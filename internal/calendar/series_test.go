package calendar

import (
	"strings"
	"testing"
	"time"
)

func ny(t *testing.T) *time.Location {
	t.Helper()
	l, err := time.LoadLocation("America/New_York")
	if err != nil {
		t.Skip("no zone data")
	}
	return l
}

func TestBuildRuleFromTheFormsControls(t *testing.T) {
	loc := ny(t)
	mon := time.Date(2026, 3, 2, 9, 0, 0, 0, loc) // a Monday, the first of its weekday in March
	cases := []struct {
		f    RuleForm
		want string
	}{
		{RuleForm{Freq: "none"}, ""},
		{RuleForm{Freq: "daily", Start: mon}, "FREQ=DAILY"},
		{RuleForm{Freq: "daily", Interval: 3, Start: mon, End: "after", Count: 5}, "FREQ=DAILY;INTERVAL=3;COUNT=5"},
		{RuleForm{Freq: "weekdays", Start: mon}, "FREQ=WEEKLY;BYDAY=MO,TU,WE,TH,FR"},
		{RuleForm{Freq: "weekly", Start: mon}, "FREQ=WEEKLY;BYDAY=MO"},
		{RuleForm{Freq: "weekly", Interval: 2, Days: []string{"tu", "TH"}, Start: mon}, "FREQ=WEEKLY;BYDAY=TU,TH;INTERVAL=2"},
		{RuleForm{Freq: "monthly", Start: mon}, "FREQ=MONTHLY;BYMONTHDAY=2"},
		{RuleForm{Freq: "monthly", MonthMode: "weekday", Start: mon}, "FREQ=MONTHLY;BYDAY=1MO"},
		{RuleForm{Freq: "monthly", MonthMode: "weekday", Start: time.Date(2026, 3, 30, 9, 0, 0, 0, loc)}, "FREQ=MONTHLY;BYDAY=-1MO"},
		{RuleForm{Freq: "yearly", Start: mon, End: "on", Until: time.Date(2030, 1, 1, 0, 0, 0, 0, time.UTC)}, "FREQ=YEARLY;UNTIL=20300101T000000Z"},
	}
	for _, c := range cases {
		got, err := BuildRule(c.f)
		if err != nil || got != c.want {
			t.Errorf("%+v: got %q, %v want %q", c.f, got, err, c.want)
		}
	}
	for _, bad := range []RuleForm{{Freq: "hourly"}, {Freq: "weekly", Days: []string{"XX"}, Start: mon}, {Freq: "daily", End: "after", Count: 0}, {Freq: "daily", End: "on"}} {
		if _, err := BuildRule(bad); err == nil {
			t.Errorf("%+v was accepted", bad)
		}
	}
}

func TestDescribeSaysTheRuleInWords(t *testing.T) {
	loc := time.UTC
	for rule, want := range map[string]string{
		"FREQ=DAILY":                         "Every day",
		"FREQ=WEEKLY;BYDAY=MO,TU,WE,TH,FR":   "Every weekday",
		"FREQ=WEEKLY;BYDAY=TU,TH;INTERVAL=2": "Every 2 weeks on Tue, Thu",
		"FREQ=MONTHLY;BYDAY=-1FR":            "Every month on last Fri",
		"FREQ=MONTHLY;BYMONTHDAY=15;COUNT=6": "Every month on day 15, 6 times",
		"FREQ=YEARLY;UNTIL=20300101T000000Z": "Every year, until Jan 1, 2030",
	} {
		if got := Describe(rule, loc); got != want {
			t.Errorf("%s: got %q want %q", rule, got, want)
		}
	}
}

func TestAWeeklyMeetingStaysAtNineAcrossAClockChange(t *testing.T) {
	loc := ny(t)
	start := time.Date(2026, 3, 2, 9, 0, 0, 0, loc) // the Monday before the US clocks go forward on Mar 8
	s := &Series{ID: "s1", Title: "Standup", StartsAt: start, EndsAt: start.Add(30 * time.Minute), TZ: "America/New_York", Rule: "FREQ=WEEKLY;BYDAY=MO"}
	es, err := s.Expand(start, start.AddDate(0, 0, 22))
	if err != nil || len(es) != 4 {
		t.Fatalf("occurrences: %d %v", len(es), err)
	}
	for _, e := range es {
		if h := e.StartsAt.In(loc).Hour(); h != 9 {
			t.Errorf("%s is at %d, not 9", e.StartsAt.In(loc).Format(time.RFC3339), h)
		}
		if e.SeriesID != "s1" || !strings.HasPrefix(e.ID, "ser:s1:") || e.Repeats != "Every week on Mon" {
			t.Errorf("entry: %+v", e)
		}
	}
	if es[1].StartsAt.Sub(es[0].StartsAt) == 7*24*time.Hour {
		t.Error("the second Monday should be an hour earlier in UTC after the change, so it is not exactly 7x24h later")
	}
}

const sid2 = "11111111-1111-4111-8111-111111111111"

