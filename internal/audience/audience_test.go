package audience

import "testing"

func TestKeyFor(t *testing.T) {
	for in, want := range map[string]string{"Trade press": "trade-press", "  Partners! ": "partners", "OEM / Integrators": "oem-integrators", "!!!": ""} {
		if got := KeyFor(in); got != want {
			t.Errorf("KeyFor(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestWith(t *testing.T) {
	cases := []struct {
		v, key string
		on     bool
		want   string
		chg    bool
	}{
		{"", "industry", true, "industry", true},
		{"press-list", "industry", true, "press-list,industry", true},
		{"press-list,industry", "industry", true, "press-list,industry", false},
		{"press-list, industry", "industry", false, "press-list", true},
		{"industry", "industry", false, "", true},
		{"press-list", "industry", false, "press-list", false},
		{"trade-press", "press", false, "trade-press", false},
	}
	for _, c := range cases {
		got, chg := With(c.v, c.key, c.on)
		if got != c.want || chg != c.chg {
			t.Errorf("With(%q,%q,%v) = %q,%v want %q,%v", c.v, c.key, c.on, got, chg, c.want, c.chg)
		}
	}
}
