package stores_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/Embernet-ai/hearth/internal/calendar"
	"github.com/Embernet-ai/hearth/internal/emberops/stores"
)

type calPeople struct {
	spaces []string
	google []calendar.Entry
}

func (c calPeople) FeedOwner(_ context.Context, tok string) (string, string, string, error) {
	if tok != "good" {
		return "", "", "", calendar.ErrNoFeed
	}
	return org, ann, "Ann", nil
}
func (c calPeople) SpacesOf(context.Context, string) ([]string, error) { return c.spaces, nil }
func (c calPeople) Between(context.Context, string, string, time.Time, time.Time) ([]calendar.Entry, error) {
	return c.google, nil
}

func TestCalendarEventsDueWorkAndGoogle(t *testing.T) {
	e := newEnv(t)
	dept := "dddddddd-0000-0000-0000-000000000001"
	other := "dddddddd-0000-0000-0000-000000000002"
	e.f.Put("Hearth Space", map[string]any{"name": "HSP-1", "hearth_id": dept, "space_name": "Maintenance"})
	e.f.Put("Hearth Space", map[string]any{"name": "HSP-2", "hearth_id": other, "space_name": "Sales"})
	goog := calendar.Entry{ID: "google-1", Kind: calendar.KindGoogle, Title: "Dentist", StartsAt: time.Date(2026, 3, 4, 9, 0, 0, 0, time.UTC), EndsAt: time.Date(2026, 3, 4, 10, 0, 0, 0, time.UTC)}
	s := &stores.Calendar{Base: e.base, Dir: e.dir, PG: calPeople{spaces: []string{dept}, google: []calendar.Entry{goog}}}
	ctx := e.as("ann-tok")

	d := time.Date(2026, 3, 3, 9, 0, 0, 0, time.UTC)
	mine, err := s.Create(ctx, org, ann, calendar.Params{Title: " Standup ", StartsAt: d, EndsAt: d.Add(30 * time.Minute)})
	if err != nil {
		t.Fatal(err)
	}
	shared, _ := s.Create(ctx, org, ann, calendar.Params{Title: "Shutdown", StartsAt: d.Add(24 * time.Hour), EndsAt: d.Add(26 * time.Hour), SpaceID: dept})
	if _, err := s.Create(ctx, org, ann, calendar.Params{Title: "", StartsAt: d}); err == nil {
		t.Fatal("untitled event accepted")
	}
	evs := e.f.All("Event")
	if len(evs) != 2 {
		t.Fatalf("events = %v", evs)
	}
	for _, ev := range evs {
		switch ev["hearth_id"] {
		case mine.ID:
			if ev["event_type"] != "Private" || ev["subject"] != "Standup" || ev["starts_on"] != "2026-03-03 09:00:00" || ev["owner"] != "ann@example.com" {
				t.Fatalf("personal = %v", ev)
			}
		case shared.ID:
			if ev["event_type"] != "Public" || ev["hearth_space"] != "HSP-1" {
				t.Fatalf("department event = %v", ev)
			}
		}
	}
	// Someone else's personal event, and an event in a department ann is not in.
	e.f.Put("Event", map[string]any{"name": "EV-x", "hearth_id": "e1", "subject": "Bob's dentist", "owner": "bob@example.com", "event_type": "Private", "starts_on": "2026-03-03 10:00:00", "ends_on": "2026-03-03 11:00:00"})
	e.f.Put("Event", map[string]any{"name": "EV-y", "hearth_id": "e2", "subject": "Sales kickoff", "owner": "bob@example.com", "event_type": "Public", "hearth_space": "HSP-2", "starts_on": "2026-03-03 10:00:00", "ends_on": "2026-03-03 11:00:00"})
	// Work due: assigned to ann, open, in the window; and one that is done.
	e.f.Put("Task", map[string]any{"name": "T1", "hearth_id": taskID, "subject": "Fix belt", "status": "Open", "hearth_primary_assignee": "ann@example.com", "hearth_due_at": "2026-03-05 00:00:00"})
	e.f.Put("Task", map[string]any{"name": "T2", "hearth_id": "t2", "subject": "Old", "status": "Completed", "hearth_primary_assignee": "ann@example.com", "_assign": "[\"ann@example.com\"]", "hearth_due_at": "2026-03-05 00:00:00"})
	e.f.Put("Maintenance Work Order", map[string]any{"name": "W1", "hearth_id": woID, "title": "PM press", "status": "In Progress", "hearth_primary_assignee": "ann@example.com", "_assign": "[\"ann@example.com\"]", "planned_end": "2026-03-06 00:00:00"})

	before := len(e.f.Calls)
	got, err := s.Between(ctx, org, ann, time.Date(2026, 3, 1, 0, 0, 0, 0, time.UTC), time.Date(2026, 3, 10, 0, 0, 0, 0, time.UTC))
	if err != nil {
		t.Fatal(err)
	}
	var titles []string
	for _, g := range got {
		titles = append(titles, string(g.Kind)+":"+g.Title)
	}
	want := []string{"event:Standup", "event:Shutdown", "google:Dentist", "due:Fix belt", "due:PM press"}
	if len(got) != len(want) {
		t.Fatalf("calendar = %v, want %v", titles, want)
	}
	for _, w := range want {
		found := false
		for _, g := range titles {
			found = found || g == w
		}
		if !found {
			t.Fatalf("calendar = %v, missing %s", titles, w)
		}
	}
	for _, g := range got {
		if g.Title == "Shutdown" && g.OwnerName != "Maintenance" {
			t.Fatalf("department event = %+v", g)
		}
		if g.Kind == calendar.KindDue && (g.DocumentID == "" || !g.AllDay) {
			t.Fatalf("due = %+v", g)
		}
	}
	if n := len(e.f.Calls) - before; n > 6 {
		t.Fatalf("%d calls for a month: %v", n, e.f.Calls[before:])
	}

	// The feed reads the same, for the token's owner, with no one signed in.
	name, entries, err := s.Feed(e.as("svc-tok"), "good", time.Date(2026, 3, 5, 0, 0, 0, 0, time.UTC))
	if err != nil || name != "Ann" || len(entries) != len(want) {
		t.Fatalf("feed = %s %v %v", name, entries, err)
	}
	if _, _, err := s.Feed(ctx, "bad", time.Now()); !errors.Is(err, calendar.ErrNoFeed) {
		t.Fatalf("bad token: %v", err)
	}

	if err := s.Delete(ctx, org, ann, mine.ID); err != nil {
		t.Fatal(err)
	}
	if err := s.Delete(ctx, org, ann, mine.ID); !errors.Is(err, calendar.ErrNotFound) {
		t.Fatalf("delete twice: %v", err)
	}
}

