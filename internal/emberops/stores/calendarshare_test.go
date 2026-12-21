package stores_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/Embernet-ai/hearth/internal/calendar"
	"github.com/Embernet-ai/hearth/internal/emberops/stores"
)

// grants stands in for the Postgres service: the grants live there whichever store keeps the events.
type grants struct {
	calendar.Store
	owner, viewer string
	edit          bool
}

func (g *grants) Share(_ context.Context, _, owner, _, grantee string, edit bool) error {
	g.owner, g.viewer, g.edit = owner, grantee, edit
	return nil
}
func (g *grants) Unshare(context.Context, string, string, string) error { g.owner = ""; return nil }
func (g *grants) MyShares(context.Context, string, string) ([]calendar.Share, error) {
	return nil, nil
}
func (g *grants) SharedWithMe(_ context.Context, _, viewer string) ([]calendar.Shared, error) {
	if g.owner != "" && g.viewer == viewer {
		return []calendar.Shared{{OwnerID: g.owner, OwnerName: "Ann", CanEdit: g.edit}}, nil
	}
	return nil, nil
}
func (g *grants) SharedBetween(context.Context, string, string, []string, time.Time, time.Time) ([]calendar.Entry, error) {
	return nil, errors.New("the Postgres events are not read when EmberOPS holds them")
}
func (g *grants) CreateOn(context.Context, string, string, string, calendar.Params) (*calendar.Entry, error) {
	return nil, errors.New("not here")
}
func (g *grants) DeleteShared(context.Context, string, string, string) error {
	return calendar.ErrNotFound
}

// Live 2.55.0: sharing answered 404 with EmberOPS connected, because the page wanted the Postgres service. The grants are Hearth's,
// the events are EmberOPS's, and a colleague sees, adds to and removes from the owner's calendar only as far as the grant goes.
func TestASharedCalendarIsReadAndEditedThroughEmberOPS(t *testing.T) {
	e := newEnv(t)
	g := &grants{}
	s := &stores.Calendar{Store: g, Base: e.base, Dir: e.dir, PG: calPeople{}}
	var _ calendar.Sharing = s
	d := time.Date(2026, 3, 3, 9, 0, 0, 0, time.UTC)
	win := func(viewer string) []calendar.Entry {
		got, err := s.SharedBetween(e.as("svc-tok"), org, viewer, []string{ann}, d.Add(-time.Hour), d.Add(48*time.Hour))
		if err != nil {
			t.Fatal(err)
		}
		return got
	}
	if _, err := s.Create(e.as("ann-tok"), org, ann, calendar.Params{Title: "Dentist", StartsAt: d, EndsAt: d.Add(time.Hour)}); err != nil {
		t.Fatal(err)
	}
	if n := len(win(bob)); n != 0 {
		t.Fatalf("before any share, bob sees %d", n)
	}
	if err := s.Share(e.as("ann-tok"), org, ann, "person", bob, false); err != nil {
		t.Fatal(err)
	}
	got := win(bob)
	if len(got) != 1 || got[0].Title != "Dentist" || !got[0].Shared || got[0].Editable || got[0].OwnerName != "Ann" || got[0].OwnerID != ann {
		t.Fatalf("view-only share = %+v", got)
	}
	// Not the owner's own Private event beyond the owner: Bob's own events never ride in on Ann's calendar.
	if _, err := s.Create(e.as("bob-tok"), org, bob, calendar.Params{Title: "Bob's own", StartsAt: d, EndsAt: d.Add(time.Hour)}); err != nil {
		t.Fatal(err)
	}
	if n := len(win(bob)); n != 1 {
		t.Fatalf("bob's own event leaked onto ann's calendar: %d", n)
	}
	if _, err := s.CreateOn(e.as("svc-tok"), org, bob, ann, calendar.Params{Title: "Nope", StartsAt: d, EndsAt: d.Add(time.Hour)}); !errors.Is(err, calendar.ErrNotFound) {
		t.Fatalf("view-only create: %v", err)
	}

	if err := s.Share(e.as("ann-tok"), org, ann, "person", bob, true); err != nil {
		t.Fatal(err)
	}
	made, err := s.CreateOn(e.as("bob-tok"), org, bob, ann, calendar.Params{Title: "Booked by Bob", StartsAt: d.Add(2 * time.Hour), EndsAt: d.Add(3 * time.Hour)})
	if err != nil {
		t.Fatal(err)
	}
	owned := false
	for _, ev := range e.f.All("Event") {
		if ev["hearth_id"] == made.ID {
			owned = ev["owner"] == "ann@example.com"
		}
	}
	if !owned {
		t.Fatal("an event added to ann's calendar is not ann's")
	}
	got = win(bob)
	if len(got) != 2 || !got[0].Editable {
		t.Fatalf("edit share = %+v", got)
	}
	if err := s.DeleteShared(e.as("svc-tok"), org, bob, made.ID); err != nil {
		t.Fatal(err)
	}
	if n := len(win(bob)); n != 1 {
		t.Fatalf("after removing, %d on the calendar", n)
	}
	if err := s.DeleteShared(e.as("svc-tok"), org, bob, made.ID); !errors.Is(err, calendar.ErrNotFound) {
		t.Fatalf("second removal: %v", err)
	}
	// A stranger can neither read nor remove.
	if err := s.DeleteShared(e.as("svc-tok"), org, "33333333-3333-3333-3333-333333333333", made.ID); !errors.Is(err, calendar.ErrNotFound) {
		t.Fatalf("stranger removal: %v", err)
	}
	if err := s.Unshare(e.as("ann-tok"), org, ann, "x"); err != nil || len(win(bob)) != 0 {
		t.Fatalf("after unshare: %v", err)
	}
}

// Live 2.56.29: the Executive Calendar showed only the viewer's own events with EmberOPS connected, because this store did not pass on
// who the Executive team is, so the page found nobody else to gather.
type teamGrants struct {
	grants
	team []calendar.Person
}

func (g *teamGrants) ExecutiveTeam(context.Context, string) ([]calendar.Person, error) {
	return g.team, nil
}

func TestTheExecutiveTeamIsPassedOnWithEmberOPSConnected(t *testing.T) {
	e := newEnv(t)
	want := []calendar.Person{{ID: ann, Name: "Ann"}}
	s := &stores.Calendar{Store: &teamGrants{team: want}, Base: e.base, Dir: e.dir, PG: calPeople{}}
	tm, ok := any(s).(calendar.ExecutiveTeam)
	if !ok {
		t.Fatal("the EmberOPS calendar store does not offer the Executive team")
	}
	got, err := tm.ExecutiveTeam(e.as("svc-tok"), org)
	if err != nil || len(got) != 1 || got[0].ID != ann {
		t.Fatalf("team = %v, %v", got, err)
	}
	bare := &stores.Calendar{Store: &grants{}, Base: e.base, Dir: e.dir, PG: calPeople{}}
	if got, err := any(bare).(calendar.ExecutiveTeam).ExecutiveTeam(e.as("svc-tok"), org); err != nil || len(got) != 0 {
		t.Fatalf("a store with no team answered %v, %v", got, err)
	}
}
