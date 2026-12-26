package main

import (
	"context"
	"log/slog"
	"os"
	"testing"

	"github.com/google/uuid"

	"github.com/Embernet-ai/hearth/internal/platform/pg"
)

// task-create makes a task as a named person, assigned to somebody else and in a department, and the person it is assigned to
// can see it and holds it as their own.
func TestTaskCreateAssignsAndFilesIt(t *testing.T) {
	dsn := os.Getenv("TEST_DATABASE_URL")
	if dsn == "" {
		t.Skip("TEST_DATABASE_URL not set")
	}
	ctx := context.Background()
	pools, err := pg.Open(ctx, pg.DefaultOptions(dsn))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(pools.Close)
	if err := pg.Migrate(ctx, pools, slog.New(slog.NewTextHandler(os.Stderr, &slog.HandlerOptions{Level: slog.LevelError}))); err != nil {
		t.Fatal(err)
	}
	db := pools.Web
	org, maker, lead, dept := uuid.NewString(), uuid.NewString(), uuid.NewString(), uuid.NewString()
	exec := func(q string, a ...any) {
		t.Helper()
		if _, err := db.Exec(ctx, q, a...); err != nil {
			t.Fatalf("%s: %v", q, err)
		}
	}
	exec(`INSERT INTO orgs (id, slug, name) VALUES ($1,$2,'Task Create Test')`, org, "tc-"+org[:8])
	exec(`INSERT INTO principals (id, org_id, kind, display_name) VALUES ($1,$2,'user','Maker'),($3,$2,'user','Lead')`, maker, org, lead)
	exec(`INSERT INTO spaces (id, org_id, name, kind, created_by) VALUES ($1,$2,'Engineering','area',$3)`, dept, org, maker)
	t.Cleanup(func() {
		for _, q := range []string{`SELECT audit_purge_org($1)`, `DELETE FROM documents WHERE org_id=$1`, `DELETE FROM spaces WHERE org_id=$1`, `DELETE FROM principals WHERE org_id=$1`, `DELETE FROM orgs WHERE id=$1`} {
			_, _ = db.Exec(context.Background(), q, org)
		}
	})
	id, line, err := taskCreateDo(ctx, pools, org, maker, lead, &dept, "EmberOps on a Go framework", "the whole brief", 3, nil)
	if err != nil {
		t.Fatal(err)
	}
	var assignee, space, status string
	if err := db.QueryRow(ctx, `SELECT t.assignee_id::text, d.space_id::text, t.status FROM documents d JOIN task_fields t ON t.document_id=d.id WHERE d.id=$1`, id).Scan(&assignee, &space, &status); err != nil {
		t.Fatal(err)
	}
	if assignee != lead || space != dept || status != "todo" {
		t.Fatalf("task = assignee %s space %s status %s (%s)", assignee, space, status, line)
	}
	var sees bool
	if err := db.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM grants WHERE org_id=$1 AND entity_type='document' AND entity_id=$2 AND subject_key LIKE '%'||$3 AND level='edit')`, org, id, lead).Scan(&sees); err != nil || !sees {
		t.Fatalf("the assignee holds no edit grant on the task: %v", err)
	}
}
