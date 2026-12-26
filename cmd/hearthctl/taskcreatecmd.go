package main

// Making a task as a named person, assigned to someone, in a department, with that person's own access.
//
//	hearthctl task-create -as EMAIL -title T (-body TEXT | -body-file F) -assignee EMAIL [-space "Parent / Child"] [-priority N] [-due YYYY-MM-DD] [-apply]
//
// It runs the same document service the page and the API run, for the subjects of the person named, so the task is theirs
// (created by them, with the assignee given access as a task made with an assignee always does) and the creation is audited
// the page's way. Without -apply it resolves everyone and says what it would make. With -apply it reads the task back and
// prints its id, its assignee and its department.

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"os"
	"strings"
	"time"

	"github.com/Embernet-ai/hearth/internal/authz"
	"github.com/Embernet-ai/hearth/internal/docs"
	"github.com/Embernet-ai/hearth/internal/platform/pg"
)

func runTaskCreate(ctx context.Context, args []string) error {
	fs := flag.NewFlagSet("task-create", flag.ExitOnError)
	dsn := envFlag(fs, "dsn", "HEARTH_DATABASE_URL", "Postgres URL, or HEARTH_DATABASE_URL")
	as := fs.String("as", "", "email of the person who makes the task (required)")
	title := fs.String("title", "", "the task's title (required)")
	body := fs.String("body", "", "the task's body, markdown")
	bodyFile := fs.String("body-file", "", "read the body from this file instead")
	assignee := fs.String("assignee", "", "email of who the task is assigned to (required)")
	space := fs.String("space", "", "the department, by name or \"Parent / Child\"")
	priority := fs.Int("priority", 2, "priority 0 to 4, the page's own scale")
	due := fs.String("due", "", "due day, YYYY-MM-DD")
	apply := fs.Bool("apply", false, "make it. Without this nothing changes")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if *as == "" || strings.TrimSpace(*title) == "" || *assignee == "" {
		return errors.New("-as, -title and -assignee are required")
	}
	text := *body
	if *bodyFile != "" {
		raw, err := os.ReadFile(*bodyFile)
		if err != nil {
			return err
		}
		text = string(raw)
	}
	if strings.TrimSpace(text) == "" {
		return errors.New("a body is required: -body or -body-file")
	}
	if strings.TrimSpace(*dsn) == "" {
		return errors.New("a database is required: -dsn or HEARTH_DATABASE_URL")
	}
	var dueAt *time.Time
	if *due != "" {
		d, err := time.Parse("2006-01-02", *due)
		if err != nil {
			return fmt.Errorf("-due: %w", err)
		}
		dueAt = &d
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
	to, err := personByEmail(ctx, pools.Web, orgID, *assignee)
	if err != nil {
		return err
	}
	var spaceID *string
	if strings.TrimSpace(*space) != "" {
		parts := strings.Split(*space, "/")
		name := strings.TrimSpace(parts[len(parts)-1])
		parent := ""
		if len(parts) > 1 {
			parent = strings.TrimSpace(parts[len(parts)-2])
		}
		rows, err := pools.Web.Query(ctx, `
			SELECT s.id::text FROM spaces s LEFT JOIN spaces p ON p.id = s.parent_id
			 WHERE s.org_id = $1 AND s.deleted_at IS NULL AND lower(s.name) = lower($2) AND ($3 = '' OR lower(p.name) = lower($3))`, orgID, name, parent)
		if err != nil {
			return err
		}
		var ids []string
		for rows.Next() {
			var id string
			if err := rows.Scan(&id); err != nil {
				rows.Close()
				return err
			}
			ids = append(ids, id)
		}
		rows.Close()
		if len(ids) != 1 {
			return fmt.Errorf("%q names %d departments, want exactly one: write it as \"Parent / Child\"", *space, len(ids))
		}
		spaceID = &ids[0]
	}
	if !*apply {
		fmt.Printf("would make task %q for %s, made by %s, in %q; nothing changed, add -apply\n", *title, *assignee, *as, *space)
		return nil
	}
	id, line, err := taskCreateDo(ctx, pools, orgID, who, to, spaceID, strings.TrimSpace(*title), text, int16(*priority), dueAt)
	if err != nil {
		return err
	}
	fmt.Printf("made task %s %s, read back\n", id, line)
	return nil
}

// taskCreateDo is the work, apart from the flags and the lookups, so a test can run it against a database it built.
func taskCreateDo(ctx context.Context, pools *pg.Pools, orgID, who, to string, spaceID *string, title, text string, priority int16, dueAt *time.Time) (string, string, error) {
	az := authz.New(pools.Web)
	actor, err := az.SubjectsFor(ctx, orgID, who)
	if err != nil {
		return "", "", fmt.Errorf("resolve the maker's access: %w", err)
	}
	svc := docs.New(pools.Web, az)
	d, err := svc.Create(ctx, orgID, actor, docs.CreateParams{
		Kind: docs.KindTask, Title: title, Body: text, SpaceID: spaceID,
		Task: &docs.TaskFields{Status: "todo", Priority: priority, AssigneeID: &to, DueAt: dueAt},
	})
	if err != nil {
		return "", "", err
	}
	var gotAssignee, gotSpace, gotTitle string
	if err := pools.Web.QueryRow(ctx, `
		SELECT COALESCE(t.assignee_id::text,''), COALESCE(s.name,''), d.title
		  FROM documents d JOIN task_fields t ON t.document_id = d.id LEFT JOIN spaces s ON s.id = d.space_id
		 WHERE d.id = $1`, d.ID).Scan(&gotAssignee, &gotSpace, &gotTitle); err != nil {
		return "", "", fmt.Errorf("read back: %w", err)
	}
	if gotAssignee != to {
		return "", "", fmt.Errorf("read back: assignee is %s, wanted %s", gotAssignee, to)
	}
	return d.ID, fmt.Sprintf("%q assigned to %s in %q", gotTitle, gotAssignee, gotSpace), nil
}
