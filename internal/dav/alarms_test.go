package dav

import (
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/emersion/go-ical"
)

func eventWith(t *testing.T, triggers ...string) *ical.Component {
	t.Helper()
	var b strings.Builder
	b.WriteString("BEGIN:VCALENDAR\r\nVERSION:2.0\r\nPRODID:-//t//EN\r\nBEGIN:VEVENT\r\nUID:a\r\nDTSTAMP:20270101T000000Z\r\nDTSTART:20270105T100000Z\r\nDTEND:20270105T110000Z\r\nSUMMARY:x\r\n")
	for _, tr := range triggers {
		b.WriteString("BEGIN:VALARM\r\nACTION:DISPLAY\r\nDESCRIPTION:x\r\n" + tr + "\r\nEND:VALARM\r\n")
	}
	b.WriteString("END:VEVENT\r\nEND:VCALENDAR\r\n")
	cal, err := ical.NewDecoder(strings.NewReader(b.String())).Decode()
	if err != nil {
		t.Fatal(err)
	}
	return cal.Events()[0].Component
}

// Every way an app writes "when to remind me" is read: a lead before the start, zero at the start in any spelling, a lead before the end, and an
// exact time. Only a trigger after the start is left out, and an event with no VALARM says so.
func TestAlarmsOfReadsEveryWayATriggerIsWritten(t *testing.T) {
	start := time.Date(2027, 1, 5, 10, 0, 0, 0, time.UTC)
	end := start.Add(time.Hour)
	cases := []struct {
		name     string
		triggers []string
		want     []int
		has      bool
	}{
		{"none", nil, nil, false},
		{"before the start", []string{"TRIGGER:-PT15M"}, []int{15}, true},
		{"zero as PT0S", []string{"TRIGGER:PT0S"}, []int{0}, true},
		{"zero as P0D", []string{"TRIGGER:P0D"}, []int{0}, true},
		{"zero as -PT0M, what Hearth writes", []string{"TRIGGER:-PT0M"}, []int{0}, true},
		{"zero with a plus", []string{"TRIGGER:+PT0S"}, []int{0}, true},
		{"a day before", []string{"TRIGGER:-P1D"}, []int{1440}, true},
		{"before the end, an hour long event", []string{"TRIGGER;RELATED=END:-PT0S"}, nil, true},
		{"before the end, 90 minutes out", []string{"TRIGGER;RELATED=END:-PT90M"}, []int{30}, true},
		{"an exact time 30 minutes before", []string{"TRIGGER;VALUE=DATE-TIME:20270105T093000Z"}, []int{30}, true},
		{"an exact time after the start", []string{"TRIGGER;VALUE=DATE-TIME:20270105T101000Z"}, nil, true},
		{"after the start", []string{"TRIGGER:PT10M"}, nil, true},
		{"two of them, soonest last", []string{"TRIGGER:-PT5M", "TRIGGER:-PT1H"}, []int{60, 5}, true},
	}
	for _, c := range cases {
		got, has := alarmsOf(eventWith(t, c.triggers...), start, end)
		if has != c.has || !reflect.DeepEqual(got, c.want) {
			t.Errorf("%s: got %v %v, want %v %v", c.name, got, has, c.want, c.has)
		}
	}
}

// A person's reminders are part of the tag an event is read under, so a second device sees a changed reminder as a changed event.
func TestTheTagChangesWithTheReminders(t *testing.T) {
	a, b, c := withReminderTag("t", []int{10}), withReminderTag("t", []int{5}), withReminderTag("t", nil)
	if a == b || a == c || b == c {
		t.Fatalf("the tag ignores the reminders: %s %s %s", a, b, c)
	}
	if a != withReminderTag("t", []int{10}) {
		t.Fatal("the tag is not stable")
	}
}
