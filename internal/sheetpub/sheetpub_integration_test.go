package sheetpub_test

// Publishing a timeline against a real Postgres: a link reads the sheet, publishing twice keeps one link, stopping kills it, and an archived sheet stops answering.

import (
	"context"
	"errors"
	"log/slog"
	"os"
	"testing"

	"github.com/google/uuid"

	"github.com/Embernet-ai/hearth/internal/authz"
	"github.com/Embernet-ai/hearth/internal/docs"
	"github.com/Embernet-ai/hearth/internal/platform/pg"
	"github.com/Embernet-ai/hearth/internal/sheetpub"
)

func TestPublishedLinkLifecycle(t *testing.T) {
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
	exec(`INSERT INTO orgs (id, slug, name) VALUES ($1,$2,'Sheet Publish Test')`, org, "sp-"+org[:8])
	exec(`INSERT INTO principals (id, org_id, kind, display_name) VALUES ($1,$2,'user','Alice')`, alice, org)
	t.Cleanup(func() {
		for _, q := range []string{`SELECT audit_purge_org($1)`, `DELETE FROM outbox WHERE org_id=$1`, `DELETE FROM grants WHERE org_id=$1`, `DELETE FROM sheet_publish WHERE org_id=$1`,
			`DELETE FROM document_versions WHERE document_id IN (SELECT id FROM documents WHERE org_id=$1)`,
			`DELETE FROM documents WHERE org_id=$1`, `DELETE FROM principals WHERE org_id=$1`, `DELETE FROM orgs WHERE id=$1`} {
			_, _ = pools.Web.Exec(context.Background(), q, org)
		}
	})
	as, err := az.SubjectsFor(ctx, org, alice)
	if err != nil {
		t.Fatal(err)
	}
	d, err := docs.New(pools.Web, az).Create(ctx, org, as, docs.CreateParams{Kind: docs.KindSheet, Title: "Plan", Body: `{"rows":10,"cols":5,"cells":{}}`})
	if err != nil {
		t.Fatal(err)
	}
	svc := sheetpub.New(pools.Web)
	if tok, _ := svc.Token(ctx, org, d.ID, "tl:t1"); tok != "" {
		t.Fatalf("a sheet nobody published has a link: %q", tok)
	}
	a, err := svc.Publish(ctx, org, d.ID, "tl:t1", alice)
	if err != nil || len(a) < 32 {
		t.Fatalf("publish: %q %v", a, err)
	}
	if b, _ := svc.Publish(ctx, org, d.ID, "tl:t1", alice); b != a {
		t.Fatal("publishing twice made a second link")
	}
	p, err := svc.Lookup(ctx, a)
	if err != nil || p.Title != "Plan" || p.Item != "tl:t1" {
		t.Fatalf("lookup: %+v %v", p, err)
	}
	exec(`UPDATE documents SET deleted_at = now() WHERE id = $1`, d.ID)
	if _, err := svc.Lookup(ctx, a); !errors.Is(err, sheetpub.ErrNotFound) {
		t.Fatalf("an archived deck still answers: %v", err)
	}
	exec(`UPDATE documents SET deleted_at = NULL WHERE id = $1`, d.ID)
	if err := svc.Unpublish(ctx, org, d.ID, "tl:t1"); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.Lookup(ctx, a); !errors.Is(err, sheetpub.ErrNotFound) {
		t.Fatalf("a stopped link still answers: %v", err)
	}
}
