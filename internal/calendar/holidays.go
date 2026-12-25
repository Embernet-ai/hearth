package calendar

import (
	"fmt"
	"sort"
	"time"
)

// Built-in, read-only holiday calendars: United States federal holidays and Mexico's federal (official rest day) holidays, and, in
// holidays_latam.go, Argentina's, Chile's and Bolivia's national holidays. Worked out
// in code from the rules in the law, never copied from a list, so every year is right the day somebody opens it.

// The holiday calendars a person can add.
const (
	HolidaysUS = "hol:us"
	HolidaysMX = "hol:mx"
	HolidaysAR = "hol:ar"
	HolidaysCL = "hol:cl"
	HolidaysBO = "hol:bo"
)

// HolidayCalendar is one built-in holiday calendar. Country is the ISO code of the country it belongs to. Work is true when a person can
// be based in that country, which is what excuses their daily report on its holidays; a calendar with Work false (Chile and Bolivia) is only
// there to look at.
type HolidayCalendar struct {
	Key, Name, Country string
	Work               bool
}

// HolidayCalendars are the ones on offer, in the order the list shows them: United States, Mexico, Argentina, Chile, Bolivia.
var HolidayCalendars = []HolidayCalendar{
	{HolidaysUS, "US federal holidays", "US", true},
	{HolidaysMX, "Mexico federal holidays", "MX", true},
	{HolidaysAR, "Argentina national holidays", "AR", true},
	{HolidaysCL, "Chile national holidays", "CL", false},
	{HolidaysBO, "Bolivia national holidays", "BO", false},
}

// ShownByDefault says whether a calendar is ticked for somebody who has not chosen: the first two always were, and the countries added
// after them are there to pick.
func (c HolidayCalendar) ShownByDefault() bool { return c.Key == HolidaysUS || c.Key == HolidaysMX }

// WorkCountries are the countries a person can be based in, as the codes principals.holiday_country holds.
func WorkCountries() []HolidayCalendar {
	var out []HolidayCalendar
	for _, c := range HolidayCalendars {
		if c.Work {
			out = append(out, c)
		}
	}
	return out
}

// CountryHolidays are a country's holidays for a year, by ISO code, or nil for a code with no calendar.
func CountryHolidays(country string, year int) []Holiday {
	switch country {
	case "US":
		return USFederal(year)
	case "MX":
		return MexicoFederal(year)
	case "AR":
		return ArgentinaFederal(year)
	case "CL":
		return ChileFederal(year)
	case "BO":
		return BoliviaFederal(year)
	}
	return nil
}

// OffDay says whether a day is a day off for somebody based in a country, the test a daily report owes nothing on: a holiday on its date,
// or the weekday it is taken on when it falls on a weekend (US). An optional day (Argentina's tourist days and Holy Thursday) does not
// count, because an employer need not give it.
func OffDay(country string, d time.Time) bool {
	d = day(d.Year(), d.Month(), d.Day())
	for _, y := range []int{d.Year(), d.Year() + 1} {
		for _, h := range CountryHolidays(country, y) {
			if h.Optional {
				continue
			}
			if h.Date.Equal(d) || (!h.Observed.IsZero() && h.Observed.Equal(d)) {
				return true
			}
		}
	}
	return false
}

// CountriesOff are the work countries that have a day off on d, as ISO codes, for the owed-report queries to excuse.
func CountriesOff(d time.Time) []string {
	out := []string{}
	for _, c := range WorkCountries() {
		if OffDay(c.Country, d) {
			out = append(out, c.Country)
		}
	}
	return out
}

// Holiday is one day off, and the day it is taken when that is a different day.
type Holiday struct {
	Name string
	Date time.Time
	// Observed is the weekday taken off when the date falls on a weekend (US), set only when it differs from Date.
	Observed time.Time
	// Optional marks a day the law gives to some workers and leaves to the employer for the rest (Argentina's tourist days). It shows on the
	// calendar and does not excuse a daily report.
	Optional bool
}

func day(y int, m time.Month, d int) time.Time { return time.Date(y, m, d, 0, 0, 0, 0, time.Local) }

// nthWeekday is the nth (1-based) given weekday of a month; n = -1 is the last one.
func nthWeekday(y int, m time.Month, wd time.Weekday, n int) time.Time {
	if n > 0 {
		first := day(y, m, 1)
		return first.AddDate(0, 0, (int(wd)-int(first.Weekday())+7)%7+7*(n-1))
	}
	last := day(y, m+1, 0)
	return last.AddDate(0, 0, -((int(last.Weekday())-int(wd))+7)%7)
}

