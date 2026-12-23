package main

import (
	"bytes"
	"context"
	"log/slog"
	"os"
	"strings"
	"testing"

	"github.com/google/uuid"

	"github.com/Embernet-ai/hearth/internal/authz"
	"github.com/Embernet-ai/hearth/internal/core"
	"github.com/Embernet-ai/hearth/internal/docs"
	"github.com/Embernet-ai/hearth/internal/platform/pg"
)

// Two accounts that are one person are made one: everything the emptied account holds moves to the one that stays,
// what both held keeps the stronger share, the emptied account is suspended and not deleted, the audit log is not
// rewritten, and a dry run changes nothing.
func TestPersonMergeMovesEverythingAndSuspendsTheOldAccount(t *testing.T) {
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
	org, owner, admin, keep, old := uuid.NewString(), uuid.NewString(), uuid.NewString(), uuid.NewString(), uuid.NewString()
	exec := func(q string, a ...any) {
		t.Helper()
		if _, err := db.Exec(ctx, q, a...); err != nil {
			t.Fatalf("%s: %v", q, err)
		}
	}
	exec(`INSERT INTO orgs (id, slug, name) VALUES ($1,$2,'Merge Test')`, org, "pm-"+org[:8])
	// created_at order makes the first the owner.
	exec(`INSERT INTO principals (id, org_id, kind, display_name, created_at) VALUES ($1,$2,'user','Owner', now() - interval '3 days')`, owner, org)
	exec(`INSERT INTO principals (id, org_id, kind, display_name) VALUES ($1,$2,'user','Admin')`, admin, org)
	exec(`INSERT INTO capability_grants (org_id, principal_id, capability, granted_by) VALUES ($1,$2,'super_admin',$2)`, org, admin)
	exec(`INSERT INTO principals (id, org_id, kind, display_name) VALUES ($1,$2,'user','Lucas')`, keep, org)
	exec(`INSERT INTO principals (id, org_id, kind, display_name) VALUES ($1,$2,'user','Lucas')`, old, org)
	exec(`INSERT INTO user_identities (principal_id, issuer, subject, email) VALUES ($1,'https://vord.test/realms/x','lucas-sub','lucas@example.test')`, keep)
	// The same capability on both, and one only the old account held.
	exec(`INSERT INTO capability_grants (org_id, principal_id, capability, granted_by) VALUES ($1,$2,'finance',$3),($1,$4,'finance',$3),($1,$4,'people',$3)`, org, keep, admin, old)
	team := uuid.NewString()
	exec(`INSERT INTO teams (id, org_id, name) VALUES ($1,$2,'Red')`, team, org)
	exec(`INSERT INTO team_members (team_id, principal_id) VALUES ($1,$2),($1,$3)`, team, keep, old)

	az := authz.New(db)
	ds := docs.New(db, az)
	subj := func(id string) core.Subjects {
		s, err := az.SubjectsFor(ctx, org, id)
		if err != nil {
			t.Fatal(err)
		}
		return s
	}
	t.Cleanup(func() {
		for _, q := range []string{`SELECT audit_purge_org($1)`, `DELETE FROM outbox WHERE org_id=$1`, `DELETE FROM watches WHERE principal_id IN (SELECT id FROM principals WHERE org_id=$1)`,
			`DELETE FROM grants WHERE org_id=$1`, `DELETE FROM document_assignees WHERE document_id IN (SELECT id FROM documents WHERE org_id=$1)`,
			`DELETE FROM document_versions WHERE document_id IN (SELECT id FROM documents WHERE org_id=$1)`,
			`DELETE FROM task_fields WHERE document_id IN (SELECT id FROM documents WHERE org_id=$1)`, `DELETE FROM documents WHERE org_id=$1`,
			`DELETE FROM team_members WHERE team_id=` + "'" + team + "'", `DELETE FROM teams WHERE org_id=$1`, `DELETE FROM capability_grants WHERE org_id=$1`,
			`DELETE FROM user_identities WHERE principal_id IN (SELECT id FROM principals WHERE org_id=$1)`, `DELETE FROM sessions WHERE org_id=$1`,
			`DELETE FROM principals WHERE org_id=$1`, `DELETE FROM orgs WHERE id=$1`} {
			_, _ = db.Exec(context.Background(), q, org)
		}
	})
	// Work the old account made and owns, and one the kept account made that the old account was also shared on, higher.
	mine, err := ds.Create(ctx, org, subj(old), docs.CreateParams{Kind: docs.KindTask, Title: "Made by the old account"})
	if err != nil {
		t.Fatal(err)
	}
	both, err := ds.Create(ctx, org, subj(keep), docs.CreateParams{Kind: docs.KindTask, Title: "Made by the kept account"})
	if err != nil {
		t.Fatal(err)
	}
	// The old account holds edit on it; the kept one holds admin as its creator. The reverse on a second document.
	if err := ds.Share(ctx, org, subj(keep), both.ID, core.Subject{Kind: core.SubjectPrincipal, ID: old}, core.AccessEdit, keep); err != nil {
		t.Fatal(err)
	}
	third, err := ds.Create(ctx, org, subj(old), docs.CreateParams{Kind: docs.KindTask, Title: "Old admin, kept view"})
	if err != nil {
		t.Fatal(err)
	}
	if err := ds.Share(ctx, org, subj(old), third.ID, core.Subject{Kind: core.SubjectPrincipal, ID: keep}, core.AccessView, old); err != nil {
		t.Fatal(err)
	}
	exec(`INSERT INTO watches (principal_id, entity_type, entity_id) VALUES ($1,'document',$2),($3,'document',$2)`, keep, third.ID, old)

	titles := func(id string) map[string]bool {
		rows, err := ds.Search(ctx, org, subj(id), docs.Query{})
		if err != nil {
			t.Fatal(err)
		}
		out := map[string]bool{}
		for _, r := range rows {
			out[r.Title] = true
		}
		return out
	}
	before := titles(old)
	if len(before) != 3 {
		t.Fatalf("the old account sees %v before, want its three", before)
	}
	count := func(q string, a ...any) int {
		var n int
		if err := db.QueryRow(ctx, q, a...).Scan(&n); err != nil {
			t.Fatal(err)
		}
		return n
	}
	var out bytes.Buffer
	// A dry run changes nothing.
	if err := mergePeople(ctx, db, org, admin, old, keep, "same person", false, &out); err != nil {
		t.Fatalf("dry run: %v\n%s", err, out.String())
	}
	if !strings.Contains(out.String(), "nothing changed") || count(`SELECT count(*) FROM documents WHERE owner_id=$1`, old) != 2 {
		t.Fatalf("a dry run changed something:\n%s", out.String())
	}
	out.Reset()
	if err := mergePeople(ctx, db, org, admin, old, keep, "same person", true, &out); err != nil {
		t.Fatalf("apply: %v\n%s", err, out.String())
	}
	t.Log(out.String())

	if n := count(`SELECT count(*) FROM documents WHERE owner_id=$1 OR created_by=$1`, old); n != 0 {
		t.Errorf("%d documents still name the old account", n)
	}
	if n := count(`SELECT count(*) FROM documents WHERE owner_id=$1`, keep); n != 3 {
		t.Errorf("the kept account owns %d documents, want 3", n)
	}
	// Sees everything the old account saw, and what it saw before.
	after := titles(keep)
	for ti := range before {
		if !after[ti] {
			t.Errorf("the kept account lost sight of %q", ti)
		}
	}
	// The stronger of two shares wins: edit would have been lost against admin, view against admin.
	var lvl string
	if err := db.QueryRow(ctx, `SELECT level::text FROM grants WHERE entity_id=$1 AND subject_key=$2`, third.ID, "principal:"+keep).Scan(&lvl); err != nil || lvl != "admin" {
		t.Errorf("the share on the shared document is %q (%v), want admin", lvl, err)
	}
	// Capabilities: the one only the old account held moved, the duplicate stayed behind.
	if n := count(`SELECT count(*) FROM capability_grants WHERE principal_id=$1 AND capability='people'`, keep); n != 1 {
		t.Errorf("the capability only the old account held did not move")
	}
	if n := count(`SELECT count(*) FROM capability_grants WHERE principal_id=$1`, keep); n != 2 {
		t.Errorf("the kept account holds %d capabilities, want finance and people", n)
	}
	// Suspending the old account drops the duplicate capability it still held, since a suspended account
	// keeps no grants, and the suspension's audit row names it so the record is not lost.
	if n := count(`SELECT count(*) FROM capability_grants WHERE principal_id=$1`, old); n != 0 {
		t.Errorf("the suspended old account still holds %d capabilities", n)
	}
	if n := count(`SELECT count(*) FROM audit_log WHERE org_id=$1 AND action='person.status' AND entity_id=$2 AND after ? 'removed_capabilities'`, org, old); n != 1 {
		t.Errorf("%d person.status rows name the dropped capability, want 1", n)
	}
	// Suspended, not deleted; its sign-in untouched; the audit log not rewritten and a merge row written.
	var status string
	if err := db.QueryRow(ctx, `SELECT status FROM principals WHERE id=$1`, old).Scan(&status); err != nil || status != "suspended" {
		t.Errorf("the old account is %q (%v), want suspended", status, err)
	}
	if n := count(`SELECT count(*) FROM audit_log WHERE org_id=$1 AND action='person.merge' AND entity_id=$2`, org, keep); n != 1 {
		t.Errorf("%d person.merge audit rows, want 1", n)
	}
	if n := count(`SELECT count(*) FROM user_identities WHERE principal_id=$1`, keep); n != 1 {
		t.Errorf("the kept account's sign-in changed")
	}
	// Merging again is refused: the old account is no longer active.
	if err := mergePeople(ctx, db, org, admin, old, keep, "again", true, &out); err == nil {
		t.Error("a second merge of the same account was accepted")
	}
	_ = mine
}
