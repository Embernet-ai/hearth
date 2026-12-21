package docs_test

import (
	"context"
	"errors"
	"testing"

	"github.com/Embernet-ai/hearth/internal/core"
	"github.com/Embernet-ai/hearth/internal/docs"
)

func (f *fx) mk(t *testing.T, kind, title, body string) *docs.Document {
	t.Helper()
	d, err := f.svc.Create(context.Background(), f.org, f.subj(t, f.alice), docs.CreateParams{Kind: kind, Title: title, Body: body, BodyFormat: docs.FormatPlain})
	if err != nil {
		t.Fatalf("create %s: %v", kind, err)
	}
	return d
}

func (f *fx) gone(t *testing.T, id string) bool {
	t.Helper()
	_, err := f.svc.Get(context.Background(), f.org, f.subj(t, f.alice), id)
	return errors.Is(err, docs.ErrNotFound)
}

func TestEmptyFilesAreArchivedOnLeave(t *testing.T) {
	f := setup(t)
	ctx := context.Background()
	alice, bob := f.subj(t, f.alice), f.subj(t, f.bob)

	sheet := f.mk(t, docs.KindSheet, "Untitled sheet", `{"rows":100,"cols":26,"cells":{}}`)
	deck := f.mk(t, docs.KindDeck, "Untitled presentation", "")
	doc := f.mk(t, docs.KindDoc, "", "")
	for _, d := range []*docs.Document{sheet, deck, doc} {
		ok, err := f.svc.DiscardIfBlank(ctx, f.org, alice, d.ID)
		if err != nil || !ok {
			t.Fatalf("%s: discarded=%v err=%v, want it archived", d.Kind, ok, err)
		}
		if !f.gone(t, d.ID) {
			t.Errorf("%s still reads after it was discarded", d.Kind)
		}
		// archived, not purged: it is in the archive and Unarchive brings it back
		list, _ := f.svc.ArchivedList(ctx, f.org, alice, d.Kind, 50)
		found := false
		for _, a := range list {
			found = found || a.ID == d.ID
		}
		if !found {
			t.Errorf("%s is not in the archive", d.Kind)
		}
		if _, err := f.svc.Unarchive(ctx, f.org, alice, d.ID); err != nil || f.gone(t, d.ID) {
			t.Errorf("%s did not come back: %v", d.Kind, err)
		}
	}

	// anything in it keeps it
	typed := f.mk(t, docs.KindDoc, "", "hello")
	titled := f.mk(t, docs.KindDoc, "Plan", "")
	cell := f.mk(t, docs.KindSheet, "Untitled sheet", `{"rows":100,"cols":26,"cells":{"A1":{"v":"1"}}}`)
	// or anyone else on it
	shared := f.mk(t, docs.KindDoc, "", "")
	if err := f.svc.ShareWith(ctx, f.org, alice, shared.ID, f.bob, core.AccessView); err != nil {
		t.Fatalf("share: %v", err)
	}
	opened := f.mk(t, docs.KindDoc, "", "")
	if err := f.svc.MarkOpened(ctx, f.dave, opened.ID); err != nil {
		t.Fatalf("opened: %v", err)
	}
	commented := f.mk(t, docs.KindDoc, "", "")
	if _, err := f.pools.Web.Exec(ctx, `INSERT INTO document_comments (id, org_id, document_id, anchor_kind, author_id, body) VALUES (gen_random_uuid(),$1,$2,'doc',$3,'hi')`, f.org, commented.ID, f.alice); err != nil {
		t.Fatalf("comment: %v", err)
	}
	for name, d := range map[string]*docs.Document{"typed": typed, "titled": titled, "cell": cell, "shared": shared, "opened by someone else": opened, "commented": commented} {
		ok, err := f.svc.DiscardIfBlank(ctx, f.org, alice, d.ID)
		if err != nil || ok || f.gone(t, d.ID) {
			t.Errorf("%s: discarded=%v err=%v gone=%v, want it kept", name, ok, err, f.gone(t, d.ID))
		}
	}

	// only the owner may ask; somebody else's empty file is not theirs to clear
	other := f.mk(t, docs.KindDoc, "", "")
	if err := f.svc.ShareWith(ctx, f.org, alice, other.ID, f.bob, core.AccessAdmin); err == nil {
		if ok, _ := f.svc.DiscardIfBlank(ctx, f.org, bob, other.ID); ok {
			t.Error("a person who is not the owner discarded the file")
		}
	}
}

func TestSweepTakesOnlyOldUntouchedEmptyFiles(t *testing.T) {
	f := setup(t)
	ctx := context.Background()
	old := func(id string) {
		t.Helper()
		if _, err := f.pools.Web.Exec(ctx, `UPDATE documents SET created_at = now() - interval '5 hours', updated_at = now() - interval '5 hours' WHERE id = $1`, id); err != nil {
			t.Fatal(err)
		}
	}
	stale := f.mk(t, docs.KindDoc, "", "")
	fresh := f.mk(t, docs.KindSheet, "Untitled sheet", "")
	open := f.mk(t, docs.KindDeck, "Untitled presentation", "")
	full := f.mk(t, docs.KindDoc, "", "words")
	for _, d := range []*docs.Document{stale, open, full} {
		old(d.ID)
	}
	// the owner has the editor open right now
	if err := f.svc.MarkOpened(ctx, f.alice, open.ID); err != nil {
		t.Fatal(err)
	}

	if _, err := f.svc.SweepBlank(ctx, docs.BlankGrace); err != nil {
		t.Fatalf("sweep: %v", err)
	}
	for name, want := range map[string]struct {
		id   string
		gone bool
	}{"stale": {stale.ID, true}, "fresh": {fresh.ID, false}, "open in an editor": {open.ID, false}, "has words": {full.ID, false}} {
		if got := f.gone(t, want.id); got != want.gone {
			t.Errorf("%s: gone = %v, want %v", name, got, want.gone)
		}
	}
	// a second sweep finds nothing more, and a sweep with the same grace never takes the fresh one
	n, err := f.svc.SweepBlank(ctx, docs.BlankGrace)
	if err != nil || n != 0 {
		t.Errorf("second sweep = %d, %v; want 0", n, err)
	}
}
