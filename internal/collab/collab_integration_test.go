package collab_test

// Editing together against a real Postgres.

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"os"
	"strings"
	"testing"

	"github.com/google/uuid"

	"github.com/Embernet-ai/hearth/internal/authz"
	"github.com/Embernet-ai/hearth/internal/collab"
	"github.com/Embernet-ai/hearth/internal/docs"
	"github.com/Embernet-ai/hearth/internal/esign"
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

// A rich document: two people write from the same revision, the second is told to catch up instead of being merged on the
// server, and after it sends again both steps are in the log and the body is the document it sent.
func TestRichDocumentRejectsStaleEditsAndTakesTheRetry(t *testing.T) {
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
	exec(`INSERT INTO orgs (id, slug, name) VALUES ($1,$2,'Rich Test')`, org, "rich-"+org[:8])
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
	d, err := docs.New(pools.Web, az).Create(ctx, org, as, docs.CreateParams{Kind: docs.KindDoc, Title: "Rich", Body: `{"type":"doc","content":[{"type":"paragraph"}]}`})
	if err != nil {
		t.Fatal(err)
	}
	exec(`UPDATE documents SET body_format='rich' WHERE id=$1`, d.ID)
	exec(`INSERT INTO grants (id, org_id, entity_type, entity_id, subject_key, level, granted_by) VALUES (gen_random_uuid(), $1, 'document', $2, $3, 'edit', $4)`,
		org, d.ID, "principal:"+bob, alice)
	bs, err := az.SubjectsFor(ctx, org, bob)
	if err != nil {
		t.Fatal(err)
	}
	e := collab.New(pools.Web, az, realtime.NewHub(log), log)
	mk := func(client, text string) json.RawMessage {
		b, _ := json.Marshal(map[string]any{"client": client, "steps": []any{map[string]any{"stepType": "replace", "from": 1, "to": 1}},
			"doc": map[string]any{"type": "doc", "content": []any{map[string]any{"type": "paragraph", "content": []any{map[string]any{"type": "text", "text": text}}}}}})
		return b
	}
	st, err := e.Open(ctx, org, as, d.ID)
	if err != nil || st.Format != "rich" {
		t.Fatalf("open: %v %+v", err, st)
	}
	if _, err := e.Submit(ctx, org, as, d.ID, 0, mk("a", "alice")); err != nil {
		t.Fatal(err)
	}
	if _, err := e.Submit(ctx, org, bs, d.ID, 0, mk("b", "bob")); !errors.Is(err, collab.ErrBehind) {
		t.Fatalf("stale edit: got %v, want ErrBehind", err)
	}
	ops, err := e.Since(ctx, org, bs, d.ID, 0)
	if err != nil || len(ops) != 1 || strings.Contains(string(ops[0].Op), "alice") {
		t.Fatalf("log must hold steps only: %v %d", err, len(ops))
	}
	if _, err := e.Submit(ctx, org, bs, d.ID, 1, mk("b", "alice and bob")); err != nil {
		t.Fatal(err)
	}
	st, err = e.Open(ctx, org, as, d.ID)
	if err != nil || !strings.Contains(st.Body, "alice and bob") || st.Rev != 2 {
		t.Fatalf("%v %+v", err, st)
	}
	// A version written for a rich document says rich, whoever writes it (the trigger in migration 00119).
	exec(`INSERT INTO document_versions (document_id, version, title, body, author_id) VALUES ($1, 99, 'Rich', $2, $3)`, d.ID, st.Body, alice)
	var f string
	if err := pools.Web.QueryRow(ctx, `SELECT body_format FROM document_versions WHERE document_id=$1 AND version=99`, d.ID).Scan(&f); err != nil || f != "rich" {
		t.Fatalf("a version of a rich document must say rich: %q %v", f, err)
	}
}

// A Markdown document that was imported and never opened in the editor is turned into a rich one on the server, and the rich body is the kind
// a signature request accepts: nobody has to open the editor first.
func TestAMarkdownImportBecomesARichBodyWithoutTheEditor(t *testing.T) {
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
	org, alice := uuid.NewString(), uuid.NewString()
	exec := func(sql string, args ...any) {
		t.Helper()
		if _, err := pools.Web.Exec(ctx, sql, args...); err != nil {
			t.Fatal(err)
		}
	}
	exec(`INSERT INTO orgs (id, slug, name) VALUES ($1,$2,'Rich Body Test')`, org, "rb-"+org[:8])
	exec(`INSERT INTO principals (id, org_id, kind, display_name) VALUES ($1,$2,'user','Alice')`, alice, org)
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
	d, err := docs.New(pools.Web, az).Create(ctx, org, as, docs.CreateParams{Kind: docs.KindDoc, Title: "Agreement", Body: "# Agreement\n\nI agree to **the terms**.\n"})
	if err != nil {
		t.Fatal(err)
	}
	if d.BodyFormat == docs.BodyRich {
		t.Fatal("the imported Markdown document should start as Markdown")
	}
	e := collab.New(pools.Web, az, realtime.NewHub(log), log)
	st, err := e.RichBody(ctx, org, as, d.ID)
	if err != nil {
		t.Fatal(err)
	}
	if st.Format != "rich" {
		t.Fatalf("format %q, want rich", st.Format)
	}
	fields, err := esign.Fields(st.Body)
	if err != nil {
		t.Fatalf("a signature request cannot read the converted body: %v\n%s", err, st.Body)
	}
	if len(fields) != 0 || !strings.Contains(st.Body, `"heading"`) || !strings.Contains(st.Body, `"bold"`) {
		t.Errorf("converted body: %d fields, %s", len(fields), st.Body)
	}
	// Asking again returns the same rich body, and the history keeps what the document said before.
	again, err := e.RichBody(ctx, org, as, d.ID)
	if err != nil || again.Body != st.Body || again.Version != st.Version {
		t.Errorf("second read: %v %+v", err, again)
	}
	var before int
	if err := pools.Web.QueryRow(ctx, `SELECT count(*) FROM document_versions WHERE document_id=$1 AND body LIKE '# Agreement%'`, d.ID).Scan(&before); err != nil || before != 1 {
		t.Errorf("the Markdown it was is kept in history: %d %v", before, err)
	}
}
