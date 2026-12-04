package main

import (
	"context"
	"log/slog"
	"os"
	"testing"

	"github.com/google/uuid"

	"github.com/Embernet-ai/hearth/internal/authz"
	"github.com/Embernet-ai/hearth/internal/docs"
	"github.com/Embernet-ai/hearth/internal/importer/clickup"
	"github.com/Embernet-ai/hearth/internal/platform/pg"
)

// SharePoint and OneDrive links the ClickUp import made come off their tasks, with an UNDO line each; a Drive link, and a
// link somebody added in Hearth, stay. A dry run writes nothing.
func TestDropLinksRemovesOnlyTheImportedMicrosoftLinks(t *testing.T) {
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
	exec(`INSERT INTO orgs (id, slug, name) VALUES ($1,$2,'Repair Test')`, org, "ci-"+org[:8])
	exec(`INSERT INTO principals (id, org_id, kind, display_name) VALUES ($1,$2,'user','Owner')`, admin, org)
	exec(`INSERT INTO local_credentials (principal_id, org_id, email, password_hash) VALUES ($1,$2,'owner@x.test','')`, admin, org)
	exec(`INSERT INTO capability_grants (org_id, principal_id, capability, granted_by) VALUES ($1,$2,'super_admin',$2)`, org, admin)
	t.Cleanup(func() {
		for _, q := range []string{
			`SELECT audit_purge_org($1)`, `DELETE FROM external_refs WHERE org_id=$1`, `DELETE FROM entity_links WHERE org_id=$1`,
			`DELETE FROM files WHERE org_id=$1`, `DELETE FROM grants WHERE org_id=$1`,
			`DELETE FROM document_versions WHERE document_id IN (SELECT id FROM documents WHERE org_id=$1)`,
			`DELETE FROM outbox WHERE org_id=$1`, `DELETE FROM documents WHERE org_id=$1`,
			`DELETE FROM capability_grants WHERE org_id=$1`, `DELETE FROM local_credentials WHERE org_id=$1`,
			`DELETE FROM principals WHERE org_id=$1`, `DELETE FROM orgs WHERE id=$1`,
		} {
			_, _ = db.Exec(context.Background(), q, org)
		}
	})
	az := authz.New(db)
	actor, err := az.SubjectsFor(ctx, org, admin)
	if err != nil {
		t.Fatal(err)
	}
	svc := docs.New(db, az)
	doc, err := svc.Create(ctx, org, actor, docs.CreateParams{Kind: docs.KindTask, Title: "a task with attachments"})
	if err != nil {
		t.Fatal(err)
	}
	link := func(provider, item, url string) string {
		id := uuid.NewString()
		exec(`INSERT INTO connector_file_links (id, org_id, principal_id, provider, drive_id, item_id, name, web_url, document_id)
		      VALUES ($1,$2,$3,$4,'',$5,'f',$6,$7)`, id, org, admin, provider, item, url, doc.ID)
		exec(`INSERT INTO external_refs (org_id, source, external_id, entity_type, entity_id) VALUES ($1,'clickup',$2,'file_link',$3)`, org, "attachment:"+item, id)
		return id
	}
	sp := link("microsoft", "clickup:A1", "https://x.sharepoint.com/sites/p/a.pdf")
	od := link("microsoft", "clickup:A2", "https://1drv.ms/x/abc")
	gd := link("google", "clickup:A3", "https://drive.google.com/file/d/z")
	mine := link("microsoft", "item-picked-by-a-person", "https://x.sharepoint.com/sites/p/b.pdf")
	snap := &clickup.Snapshot{}
	logf := func(string, ...any) {}
	count := func() (n int) {
		_ = db.QueryRow(ctx, `SELECT count(*) FROM connector_file_links WHERE org_id=$1`, org).Scan(&n)
		return
	}
	if err := dropLinks(ctx, db, org, snap, true, logf); err != nil || count() != 4 {
		t.Fatalf("a dry run wrote: n=%d err=%v", count(), err)
	}
	if err := dropLinks(ctx, db, org, snap, false, logf); err != nil {
		t.Fatal(err)
	}
	var left []string
	rows, _ := db.Query(ctx, `SELECT id::text FROM connector_file_links WHERE org_id=$1`, org)
	for rows.Next() {
		var id string
		_ = rows.Scan(&id)
		left = append(left, id)
	}
	rows.Close()
	if len(left) != 2 || !((left[0] == gd && left[1] == mine) || (left[0] == mine && left[1] == gd)) {
		t.Fatalf("left %v (sp %s od %s gd %s mine %s)", left, sp, od, gd, mine)
	}
	var refs int
	_ = db.QueryRow(ctx, `SELECT count(*) FROM external_refs WHERE org_id=$1 AND entity_type='file_link' AND entity_id = ANY($2::uuid[])`, org, []string{sp, od}).Scan(&refs)
	if refs != 0 {
		t.Fatalf("the ClickUp reference of a removed link was left: %d", refs)
	}
	if err := dropLinks(ctx, db, org, snap, false, logf); err != nil || count() != 2 {
		t.Fatalf("a second run changed things: n=%d err=%v", count(), err)
	}
}
