package scripting

import (
	"testing"
	"time"
)

func TestScheduleNextRun(t *testing.T) {
	ny, _ := time.LoadLocation("America/New_York")
	at := func(y int, m time.Month, d, h, mi int) time.Time { return time.Date(y, m, d, h, mi, 0, 0, ny).UTC() }
	from := time.Date(2026, 12, 25, 10, 7, 30, 0, ny)
	cases := []struct {
		name string
		tr   Trigger
		want time.Time
	}{
		{"every 5 minutes", Trigger{Every: EveryMinutes, Interval: 5, Zone: "America/New_York"}, at(2026, 12, 25, 10, 10)},
		{"every 15 minutes", Trigger{Every: EveryMinutes, Interval: 15, Zone: "America/New_York"}, at(2026, 12, 25, 10, 15)},
		{"every 2 hours", Trigger{Every: EveryHour, Interval: 2, Zone: "America/New_York"}, at(2026, 12, 25, 12, 0)},
		{"daily at 9 after it passed", Trigger{Every: EveryDay, AtHour: 9, Zone: "America/New_York"}, at(2026, 12, 26, 9, 0)},
		{"daily at 11 still to come", Trigger{Every: EveryDay, AtHour: 11, Zone: "America/New_York"}, at(2026, 12, 25, 11, 0)},
		{"weekly on Monday 8", Trigger{Every: EveryWeek, Weekday: 1, AtHour: 8, Zone: "America/New_York"}, at(2026, 12, 28, 8, 0)},
		{"monthly on the 1st", Trigger{Every: EveryMonth, Monthday: 1, AtHour: 6, Zone: "America/New_York"}, at(2027, 1, 1, 6, 0)},
	}
	for _, c := range cases {
		if got := c.tr.Schedule(from); !got.Equal(c.want) {
			t.Errorf("%s: got %s want %s", c.name, got.In(ny), c.want.In(ny))
		}
	}
	// a daily 09:00 stays 09:00 on the other side of the change of clocks (2027-03-14 in New York)
	d := Trigger{Every: EveryDay, AtHour: 9, Zone: "America/New_York"}
	n := d.Schedule(time.Date(2027, 3, 13, 10, 0, 0, 0, ny))
	if got := n.In(ny); got.Hour() != 9 || got.Day() != 14 {
		t.Errorf("across the clock change: %s", got)
	}
}

func TestTriggerValidate(t *testing.T) {
	bad := []Trigger{
		{Event: "time", Function: "f", Every: EveryMinutes, Interval: 2},
		{Event: "time", Function: "f", Every: EveryDay, AtHour: 24},
		{Event: "time", Function: "f", Every: EveryMonth, Monthday: 31, AtHour: 1},
		{Event: "time", Function: "f", Every: "yearly"},
		{Event: "open", Function: "f", Every: EveryDay},
		{Event: "weird", Function: "f"},
		{Event: "open", Function: "not a name"},
		{Event: "time", Function: "f", Every: EveryDay, Zone: "Mars/Base"},
	}
	for i, b := range bad {
		if err := b.Validate(); err == nil {
			t.Errorf("bad trigger %d was accepted", i)
		}
	}
	ok := Trigger{Event: "time", Function: "nightly", Every: EveryDay, AtHour: 2}
	if err := ok.Validate(); err != nil {
		t.Fatal(err)
	}
}

func TestEditRateLimit(t *testing.T) {
	var r rate
	n := 0
	for i := 0; i < 100; i++ {
		if r.allow("p|x|edit") {
			n++
		}
	}
	if n != 30 {
		t.Fatalf("allowed %d", n)
	}
	if !r.allow("other") {
		t.Fatal("one person's flood blocked another")
	}
}
