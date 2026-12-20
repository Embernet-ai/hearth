package calendar

import (
	"testing"
	"time"
)

func ymd(h Holiday) string { return h.Date.Format("2006-01-02") }

func TestUSFederalMatchesOPM(t *testing.T) {
	// OPM's published lists, https://www.opm.gov/policy-data-oversight/pay-leave/federal-holidays/
	want := map[int][]string{
		2024: {"2024-01-01", "2024-01-15", "2024-02-19", "2024-05-27", "2024-06-19", "2024-07-04", "2024-09-02", "2024-10-14", "2024-11-11", "2024-11-28", "2024-12-25"},
		2025: {"2025-01-01", "2025-01-20", "2025-02-17", "2025-05-26", "2025-06-19", "2025-07-04", "2025-09-01", "2025-10-13", "2025-11-11", "2025-11-27", "2025-12-25"},
		2026: {"2026-01-01", "2026-01-19", "2026-02-16", "2026-05-25", "2026-06-19", "2026-07-04", "2026-09-07", "2026-10-12", "2026-11-11", "2026-11-26", "2026-12-25"},
		2027: {"2027-01-01", "2027-01-18", "2027-02-15", "2027-05-31", "2027-06-19", "2027-07-04", "2027-09-06", "2027-10-11", "2027-11-11", "2027-11-25", "2027-12-25"},
	}
	for y, days := range want {
		got := USFederal(y)
		if len(got) != len(days) {
			t.Fatalf("%d: %d holidays, want %d", y, len(got), len(days))
		}
		for i, h := range got {
			if ymd(h) != days[i] {
				t.Errorf("%d %s: %s, want %s", y, h.Name, ymd(h), days[i])
			}
		}
	}
}

func TestUSFederalObservedShifts(t *testing.T) {
	obs := func(y int, name string) string {
		for _, h := range USFederal(y) {
			if h.Name == name {
				if h.Observed.IsZero() {
					return ""
				}
				return h.Observed.Format("2006-01-02")
			}
		}
		return "missing"
	}
	// 4 July 2026 is a Saturday, taken Friday 3 July; 25 December 2022 a Sunday, taken Monday the 26th; 1 January 2022 a Saturday, taken
	// Friday 31 December 2021 (so it belongs to the previous year's list of days off, but is this year's holiday date).
	if g := obs(2026, "Independence Day"); g != "2026-07-03" {
		t.Errorf("Independence Day 2026 observed %q", g)
	}
	if g := obs(2022, "Christmas Day"); g != "2022-12-26" {
		t.Errorf("Christmas 2022 observed %q", g)
	}
	if g := obs(2022, "New Year's Day"); g != "2021-12-31" {
		t.Errorf("New Year 2022 observed %q", g)
	}
	if g := obs(2026, "Christmas Day"); g != "" {
		t.Errorf("Christmas 2026 is a Friday and does not move, got %q", g)
	}
	// a Monday to Friday holiday never shifts
	if g := obs(2025, "Labor Day"); g != "" {
		t.Errorf("Labor Day moved: %q", g)
	}
}

func TestUSJuneteenthStartsIn2021(t *testing.T) {
	for _, h := range USFederal(2020) {
		if h.Name == "Juneteenth National Independence Day" {
			t.Fatal("Juneteenth is not federal in 2020")
		}
	}
	if len(USFederal(2021)) != 11 {
		t.Fatalf("2021 has %d", len(USFederal(2021)))
	}
}

func TestMexicoFederalArticle74(t *testing.T) {
	want := map[int][]string{
		2024: {"2024-01-01", "2024-02-05", "2024-03-18", "2024-05-01", "2024-09-16", "2024-10-01", "2024-11-18", "2024-12-25"},
		2025: {"2025-01-01", "2025-02-03", "2025-03-17", "2025-05-01", "2025-09-16", "2025-11-17", "2025-12-25"},
		2026: {"2026-01-01", "2026-02-02", "2026-03-16", "2026-05-01", "2026-09-16", "2026-11-16", "2026-12-25"},
		2030: {"2030-01-01", "2030-02-04", "2030-03-18", "2030-05-01", "2030-09-16", "2030-10-01", "2030-11-18", "2030-12-25"},
	}
	for y, days := range want {
		got := MexicoFederal(y)
		if len(got) != len(days) {
			t.Fatalf("%d: %d, want %d: %v", y, len(got), len(days), got)
		}
		for i, h := range got {
			if ymd(h) != days[i] {
				t.Errorf("%d %s: %s, want %s", y, h.Name, ymd(h), days[i])
			}
		}
	}
	if len(MexicoFederal(2027)) != 7 {
		t.Error("2027 has no change of federal power")
	}
}

func TestHolidayEntriesForAWindow(t *testing.T) {
	from := time.Date(2026, 6, 28, 0, 0, 0, 0, time.Local)
	to := time.Date(2026, 8, 9, 0, 0, 0, 0, time.Local)
	es := HolidayEntries(HolidaysUS, from, to)
	if len(es) != 2 || es[0].Title != "Independence Day (observed)" || es[0].StartsAt.Day() != 3 || es[1].Title != "Independence Day" {
		t.Fatalf("got %+v", es)
	}
	if !es[0].AllDay || es[0].Kind != KindHoliday || es[0].Key != HolidaysUS {
		t.Errorf("entry %+v", es[0])
	}
	// a window across a year end reads both years
	es = HolidayEntries(HolidaysMX, time.Date(2026, 12, 20, 0, 0, 0, 0, time.Local), time.Date(2027, 1, 10, 0, 0, 0, 0, time.Local))
	if len(es) != 2 || es[0].Title != "Navidad" || es[1].Title != "Año Nuevo" {
		t.Fatalf("got %+v", es)
	}
	if HolidayEntries("hol:xx", from, to) != nil {
		t.Error("an unknown calendar has no entries")
	}
}
