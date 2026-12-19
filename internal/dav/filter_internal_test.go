package dav

import (
	"github.com/emersion/go-ical"
	"strings"
	"testing"
	"time"

	"github.com/emersion/go-webdav/caldav"
	"github.com/emersion/go-webdav/carddav"

	"github.com/Embernet-ai/hearth/internal/calendar"
	"github.com/Embernet-ai/hearth/internal/crm"
)

func TestTheFiltersFindWhatWeDraw(t *testing.T) {
	start := time.Now().Add(24 * time.Hour).Truncate(time.Minute)
	o := toObject("/x/a.ics", calendar.Entry{ID: "e1", Kind: calendar.KindEvent, Title: "Walk", StartsAt: start, EndsAt: start.Add(time.Hour)}, "")
	q := &caldav.CalendarQuery{CompFilter: caldav.CompFilter{Name: "VCALENDAR", Comps: []caldav.CompFilter{{Name: "VEVENT", Start: start.Add(-time.Hour), End: start.Add(2 * time.Hour)}}}}
	got, err := caldav.Filter(q, []caldav.CalendarObject{o})
	if err != nil || len(got) != 1 {
		t.Fatalf("calendar filter: %d %v", len(got), err)
	}
	a := toAddress("/x/a.vcf", &crm.Contact{ID: "c1", Name: "Dana Reyes", Email: "d@example.test"}, "")
	aq := &carddav.AddressBookQuery{PropFilters: []carddav.PropFilter{{Name: "EMAIL", TextMatches: []carddav.TextMatch{{Text: "d@example"}}}}}
	ags, err := carddav.Filter(aq, []carddav.AddressObject{a})
	if err != nil || len(ags) != 1 {
		t.Fatalf("address filter: %d %v", len(ags), err)
	}
}

func TestFromICalReadsTheRuleTheExclusionAndTheChange(t *testing.T) {
	src := "BEGIN:VCALENDAR\r\nVERSION:2.0\r\nPRODID:-//t//EN\r\n" +
		"BEGIN:VEVENT\r\nUID:u1\r\nDTSTAMP:20270101T000000Z\r\nDTSTART;TZID=America/New_York:20270301T090000\r\nDTEND;TZID=America/New_York:20270301T093000\r\nSUMMARY:Standup\r\nRRULE:FREQ=WEEKLY;BYDAY=MO;COUNT=6\r\nEXDATE;TZID=America/New_York:20270308T090000\r\nEND:VEVENT\r\n" +
		"BEGIN:VEVENT\r\nUID:u1\r\nDTSTAMP:20270101T000000Z\r\nRECURRENCE-ID;TZID=America/New_York:20270315T090000\r\nDTSTART;TZID=America/New_York:20270315T110000\r\nDTEND;TZID=America/New_York:20270315T113000\r\nSUMMARY:Moved\r\nEND:VEVENT\r\n" +
		"END:VCALENDAR\r\n"
	cal, err := ical.NewDecoder(strings.NewReader(src)).Decode()
	if err != nil {
		t.Fatal(err)
	}
	p, err := fromICal(cal)
	if err != nil {
		t.Fatal(err)
	}
	if p.params.Rule != "FREQ=WEEKLY;BYDAY=MO;COUNT=6" || p.params.TZ != "America/New_York" || len(p.skips) != 1 || len(p.changes) != 1 {
		t.Fatalf("%+v", p)
	}
	ny, _ := time.LoadLocation("America/New_York")
	if !p.skips[0].Equal(time.Date(2027, 3, 8, 9, 0, 0, 0, ny)) || p.changes[0].Title != "Moved" || !p.changes[0].Original.Equal(time.Date(2027, 3, 15, 9, 0, 0, 0, ny)) {
		t.Fatalf("%+v", p)
	}
}
