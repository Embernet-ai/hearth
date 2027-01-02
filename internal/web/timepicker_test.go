package web

import (
	"testing"

	"github.com/Embernet-ai/hearth/internal/timelog"
)

// Nobody to pick means no picker at all (the page draws none), and a picker always starts with the signed-in person.
func TestTimePickerIsEmptyForAPersonWithNobodyAndStartsWithMeOtherwise(t *testing.T) {
	if got := timePicker(nil, "me", "Mona"); got != nil {
		t.Fatalf("a person who manages nobody got a picker: %v", got)
	}
	got := timePicker([]timelog.Person{{ID: "a", Name: "Ann"}, {ID: "b", Name: "Bea"}}, "me", "Mona")
	if len(got) != 3 || got[0].ID != "me" || got[0].Name != "Mona" || got[1].ID != "a" || got[2].ID != "b" {
		t.Fatalf("picker %v, want me first then Ann and Bea", got)
	}
	if got := timePicker([]timelog.Person{{ID: "a", Name: "Ann"}}, "me", ""); got[0].Name != "me" {
		t.Fatalf("a person with no display name reads %q, want me", got[0].Name)
	}
}
