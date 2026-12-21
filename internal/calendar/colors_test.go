package calendar

import (
	"fmt"
	"testing"
)

func TestPeopleOnOnePageNeverShareAColour(t *testing.T) {
	keys := []string{"me", HolidaysUS}
	for i := 0; i < len(Palette)-2; i++ {
		keys = append(keys, fmt.Sprintf("d1b8e0a5-0000-4000-8000-%012d", i))
	}
	got := DistinctColors(keys)
	seen := map[string]string{}
	for k, c := range got {
		if o, dup := seen[c]; dup {
			t.Fatalf("%s and %s share %s", k, o, c)
		}
		seen[c] = k
	}
	if got["me"] != Palette[0] || got[HolidaysUS] != DefaultColor(HolidaysUS) {
		t.Errorf("the person's own and the holiday colours moved: %s %s", got["me"], got[HolidaysUS])
	}
	again := DistinctColors(keys)
	for k, c := range got {
		if again[k] != c {
			t.Errorf("%s is not stable", k)
		}
	}
}