func TestCountSkipsAndChangesAreHonoured(t *testing.T) {
	loc := ny(t)
	start := time.Date(2026, 6, 1, 14, 0, 0, 0, loc)
	s := &Series{ID: sid2, Title: "Review", StartsAt: start, EndsAt: start.Add(time.Hour), TZ: "America/New_York", Rule: "FREQ=DAILY;COUNT=5"}
	all, _ := s.Expand(start.AddDate(0, 0, -1), start.AddDate(0, 0, 30))
	if len(all) != 5 {
		t.Fatalf("count: %d", len(all))
	}
	s.Skips = []time.Time{start.AddDate(0, 0, 1)}
	moved := start.AddDate(0, 0, 2)
	s.Changes = []Change{{Original: moved, Title: "Review (late)", StartsAt: moved.Add(5 * time.Hour), EndsAt: moved.Add(6 * time.Hour)}}
	got, _ := s.Expand(start.AddDate(0, 0, -1), start.AddDate(0, 0, 30))
	if len(got) != 4 {
		t.Fatalf("after a skip: %d", len(got))
	}
	var late *Entry
	for i := range got {
		if got[i].Title == "Review (late)" {
			late = &got[i]
		}
	}
	if late == nil || !late.Changed || late.StartsAt.Hour() != moved.Add(5*time.Hour).Hour() {
		t.Fatalf("the changed occurrence: %+v", late)
	}
	if id, orig, ok := ParseOccurrenceID(late.ID); !ok || id != sid2 {
		t.Fatalf("occurrence id: %s", late.ID)
	} else if orig.Unix() != moved.Unix() {
		t.Fatalf("occurrence id names %v, not where it began %v", orig, moved)
	}
	// A narrow window sees only what touches it.
	one, _ := s.Expand(start.AddDate(0, 0, 3), start.AddDate(0, 0, 3).Add(30*time.Minute))
	if len(one) != 1 {
		t.Fatalf("window: %d", len(one))
	}
}

func TestAnAllDayRepeatKeepsItsDates(t *testing.T) {
	loc := ny(t)
	start := time.Date(2026, 1, 30, 0, 0, 0, 0, loc)
	s := &Series{ID: "s3", Title: "Payday", StartsAt: start, EndsAt: start, AllDay: true, TZ: "America/New_York", Rule: "FREQ=MONTHLY;BYMONTHDAY=30"}
	es, _ := s.Expand(start, start.AddDate(0, 4, 0))
	// February has no 30th, so the rule skips it, as RFC 5545 says.
	if len(es) != 4 || es[1].StartsAt.Month() != time.March {
		t.Fatalf("%d %+v", len(es), es)
	}
}

func TestUnusableRulesAreRefused(t *testing.T) {
	now := time.Now()
	for _, r := range []string{"", "FREQ=HOURLY", "FREQ=SOMETIMES", "nonsense"} {
		if _, err := ParseRule(r, now, time.UTC); err == nil {
			t.Errorf("%q was accepted", r)
		}
	}
	if _, err := ParseRule("RRULE:FREQ=WEEKLY;BYDAY=MO", now, time.UTC); err != nil {
		t.Error(err)
	}
}

func TestSplittingKeepsWhatIsLeftOfACount(t *testing.T) {
	start := time.Date(2026, 6, 1, 9, 0, 0, 0, time.UTC)
	s := &Series{StartsAt: start, EndsAt: start.Add(time.Hour), TZ: "UTC", Rule: "FREQ=DAILY;COUNT=10"}
	if got := rebaseCount(s, start.AddDate(0, 0, 4)); got != "FREQ=DAILY;COUNT=6" {
		t.Errorf("tail: %s", got)
	}
	if got := withUntil("FREQ=DAILY;COUNT=10", start.AddDate(0, 0, 4)); got != "FREQ=DAILY;UNTIL=20260605T085959Z" {
		t.Errorf("head: %s", got)
	}
}

func TestShiftRule(t *testing.T) {
	loc := time.UTC
	tue := time.Date(2027, 3, 2, 9, 0, 0, 0, loc)
	wed := tue.AddDate(0, 0, 1)
	for _, c := range []struct{ in, want string }{
		{"FREQ=WEEKLY;BYDAY=MO,TU", "FREQ=WEEKLY;BYDAY=TU,WE"},
		{"FREQ=WEEKLY;BYDAY=SU", "FREQ=WEEKLY;BYDAY=MO"},
		{"FREQ=MONTHLY;BYDAY=1TU", "FREQ=MONTHLY;BYDAY=1WE"},
		{"FREQ=MONTHLY;BYMONTHDAY=2", "FREQ=MONTHLY;BYMONTHDAY=3"},
		{"FREQ=DAILY;COUNT=5", "FREQ=DAILY;COUNT=5"},
	} {
		if got := ShiftRule(c.in, wed, tue, loc); got != c.want {
			t.Errorf("%s: got %s want %s", c.in, got, c.want)
		}
	}
	if got := ShiftRule("FREQ=WEEKLY;BYDAY=TU", tue.Add(time.Hour), tue, loc); got != "FREQ=WEEKLY;BYDAY=TU" {
		t.Errorf("a change of hour keeps the rule: %s", got)
	}
}
