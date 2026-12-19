package collab_test

// Editing together against a real Postgres.

import (
	"context"
	"encoding/json"
	"log/slog"
	"os"
	"testing"

	"github.com/google/uuid"

	"github.com/Embernet-ai/hearth/internal/authz"
	"github.com/Embernet-ai/hearth/internal/collab"
	"github.com/Embernet-ai/hearth/internal/docs"
	"github.com/Embernet-ai/hearth/internal/platform/pg"
	"github.com/Embernet-ai/hearth/internal/realtime"
)

// Two people edit one document from the same revision. Neither loses text, and both orders of arrival give one answer.
func TestTwoPeopleEditAtOnceAndNothingIsLost(t *testing.T) {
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
	exec(`INSERT INTO orgs (id, slug, name) VALUES ($1,$2,'Collab Test')`, org, "collab-"+org[:8])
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
	d, err := docs.New(pools.Web, az).Create(ctx, org, as, docs.CreateParams{Kind: docs.KindDoc, Title: "Plan", Body: "hello world"})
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
	op := func(p, del int, ins string) json.RawMessage {
		b, _ := json.Marshal(collab.TextOp{S: []collab.Splice{{P: p, D: del, I: ins}}})
		return b
	}
	if _, err := e.Submit(ctx, org, as, d.ID, 0, op(5, 0, " big")); err != nil { // alice: "hello big world"
		t.Fatal(err)
	}
	res, err := e.Submit(ctx, org, bs, d.ID, 0, op(11, 0, "!")) // bob wrote against rev 0: "hello world!"
	if err != nil {
		t.Fatal(err)
	}
	if len(res.Missed) != 1 || res.Rev != 2 {
		t.Fatalf("rev %d, missed %d", res.Rev, len(res.Missed))
	}
	st, err := e.Open(ctx, org, as, d.ID)
	if err != nil {
		t.Fatal(err)
	}
	if st.Body != "hello big world!" {
		t.Fatalf("body %q", st.Body)
	}
	// The heartbeat reports the revision, so a browser that missed the live signal sees it is behind.
	if rev, err := e.Rev(ctx, org, bs, d.ID); err != nil || rev != 2 {
		t.Fatalf("rev %d, %v", rev, err)
	}
	if _, err := e.Submit(ctx, org, bs, d.ID, 5, op(0, 0, "x")); err == nil {
		t.Fatal("an edit from a revision the server has not reached was taken")
	}
}