// USFederal are the federal holidays of a year under 5 U.S.C. 6103(a), https://www.law.cornell.edu/uscode/text/5/6103, with the day
// taken off when one falls on a weekend: a Saturday holiday is taken the Friday before and a Sunday one the Monday after, the rule
// the Office of Personnel Management applies to employees on a Monday to Friday week
// (https://www.opm.gov/policy-data-oversight/pay-leave/federal-holidays/). Inauguration Day (6103(c)) is for the Washington, DC area
// only and is left out. Juneteenth is a federal holiday from 2021 (Pub. L. 117-17), Washington's Birthday is the third Monday of
// February since 1971, and Martin Luther King, Jr. Day the third Monday of January since 1986.
func USFederal(year int) []Holiday {
	var hs []Holiday
	add := func(name string, d time.Time, shifts bool) {
		h := Holiday{Name: name, Date: d}
		if shifts {
			switch d.Weekday() {
			case time.Saturday:
				h.Observed = d.AddDate(0, 0, -1)
			case time.Sunday:
				h.Observed = d.AddDate(0, 0, 1)
			}
		}
		hs = append(hs, h)
	}
	add("New Year's Day", day(year, time.January, 1), true)
	if year >= 1986 {
		add("Birthday of Martin Luther King, Jr.", nthWeekday(year, time.January, time.Monday, 3), false)
	}
	if year >= 1971 {
		add("Washington's Birthday", nthWeekday(year, time.February, time.Monday, 3), false)
		add("Memorial Day", nthWeekday(year, time.May, time.Monday, -1), false)
	}
	if year >= 2021 {
		add("Juneteenth National Independence Day", day(year, time.June, 19), true)
	}
	add("Independence Day", day(year, time.July, 4), true)
	add("Labor Day", nthWeekday(year, time.September, time.Monday, 1), false)
	if year >= 1971 {
		add("Columbus Day", nthWeekday(year, time.October, time.Monday, 2), false)
	}
	add("Veterans Day", day(year, time.November, 11), true)
	add("Thanksgiving Day", nthWeekday(year, time.November, time.Thursday, 4), false)
	add("Christmas Day", day(year, time.December, 25), true)
	return hs
}

// MexicoFederal are the obligatory rest days of a year under article 74 of the Ley Federal del Trabajo (text current to its last
// reform, DOF 14-05-2026, https://www.diputados.gob.mx/LeyesBiblio/pdf/LFT.pdf): 1 January; the first Monday of February for 5 February;
// the third Monday of March for 21 March; 1 May; 16 September; the third Monday of November for 20 November; 1 October every six
// years when the federal executive power changes hands (2024, then 2030 and every sixth year after); and 25 December. The election
// day fraction IX is set by electoral law for each election and cannot be worked out from a year, so it is not here. The Monday
// moves date from the 2006 reform of the article (DOF 17-01-2006); an earlier year is not worked out.
func MexicoFederal(year int) []Holiday {
	if year < 2006 {
		return nil
	}
	hs := []Holiday{
		{Name: "Año Nuevo", Date: day(year, time.January, 1)},
		{Name: "Día de la Constitución", Date: nthWeekday(year, time.February, time.Monday, 1)},
		{Name: "Natalicio de Benito Juárez", Date: nthWeekday(year, time.March, time.Monday, 3)},
		{Name: "Día del Trabajo", Date: day(year, time.May, 1)},
		{Name: "Día de la Independencia", Date: day(year, time.September, 16)},
	}
	if year >= 2024 && (year-2024)%6 == 0 {
		hs = append(hs, Holiday{Name: "Transmisión del Poder Ejecutivo Federal", Date: day(year, time.October, 1)})
	}
	hs = append(hs,
		Holiday{Name: "Día de la Revolución", Date: nthWeekday(year, time.November, time.Monday, 3)},
		Holiday{Name: "Navidad", Date: day(year, time.December, 25)},
	)
	sort.SliceStable(hs, func(i, j int) bool { return hs[i].Date.Before(hs[j].Date) })
	return hs
}

// HolidayName is the name of a calendar key, or "" when there is none.
func HolidayName(key string) string {
	for _, c := range HolidayCalendars {
		if c.Key == key {
			return c.Name
		}
	}
	return ""
}

// HolidayEntries are the holidays of one calendar that fall inside from..to, as all-day read-only entries. A US holiday that is taken on
// another day also shows that day, marked observed, because that is the day the office is closed.
func HolidayEntries(key string, from, to time.Time) []Entry {
	cal := HolidayName(key)
	if cal == "" {
		return nil
	}
	var out []Entry
	push := func(h Holiday, d time.Time, title, notes string) {
		if d.Before(startOfDayIn(from)) || !d.Before(to) {
			return
		}
		out = append(out, Entry{
			ID: fmt.Sprintf("%s:%s", key, d.Format("2006-01-02")), Kind: KindHoliday, Title: title, Notes: notes,
			StartsAt: d, EndsAt: d, AllDay: true, OwnerName: cal, Key: key,
		})
	}
	for y := from.Year(); y <= to.Year(); y++ {
		for _, h := range CountryHolidays(countryOf(key), y) {
			if h.Observed.IsZero() {
				note := ""
				if h.Optional {
					note = "Optional day off, at the employer's choice"
				}
				push(h, h.Date, h.Name, note)
				continue
			}
			push(h, h.Date, h.Name, "Observed on "+h.Observed.Format("Monday, January 2"))
			push(h, h.Observed, h.Name+" (observed)", "Observed for "+h.Date.Format("Monday, January 2"))
		}
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].StartsAt.Before(out[j].StartsAt) })
	return out
}

func countryOf(key string) string {
	for _, c := range HolidayCalendars {
		if c.Key == key {
			return c.Country
		}
	}
	return ""
}

func startOfDayIn(t time.Time) time.Time {
	return time.Date(t.Year(), t.Month(), t.Day(), 0, 0, 0, 0, time.Local)
}
