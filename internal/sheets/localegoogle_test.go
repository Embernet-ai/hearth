package sheets

import (
	"encoding/json"
	"os"
	"strings"
	"testing"
)

// Every locale Google's sheets offer writes a date, a time, a date and time and money the way a live Google sheet set to that locale did on
// 2026-12-25 (testdata/google-locales.json: 2026-03-04 15:05:09, 2026-03-19 03:05:09 and 1234.5 in the default formats).
func TestLocalesWriteWhatGoogleWrites(t *testing.T) {
	b, err := os.ReadFile("testdata/google-locales.json")
	if err != nil {
		t.Fatal(err)
	}
	var g map[string]map[string]string
	if err := json.Unmarshal(b, &g); err != nil {
		t.Fatal(err)
	}
	tm, t2 := 15.0/24+5.0/1440+9.0/86400, 3.0/24+5.0/1440+9.0/86400
	same := strings.NewReplacer("\u00a0", " ", "\u202f", " ")
	for loc, want := range g {
		for _, c := range []struct {
			k, code string
			x       float64
		}{{"date", "m/d/yyyy", 46085}, {"time", "h:mm:ss AM/PM", tm}, {"datetime", "m/d/yyyy h:mm:ss", 46085 + tm}, {"currency", "$#,##0.00", 1234.5}, {"time2", "h:mm:ss AM/PM", t2}, {"date2", "m/d/yyyy", 46100}} {
			if got, _ := FormatNumberIn(c.code, c.x, loc); same.Replace(got) != same.Replace(want[c.k]) {
				t.Errorf("%s %s: %q, Google writes %q", loc, c.k, got, want[c.k])
			}
		}
	}
	// Google writes a negative number with the true minus U+2212 in these four locales (Patrick, picker 2026-12-25), and a hyphen everywhere else.
	minus := map[string]bool{"sv-SE": true, "nb-NO": true, "fi-FI": true, "sl-SI": true}
	for loc, want := range g {
		got, _ := FormatNumberIn("$#,##0.00", -1234.5, loc)
		if w, ok := want["currency_negative"]; ok && same.Replace(got) != same.Replace(w) {
			t.Errorf("%s negative money: %q, Google writes %q", loc, got, w)
		}
		if w, ok := want["number_negative"]; ok {
			if got, _ := FormatNumberIn("#,##0.0##", -1234.5, loc); same.Replace(got) != same.Replace(w) {
				t.Errorf("%s negative number: %q, Google writes %q", loc, got, w)
			}
			if got := LocalizeNumber("-1234.5", loc); got != "\u22121234,5" {
				t.Errorf("%s general negative: %q", loc, got)
			}
		}
		if _, ok := want["currency_negative"]; ok != minus[loc] {
			t.Errorf("%s: negative money fixture present=%v, true minus expected=%v", loc, ok, minus[loc])
		}
		if !minus[loc] && strings.ContainsRune(got, '\u2212') {
			t.Errorf("%s writes a true minus %q, Google writes a hyphen there", loc, got)
		}
		if minus[loc] && !strings.HasPrefix(got, "\u2212") {
			t.Errorf("%s negative money %q does not start with the true minus", loc, got)
		}
	}
	// a date never takes the minus, and a positive number never starts with one
	if got, _ := FormatNumberIn("m/d/yyyy", 46085, "sv-SE"); strings.ContainsRune(got, '\u2212') {
		t.Errorf("date %q has a true minus", got)
	}
	if len(g) < 30 {
		t.Errorf("only %d locales", len(g))
	}
}
