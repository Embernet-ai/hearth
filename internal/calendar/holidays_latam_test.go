package calendar

import (
	"strings"
	"testing"
	"time"
)

func days(hs []Holiday, optional bool) string {
	var out []string
	for _, h := range hs {
		if h.Optional == optional {
			out = append(out, ymd(h))
		}
	}
	return strings.Join(out, " ")
}

func TestEaster(t *testing.T) {
	for y, want := range map[int]string{2025: "2025-04-20", 2026: "2026-04-05", 2027: "2027-03-28", 2024: "2024-03-31"} {
		if got := easter(y).Format("2006-01-02"); got != want {
			t.Errorf("easter %d = %s, want %s", y, got, want)
		}
	}
}

// Argentina: Ley 27.399 (arts 1 and 6), Decreto 861/2021, and the tourist days of Resolución 164/2025; checked against the Jefatura de
// Gabinete's published 2026 list. 2027 has no tourist-day decree yet and 20 November falls on a Saturday, which stays.
func TestArgentinaNational(t *testing.T) {
	want := map[int][2]string{
		2026: {"2026-01-01 2026-02-16 2026-02-17 2026-03-24 2026-04-02 2026-04-03 2026-05-01 2026-05-25 2026-06-15 2026-06-20 2026-07-09 2026-08-17 2026-10-12 2026-11-23 2026-12-08 2026-12-25",
			"2026-03-23 2026-07-10 2026-12-07"},
		2027: {"2027-01-01 2027-02-08 2027-02-09 2027-03-24 2027-03-26 2027-04-02 2027-05-01 2027-05-25 2027-06-20 2027-06-21 2027-07-09 2027-08-16 2027-10-11 2027-11-20 2027-12-08 2027-12-25",
			"2027-03-25"},
	}
	for y, w := range want {
		hs := ArgentinaFederal(y)
		if got := days(hs, false); got != w[0] {
			t.Errorf("%d feriados:\n got %s\nwant %s", y, got, w[0])
		}
		if got := days(hs, true); got != w[1] {
			t.Errorf("%d no laborables:\n got %s\nwant %s", y, got, w[1])
		}
	}
}

// Chile: the lists feriados.cl publishes for each year from the laws in Biblioteca del Congreso Nacional (Ley 2.977, 19.668, 20.299,
// 20.983, 21.357 and the rest named on ChileFederal).
func TestChileNational(t *testing.T) {
	want := map[int]string{
		2026: "2026-01-01 2026-04-03 2026-04-04 2026-05-01 2026-05-21 2026-06-21 2026-06-29 2026-07-16 2026-08-15 2026-09-18 2026-09-19 2026-10-12 2026-10-31 2026-11-01 2026-12-08 2026-12-25",
		2027: "2027-01-01 2027-03-26 2027-03-27 2027-05-01 2027-05-21 2027-06-21 2027-06-28 2027-07-16 2027-08-15 2027-09-17 2027-09-18 2027-09-19 2027-10-11 2027-10-31 2027-11-01 2027-12-08 2027-12-25",
		// 1 January 2023 is a Sunday: Ley 20.983 adds Monday 2 January 2023.
		2023: "2023-01-01 2023-01-02 2023-04-07 2023-04-08 2023-05-01 2023-05-21 2023-06-21 2023-06-26 2023-07-16 2023-08-15 2023-09-18 2023-09-19 2023-10-09 2023-10-27 2023-11-01 2023-12-08 2023-12-25",
	}
	for y, w := range want {
		if got := days(ChileFederal(y), false); got != w {
			t.Errorf("%d:\n got %s\nwant %s", y, got, w)
		}
	}
}

// Bolivia: the standing calendar of Decreto Supremo 2750 and, for 2026, Decreto Supremo 5521 (22 January to 23 January, 21 June to 22 June,
// and 5 June and 7 August added). 2027 has no decree yet.
func TestBoliviaNational(t *testing.T) {
	want := map[int]string{
		2026: "2026-01-01 2026-01-23 2026-02-16 2026-02-17 2026-04-03 2026-05-01 2026-06-04 2026-06-05 2026-06-22 2026-08-06 2026-08-07 2026-11-02 2026-12-25",
		2027: "2027-01-01 2027-01-22 2027-02-08 2027-02-09 2027-03-26 2027-05-01 2027-05-27 2027-06-21 2027-08-06 2027-11-02 2027-12-25",
	}
	for y, w := range want {
		if got := days(BoliviaFederal(y), false); got != w {
			t.Errorf("%d:\n got %s\nwant %s", y, got, w)
		}
	}
}

func TestOffDayIsPerCountry(t *testing.T) {
	d := func(s string) time.Time { x, _ := time.ParseInLocation("2006-01-02", s, time.Local); return x }
	cases := []struct {
		country, day string
		off          bool
	}{
		{"US", "2026-07-03", true},  // Independence Day observed
		{"MX", "2026-07-03", false}, // not a Mexican holiday
		{"MX", "2026-09-16", true},
		{"US", "2026-09-16", false},
		{"AR", "2026-07-09", true},
		{"AR", "2026-07-10", false}, // tourist day: optional, excuses nobody
		{"AR", "2026-04-03", true},
		{"US", "2027-01-01", true},
		{"US", "2026-12-31", false},
		{"CL", "2026-09-18", true},
	}
	for _, c := range cases {
		if got := OffDay(c.country, d(c.day)); got != c.off {
			t.Errorf("%s %s = %v, want %v", c.country, c.day, got, c.off)
		}
	}
	// 1 January 2027 is a Friday: observed 31 December 2026 does not apply, a Saturday holiday would. A Saturday 4 July 2026 is observed on
	// Friday 3 July, and a New Year on a Saturday is observed on the Friday before, which belongs to the previous year.
	if got := CountriesOff(d("2026-12-25")); strings.Join(got, ",") != "US,MX,AR" {
		t.Errorf("Christmas 2026: %v", got)
	}
	if got := CountriesOff(d("2026-06-15")); strings.Join(got, ",") != "AR" {
		t.Errorf("15 June 2026: %v", got)
	}
}

func TestCalendarsOnOfferInOrder(t *testing.T) {
	var keys []string
	for _, c := range HolidayCalendars {
		keys = append(keys, c.Key)
	}
	if strings.Join(keys, ",") != "hol:us,hol:mx,hol:ar,hol:cl,hol:bo" {
		t.Fatalf("order: %v", keys)
	}
	if w := WorkCountries(); len(w) != 3 || w[2].Country != "AR" {
		t.Errorf("work countries: %+v", w)
	}
}