// Removing an event archives it: the Event stays in EmberOPS with hearth_deleted_at set, is off the calendar,
// is listed in the archive, and comes back with Restore. A second removal is a not-found.
func TestRemovingAnEventArchivesItInEmberOPS(t *testing.T) {
	e := newEnv(t)
	s := &stores.Calendar{Base: e.base, Dir: e.dir, PG: calPeople{}}
	ctx := e.as("ann-tok")
	d := time.Date(2026, 3, 3, 9, 0, 0, 0, time.UTC)
	ev, err := s.Create(ctx, org, ann, calendar.Params{Title: "Walkdown", StartsAt: d, EndsAt: d.Add(time.Hour)})
	if err != nil {
		t.Fatal(err)
	}
	if !s.Archives() {
		t.Fatal("the EmberOPS calendar should archive")
	}
	window := func() int {
		rows, err := s.Between(ctx, org, ann, d.Add(-time.Hour), d.Add(24*time.Hour))
		if err != nil {
			t.Fatal(err)
		}
		n := 0
		for _, r := range rows {
			if r.Title == "Walkdown" {
				n++
			}
		}
		return n
	}
	if window() != 1 {
		t.Fatal("the event is not on the calendar before it is removed")
	}
	if err := s.Delete(ctx, org, ann, ev.ID); err != nil {
		t.Fatal(err)
	}
	evs := e.f.All("Event")
	if len(evs) != 1 || evs[0]["hearth_deleted_at"] == nil || evs[0]["hearth_deleted_at"] == "" {
		t.Fatalf("the Event was removed or not marked: %v", evs)
	}
	if window() != 0 {
		t.Error("an archived event is still on the calendar")
	}
	if rows, err := s.Archived(ctx, org, ann, 10); err != nil || len(rows) != 1 || rows[0].ID != ev.ID {
		t.Errorf("archived = %v %v", rows, err)
	}
	if err := s.Delete(ctx, org, ann, ev.ID); !errors.Is(err, calendar.ErrNotFound) {
		t.Errorf("a second archive: %v", err)
	}
	if err := s.Restore(ctx, org, ann, ev.ID); err != nil {
		t.Fatal(err)
	}
	if window() != 1 {
		t.Error("a restored event is not back on the calendar")
	}
	if err := s.Restore(ctx, org, ann, ev.ID); !errors.Is(err, calendar.ErrNotFound) {
		t.Errorf("restoring one that is not archived: %v", err)
	}
}

