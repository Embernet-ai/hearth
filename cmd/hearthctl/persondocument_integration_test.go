package main

import (
	"context"
	"log/slog"
	"os"
	"testing"

	"github.com/google/uuid"

	"github.com/Embernet-ai/hearth/internal/platform/pg"
	"github.com/Embernet-ai/hearth/internal/schedule"
)

// A document filed on a profile goes through the same AddDocument the API calls, writes one audit row naming the admin, is refused
// for somebody who is not a manager, and the profile lists it.
func TestPersonDocumentIsAuditedAndRefusedForNonManagers(t *testing.T) {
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
	org, admin, person, other := uuid.NewString(), uuid.NewString(), uuid.NewString(), uuid.NewString()
	exec := func(q string, a ...any) {
		t.Helper()
		if _, err := db.Exec(ctx, q, a...); err != nil {
			t.Fatalf("%s: %v", q, err)
		}
	}
	exec(`INSERT INTO orgs (id, slug, name) VALUES ($1,$2,'Person Doc Test')`, org, "pd-"+org[:8])
	for id, n := range map[string]string{admin: "Admin", person: "Person", other: "Other"} {
		exec(`INSERT INTO principals (id, org_id, kind, display_name) VALUES ($1,$2,'user',$3)`, id, org, n)
	}
	exec(`INSERT INTO capability_grants (org_id, principal_id, capability, granted_by) VALUES ($1,$2,'super_admin',$2)`, org, admin)
	t.Cleanup(func() {
		for _, q := range []string{`SELECT audit_purge_org($1)`, `DELETE FROM principal_documents WHERE org_id=$1`, `DELETE FROM capability_grants WHERE org_id=$1`, `DELETE FROM principals WHERE org_id=$1`, `DELETE FROM orgs WHERE id=$1`} {
			_, _ = db.Exec(context.Background(), q, org)
		}
	})
	sched := schedule.New(db, nil, nil)
	if _, err := sched.AddDocument(ctx, org, other, person, schedule.Document{Name: "x"}); err == nil {
		t.Fatal("a person who is not a manager filed a document")
	}
	d, err := sched.AddDocument(ctx, org, admin, person, schedule.Document{Name: "Training certificate", FileKey: "file-1"})
	if err != nil {
		t.Fatal(err)
	}
	var n int
	if err := db.QueryRow(ctx, `SELECT count(*) FROM audit_log WHERE org_id=$1 AND action=$2 AND entity_id=$3 AND actor_id=$4`,
		org, schedule.ActionDocument, d.ID, admin).Scan(&n); err != nil || n != 1 {
		t.Fatalf("audit rows for the filing: %d, %v", n, err)
	}
	if err := db.QueryRow(ctx, `SELECT count(*) FROM principal_documents WHERE principal_id=$1 AND file_key='file-1' AND archived_at IS NULL`, person).Scan(&n); err != nil || n != 1 {
		t.Fatalf("profile document rows: %d, %v", n, err)
	}
}
