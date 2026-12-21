package comments_test

// Anchored comments against a real Postgres.

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"os"
	"testing"

	"github.com/google/uuid"

	"github.com/Embernet-ai/hearth/internal/authz"
	"github.com/Embernet-ai/hearth/internal/comments"
	"github.com/Embernet-ai/hearth/internal/docs"
	"github.com/Embernet-ai/hearth/internal/platform/pg"
)

// A thread on a place in a document: start it, reply, assign, resolve, reopen; a person who can only view may read it but not add to it.
func TestAnchoredThread(t *testing.T) {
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
	org, alice, bob, vera := uuid.NewString(), uuid.NewString(), uuid.NewString(), uuid.NewString()
	exec := func(sql string, args ...any) {
		t.Helper()
		if _, err := pools.Web.Exec(ctx, sql, args...); err != nil {
			t.Fatal(err)
		}
	}
	exec(`INSERT INTO orgs (id, slug, name) VALUES ($1,$2,'Comments Test')`, org, "cm-"+org[:8])
	for n, id := range map[string]string{"Alice": alice, "Bob": bob, "Vera": vera} {
		exec(`INSERT INTO principals (id, org_id, kind, display_name) VALUES ($1,$2,'user',$3)`, id, org, n)
	}
	t.Cleanup(func() {
		for _, q := range []string{`SELECT audit_purge_org($1)`, `DELETE FROM outbox WHERE org_id=$1`, `DELETE FROM grants WHERE org_id=$1`,
			`DELETE FROM document_comments WHERE org_id=$1`,
			`DELETE FROM document_versions WHERE document_id IN (SELECT id FROM documents WHERE org_id=$1)`,
			`DELETE FROM documents WHERE org_id=$1`, `DELETE FROM principals WHERE org_id=$1`, `DELETE FROM orgs WHERE id=$1`} {
			_, _ = pools.Web.Exec(context.Background(), q, org)
		}
	})
	as, err := az.SubjectsFor(ctx, org, alice)
	if err != nil {
		t.Fatal(err)
	}
	d, err := docs.New(pools.Web, az).Create(ctx, org, as, docs.CreateParams{Kind: docs.KindDoc, Title: "Plan", Body: "hello"})
	if err != nil {
		t.Fatal(err)
	}
	exec(`INSERT INTO grants (id, org_id, entity_type, entity_id, subject_key, level, granted_by) VALUES (gen_random_uuid(), $1, 'document', $2, $3, 'comment', $4)`, org, d.ID, "principal:"+bob, alice)
	exec(`INSERT INTO grants (id, org_id, entity_type, entity_id, subject_key, level, granted_by) VALUES (gen_random_uuid(), $1, 'document', $2, $3, 'view', $4)`, org, d.ID, "principal:"+vera, alice)
	bs, _ := az.SubjectsFor(ctx, org, bob)
	vs, _ := az.SubjectsFor(ctx, org, vera)

	svc := comments.New(pools.Web, az, nil)
	root, err := svc.Create(ctx, org, bs, d.ID, comments.NewParams{AnchorKind: comments.KindDoc, Anchor: json.RawMessage(`{"mark":"m1","quote":"hello"}`), Body: "Is this the right word?"})
	if err != nil || root.AuthorName != "Bob" || root.ParentID != nil {
		t.Fatalf("root: %v %+v", err, root)
	}
	reply, err := svc.Create(ctx, org, as, d.ID, comments.NewParams{ParentID: root.ID, Body: "Yes."})
	if err != nil || reply.ParentID == nil || *reply.ParentID != root.ID || reply.AnchorKind != comments.KindDoc || string(reply.Anchor) == "{}" {
		t.Fatalf("reply must sit on the thread and share its anchor: %v %+v", err, reply)
	}
	if _, err := svc.Create(ctx, org, vs, d.ID, comments.NewParams{AnchorKind: comments.KindDoc, Body: "I can only view"}); err == nil {
		t.Fatal("a viewer commented")
	}
	if l, err := svc.List(ctx, org, vs, d.ID); err != nil || len(l) != 2 {
		t.Fatalf("a viewer reads the thread: %v %d", err, len(l))
	}
	if c, err := svc.Assign(ctx, org, as, d.ID, reply.ID, alice); err != nil || c.AssigneeName != "Alice" || c.ID != root.ID {
		t.Fatalf("assign goes to the thread: %v %+v", err, c)
	}
	if c, err := svc.Resolve(ctx, org, bs, d.ID, root.ID, true); err != nil || c.ResolvedAt == nil {
		t.Fatalf("resolve: %v %+v", err, c)
	}
	if c, err := svc.Resolve(ctx, org, as, d.ID, root.ID, false); err != nil || c.ResolvedAt != nil {
		t.Fatalf("reopen: %v %+v", err, c)
	}
	if _, err := svc.Edit(ctx, org, as, d.ID, root.ID, "not mine"); !errors.Is(err, comments.ErrForbidden) {
		t.Fatalf("somebody edited another's comment: %v", err)
	}
	// the sheet and slide kinds share the table
	if c, err := svc.Create(ctx, org, bs, d.ID, comments.NewParams{AnchorKind: comments.KindSheet, Anchor: json.RawMessage(`{"cell":"B3"}`), Body: "check this cell"}); err != nil || c.AnchorKind != "sheet" {
		t.Fatalf("sheet anchor: %v", err)
	}
	if _, err := svc.Create(ctx, org, bs, d.ID, comments.NewParams{AnchorKind: "page", Body: "x"}); !errors.Is(err, comments.ErrBad) {
		t.Fatalf("unknown kind: %v", err)
	}
	// reactions: put on, seen by name, taken off by pressing again; a viewer may not react
	if c, err := svc.React(ctx, org, bs, d.ID, root.ID, "\U0001F44D"); err != nil || len(c.Reactions) != 1 || c.Reactions[0].Count != 1 || !c.Reactions[0].Mine {
		t.Fatalf("react: %v %+v", err, c)
	}
	if c, err := svc.React(ctx, org, as, d.ID, root.ID, "\U0001F44D"); err != nil || c.Reactions[0].Count != 2 {
		t.Fatalf("a second person: %v %+v", err, c)
	}
	if l, _ := svc.List(ctx, org, vs, d.ID); len(l) == 0 || len(l[0].Reactions) != 1 || l[0].Reactions[0].Mine || len(l[0].Reactions[0].Names) != 2 {
		t.Fatalf("a viewer sees the reactions, none of them theirs: %+v", l[0].Reactions)
	}
	if c, err := svc.React(ctx, org, bs, d.ID, root.ID, "\U0001F44D"); err != nil || c.Reactions[0].Count != 1 || c.Reactions[0].Mine {
		t.Fatalf("pressing again takes it off: %v %+v", err, c)
	}
	if _, err := svc.React(ctx, org, vs, d.ID, root.ID, "x"); err == nil {
		t.Fatal("a viewer reacted")
	}
	// @ names: whole names, longest first, never the writer, never half a word
	if got, err := svc.Mentioned(ctx, org, bob, "@Alice please look, and @alicexyz is nobody, cc @bob @vera."); err != nil || len(got) != 2 {
		t.Fatalf("mentioned: %v %+v", err, got)
	}
	if got, _ := svc.Mentioned(ctx, org, bob, "@Alicia no"); len(got) != 0 {
		t.Fatalf("half a name matched: %+v", got)
	}
	if err := svc.Delete(ctx, org, as, d.ID, root.ID); err != nil { // the document's editor may delete another's thread
		t.Fatal(err)
	}
	if l, _ := svc.List(ctx, org, as, d.ID); len(l) != 1 {
		t.Fatalf("a deleted thread takes its replies: %d left", len(l))
	}
}
