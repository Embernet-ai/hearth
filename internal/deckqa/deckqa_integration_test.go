package deckqa_test

// The audience questions of a deck against a real Postgres: they are stored with the deck, ordered by answer and votes, and a vote counts once.

import (
	"context"
	"errors"
	"log/slog"
	"os"
	"testing"

	"github.com/google/uuid"

	"github.com/Embernet-ai/hearth/internal/authz"
	"github.com/Embernet-ai/hearth/internal/deckqa"
	"github.com/Embernet-ai/hearth/internal/docs"
	"github.com/Embernet-ai/hearth/internal/platform/pg"
)

func TestQuestionsLiveWithTheDeck(t *testing.T) {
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
	exec(`INSERT INTO orgs (id, slug, name) VALUES ($1,$2,'Deck QA Test')`, org, "qa-"+org[:8])
	for n, id := range map[string]string{"Alice": alice, "Bob": bob} {
		exec(`INSERT INTO principals (id, org_id, kind, display_name) VALUES ($1,$2,'user',$3)`, id, org, n)
	}
	t.Cleanup(func() {
		for _, q := range []string{`SELECT audit_purge_org($1)`, `DELETE FROM outbox WHERE org_id=$1`, `DELETE FROM grants WHERE org_id=$1`,
			`DELETE FROM deck_questions WHERE org_id=$1`,
			`DELETE FROM document_versions WHERE document_id IN (SELECT id FROM documents WHERE org_id=$1)`,
			`DELETE FROM documents WHERE org_id=$1`, `DELETE FROM principals WHERE org_id=$1`, `DELETE FROM orgs WHERE id=$1`} {
			_, _ = pools.Web.Exec(context.Background(), q, org)
		}
	})
	as, err := az.SubjectsFor(ctx, org, alice)
	if err != nil {
		t.Fatal(err)
	}
	d, err := docs.New(pools.Web, az).Create(ctx, org, as, docs.CreateParams{Kind: docs.KindDeck, Title: "Talk", Body: ""})
	if err != nil {
		t.Fatal(err)
	}
	svc := deckqa.New(pools.Web)
	if err := svc.Ask(ctx, org, d.ID, alice, "Alice", "Why now?"); err != nil {
		t.Fatal(err)
	}
	if err := svc.Ask(ctx, org, d.ID, bob, "Bob", "What does it cost?"); err != nil {
		t.Fatal(err)
	}
	list, err := svc.List(ctx, org, d.ID)
	if err != nil || len(list) != 2 {
		t.Fatalf("list %v %v", list, err)
	}
	second := list[1].ID
	for i := 0; i < 2; i++ {
		if err := svc.Vote(ctx, org, d.ID, second, alice); err != nil {
			t.Fatal(err)
		}
	}
	list, _ = svc.List(ctx, org, d.ID)
	if list[0].ID != second || list[0].Votes != 1 {
		t.Fatalf("a vote counts once and moves the question up: %+v", list)
	}
	if err := svc.Answer(ctx, org, d.ID, second); err != nil {
		t.Fatal(err)
	}
	list, _ = svc.List(ctx, org, d.ID)
	if list[len(list)-1].ID != second || !list[len(list)-1].Answered {
		t.Fatalf("an answered question goes last: %+v", list)
	}
	if err := svc.Vote(ctx, org, d.ID, uuid.NewString(), alice); !errors.Is(err, deckqa.ErrNotFound) {
		t.Fatalf("a vote on nothing: %v", err)
	}
	if err := svc.Clear(ctx, org, d.ID); err != nil {
		t.Fatal(err)
	}
	if list, _ = svc.List(ctx, org, d.ID); len(list) != 0 {
		t.Fatalf("clear left %v", list)
	}
}
