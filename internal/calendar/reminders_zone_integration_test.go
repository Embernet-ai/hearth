package calendar_test

import (
	"context"
	"testing"
	"time"

	"github.com/Embernet-ai/hearth/internal/calendar"
)

type zoneMap map[string]*time.Location

func (z zoneMap) Of(_ context.Context, who string) *time.Location { return z[who] }

func (n *noteLog) reminders(to string) (out []calendar.Note) {
	n.mu.Lock()
	defer n.mu.Unlock()
	for _, x := range n.notes {
		if x.To == to && x.Kind == calendar.NoteReminder {
			out = append(out, x)
		}
	}
	return out
}

// Two people on one all-day event are each reminded when the date begins for them: Mexico City one hour after Cleveland in January, and the
// text each is told reads their own date. A timed event rings at one instant for both and each hears it on their own clock.
func TestReminderRingsAtEachPersonsOwnMidnightAndClock(t *testing.T) {
	ny, err := time.LoadLocation("America/New_York")
	if err != nil {
		t.Skip("no zone data")
	}
	mx, _ := time.LoadLocation("America/Mexico_City")
	old := time.Local
	time.Local = ny // the company zone, as cmd/hearth sets it
	defer func() { time.Local = old }()

	f := newGuestFx(t)
	ctx := context.Background()
	rs := calendar.NewReminders(f.pools.Web, nil).WithNotifier(f.notes).WithZones(zoneMap{f.ann: mx, f.bob: ny})

	day := time.Date(2027, 1, 5, 0, 0, 0, 0, ny)
	made, err := f.store.Create(ctx, f.org, f.ann, calendar.Params{Title: "Plant shutdown", StartsAt: day, EndsAt: day, AllDay: true})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := f.att.Invite(ctx, f.org, f.ann, f.ann, made.ID, calendar.Entry{Title: "Plant shutdown", StartsAt: day, AllDay: true}, []string{f.bob}); err != nil {
		t.Fatal(err)
	}
	for _, who := range []string{f.ann, f.bob} {
		if err := rs.Set(ctx, f.org, who, made.ID, []int{0}); err != nil {
			t.Fatal(err)
		}
	}
	// 05:00Z is 5 January beginning in Cleveland: Bob is told, Ann (Mexico City, still the 4th) is not
	if _, err := rs.Run(ctx, time.Date(2027, 1, 5, 5, 0, 0, 0, time.UTC)); err != nil {
		t.Fatal(err)
	}
	if n := len(f.notes.reminders(f.bob)); n != 1 {
		t.Errorf("Bob was told %d times at his midnight, want 1", n)
	}
	if n := len(f.notes.reminders(f.ann)); n != 0 {
		t.Errorf("Ann was told %d times before her date began, want 0", n)
	}
	// 06:00Z is the 5th beginning in Mexico City: now Ann is told, and Bob is not told again
	if _, err := rs.Run(ctx, time.Date(2027, 1, 5, 6, 0, 0, 0, time.UTC)); err != nil {
		t.Fatal(err)
	}
	if n := len(f.notes.reminders(f.ann)); n != 1 {
		t.Errorf("Ann was told %d times at her midnight, want 1", n)
	}
	if n := len(f.notes.reminders(f.bob)); n != 1 {
		t.Errorf("Bob was told %d times in all, want 1", n)
	}
	got := f.notes.reminders(f.ann)[0]
	if !got.At.Equal(time.Date(2027, 1, 5, 6, 0, 0, 0, time.UTC)) || got.In != mx || !got.AllDay {
		t.Errorf("Ann's note: at %s in %v all day %v", got.At.UTC().Format(time.RFC3339), got.In, got.AllDay)
	}

	// a timed event at 14:00Z: one instant, ten minutes ahead for both, each told on their own clock
	at := time.Date(2027, 3, 14, 14, 0, 0, 0, time.UTC)
	timed, err := f.store.Create(ctx, f.org, f.ann, calendar.Params{Title: "Crew meeting", StartsAt: at, EndsAt: at.Add(time.Hour)})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := f.att.Invite(ctx, f.org, f.ann, f.ann, timed.ID, calendar.Entry{Title: "Crew meeting", StartsAt: at}, []string{f.bob}); err != nil {
		t.Fatal(err)
	}
	if _, err := rs.Run(ctx, at.Add(-10*time.Minute)); err != nil {
		t.Fatal(err)
	}
	title := func(who string) string {
		for _, n := range f.notes.reminders(who) {
			if n.Title == "Crew meeting" {
				return calendar.ReminderTitle(n)
			}
		}
		return ""
	}
	if got := title(f.ann); got != "Crew meeting starts at 08:00" {
		t.Errorf("Ann (Mexico City): %q", got)
	}
	if got := title(f.bob); got != "Crew meeting starts at 10:00" {
		t.Errorf("Bob (Cleveland, after the clocks went forward): %q", got)
	}
}
