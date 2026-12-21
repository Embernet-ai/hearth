package main

// Closing or noting tasks as a named person, with that person's own access.
//
//	hearthctl task-update -as EMAIL -ids ID[,ID] -note TEXT [-close] [-apply]
//
// It runs the same document service the web page and the API run, for the subjects of the person named, so it reaches the
// tasks that person can reach (including the ones private to them) and nothing else. The note is added to the end of each
// task body under a dated line, and -close also sets the task done. Without -apply it reads each task and says what would
// change. A task already done is left alone.

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"strings"
	"time"

	"github.com/Embernet-ai/hearth/internal/authz"
	"github.com/Embernet-ai/hearth/internal/docs"
	"github.com/Embernet-ai/hearth/internal/platform/pg"
)

// taskNote is the body with the dated note added under a rule, the same shape the other closing notes use.
func taskNote(body, label string, day time.Time, note string) string {
	return strings.TrimRight(body, "\n") + "\n\n---\n" + label + " " + day.Format("2006-01-02") + ".\n\n" + strings.TrimSpace(note) + "\n"
}

func runTaskUpdate(ctx context.Context, args []string) error {
	fs := flag.NewFlagSet("task-update", flag.ExitOnError)
	dsn := envFlag(fs, "dsn", "HEARTH_DATABASE_URL", "Postgres URL, or HEARTH_DATABASE_URL")
	as := fs.String("as", "", "email of the person who acts (required)")
	ids := fs.String("ids", "", "comma separated task ids, full or the first 8 characters")
	note := fs.String("note", "", "the note added to the end of each task (required)")
	closeIt := fs.Bool("close", false, "also set each task done")
	apply := fs.Bool("apply", false, "do it. Without this nothing changes")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if *as == "" || strings.TrimSpace(*note) == "" {
		return errors.New("-as and -note are required")
	}
	if strings.TrimSpace(*dsn) == "" {
		return errors.New("a database is required: -dsn or HEARTH_DATABASE_URL")
	}
	var want []string
	for _, id := range strings.Split(*ids, ",") {
		if id = strings.TrimSpace(id); id != "" {
			want = append(want, id)
		}
	}
	if len(want) == 0 {
		return errors.New("name at least one task in -ids")
	}
	pools, err := pg.Open(ctx, pg.DefaultOptions(*dsn))
	if err != nil {
		return err
	}
	defer pools.Close()
	orgID, _, err := soleOwner(ctx, pools)
	if err != nil {
		return err
	}
	who, err := personByEmail(ctx, pools.Web, orgID, *as)
	if err != nil {
		return err
	}
	az := authz.New(pools.Web)
	actor, err := az.SubjectsFor(ctx, orgID, who)
	if err != nil {
		return fmt.Errorf("resolve %s's access: %w", *as, err)
	}
	svc := docs.New(pools.Web, az)
	failed := 0
	for _, w := range want {
		id := w
		if len(w) < 36 {
			if err := pools.Web.QueryRow(ctx, `SELECT d.id::text FROM documents d WHERE d.org_id=$1 AND d.kind='task' AND d.id::text LIKE $2 || '%' LIMIT 2`, orgID, w).Scan(&id); err != nil {
				failed++
				fmt.Printf("NOT FOUND %s: %v\n", w, err)
				continue
			}
		}
		d, err := svc.Get(ctx, orgID, actor, id)
		if err != nil {
			failed++
			fmt.Printf("REFUSED %s: %v\n", w, err)
			continue
		}
		label := "Update"
		p := docs.UpdateParams{ExpectedVersion: d.Version}
		if *closeIt {
			label = "Closed"
			done := "done"
			p.Task = &docs.TaskPatch{Status: &done}
		}
		nb := taskNote(d.Body, label, time.Now().UTC(), *note)
		p.Body = &nb
		if !*apply {
			fmt.Printf("would %s %s: %s\n", strings.ToLower(label), id, d.Title)
			continue
		}
		if _, err := svc.Update(ctx, orgID, actor, id, p); err != nil {
			failed++
			fmt.Printf("FAILED %s: %v\n", w, err)
			continue
		}
		fmt.Printf("%s %s: %s\n", strings.ToLower(label), id, d.Title)
	}
	if !*apply {
		fmt.Println("nothing changed, add -apply")
	}
	if failed > 0 {
		return fmt.Errorf("%d refused or failed", failed)
	}
	return nil
}
