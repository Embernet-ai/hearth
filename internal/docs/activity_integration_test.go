package docs_test

import (
	"context"
	"testing"

	"github.com/Embernet-ai/hearth/internal/docs"
)

// The activity view lists what happened to a document, newest first, to somebody who may view it; a person with no access learns nothing.
func TestActivityStoryOfADocument(t *testing.T) {
	f := setup(t)
	ctx := context.Background()
	alice := f.subj(t, f.alice)

	d, err := f.svc.Create(ctx, f.org, alice, docs.CreateParams{Kind: docs.KindDoc, Title: "Pump plan", Body: "one"})
	if err != nil {
		t.Fatal(err)
	}
	body := "two"
	if _, err := f.svc.Update(ctx, f.org, alice, d.ID, docs.UpdateParams{Body: &body, ExpectedVersion: d.Version}); err != nil {
		t.Fatal(err)
	}
	ev, err := f.svc.Activity(ctx, f.org, alice, d.ID, 50)
	if err != nil {
		t.Fatal(err)
	}
	var created, edited bool
	for _, e := range ev {
		if e.Who != "Alice" {
			t.Errorf("who = %q", e.Who)
		}
		created = created || e.Kind == "created"
		edited = edited || e.Kind == "edited"
	}
	if !created || !edited {
		t.Fatalf("created=%v edited=%v: %+v", created, edited, ev)
	}
	for i := 1; i < len(ev); i++ {
		if ev[i].At.After(ev[i-1].At) {
			t.Fatal("not newest first")
		}
	}
	if _, err := f.svc.Activity(ctx, f.org, f.subj(t, f.dave), d.ID, 50); err == nil {
		t.Fatal("somebody with no access read the activity")
	}
}