// Written by the service account (the assistant connector has no EmberOPS token of the person's own), a personal event is still the
// person's: owned by them, so it shows on their calendar.
func TestAnEventMadeForAPersonByTheServiceAccountIsTheirOwn(t *testing.T) {
	e := newEnv(t)
	s := &stores.Calendar{Base: e.base, Dir: e.dir, PG: calPeople{}}
	d := time.Date(2026, 3, 3, 9, 0, 0, 0, time.UTC)
	via, err := s.Create(e.as("svc-tok"), org, ann, calendar.Params{Title: "By the assistant", StartsAt: d, EndsAt: d.Add(time.Hour)})
	if err != nil {
		t.Fatal(err)
	}
	for _, ev := range e.f.All("Event") {
		if ev["hearth_id"] == via.ID && ev["owner"] != "ann@example.com" {
			t.Errorf("an event made for the person by the service account is owned by %v, want ann@example.com", ev["owner"])
		}
	}
	rows, err := s.Between(e.as("ann-tok"), org, ann, d.Add(-time.Hour), d.Add(24*time.Hour))
	if err != nil || len(rows) != 1 || rows[0].Title != "By the assistant" {
		t.Errorf("the person's calendar: %v %v", rows, err)
	}
}

// Live (2026-12-03): Frappe hides a Private Event from everyone but its owner, the service account too, so the assistant, which
// writes as the service account, could make a person's event but never list or archive it. It goes through the addon's person calls.
// And one person can never list, read or archive another's private event through them.
func TestTheAssistantListsAndArchivesAPersonsOwnEventAndNoOneElses(t *testing.T) {
	e := newEnv(t)
	s := &stores.Calendar{Base: e.base, Dir: e.dir, PG: calPeople{}}
	svc := e.as("svc-tok")
	d := time.Date(2026, 3, 3, 9, 0, 0, 0, time.UTC)
	mine, err := s.Create(svc, org, ann, calendar.Params{Title: "Ann's dentist", StartsAt: d, EndsAt: d.Add(time.Hour)})
	if err != nil {
		t.Fatal(err)
	}
	e.f.Put("Event", map[string]any{"name": "EV-bob", "hearth_id": "b1", "subject": "Bob's therapy", "owner": "bob@example.com", "event_type": "Private",
		"starts_on": "2026-03-03 10:00:00", "ends_on": "2026-03-03 11:00:00"})
	titles := func() []string {
		rows, err := s.Between(svc, org, ann, d.Add(-time.Hour), d.Add(24*time.Hour))
		if err != nil {
			t.Fatal(err)
		}
		var out []string
		for _, r := range rows {
			out = append(out, r.Title)
		}
		return out
	}
	if got := titles(); len(got) != 1 || got[0] != "Ann's dentist" {
		t.Fatalf("ann's calendar through the service account = %v", got)
	}
	if err := s.Delete(svc, org, ann, "b1"); !errors.Is(err, calendar.ErrNotFound) {
		t.Fatalf("ann archiving bob's private event: %v", err)
	}
	if err := s.Restore(svc, org, ann, "b1"); !errors.Is(err, calendar.ErrNotFound) {
		t.Fatalf("ann restoring bob's private event: %v", err)
	}
	for _, ev := range e.f.All("Event") {
		if ev["hearth_id"] == "b1" && ev["hearth_deleted_at"] != nil {
			t.Fatalf("bob's event was changed: %v", ev)
		}
	}
	if err := s.Delete(svc, org, ann, mine.ID); err != nil {
		t.Fatal(err)
	}
	if got := titles(); len(got) != 0 {
		t.Fatalf("an archived event is still on the calendar: %v", got)
	}
	if rows, err := s.Archived(svc, org, ann, 10); err != nil || len(rows) != 1 || rows[0].ID != mine.ID {
		t.Fatalf("archived = %v %v", rows, err)
	}
	if err := s.Restore(svc, org, ann, mine.ID); err != nil {
		t.Fatal(err)
	}
	if got := titles(); len(got) != 1 {
		t.Fatalf("a restored event is not back: %v", got)
	}
}

