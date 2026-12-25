package calendar

import (
	"context"
	"fmt"
	"math"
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

func TestThePaletteHoldsNoRedBlueOrWhite(t *testing.T) {
	for _, c := range append(append([]string{}, Palette...), DefaultColor(HolidaysUS), DefaultColor(HolidaysMX), DefaultColor(HolidaysAR), DefaultColor(HolidaysCL), DefaultColor(HolidaysBO)) {
		var r, g, b int
		if _, err := fmt.Sscanf(c, "#%02x%02x%02x", &r, &g, &b); err != nil {
			t.Fatalf("%s: %v", c, err)
		}
		h := hue(r, g, b)
		if h < 12 || h > 345 {
			t.Errorf("%s is a red (hue %.0f)", c, h)
		}
		if h > 200 && h < 255 {
			t.Errorf("%s is a blue (hue %.0f)", c, h)
		}
		if r > 220 && g > 220 && b > 220 {
			t.Errorf("%s is white", c)
		}
	}
}

func hue(r, g, b int) float64 {
	fr, fg, fb := float64(r)/255, float64(g)/255, float64(b)/255
	mx, mn := math.Max(fr, math.Max(fg, fb)), math.Min(fr, math.Min(fg, fb))
	d := mx - mn
	if d == 0 {
		return 0
	}
	var h float64
	switch mx {
	case fr:
		h = math.Mod((fg-fb)/d, 6)
	case fg:
		h = (fb-fr)/d + 2
	default:
		h = (fr-fg)/d + 4
	}
	h *= 60
	if h < 0 {
		h += 360
	}
	return h
}

// the page asks the calendar it holds, which is the recurring wrapper, so the wrapper must pass pins through
var _ interface {
	Pins(context.Context, string) (map[string]string, error)
	SetPin(context.Context, string, string, string) error
} = (*Recurring)(nil)
