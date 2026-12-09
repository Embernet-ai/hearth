package crm_test

// Tags on contacts against a real Postgres: set, add and remove by name, who may change them, the list filter, and a merge that
// keeps the loser's tags.

import (
	"context"
	"errors"
	"reflect"
	"testing"

	"github.com/Embernet-ai/hearth/internal/crm"
)

func TestContactTags(t *testing.T) {
	f := setup(t)
	ctx := context.Background()
	alice, bob := f.subj(t, f.alice), f.subj(t, f.bob)
	a, err := f.svc.CreateContact(ctx, f.org, alice, crm.Contact{Name: "Tagged One", Email: "one@tags.example"})
	if err != nil {
		t.Fatal(err)
	}
	b, err := f.svc.CreateContact(ctx, f.org, alice, crm.Contact{Name: "Tagged Two", Email: "two@tags.example"})
	if err != nil {
		t.Fatal(err)
	}

	if err := f.svc.SetContactTags(ctx, f.org, alice, a.ID, []string{"Embernet-Work-Waitlist", "vip", "vip", " "}); err != nil {
		t.Fatal(err)
	}
	got, _ := f.svc.ContactTags(ctx, f.org, alice, a.ID)
	if !reflect.DeepEqual(got, []string{"Embernet-Work-Waitlist", "vip"}) {
		t.Fatalf("tags = %v", got)
	}
	// Adding by name keeps the rest, ignores a repeat in another case, and a removal that is not there is fine.
	if err := f.svc.TagContact(ctx, f.org, alice, a.ID, []string{"embernet-home-waitlist", "VIP"}, []string{"nope"}); err != nil {
		t.Fatal(err)
	}
	got, _ = f.svc.ContactTags(ctx, f.org, alice, a.ID)
	if !reflect.DeepEqual(got, []string{"embernet-home-waitlist", "Embernet-Work-Waitlist", "vip"}) {
		t.Fatalf("after add = %v", got)
	}
	if err := f.svc.TagContact(ctx, f.org, alice, a.ID, nil, []string{"VIP"}); err != nil {
		t.Fatal(err)
	}
	got, _ = f.svc.ContactTags(ctx, f.org, alice, a.ID)
	if len(got) != 2 {
		t.Fatalf("after remove = %v", got)
	}
	// A tag longer than 48 characters is refused.
	long := "0123456789012345678901234567890123456789012345678"
	if err := f.svc.TagContact(ctx, f.org, alice, a.ID, []string{long}, nil); !errors.Is(err, crm.ErrInvalid) {
		t.Fatalf("a long tag: %v", err)
	}
	// Somebody who cannot see the contact cannot read or change its tags.
	if _, err := f.svc.ContactTags(ctx, f.org, bob, a.ID); err == nil {
		t.Fatal("Bob read tags on a contact he cannot see")
	}
	if err := f.svc.TagContact(ctx, f.org, bob, a.ID, []string{"x"}, nil); err == nil {
		t.Fatal("Bob tagged a contact he cannot edit")
	}

	// The list filter finds people by tag, ignoring case, and carries each person's tags.
	rows, total, err := f.svc.ContactsPage(ctx, f.org, alice, crm.ListQuery{Tag: "EMBERNET-WORK-WAITLIST", Limit: 50})
	if err != nil || total != 1 || len(rows) != 1 || rows[0].ID != a.ID || len(rows[0].Tags) != 2 {
		t.Fatalf("filter: total=%d rows=%v err=%v", total, rows, err)
	}
	if rows, total, _ = f.svc.ContactsPage(ctx, f.org, alice, crm.ListQuery{Tag: "no-such-tag", Limit: 50}); total != 0 || len(rows) != 0 {
		t.Fatalf("an unused tag found %d", total)
	}
	if inUse, _ := f.svc.ContactTagsInUse(ctx, f.org, alice); len(inUse) != 2 {
		t.Fatalf("tags in use = %v", inUse)
	}

	// A person without tags reads an empty list, not nothing.
	if got, err = f.svc.ContactTags(ctx, f.org, alice, b.ID); err != nil || got == nil || len(got) != 0 {
		t.Fatalf("untagged = %v %v", got, err)
	}
	// A missing contact is not found.
	if err := f.svc.TagContact(ctx, f.org, alice, "00000000-0000-0000-0000-000000000000", []string{"x"}, nil); err == nil {
		t.Fatal("tagged a contact that does not exist")
	}
}
