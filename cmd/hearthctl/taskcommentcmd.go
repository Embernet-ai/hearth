package main

// Commenting on tasks as a named person, with that person's own access.
//
//	hearthctl task-comment -as EMAIL -ids ID[,ID] -body TEXT [-apply]
//
// It runs the same channels service the document page runs, for the subjects of the person named, so it reaches the tasks that
// person can reach (including the ones private to them) and nothing else. The comment is a real comment: it shows in the
// thread, it carries that person as its author, it notifies anyone it mentions, and the post is recorded as an event. Without
// -apply it reads each task and says what would be posted.

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"strings"

	"github.com/Embernet-ai/hearth/internal/authz"
	"github.com/Embernet-ai/hearth/internal/channels"
	"github.com/Embernet-ai/hearth/internal/core"
	"github.com/Embernet-ai/hearth/internal/docs"
	"github.com/Embernet-ai/hearth/internal/platform/pg"
)

// splitTaskIDs turns the -ids list into its ids, dropping blanks and doubles.
func splitTaskIDs(list string) []string {
	var out []string
	seen := map[string]bool{}
	for _, id := range strings.Split(list, ",") {
		if id = strings.TrimSpace(id); id != "" && !seen[id] {
			seen[id] = true
			out = append(out, id)
		}
	}
	return out
}

func runTaskComment(ctx context.Context, args []string) error {
	fs := flag.NewFlagSet("task-comment", flag.ExitOnError)
	dsn := envFlag(fs, "dsn", "HEARTH_DATABASE_URL", "Postgres URL, or HEARTH_DATABASE_URL")
	as := fs.String("as", "", "email of the person who comments (required)")
	ids := fs.String("ids", "", "comma separated task ids, full or the first 8 characters")
	body := fs.String("body", "", "the comment (required)")
	apply := fs.Bool("apply", false, "post it. Without this nothing changes")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if *as == "" || strings.TrimSpace(*body) == "" {
		return errors.New("-as and -body are required")
	}
	if strings.TrimSpace(*dsn) == "" {
		return errors.New("a database is required: -dsn or HEARTH_DATABASE_URL")
	}
	want := splitTaskIDs(*ids)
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
	chat := channels.New(pools.Web, az)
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
		if !*apply {
			fmt.Printf("would comment on %s: %s\n", id, d.Title)
			continue
		}
		m, err := chat.Post(ctx, orgID, actor, channels.PostParams{Entity: core.Ref{Type: core.EntityDocument, ID: id}, Body: *body})
		if err != nil {
			failed++
			fmt.Printf("FAILED %s: %v\n", w, err)
			continue
		}
		fmt.Printf("commented %s comment %s: %s\n", id, m.ID, d.Title)
	}
	if !*apply {
		fmt.Println("nothing changed, add -apply")
	}
	if failed > 0 {
		return fmt.Errorf("%d refused or failed", failed)
	}
	return nil
}
