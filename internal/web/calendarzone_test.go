package web

import (
	"encoding/json"
	"strings"
	"testing"
	"time"

	cal "github.com/Embernet-ai/hearth/internal/calendar"
	"github.com/Embernet-ai/hearth/internal/companyzone"
)

// Live 2.56.29: the calendar drew Zulu. EmberOPS times come back as UTC instants, the page sends them as RFC 3339 text and the browser
// reads the clock from that text, so an event at 10:00 Eastern read 15:00Z. Every entry goes to the page in the company zone.
func TestCalendarEntriesReachThePageInTheCompanyZone(t *testing.T) {
	old := time.Local
	defer func() { time.Local = old }()
	loc, err := companyzone.Load(func(string) string { return "" })
	if err != nil {
		t.Fatal(err)
	}
	time.Local = loc
	at := time.Date(2026, 12, 21, 15, 0, 0, 0, time.UTC)
	es := []cal.Entry{{Title: "Board", StartsAt: at, EndsAt: at.Add(time.Hour)}}
	inZone(es, loc)
	b, _ := json.Marshal(es[0])
	if got := string(b); !strings.Contains(got, `"StartsAt":"2026-12-21T10:00:00-05:00"`) || !strings.Contains(got, `"EndsAt":"2026-12-21T11:00:00-05:00"`) {
		t.Fatalf("the page would read %s, want 10:00 and 11:00 at -05:00", got)
	}
}

// The same events reach each person on their own clock: 10:00 in Cleveland is 09:00 in Mexico City and 12:00 in Buenos Aires, on both sides
// of Cleveland's clock change, and an all-day event stays on its date for all three.
func TestCalendarEntriesReachEachPersonOnTheirOwnClock(t *testing.T) {
	old := time.Local
	defer func() { time.Local = old }()
	ny, err := time.LoadLocation("America/New_York")
	if err != nil {
		t.Skip("no zone data")
	}
	mx, _ := time.LoadLocation("America/Mexico_City")
	ba, _ := time.LoadLocation("America/Argentina/Buenos_Aires")
	time.Local = ny
	for _, c := range []struct {
		name string
		loc  *time.Location
		at   time.Time
		want string
	}{
		{"Cleveland winter", ny, time.Date(2027, 3, 13, 15, 0, 0, 0, time.UTC), "2027-03-13T10:00:00-05:00"},
		{"Cleveland summer", ny, time.Date(2027, 3, 14, 15, 0, 0, 0, time.UTC), "2027-03-14T11:00:00-04:00"},
		{"Mexico City before", mx, time.Date(2027, 3, 13, 15, 0, 0, 0, time.UTC), "2027-03-13T09:00:00-06:00"},
		{"Mexico City after", mx, time.Date(2027, 3, 14, 15, 0, 0, 0, time.UTC), "2027-03-14T09:00:00-06:00"},
		{"Buenos Aires", ba, time.Date(2027, 3, 14, 15, 0, 0, 0, time.UTC), "2027-03-14T12:00:00-03:00"},
	} {
		es := []cal.Entry{{Title: "Crew", StartsAt: c.at, EndsAt: c.at.Add(time.Hour)}}
		inZone(es, c.loc)
		b, _ := json.Marshal(es[0])
		if !strings.Contains(string(b), `"StartsAt":"`+c.want+`"`) {
			t.Errorf("%s: %s, want StartsAt %s", c.name, b, c.want)
		}
	}
	day := time.Date(2027, 1, 5, 0, 0, 0, 0, ny) // an all-day event written in Cleveland
	for _, loc := range []*time.Location{ny, mx, ba} {
		es := []cal.Entry{{Title: "Shutdown", AllDay: true, StartsAt: day, EndsAt: day.AddDate(0, 0, 1)}}
		inZone(es, loc)
		if y, m, d := es[0].StartsAt.Date(); y != 2027 || m != 1 || d != 5 || es[0].StartsAt.Hour() != 0 || es[0].StartsAt.Location() != loc {
			t.Errorf("%s: the all-day event starts %s, want 5 January 00:00 there", loc, es[0].StartsAt)
		}
		if _, _, d := es[0].EndsAt.Date(); d != 6 {
			t.Errorf("%s: the all-day event ends %s, want 6 January", loc, es[0].EndsAt)
		}
	}
}

// A datetime-local box is read on the clock of the person who typed it, with daylight saving read from their zone on that day, and an
// all-day date is anchored to the company zone so it is one date for everybody.
func TestTheFormIsReadOnThePersonsClock(t *testing.T) {
	old := time.Local
	defer func() { time.Local = old }()
	ny, err := time.LoadLocation("America/New_York")
	if err != nil {
		t.Skip("no zone data")
	}
	mx, _ := time.LoadLocation("America/Mexico_City")
	time.Local = ny
	a, err := parseWhen("2027-03-13T09:00", false, mx)
	if err != nil || !a.Equal(time.Date(2027, 3, 13, 15, 0, 0, 0, time.UTC)) {
		t.Errorf("09:00 in Mexico City on 13 March is %v, %v; want 15:00Z", a, err)
	}
	b, _ := parseWhen("2027-03-14T09:00", false, ny) // the morning the clocks went forward: EDT
	if !b.Equal(time.Date(2027, 3, 14, 13, 0, 0, 0, time.UTC)) {
		t.Errorf("09:00 in Cleveland on 14 March is %v, want 13:00Z", b)
	}
	d, _ := parseWhen("2027-01-05", true, mx)
	if d.Location() != ny || d.Day() != 5 || d.Hour() != 0 {
		t.Errorf("an all-day date typed in Mexico City is %v, want 5 January 00:00 in the company zone", d)
	}
	// RFC 5545 section 3.3.5: a time the clocks skip uses the offset from before the gap, and a repeated time is its first occurrence.
	gap, _ := parseWhen("2027-03-14T02:30", false, ny)
	if !gap.Equal(time.Date(2027, 3, 14, 7, 30, 0, 0, time.UTC)) {
		t.Errorf("02:30 on the night the clocks go forward is %v, want 07:30Z (03:30 EDT)", gap.UTC())
	}
	rep, _ := parseWhen("2027-11-07T01:30", false, ny)
	if !rep.Equal(time.Date(2027, 11, 7, 5, 30, 0, 0, time.UTC)) {
		t.Errorf("01:30 on the night the clocks go back is %v, want 05:30Z (the first, EDT)", rep.UTC())
	}
}
