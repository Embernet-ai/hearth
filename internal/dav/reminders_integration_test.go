package dav_test

import (
	"context"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"sync"
	"testing"
	"time"

	"github.com/emersion/go-ical"
	"github.com/emersion/go-webdav/caldav"

	"github.com/Embernet-ai/hearth/internal/authz"
	"github.com/Embernet-ai/hearth/internal/calendar"
	"github.com/Embernet-ai/hearth/internal/crm"
	"github.com/Embernet-ai/hearth/internal/dav"
)

type countNotes struct {
	mu sync.Mutex
	n  int
}

func (c *countNotes) Tell(_ context.Context, _ calendar.Note) { c.mu.Lock(); c.n++; c.mu.Unlock() }

func alarmsIn(o *caldav.CalendarObject) (out []string) {
	for _, ev := range o.Data.Events() {
		for _, c := range ev.Children {
			if c.Name == ical.CompAlarm {
				if tr := c.Props.Get(ical.PropTrigger); tr != nil {
					out = append(out, tr.Value)
				}
			}
		}
	}
	return out
}

func withAlarm(c *ical.Calendar, trigger string) *ical.Calendar {
	a := ical.NewComponent(ical.CompAlarm)
	a.Props.SetText(ical.PropAction, "DISPLAY")
	a.Props.SetText(ical.PropDescription, "x")
	tr := ical.NewProp(ical.PropTrigger)
	tr.Value = trigger
	a.Props.Set(tr)
	c.Events()[0].Children = append(c.Events()[0].Children, a)
	return c
}

// A CalDAV PUT is the whole event: a file with a reminder keeps it, a file with none removes it (it is not put back at the next sync), and the tag
// the app reads changes when the reminder does, so a second device sees it.
func TestAPutWithoutAReminderRemovesItAndTheTagFollowsTheReminder(t *testing.T) {
	f := setup(t)
	ctx := context.Background()
	notes := &countNotes{}
	rs := calendar.NewReminders(f.pools.Web, nil).WithNotifier(notes)
	calendar.Use(rs)
	t.Cleanup(func() { calendar.Use(nil) })

	c, err := caldav.NewClient(f.client(f.user, f.token), f.srv.URL+dav.CalPrefix+"/")
	if err != nil {
		t.Fatal(err)
	}
	principal, _ := c.FindCurrentUserPrincipal(ctx)
	home, _ := c.FindCalendarHomeSet(ctx, principal)
	cals, err := c.FindCalendars(ctx, home)
	if err != nil || len(cals) == 0 {
		t.Fatalf("calendars: %v %v", cals, err)
	}
	mine := cals[0].Path
	start := time.Now().Add(8 * time.Minute).Truncate(time.Minute)

	o1, err := c.PutCalendarObject(ctx, mine+"r.ics", withAlarm(eventFile("rem-uid", "Walk", start), "-PT30M"), nil)
	if err != nil {
		t.Fatal(err)
	}
	got, err := c.GetCalendarObject(ctx, mine+"r.ics")
	if err != nil {
		t.Fatal(err)
	}
	if a := alarmsIn(got); len(a) != 1 || a[0] != "-PT30M" {
		t.Fatalf("the reminder was not kept: %v", a)
	}
	if got.ETag != o1.ETag {
		t.Fatalf("the tag the PUT answered (%s) is not the one the next read gives (%s)", o1.ETag, got.ETag)
	}

	// the reminder changes on its own (the page, or another device), the event does not: a second device must still see the tag move
	es, err := f.cal.Between(ctx, f.org, f.alice, start.Add(-time.Hour), start.Add(2*time.Hour))
	if err != nil || len(es) != 1 {
		t.Fatalf("the event: %+v %v", es, err)
	}
	if err := rs.Set(ctx, f.org, f.alice, es[0].ID, []int{5}); err != nil {
		t.Fatal(err)
	}
	got2, _ := c.GetCalendarObject(ctx, mine+"r.ics")
	if got2.ETag == got.ETag {
		t.Fatalf("a changed reminder left the tag the same: %s", got2.ETag)
	}

	// a PUT with no VALARM: the reminder is gone, and the job writes nothing (the ten minute default would have, for an event 8 minutes out)
	if _, err := c.PutCalendarObject(ctx, mine+"r.ics", eventFile("rem-uid", "Walk", start), nil); err != nil {
		t.Fatal(err)
	}
	got3, err := c.GetCalendarObject(ctx, mine+"r.ics")
	if err != nil {
		t.Fatal(err)
	}
	if a := alarmsIn(got3); len(a) != 0 {
		t.Fatalf("a reminder came back after a PUT without one: %v", a)
	}
	if got3.ETag == got2.ETag {
		t.Fatalf("removing the reminder left the tag the same")
	}
	sent, err := rs.Run(ctx, time.Now())
	if err != nil || sent != 0 || notes.n != 0 {
		t.Fatalf("the job wrote %d notes (%d told) after the reminder was removed: %v", sent, notes.n, err)
	}
}

