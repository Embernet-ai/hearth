package quicknotes_test

import (
	"context"
	"errors"
	"log/slog"
	"os"
	"testing"

	"github.com/google/uuid"

	"github.com/Embernet-ai/hearth/internal/platform/pg"
	"github.com/Embernet-ai/hearth/internal/quicknotes"
)

// A note and a checklist are written, colored, pinned, labeled, searched and archived; archiving keeps them; another person never sees them.
func TestNotesAreOnePersonsOwn(t *testing.T) {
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
	org, ann, bob := uuid.NewString(), uuid.NewString(), uuid.NewString()
	t.Cleanup(func() { _, _ = pools.Web.Exec(context.Background(), `DELETE FROM quick_notes WHERE org_id=$1`, org) })
	s := quicknotes.New(pools.Web)

	n, err := s.Create(ctx, org, ann, quicknotes.Params{Title: "Pump 3", Body: "check the seal", Color: "yellow", Labels: []string{"plant", "Plant", " pumps "}})
	if err != nil || n.Kind != "text" || n.Color != "yellow" || len(n.Labels) != 2 {
		t.Fatalf("create: %v %+v", err, n)
	}
	l, err := s.Create(ctx, org, ann, quicknotes.Params{Kind: "list", Title: "Shutdown", Body: "[ ] lock out\n[x] tag out"})
	if err != nil || l.Kind != "list" {
		t.Fatalf("list: %v %+v", err, l)
	}
	if _, err := s.Create(ctx, org, ann, quicknotes.Params{}); !errors.Is(err, quicknotes.ErrBad) {
		t.Fatalf("an empty note: %v", err)
	}
	if _, err := s.Create(ctx, org, ann, quicknotes.Params{Body: "x", Color: "plaid"}); !errors.Is(err, quicknotes.ErrBad) {
		t.Fatalf("an unknown color: %v", err)
	}
	if p, err := s.Pin(ctx, org, ann, l.ID, true); err != nil || !p.Pinned {
		t.Fatalf("pin: %v", err)
	}
	list, labels, err := s.List(ctx, org, ann, false, "", "")
	if err != nil || len(list) != 2 || list[0].ID != l.ID || len(labels) != 2 {
		t.Fatalf("pinned first: %v %d %v", err, len(list), labels)
	}
	if got, _, _ := s.List(ctx, org, ann, false, "seal", ""); len(got) != 1 || got[0].ID != n.ID {
		t.Fatalf("search by words: %+v", got)
	}
	if got, _, _ := s.List(ctx, org, ann, false, "", "PUMPS"); len(got) != 1 {
		t.Fatalf("filter by label, any case: %d", len(got))
	}
	if got, _, _ := s.List(ctx, org, bob, false, "", ""); len(got) != 0 {
		t.Fatal("another person saw a note")
	}
	if _, err := s.Get(ctx, org, bob, n.ID); !errors.Is(err, quicknotes.ErrNotFound) {
		t.Fatalf("another person read a note: %v", err)
	}
	if _, err := s.Save(ctx, org, bob, n.ID, quicknotes.Params{Body: "mine now"}); !errors.Is(err, quicknotes.ErrNotFound) {
		t.Fatalf("another person changed a note: %v", err)
	}
	if sv, err := s.Save(ctx, org, ann, n.ID, quicknotes.Params{Title: "Pump 3", Body: "seal replaced", Color: "green"}); err != nil || sv.Body != "seal replaced" || sv.Color != "green" {
		t.Fatalf("save: %v %+v", err, sv)
	}
	if a, err := s.Archive(ctx, org, ann, n.ID, true); err != nil || a.ArchivedAt == nil {
		t.Fatalf("archive: %v", err)
	}
	if got, _, _ := s.List(ctx, org, ann, false, "", ""); len(got) != 1 {
		t.Fatalf("an archived note leaves the list: %d", len(got))
	}
	if got, _, _ := s.List(ctx, org, ann, true, "", ""); len(got) != 1 || got[0].ID != n.ID {
		t.Fatalf("the archive keeps it: %+v", got)
	}
	if r, err := s.Archive(ctx, org, ann, n.ID, false); err != nil || r.ArchivedAt != nil {
		t.Fatalf("restore: %v", err)
	}
	f := quicknotes.File{ID: uuid.NewString(), Name: "valve.jpg", Type: "image/jpeg"}
	if w, err := s.AddFile(ctx, org, ann, n.ID, f); err != nil || len(w.Files) != 1 || !s.HasFile(ctx, org, ann, n.ID, f.ID) || s.HasFile(ctx, org, bob, n.ID, f.ID) {
		t.Fatalf("file: %v %+v", err, w)
	}
	if w, err := s.RemoveFile(ctx, org, ann, n.ID, f.ID); err != nil || len(w.Files) != 0 {
		t.Fatalf("remove file: %v", err)
	}
}
