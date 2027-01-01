package api

import (
	"testing"
	"time"
)

// A time an assistant is given with no zone is on the clock of the person it acts for, on both sides of a clock change, and an all-day
// date is the same date for everybody.
func TestAnAssistantsTimeIsThePersonsClock(t *testing.T) {
	ny, err := time.LoadLocation("America/New_York")
	if err != nil {
		t.Skip("no zone data")
	}
	mx, _ := time.LoadLocation("America/Mexico_City")
	old := time.Local
	defer func() { time.Local = old }()
	time.Local = ny
	for _, c := range []struct {
		in   string
		loc  *time.Location
		want time.Time
	}{
		{"2027-03-13T09:00", mx, time.Date(2027, 3, 13, 15, 0, 0, 0, time.UTC)},
		{"2027-03-14T09:00", mx, time.Date(2027, 3, 14, 15, 0, 0, 0, time.UTC)},
		{"2027-03-13T09:00", ny, time.Date(2027, 3, 13, 14, 0, 0, 0, time.UTC)},
		{"2027-03-14T09:00", ny, time.Date(2027, 3, 14, 13, 0, 0, 0, time.UTC)},
		{"2027-03-14T09:00:00Z", mx, time.Date(2027, 3, 14, 9, 0, 0, 0, time.UTC)},
	} {
		got, err := whenOf(c.in, false, c.loc)
		if err != nil || !got.Equal(c.want) {
			t.Errorf("%s in %s: %v %v, want %s", c.in, c.loc, got.UTC(), err, c.want.Format(time.RFC3339))
		}
	}
	d, _ := whenOf("2027-01-05", true, mx)
	if d.Location() != ny || d.Day() != 5 || d.Hour() != 0 {
		t.Errorf("an all-day date is %v, want 5 January 00:00 in the company zone", d)
	}
}