// The regression of 2026-12-03 (EmberOPS 1.3.8): the calendar page calls EmberOPS as the signed-in person, who is not Hearth Admin,
// and the addon's person calls refused them, so every non-admin lost every one of their own events (nidia 76, jeff 67, isaac 33...).
// Hearth makes those calls as its service account for the person it names. These are the shapes that vanished.
func TestAPersonWhoIsNotAnAdminStillSeesTheirOwnEvents(t *testing.T) {
	e := newEnv(t)
	s := &stores.Calendar{Base: e.base, Dir: e.dir, PG: calPeople{}}
	annCtx := e.as("ann-tok") // a person's own token: the fake refuses the person calls to it, as EmberOPS 1.3.8 does
	d := time.Date(2026, 3, 3, 9, 0, 0, 0, time.UTC)
	// A native EmberOPS event (no hearth_id), owned by ann: most of what people had.
	e.f.Put("Event", map[string]any{"name": "EV-native", "subject": "Made in EmberOPS", "owner": "ann@example.com", "event_type": "Private",
		"starts_on": "2026-03-03 12:00:00", "ends_on": "2026-03-03 13:00:00"})
	// One she owns that Hearth made, and a Public one of hers outside any department.
	made, err := s.Create(annCtx, org, ann, calendar.Params{Title: "Hearth made", StartsAt: d, EndsAt: d.Add(time.Hour)})
	if err != nil {
		t.Fatal(err)
	}
	e.f.Put("Event", map[string]any{"name": "EV-pub", "hearth_id": "p1", "subject": "Public of hers", "owner": "ann@example.com", "event_type": "Public",
		"starts_on": "2026-03-03 14:00:00", "ends_on": "2026-03-03 15:00:00"})
	// Someone else's private event, which she must never see.
	e.f.Put("Event", map[string]any{"name": "EV-bob", "hearth_id": "b1", "subject": "Bob's", "owner": "bob@example.com", "event_type": "Private",
		"starts_on": "2026-03-03 10:00:00", "ends_on": "2026-03-03 11:00:00"})
	rows, err := s.Between(annCtx, org, ann, d.Add(-time.Hour), d.Add(24*time.Hour))
	if err != nil {
		t.Fatalf("a person's own calendar read failed: %v", err)
	}
	got := map[string]bool{}
	for _, r := range rows {
		got[r.Title] = true
	}
	for _, want := range []string{"Made in EmberOPS", "Hearth made", "Public of hers"} {
		if !got[want] {
			t.Errorf("%q vanished from their own calendar: %v", want, got)
		}
	}
	if got["Bob's"] {
		t.Error("another person's private event is on their calendar")
	}
	if err := s.Delete(annCtx, org, ann, made.ID); err != nil {
		t.Fatalf("archiving their own event: %v", err)
	}
	if err := s.Delete(annCtx, org, ann, "b1"); !errors.Is(err, calendar.ErrNotFound) {
		t.Fatalf("archiving bob's event: %v", err)
	}
	if rows, err := s.Archived(annCtx, org, ann, 10); err != nil || len(rows) != 1 {
		t.Fatalf("archived = %v %v", rows, err)
	}
}

