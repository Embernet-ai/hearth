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
	if len(g) < 30 {
		t.Errorf("only %d locales", len(g))
	}
}
