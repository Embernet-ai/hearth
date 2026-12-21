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
	inCompanyZone(es)
	b, _ := json.Marshal(es[0])
	if got := string(b); !strings.Contains(got, `"StartsAt":"2026-12-21T10:00:00-05:00"`) || !strings.Contains(got, `"EndsAt":"2026-12-21T11:00:00-05:00"`) {
		t.Fatalf("the page would read %s, want 10:00 and 11:00 at -05:00", got)
	}
}
