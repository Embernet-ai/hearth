package machine

import (
	"strings"
	"testing"
	"time"
)

func TestComposeDailyReports(t *testing.T) {
	day := func(s string) time.Time { d, _ := time.Parse("2006-01-02", s); return d }
	fri, sat := day("2030-03-08"), day("2030-03-09")
	got := ComposeDailyReports("https://h.test", []DayMissing{
		{Day: fri, Missing: []Person{{Name: "Ana", Handle: "ana"}, {Name: "No Handle"}}},
		{Day: sat, Missing: nil},
		{Day: day("2030-03-10"), Missing: []Person{{Name: "Cara", Handle: "cara", Scheduled: true}}},
	})
	for _, want := range []string{"**Friday 8 Mar**", "\n@ana\n", "\nNo Handle\n", "file it", "**Sunday 10 Mar, for the people who were scheduled to work**", "\n@cara\n", "day=2030-03-10"} {
		if !strings.Contains(strings.ToLower(got), strings.ToLower(want)) {
			t.Errorf("missing %q in:\n%s", want, got)
		}
	}
	if strings.Contains(got, "Saturday") {
		t.Errorf("a day with nobody missing is listed:\n%s", got)
	}
	if got := ComposeDailyReports("", []DayMissing{{Day: fri}, {Day: sat}}); !strings.Contains(got, "Friday 8 Mar to Saturday 9 Mar is in") {
		t.Errorf("range all-clear: %s", got)
	}
	if got := ComposeDailyReports("", []DayMissing{{Day: fri, Closed: true}}); !strings.Contains(got, "company holiday") {
		t.Errorf("holiday: %s", got)
	}
}
