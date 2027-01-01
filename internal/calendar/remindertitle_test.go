package calendar

import (
	"testing"
	"time"
)

// A reminder for an event with a time says when it starts; one for an all-day event says it is today, not "starts at 00:00".
func TestReminderTitleForTimedAndAllDayEvents(t *testing.T) {
	at := time.Date(2027, 1, 5, 9, 30, 0, 0, time.UTC)
	if got := ReminderTitle(Note{Title: "Crew meeting", At: at}); got != "Crew meeting starts at 09:30" {
		t.Fatalf("timed: %q", got)
	}
	if got := ReminderTitle(Note{Title: "Plant shutdown", At: time.Date(2027, 1, 5, 0, 0, 0, 0, time.UTC), AllDay: true}); got != "Plant shutdown is today" {
		t.Fatalf("all day: %q", got)
	}
}
