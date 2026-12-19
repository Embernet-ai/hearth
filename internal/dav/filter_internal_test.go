package dav

import (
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