// A guest's own CalDAV read shows the organizer's event with the guest's own reminder: what they picked on Hearth's page, or the default.
func TestAGuestReadsTheInvitedEventWithTheirOwnReminder(t *testing.T) {
	f := setup(t)
	ctx := context.Background()
	rs := calendar.NewReminders(f.pools.Web, nil)
	calendar.Use(rs)
	t.Cleanup(func() { calendar.Use(nil) })

	ser := calendar.NewSeries(f.pools.Web, nil)
	att := calendar.NewAttendees(f.pools.Web, ser)
	store := calendar.WithGuests(calendar.WithSeries(f.cal, ser), att)
	start := time.Now().Add(48 * time.Hour).Truncate(time.Minute)
	made, err := store.Create(ctx, f.org, f.alice, calendar.Params{Title: "Crew meeting", StartsAt: start, EndsAt: start.Add(time.Hour)})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := att.Invite(ctx, f.org, f.alice, f.alice, made.ID, calendar.Entry{Title: "Crew meeting", StartsAt: start}, []string{f.bob}); err != nil {
		t.Fatal(err)
	}

	az := authz.New(f.pools.Web)
	s := dav.New(f.pools.Web, f.pw, store, f.cal, crm.New(f.pools.Web, az), az, slog.New(slog.NewTextHandler(os.Stderr, &slog.HandlerOptions{Level: slog.LevelError})))
	mux := http.NewServeMux()
	s.Register(mux)
	srv := httptest.NewServer(mux)
	t.Cleanup(srv.Close)
	user, token, err := f.pw.Issue(ctx, f.org, f.bob, "bob phone")
	if err != nil {
		t.Fatal(err)
	}
	c, err := caldav.NewClient(f.client(user, token), srv.URL+dav.CalPrefix+"/")
	if err != nil {
		t.Fatal(err)
	}
	principal, _ := c.FindCurrentUserPrincipal(ctx)
	home, _ := c.FindCalendarHomeSet(ctx, principal)
	cals, err := c.FindCalendars(ctx, home)
	if err != nil || len(cals) == 0 {
		t.Fatalf("calendars: %v %v", cals, err)
	}
	read := func() []string {
		hits, err := c.QueryCalendar(ctx, cals[0].Path, &caldav.CalendarQuery{CompRequest: caldav.CalendarCompRequest{Name: "VCALENDAR", AllProps: true, AllComps: true}, CompFilter: caldav.CompFilter{Name: "VCALENDAR",
			Comps: []caldav.CompFilter{{Name: "VEVENT", Start: start.Add(-time.Hour).UTC(), End: start.Add(2 * time.Hour).UTC()}}}})
		if err != nil || len(hits) != 1 {
			t.Fatalf("Bob's calendar holds %d events (%v), want the invited one", len(hits), err)
		}
		return alarmsIn(&hits[0])
	}
	if a := read(); len(a) != 1 || a[0] != "-PT10M" {
		t.Fatalf("Bob has not chosen, so the default shows: %v", a)
	}
	if err := rs.Set(ctx, f.org, f.bob, made.ID, []int{20}); err != nil { // Bob picks 20 minutes on Hearth's page
		t.Fatal(err)
	}
	if a := read(); len(a) != 1 || a[0] != "-PT20M" {
		t.Fatalf("Bob picked 20 minutes on Hearth's page and his calendar app shows %v", a)
	}

	// Bob sends the event back from his calendar app with another reminder: that is saved for Bob, and the organizer's event and reminders stay.
	if err := rs.Set(ctx, f.org, f.alice, made.ID, []int{15}); err != nil {
		t.Fatal(err)
	}
	hits, err := c.QueryCalendar(ctx, cals[0].Path, &caldav.CalendarQuery{CompRequest: caldav.CalendarCompRequest{Name: "VCALENDAR", AllProps: true, AllComps: true}, CompFilter: caldav.CompFilter{Name: "VCALENDAR",
		Comps: []caldav.CompFilter{{Name: "VEVENT", Start: start.Add(-time.Hour).UTC(), End: start.Add(2 * time.Hour).UTC()}}}})
	if err != nil || len(hits) != 1 {
		t.Fatalf("Bob's calendar: %d %v", len(hits), err)
	}
	resend := func(title, trigger string) error {
		cal := hits[0].Data
		ev := cal.Events()[0]
		ev.Children = nil
		if title != "" {
			ev.Props.SetText(ical.PropSummary, title)
		}
		if trigger != "" {
			withAlarm(cal, trigger)
		}
		_, err := c.PutCalendarObject(ctx, hits[0].Path, cal, nil)
		return err
	}
	if err := resend("", "-PT45M"); err != nil {
		t.Fatalf("Bob's own reminder was refused: %v", err)
	}
	if a := read(); len(a) != 1 || a[0] != "-PT45M" {
		t.Fatalf("Bob sent 45 minutes and his calendar shows %v", a)
	}
	if m, ok := rs.Get(ctx, f.alice, made.ID); !ok || len(m) != 1 || m[0] != 15 {
		t.Fatalf("Bob's resend touched the organizer's reminders: %v %v", m, ok)
	}
	es, err := store.Between(ctx, f.org, f.alice, start.Add(-time.Hour), start.Add(2*time.Hour))
	if err != nil || len(es) != 1 || es[0].Title != "Crew meeting" {
		t.Fatalf("the organizer's event changed: %+v %v", es, err)
	}
	// and nothing else of the event may change from a guest's calendar app
	if err := resend("Crew meeting, renamed", "-PT45M"); err == nil {
		t.Fatal("a guest renamed the organizer's event")
	}
	es, _ = store.Between(ctx, f.org, f.alice, start.Add(-time.Hour), start.Add(2*time.Hour))
	gs, _ := store.Between(ctx, f.org, f.bob, start.Add(-time.Hour), start.Add(2*time.Hour))
	if len(es) != 1 || es[0].Title != "Crew meeting" || len(gs) != 1 || gs[0].Title != "Crew meeting" {
		t.Fatalf("a refused rename left %+v for the organizer and %+v for the guest", es, gs)
	}
}
