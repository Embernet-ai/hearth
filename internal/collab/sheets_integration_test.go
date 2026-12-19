package collab_test

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"os"
	"testing"

	"github.com/google/uuid"

	"github.com/Embernet-ai/hearth/internal/authz"
	"github.com/Embernet-ai/hearth/internal/collab"
	"github.com/Embernet-ai/hearth/internal/docs"
	"github.com/Embernet-ai/hearth/internal/platform/pg"
	"github.com/Embernet-ai/hearth/internal/realtime"
	"github.com/Embernet-ai/hearth/internal/sheets"
)

// Alice protects a block of a sheet. The engine hands her principal to the sheet kind, which refuses Bob's edit of the
// block before anything is logged, takes his edit elsewhere, and lets only Alice lift the rule.
func TestProtectedRangeRefusesOtherEditors(t *testing.T) {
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
	log := slog.New(slog.NewTextHandler(os.Stderr, &slog.HandlerOptions{Level: slog.LevelError}))
	if err := pg.Migrate(ctx, pools, log); err != nil {
		t.Fatal(err)
	}
	az := authz.New(pools.Web)
	org, alice, bob := uuid.NewString(), uuid.NewString(), uuid.NewString()
	exec := func(sql string, args ...any) {
		t.Helper()
		if _, err := pools.Web.Exec(ctx, sql, args...); err != nil {
			t.Fatal(err)
		}
	}
	exec(`INSERT INTO orgs (id, slug, name) VALUES ($1,$2,'Collab Sheet Test')`, org, "collab-"+org[:8])
	for n, id := range map[string]string{"Alice": alice, "Bob": bob} {
		exec(`INSERT INTO principals (id, org_id, kind, display_name) VALUES ($1,$2,'user',$3)`, id, org, n)
	}
	t.Cleanup(func() {
		for _, q := range []string{`SELECT audit_purge_org($1)`, `DELETE FROM outbox WHERE org_id=$1`, `DELETE FROM grants WHERE org_id=$1`,
			`DELETE FROM document_versions WHERE document_id IN (SELECT id FROM documents WHERE org_id=$1)`,
			`DELETE FROM documents WHERE org_id=$1`, `DELETE FROM principals WHERE org_id=$1`, `DELETE FROM orgs WHERE id=$1`} {
			_, _ = pools.Web.Exec(context.Background(), q, org)
		}
	})
	as, err := az.SubjectsFor(ctx, org, alice)
	if err != nil {
		t.Fatal(err)
	}
	bs, err := az.SubjectsFor(ctx, org, bob)
	if err != nil {
		t.Fatal(err)
	}
	d, err := docs.New(pools.Web, az).Create(ctx, org, as, docs.CreateParams{Kind: docs.KindSheet, Title: "Budget", Body: ""})
	if err != nil {
		t.Fatal(err)
	}
	// Bob may edit it too.
	exec(`INSERT INTO grants (id, org_id, entity_type, entity_id, subject_key, level, granted_by) VALUES (gen_random_uuid(), $1, 'document', $2, $3, 'edit', $4)`,
		org, d.ID, "principal:"+bob, alice)
	bs, err = az.SubjectsFor(ctx, org, bob)
	if err != nil {
		t.Fatal(err)
	}

	e := collab.New(pools.Web, az, realtime.NewHub(log), log)
	e.Register(docs.KindSheet, sheets.Kind{})
	op := func(o sheets.Op) json.RawMessage { b, _ := json.Marshal(o); return b }
	v := func(s string) *string { return &s }
	if _, err := e.Submit(ctx, org, as, d.ID, 0, op(sheets.Op{T: "protect", ID: "p1", Prot: &sheets.Protect{ID: "p1", Range: "B1:B9"}})); err != nil {
		t.Fatal(err)
	}
	set := func(a string) sheets.Op { return sheets.Op{T: "set", Cells: []sheets.SetCell{{C: a, V: v("9")}}} }
	if _, err := e.Submit(ctx, org, bs, d.ID, 1, op(set("B2"))); !errors.Is(err, sheets.ErrProtected) {
		t.Fatalf("bob inside the block: %v", err)
	}
	if _, err := e.Submit(ctx, org, bs, d.ID, 1, op(set("A2"))); err != nil {
		t.Fatalf("bob outside the block: %v", err)
	}
	if _, err := e.Submit(ctx, org, as, d.ID, 2, op(set("B2"))); err != nil {
		t.Fatalf("alice inside the block: %v", err)
	}
	if _, err := e.Submit(ctx, org, bs, d.ID, 3, op(sheets.Op{T: "protect", ID: "p1"})); !errors.Is(err, sheets.ErrProtected) {
		t.Fatalf("bob lifting the rule: %v", err)
	}
	st, err := e.Open(ctx, org, as, d.ID)
	if err != nil {
		t.Fatal(err)
	}
	g, _ := sheets.Parse(st.Body)
	if g.Cells["B2"] == nil || g.Cells["B2"].V != "9" || g.Cells["A2"] == nil || len(g.Prot) != 1 || g.Prot[0].Editors[0] != as.Principal() {
		t.Fatalf("body %s", st.Body)
	}
}
