package web

import (
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"
)

func TestTheAddFormsRepeatControlsBecomeARule(t *testing.T) {
	start := time.Date(2027, 3, 1, 9, 0, 0, 0, time.Local) // a Monday
	post := func(v url.Values) (string, error) {
		r := httptest.NewRequest("POST", "/calendar", strings.NewReader(v.Encode()))
		r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		_ = r.ParseForm()
		return repeatRule(r, start)
	}
	for name, c := range map[string]struct {
		form url.Values
		want string
	}{
		"none":             {url.Values{"repeat": {"none"}}, ""},
		"absent":           {url.Values{}, ""},
		"weekly two days":  {url.Values{"repeat": {"weekly"}, "days": {"TU", "TH"}, "interval": {"2"}}, "FREQ=WEEKLY;BYDAY=TU,TH;INTERVAL=2"},
		"monthly weekday":  {url.Values{"repeat": {"monthly"}, "month_mode": {"weekday"}}, "FREQ=MONTHLY;BYDAY=1MO"},
		"daily, ten times": {url.Values{"repeat": {"daily"}, "end": {"after"}, "count": {"10"}}, "FREQ=DAILY;COUNT=10"},
	} {
		got, err := post(c.form)
		if err != nil || got != c.want {
			t.Errorf("%s: %q %v want %q", name, got, err, c.want)
		}
	}
	// An end day takes the whole of that day.
	got, err := post(url.Values{"repeat": {"daily"}, "end": {"on"}, "until": {"2027-03-10"}})
	if err != nil || !strings.HasPrefix(got, "FREQ=DAILY;UNTIL=20270310T") && !strings.HasPrefix(got, "FREQ=DAILY;UNTIL=20270311T") {
		t.Errorf("until: %q %v", got, err)
	}
	if _, err := post(url.Values{"repeat": {"daily"}, "end": {"on"}, "until": {"soon"}}); err == nil {
		t.Error("a last day that is not a date was accepted")
	}
	if _, err := post(url.Values{"repeat": {"daily"}, "end": {"after"}, "count": {"0"}}); err == nil {
		t.Error("a count of zero was accepted")
	}
}
