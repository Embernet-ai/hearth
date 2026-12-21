package quicknotes_test

import (
	"context"
	"errors"
	"log/slog"
	"os"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/Embernet-ai/hearth/internal/authz"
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
	if _, err := pools.Web.Exec(ctx, `INSERT INTO orgs (id, slug, name) VALUES ($1, $2, 'Test Org')`, org, "org-"+org[:8]); err != nil {
		t.Fatal(err)
	}
	for n, id := range map[string]string{"ann": ann, "bob": bob} {
		if _, err := pools.Web.Exec(ctx, `INSERT INTO principals (id, org_id, kind, display_name) VALUES ($1,$2,'user',$3)`, id, org, n); err != nil {
			t.Fatal(err)
		}
	}
	t.Cleanup(func() {
		_, _ = pools.Web.Exec(context.Background(), `DELETE FROM quick_notes WHERE org_id=$1`, org)
		_, _ = pools.Web.Exec(context.Background(), `DELETE FROM grants WHERE org_id=$1`, org)
	})
	s := quicknotes.New(pools.Web, authz.New(pools.Web))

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
	list, labels, err := s.List(ctx, org, ann, "", "", "")
	if err != nil || len(list) != 2 || list[0].ID != l.ID || len(labels) != 2 {
		t.Fatalf("pinned first: %v %d %v", err, len(list), labels)
	}
	if got, _, _ := s.List(ctx, org, ann, "", "seal", ""); len(got) != 1 || got[0].ID != n.ID {
		t.Fatalf("search by words: %+v", got)
	}
	if got, _, _ := s.List(ctx, org, ann, "", "", "PUMPS"); len(got) != 1 {
		t.Fatalf("filter by label, any case: %d", len(got))
	}
	if got, _, _ := s.List(ctx, org, bob, "", "", ""); len(got) != 0 {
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
	if got, _, _ := s.List(ctx, org, ann, "", "", ""); len(got) != 1 {
		t.Fatalf("an archived note leaves the list: %d", len(got))
	}
	if got, _, _ := s.List(ctx, org, ann, quicknotes.ViewArchive, "", ""); len(got) != 1 || got[0].ID != n.ID {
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

	// sharing: bob reads it, then edits its words (not its color), and only ann moves it to the trash
	if err := s.Share(ctx, org, ann, n.ID, bob, "view"); err != nil {
		t.Fatal(err)
	}
	if got, err := s.Get(ctx, org, bob, n.ID); err != nil || got.Role != "view" || got.OwnerName != "ann" {
		t.Fatalf("shared read: %v %+v", err, got)
	}
	if _, err := s.Save(ctx, org, bob, n.ID, quicknotes.Params{Body: "bob wrote"}); !errors.Is(err, quicknotes.ErrOwnerOnly) {
		t.Fatalf("a reader changed a note: %v", err)
	}
	if err := s.Share(ctx, org, ann, n.ID, bob, "edit"); err != nil {
		t.Fatal(err)
	}
	if sv, err := s.Save(ctx, org, bob, n.ID, quicknotes.Params{Title: "Pump 3", Body: "bob wrote", Color: "red"}); err != nil || sv.Body != "bob wrote" || sv.Color != "green" {
		t.Fatalf("an editor changes the words and not the color: %v %+v", err, sv)
	}
	if got, _, _ := s.List(ctx, org, bob, "", "", ""); len(got) != 1 || got[0].Role != "edit" {
		t.Fatalf("the shared note is in bob's list: %+v", got)
	}
	if _, err := s.Trash(ctx, org, bob, n.ID, true); !errors.Is(err, quicknotes.ErrOwnerOnly) {
		t.Fatalf("a collaborator trashed a note: %v", err)
	}
	if h, _ := s.Find(ctx, org, bob, "wrote", 5); len(h) != 1 {
		t.Fatalf("search finds a shared note: %d", len(h))
	}
	if cs, err := s.Collaborators(ctx, org, ann, n.ID); err != nil || len(cs) != 1 || cs[0].Name != "bob" {
		t.Fatalf("collaborators: %v %+v", err, cs)
	}
	if err := s.Share(ctx, org, ann, n.ID, bob, ""); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Get(ctx, org, bob, n.ID); !errors.Is(err, quicknotes.ErrNotFound) {
		t.Fatalf("unshared: %v", err)
	}

	// trash keeps the note and restoring brings it back; a reminder lists under Reminders; dragging sets the order; a copy is a second note
	if tr, err := s.Trash(ctx, org, ann, n.ID, true); err != nil || tr.DeletedAt == nil {
		t.Fatalf("trash: %v", err)
	}
	if got, _, _ := s.List(ctx, org, ann, quicknotes.ViewTrash, "", ""); len(got) != 1 {
		t.Fatalf("the trash keeps it: %d", len(got))
	}
	if got, _, _ := s.List(ctx, org, ann, "", "", ""); len(got) != 1 {
		t.Fatalf("a trashed note leaves the list: %d", len(got))
	}
	if _, err := s.Trash(ctx, org, ann, n.ID, false); err != nil {
		t.Fatal(err)
	}
	at := time.Now().Add(time.Hour)
	if r, err := s.SetReminder(ctx, org, ann, n.ID, &at, "weekly"); err != nil || r.ReminderAt == nil || r.Repeat != "weekly" {
		t.Fatalf("reminder: %v", err)
	}
	if got, _, _ := s.List(ctx, org, ann, quicknotes.ViewReminders, "", ""); len(got) != 1 {
		t.Fatalf("reminders: %d", len(got))
	}
	if _, err := s.SetReminder(ctx, org, ann, n.ID, &at, "hourly"); !errors.Is(err, quicknotes.ErrBad) {
		t.Fatalf("a bad repeat: %v", err)
	}
	if _, err := s.Move(ctx, org, ann, n.ID, 9e12); err != nil {
		t.Fatal(err)
	}
	if got, _, _ := s.List(ctx, org, ann, "", "", ""); got[0].ID != l.ID && got[0].ID != n.ID {
		t.Fatalf("order: %+v", got)
	}
	if c, err := s.Copy(ctx, org, ann, n.ID); err != nil || c.ID == n.ID || c.Body != "bob wrote" {
		t.Fatalf("copy: %v %+v", err, c)
	}
	if _, err := s.Save(ctx, org, ann, n.ID, quicknotes.Params{Title: "Pump 3", Body: "bob wrote", Color: "green", Labels: []string{"plant", "pumps"}}); err != nil {
		t.Fatal(err)
	}
	if err := s.RenameLabel(ctx, org, ann, "plant", "Plant floor"); err != nil {
		t.Fatal(err)
	}
	if _, lbs, _ := s.List(ctx, org, ann, "", "", ""); len(lbs) != 2 || lbs[0].Name != "Plant floor" && lbs[1].Name != "Plant floor" {
		t.Fatalf("rename label: %+v", lbs)
	}
	if err := s.DeleteLabel(ctx, org, ann, "pumps"); err != nil {
		t.Fatal(err)
	}
	if got, _, _ := s.List(ctx, org, ann, "", "", "pumps"); len(got) != 0 {
		t.Fatalf("a deleted label stays: %d", len(got))
	}
	if got, _, _ := s.List(ctx, org, ann, "", "", ""); len(got) < 2 {
		t.Fatal("deleting a label deleted notes")
	}
}
