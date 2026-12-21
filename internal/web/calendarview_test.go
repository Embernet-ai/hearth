package web

import (
	"os"
	"strings"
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

func TestAPinnedColourBeatsThePaletteAndNobodyElseTakesIt(t *testing.T) {
	pins := map[string]string{"pat": "#b42318", "eric": "#1a73e8", "yes": "#ffffff"}
	keys := []string{"me", "pat", "eric", "yes", "a", "b", "c", "d"}
	got := calColors(map[string]cal.Pref{"d": {Color: "#123456"}}, pins, "pat", keys)
	if got["pat"] != "#b42318" || got["eric"] != "#1a73e8" || got["yes"] != "#ffffff" {
		t.Errorf("pins lost: %v", got)
	}
	if got["me"] != "#b42318" {
		t.Errorf("my own calendar is not my pin: %s", got["me"])
	}
	if got["d"] != "#123456" {
		t.Errorf("a person's own choice lost to the palette: %s", got["d"])
	}
	for _, k := range []string{"a", "b", "c"} {
		for _, p := range pins {
			if got[k] == p {
				t.Errorf("%s took a pinned colour %s", k, p)
			}
		}
	}
}

func TestEveryPersonsChipHasALineInBothThemes(t *testing.T) {
	b, err := os.ReadFile("../../ui/src/views/pages/calendar.svelte")
	if err != nil {
		t.Skip("ui source not here")
	}
	src := string(b)
	for _, want := range []string{".evchip.hc-ev, .key i, .swatch { --chipline: rgba(255, 255, 255, 0.85); outline: 1px solid var(--chipline)", ":global(:root[data-theme='day']) .evchip.hc-ev", "--chipline: #000"} {
		if !strings.Contains(src, want) {
			t.Errorf("the chip line rule is gone: %q", want)
		}
	}
}
