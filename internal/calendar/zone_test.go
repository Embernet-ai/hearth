package calendar

import (
	"testing"
	"time"
)

func zone(t *testing.T, name string) *time.Location {
	t.Helper()
	l, err := time.LoadLocation(name)
	if err != nil {
		t.Skip("no zone data")
	}
	return l
}

// A reminder says when the event starts on the clock of the person it tells. The same instant is 10:00 in Cleveland, 09:00 in Mexico City and
// 12:00 in Buenos Aires, and Cleveland's clocks move on 14 March 2027 while the other two do not, so the same Cleveland 09:00 meeting reads
// 08:00 and then 07:00 in Mexico City.
func TestAReminderSaysTheRecipientsOwnClock(t *testing.T) {
	ny, mx, ba := zone(t, "America/New_York"), zone(t, "America/Mexico_City"), zone(t, "America/Argentina/Buenos_Aires")
	at := time.Date(2026, 12, 21, 15, 0, 0, 0, time.UTC)
	for _, c := range []struct {
		who  string
		loc  *time.Location
		want string
	}{{"Cleveland", ny, "Board starts at 10:00"}, {"Mexico City", mx, "Board starts at 09:00"}, {"Buenos Aires", ba, "Board starts at 12:00"}} {
		if got := ReminderTitle(Note{Title: "Board", At: at, In: c.loc}); got != c.want {
			t.Errorf("%s: %q, want %q", c.who, got, c.want)
		}
	}
	// a weekly Cleveland 09:00 meeting, the Saturday before and the Monday after the clocks go forward
	s := &Series{ID: "s1", Title: "Standup", StartsAt: time.Date(2027, 3, 8, 9, 0, 0, 0, ny), EndsAt: time.Date(2027, 3, 8, 9, 30, 0, 0, ny), TZ: "America/New_York", Rule: "FREQ=WEEKLY;BYDAY=MO"}
	es, err := s.Expand(time.Date(2027, 3, 1, 0, 0, 0, 0, ny), time.Date(2027, 3, 20, 0, 0, 0, 0, ny))
	if err != nil || len(es) != 2 {
		t.Fatalf("occurrences: %d %v", len(es), err)
	}
	for i, want := range []struct{ cle, mex string }{{"09:00", "08:00"}, {"09:00", "07:00"}} {
		n := Note{Title: "Standup", At: es[i].StartsAt}
		n.In = ny
		if got := ReminderTitle(n); got != "Standup starts at "+want.cle {
			t.Errorf("occurrence %d in Cleveland: %q", i, got)
		}
		n.In = mx
		if got := ReminderTitle(n); got != "Standup starts at "+want.mex {
			t.Errorf("occurrence %d in Mexico City: %q, want %s", i, got, want.mex)
		}
	}
}

// An all-day event is a date. It begins when that date begins on the person's own clock, on both sides of a clock change.
func TestAnAllDayEventBeginsAtEachPersonsOwnMidnight(t *testing.T) {
	ny, mx, ba := zone(t, "America/New_York"), zone(t, "America/Mexico_City"), zone(t, "America/Argentina/Buenos_Aires")
	jan := time.Date(2027, 1, 5, 0, 0, 0, 0, ny)
	for _, c := range []struct {
		who  string
		loc  *time.Location
		want time.Time
	}{
		{"Cleveland", ny, time.Date(2027, 1, 5, 5, 0, 0, 0, time.UTC)},
		{"Mexico City", mx, time.Date(2027, 1, 5, 6, 0, 0, 0, time.UTC)},
		{"Buenos Aires", ba, time.Date(2027, 1, 5, 3, 0, 0, 0, time.UTC)},
	} {
		if got := StartFor(jan, true, ny, c.loc); !got.Equal(c.want) {
			t.Errorf("%s: %s, want %s", c.who, got.UTC().Format(time.RFC3339), c.want.Format(time.RFC3339))
		}
	}
	// 14 March 2027 is the day Cleveland's clocks go forward (its midnight is still EST), 15 March is the first whole day of EDT.
	for _, c := range []struct {
		day  time.Time
		want time.Time
	}{
		{time.Date(2027, 3, 14, 0, 0, 0, 0, ny), time.Date(2027, 3, 14, 5, 0, 0, 0, time.UTC)},
		{time.Date(2027, 3, 15, 0, 0, 0, 0, ny), time.Date(2027, 3, 15, 4, 0, 0, 0, time.UTC)},
	} {
		if got := StartFor(c.day, true, ny, ny); !got.Equal(c.want) {
			t.Errorf("Cleveland %s: %s, want %s", c.day.Format("2006-01-02"), got.UTC().Format(time.RFC3339), c.want.Format(time.RFC3339))
		}
		// Mexico City keeps one offset all year, so its midnight does not move with Cleveland's clocks
		if got := StartFor(c.day, true, ny, mx); got.UTC().Hour() != 6 {
			t.Errorf("Mexico City %s begins at %s, want 06:00Z", c.day.Format("2006-01-02"), got.UTC().Format(time.RFC3339))
		}
	}
	// a timed event is one instant for everybody
	at := time.Date(2027, 1, 5, 15, 0, 0, 0, time.UTC)
	if got := StartFor(at, false, ny, mx); !got.Equal(at) {
		t.Errorf("a timed event moved to %s", got)
	}
}

// An invitation names the time on the guest's clock and gives an all-day event its date with no clock.
func TestWhenTextIsTheReadersClock(t *testing.T) {
	ny, mx := zone(t, "America/New_York"), zone(t, "America/Mexico_City")
	at := time.Date(2027, 3, 14, 14, 0, 0, 0, time.UTC) // after the change: 10:00 in Cleveland, 08:00 in Mexico City
	if got := WhenText(at, false, ny); got != "Sun Mar 14 at 10:00" {
		t.Errorf("Cleveland: %q", got)
	}
	if got := WhenText(at, false, mx); got != "Sun Mar 14 at 08:00" {
		t.Errorf("Mexico City: %q", got)
	}
	if got := WhenText(time.Date(2027, 1, 5, 0, 0, 0, 0, ny), true, mx); got != "Tue Jan 5" {
		t.Errorf("all day: %q, want the date with no clock", got)
	}
	if WhenText(time.Time{}, false, ny) != "" {
		t.Error("no time should read as nothing")
	}
}
