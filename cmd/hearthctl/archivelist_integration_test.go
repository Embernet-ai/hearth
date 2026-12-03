package main

import (
	"context"
	"log/slog"
	"os"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/Embernet-ai/hearth/internal/authz"
	"github.com/Embernet-ai/hearth/internal/docs"
	"github.com/Embernet-ai/hearth/internal/importer/clickup"
	"github.com/Embernet-ai/hearth/internal/platform/pg"
)

// clickup-gap archive-list against a real Postgres: it archives only the live tasks of the named list, leaves the
// other lists' tasks and the ones already archived alone, writes the event and the audit row, changes nothing on a dry
// run, and what it archived comes back from the Archive page.
func TestArchiveListArchivesOnlyThatListThroughTheDeletePath(t *testing.T) {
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
	org, admin := uuid.NewString(), uuid.NewString()
	exec := func(q string, a ...any) {
		t.Helper()
		if _, err := db.Exec(ctx, q, a...); err != nil {
			t.Fatalf("%s: %v", q, err)
		}
	}
	exec(`INSERT INTO orgs (id, slug, name) VALUES ($1,$2,'Archive List Test')`, org, "ci-"+org[:8])
	exec(`INSERT INTO principals (id, org_id, kind, display_name) VALUES ($1,$2,'user','Owner')`, admin, org)
	exec(`INSERT INTO local_credentials (principal_id, org_id, email, password_hash) VALUES ($1,$2,'owner@x.test','')`, admin, org)
	exec(`INSERT INTO capability_grants (org_id, principal_id, capability, granted_by) VALUES ($1,$2,'super_admin',$2)`, org, admin)
	t.Cleanup(func() {
		for _, q := range []string{
			`SELECT audit_purge_org($1)`, `DELETE FROM external_refs WHERE org_id=$1`, `DELETE FROM grants WHERE org_id=$1`,
			`DELETE FROM document_versions WHERE document_id IN (SELECT id FROM documents WHERE org_id=$1)`,
			`DELETE FROM task_fields WHERE document_id IN (SELECT id FROM documents WHERE org_id=$1)`,
			`DELETE FROM outbox WHERE org_id=$1`, `DELETE FROM documents WHERE org_id=$1`,
			`DELETE FROM capability_grants WHERE org_id=$1`, `DELETE FROM local_credentials WHERE org_id=$1`,
			`DELETE FROM principals WHERE org_id=$1`, `DELETE FROM orgs WHERE id=$1`,
		} {
			_, _ = db.Exec(context.Background(), q, org)
		}
	})
	az := authz.New(db)
	subj, err := az.SubjectsFor(ctx, org, admin)
	if err != nil {
		t.Fatal(err)
	}
	svc := docs.New(db, az)
	mk := func(title, ext string) string {
		d, err := svc.Create(ctx, org, subj, docs.CreateParams{Kind: docs.KindTask, Title: title})
		if err != nil {
			t.Fatal(err)
		}
		exec(`INSERT INTO external_refs (org_id, source, external_id, entity_type, entity_id) VALUES ($1,'clickup',$2,'document',$3)`, org, ext, d.ID)
		return d.ID
	}
	a1, a2 := mk("contact one", "A1"), mk("contact two", "A2")
	aOld := mk("contact already archived", "A3")
	other := mk("a real task in another list", "B1")
	if err := svc.Delete(ctx, org, subj, aOld); err != nil {
		t.Fatal(err)
	}
	snap := &clickup.Snapshot{Lists: []clickup.SnapList{
		{List: clickup.List{ID: "contacts", Name: "Imported Contacts"}, Tasks: []clickup.Task{{ExternalID: "A1"}, {ExternalID: "A2"}, {ExternalID: "A3"}}},
		{List: clickup.List{ID: "work", Name: "Work"}, Tasks: []clickup.Task{{ExternalID: "B1"}}},
	}}
	logf := func(string, ...any) {}
	deleted := func(id string) bool {
		var at *time.Time
		if err := db.QueryRow(ctx, `SELECT deleted_at FROM documents WHERE id=$1`, id).Scan(&at); err != nil {
			t.Fatal(err)
		}
		return at != nil
	}
	count := func(q string, a ...any) int {
		var n int
		if err := db.QueryRow(ctx, q, a...).Scan(&n); err != nil {
			t.Fatal(err)
		}
		return n
	}
	auditRows := func() int {
		return count(`SELECT count(*) FROM audit_log WHERE org_id=$1 AND action='document.delete'`, org)
	}
	eventRows := func() int {
		return count(`SELECT count(*) FROM outbox WHERE org_id=$1 AND event='deleted'`, org)
	}
	auditBefore, eventsBefore := auditRows(), eventRows() // the one task deleted in setup

	// A dry run changes nothing.
	if err := archiveListTasks(ctx, db, org, admin, snap, []string{"contacts"}, true, logf); err != nil {
		t.Fatal(err)
	}
	if deleted(a1) || deleted(a2) || auditRows() != auditBefore || eventRows() != eventsBefore {
		t.Fatal("a dry run changed something")
	}

	if err := archiveListTasks(ctx, db, org, admin, snap, []string{"contacts"}, false, logf); err != nil {
		t.Fatal(err)
	}
	if !deleted(a1) || !deleted(a2) {
		t.Fatal("the named list's live tasks were not archived")
	}
	if deleted(other) {
		t.Fatal("a task in another list was archived")
	}
	if auditRows() != auditBefore+2 || eventRows() != eventsBefore+2 {
		t.Fatalf("audit %d (want %d), events %d (want %d)", auditRows(), auditBefore+2, eventRows(), eventsBefore+2)
	}
	// The one that was already archived keeps its single audit row: nothing was done to it again.
	if n := count(`SELECT count(*) FROM audit_log WHERE org_id=$1 AND action='document.delete' AND entity_id=$2`, org, aOld); n != 1 {
		t.Fatalf("the already archived task has %d delete rows", n)
	}

	// A second run finds nothing live and writes nothing.
	if err := archiveListTasks(ctx, db, org, admin, snap, []string{"contacts"}, false, logf); err != nil {
		t.Fatal(err)
	}
	if auditRows() != auditBefore+2 {
		t.Fatal("a second run wrote again")
	}

	// And it comes back from the Archive page.
	if _, err := svc.Unarchive(ctx, org, subj, a1); err != nil {
		t.Fatal(err)
	}
	if deleted(a1) || !deleted(a2) {
		t.Fatal("restoring one brought back the wrong set")
	}
}
