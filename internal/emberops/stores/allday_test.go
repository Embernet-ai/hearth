package stores

import (
	"testing"
	"time"
)

// A one day event on 4 January, made by somebody in Cleveland, reads back as the 4th when the store keeps its clock in UTC: its end is the
// close of the 4th and CalDAV's exclusive DTEND is the 5th, not the 6th.
func TestAOneDayAllDayEventStaysOneDay(t *testing.T) {
	ny, err := time.LoadLocation("America/New_York")
	if err != nil {
		t.Skip("no zone data")
	}
	for _, store := range []*time.Location{time.UTC, ny} {
		start := time.Date(2027, 1, 4, 0, 0, 0, 0, ny)
		from, last := allDayBounds(start, start, store)
		if y, m, d := from.Date(); y != 2027 || m != 1 || d != 4 {
			t.Errorf("%s: start %s", store, from)
		}
		if y, m, d := last.In(store).Date(); y != 2027 || m != 1 || d != 4 || last.In(store).Hour() != 23 {
			t.Errorf("%s: end %s, want the close of 4 January", store, last)
		}
		if got := last.In(store).AddDate(0, 0, 1).Format("20060102"); got != "20270105" {
			t.Errorf("%s: DTEND would be %s, want 20270105", store, got)
		}
	}
	// a three day event ends on the last day it names
	start, end := time.Date(2027, 1, 4, 0, 0, 0, 0, ny), time.Date(2027, 1, 6, 0, 0, 0, 0, ny)
	_, last := allDayBounds(start, end, time.UTC)
	if y, m, d := last.Date(); y != 2027 || m != 1 || d != 6 {
		t.Errorf("a three day event ends %s, want 6 January", last)
	}
}