// Frappe stores an Event whose end equals its start with ends_on empty, and the window read filters on the end, so such an event was
// saved and never shown. Both an all day event (the form sends one date for both) and an event with end equal to start now keep an end.
func TestAnEventThatEndsWhenItStartsStillHasAnEnd(t *testing.T) {
	e := newEnv(t)
	s := &stores.Calendar{Base: e.base, Dir: e.dir, PG: calPeople{}}
	ctx := e.as("ann-tok")
	d := time.Date(2026, 3, 3, 9, 0, 0, 0, time.UTC)
	day := time.Date(2026, 3, 4, 0, 0, 0, 0, time.UTC)
	if _, err := s.Create(ctx, org, ann, calendar.Params{Title: "Instant", StartsAt: d, EndsAt: d}); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Create(ctx, org, ann, calendar.Params{Title: "All day", StartsAt: day, EndsAt: day, AllDay: true}); err != nil {
		t.Fatal(err)
	}
	for _, ev := range e.f.All("Event") {
		if ev["ends_on"] == nil || ev["ends_on"] == "" || ev["ends_on"] == ev["starts_on"] {
			t.Errorf("%v saved with end %v for start %v", ev["subject"], ev["ends_on"], ev["starts_on"])
		}
	}
}

// With EmberOPS holding the events, a guest still reads the organizer's event (GuestEvent, as the organizer) and the organizer's change
// reaches the Event in place (Update), so one record is what every guest sees.
func TestAGuestReadsAnEmberOPSEventAndTheOrganizerChangesIt(t *testing.T) {
	e := newEnv(t)
	s := &stores.Calendar{Base: e.base, Dir: e.dir, PG: calPeople{}}
	ctx := e.as("ann-tok")
	d := time.Date(2026, 3, 3, 9, 0, 0, 0, time.UTC)
	ev, err := s.Create(ctx, org, ann, calendar.Params{Title: "Walkdown", Place: "Dock 2", StartsAt: d, EndsAt: d.Add(time.Hour)})
	if err != nil {
		t.Fatal(err)
	}
	got, err := s.GuestEvent(ctx, ann, ev.ID)
	if err != nil || got == nil || got.Title != "Walkdown" || got.Place != "Dock 2" || !got.StartsAt.Equal(d) {
		t.Fatalf("the guest's read of the organizer's event: %+v, %v", got, err)
	}
	if none, err := s.GuestEvent(ctx, ann, "no-such-event"); err != nil || none != nil {
		t.Fatalf("an event that is not there: %+v, %v", none, err)
	}
	later := d.Add(3 * time.Hour)
	if err := s.Update(ctx, org, ann, ev.ID, calendar.Params{Title: "Walkdown, moved", Place: "Dock 5", StartsAt: later, EndsAt: later.Add(time.Hour)}); err != nil {
		t.Fatal(err)
	}
	got, err = s.GuestEvent(ctx, ann, ev.ID)
	if err != nil || got == nil || got.Title != "Walkdown, moved" || got.Place != "Dock 5" || !got.StartsAt.Equal(later) {
		t.Fatalf("the guest after the organizer's change: %+v, %v", got, err)
	}
	if n := len(e.f.All("Event")); n != 1 {
		t.Fatalf("%d Events, want the one record changed in place", n)
	}
	if err := s.Update(ctx, org, ann, "no-such-event", calendar.Params{Title: "x", StartsAt: later}); !errors.Is(err, calendar.ErrNotFound) {
		t.Fatalf("changing an event that is not there: %v", err)
	}
}
