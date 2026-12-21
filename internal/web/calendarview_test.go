package web

import (
	"testing"

	cal "github.com/Embernet-ai/hearth/internal/calendar"
)

// The company view and a picked person's view give every person their own colour, including for an event filed under a department.
func TestEntryKeyColoursByPersonInCompanyView(t *testing.T) {
	deptEvent := cal.Entry{OwnerID: "alice", SpaceID: "dept-1"}
	if got := entryKey(deptEvent, "me", true); got != "alice" {
		t.Fatalf("company view: a department event by alice is keyed %q, want alice", got)
	}
	if got := entryKey(deptEvent, "me", false); got != "dept-1" {
		t.Fatalf("own view: a department event keeps its department, got %q", got)
	}
	if got := entryKey(cal.Entry{OwnerID: "me"}, "me", true); got != "me" {
		t.Fatalf("company view: my own event is keyed %q, want me", got)
	}
	if got := entryKey(cal.Entry{Key: "hol:us", OwnerID: "alice"}, "me", true); got != "hol:us" {
		t.Fatalf("a holiday keeps its own key, got %q", got)
	}
}
