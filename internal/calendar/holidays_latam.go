package calendar

import (
	"sort"
	"time"
)

// The Argentine, Chilean and Bolivian national holidays, worked out in code from each country's own law, the way holidays.go does the
// United States and Mexico. Every rule cites the norm it comes from. The years the governments set by decree rather than by a fixed rule
// (Argentina's tourist days, Bolivia's yearly moves, Chile's solstice day) are data below, one row per year, each row cited.

// easter is the date of Western Easter Sunday for a year (the anonymous Gregorian algorithm).
func easter(y int) time.Time {
	a := y % 19
	b, c := y/100, y%100
	d, e := b/4, b%4
	f := (b + 8) / 25
	g := (b - f + 1) / 3
	h := (19*a + b - d - g + 15) % 30
	i, k := c/4, c%4
	l := (32 + 2*e + 2*i - h - k) % 7
	m := (a + 11*h + 22*l) / 451
	mo := (h + l - 7*m + 114) / 31
	dd := (h+l-7*m+114)%31 + 1
	return day(y, time.Month(mo), dd)
}

func sortHolidays(hs []Holiday) []Holiday {
	sort.SliceStable(hs, func(i, j int) bool { return hs[i].Date.Before(hs[j].Date) })
	return hs
}

// argentinaTourist are the "días no laborables con fines turísticos" the national executive sets each year under article 7 of Ley 27.399,
// by decree, so they are data. They are optional for private employers, so the calendar shows them and nobody is excused a report by them.
// 2025: Decreto 1027/2024 (2 May, 15 August, 21 November). 2026: Resolución 164/2025 of the Jefatura de Gabinete de Ministros, in the Boletín
// Oficial (23 March, 10 July, 7 December). 2027 is not published yet (the deadline under the law is 50 days before the end of 2026).
var argentinaTourist = map[int][]string{
	2025: {"2025-05-02", "2025-08-15", "2025-11-21"},
	2026: {"2026-03-23", "2026-07-10", "2026-12-07"},
}

// ArgentinaFederal are the national holidays of a year under Ley 27.399, https://www.argentina.gob.ar/normativa/nacional/ley-27399-281835/texto.
// Article 1 fixes 1 January, the Monday and Tuesday of Carnival, 24 March, Good Friday, 2 April, 1 May, 25 May, 20 June, 9 July, 8 December
// and 25 December, and makes 17 June, 17 August, 12 October and 20 November movable. Article 6 moves a movable day that falls on a Tuesday or
// Wednesday to the Monday before and one that falls on a Thursday or Friday to the Monday after; a Saturday, Sunday or Monday stays (a
// weekend one may be moved by decree, Decreto 614/2025, and that is not worked out here). Decreto 861/2021 keeps a movable day on its own date
// when the move would land on a fixed holiday. Holy Thursday is a day off for the public sector and optional for the rest, and so are the
// tourist days each year's decree sets, so both are marked Optional.
func ArgentinaFederal(year int) []Holiday {
	e := easter(year)
	fixed := []Holiday{
		{Name: "Año Nuevo", Date: day(year, time.January, 1)},
		{Name: "Carnaval", Date: e.AddDate(0, 0, -48)},
		{Name: "Carnaval", Date: e.AddDate(0, 0, -47)},
		{Name: "Día Nacional de la Memoria por la Verdad y la Justicia", Date: day(year, time.March, 24)},
		{Name: "Día del Veterano y de los Caídos en la Guerra de Malvinas", Date: day(year, time.April, 2)},
		{Name: "Viernes Santo", Date: e.AddDate(0, 0, -2)},
		{Name: "Día del Trabajador", Date: day(year, time.May, 1)},
		{Name: "Día de la Revolución de Mayo", Date: day(year, time.May, 25)},
		{Name: "Paso a la Inmortalidad del General Manuel Belgrano", Date: day(year, time.June, 20)},
		{Name: "Día de la Independencia", Date: day(year, time.July, 9)},
		{Name: "Inmaculada Concepción de María", Date: day(year, time.December, 8)},
		{Name: "Navidad", Date: day(year, time.December, 25)},
	}
	taken := map[time.Time]bool{}
	for _, h := range fixed {
		taken[h.Date] = true
	}
	hs := append([]Holiday(nil), fixed...)
	movable := func(name string, d time.Time) {
		to := d
		switch d.Weekday() {
		case time.Tuesday, time.Wednesday:
			to = d.AddDate(0, 0, -(int(d.Weekday()) - int(time.Monday)))
		case time.Thursday, time.Friday:
			to = d.AddDate(0, 0, 8-int(d.Weekday()))
		}
		if taken[to] {
			to = d
		}
		hs = append(hs, Holiday{Name: name, Date: to})
	}
	movable("Paso a la Inmortalidad del General Martín Miguel de Güemes", day(year, time.June, 17))
	movable("Paso a la Inmortalidad del General José de San Martín", day(year, time.August, 17))
	movable("Día del Respeto a la Diversidad Cultural", day(year, time.October, 12))
	movable("Día de la Soberanía Nacional", day(year, time.November, 20))
	if ht := e.AddDate(0, 0, -3); !taken[ht] {
		hs = append(hs, Holiday{Name: "Jueves Santo (día no laborable)", Date: ht, Optional: true})
	}
	for _, s := range argentinaTourist[year] {
		d, _ := time.ParseInLocation("2006-01-02", s, time.Local)
		hs = append(hs, Holiday{Name: "Día no laborable con fines turísticos", Date: d, Optional: true})
	}
	return sortHolidays(hs)
}

// chileSolstice is the day of the June solstice the Chilean government publishes each year as the Día Nacional de los Pueblos Indígenas
// (Ley 21.357, from 2021). It follows the astronomy and moves between the 20th and 21st, so it is a published table, taken from
// https://www.feriados.cl (2025 as announced there, 2026 and 2027 from its calendar pages). A year not listed has no entry until its
// date is published.
var chileSolstice = map[int]int{2022: 21, 2023: 21, 2024: 20, 2025: 20, 2026: 21, 2027: 21}

// ChileFederal are the national holidays of a year in the order the Biblioteca del Congreso Nacional lists them
// (https://www.bcn.cl/leychile/consulta/listado_n_sel?agr=2&sub=1151, https://www.feriados.cl/leyes.php): Ley 2.977 (New Year, Good Friday,
// Holy Saturday, 21 May Navy Glories, 15 August, 18 and 19 September, 1 November, 8 December, 25 December), the Código del Trabajo (1 May),
// Ley 20.148 (16 July), Ley 3.810 (12 October), Ley 18.432 (29 June), Ley 20.299 (31 October) and Ley 21.357 (the June solstice).
// Ley 19.668 moves 29 June and 12 October to the Monday of the same week when they fall on a Tuesday, Wednesday or Thursday, and to the Monday
// after when they fall on a Friday. Ley 20.299 moves 31 October to the Friday of the week before when it falls on a Tuesday and to the Friday
// of the same week on a Wednesday. Ley 20.983 makes 17 September a holiday when 18 and 19 September are a Saturday and Sunday, and 2 January
// when 1 January is a Sunday. Ley 20.215 makes the Monday 17 September a holiday when the 18th and 19th are Tuesday and Wednesday, and the
// Friday 20 September one when they are Wednesday and Thursday. Regional holidays are not national and are left out.
func ChileFederal(year int) []Holiday {
	e := easter(year)
	monday := func(d time.Time) time.Time {
		switch d.Weekday() {
		case time.Tuesday, time.Wednesday, time.Thursday:
			return d.AddDate(0, 0, -(int(d.Weekday()) - int(time.Monday)))
		case time.Friday:
			return d.AddDate(0, 0, 3)
		}
		return d
	}
	hs := []Holiday{
		{Name: "Año Nuevo", Date: day(year, time.January, 1)},
		{Name: "Viernes Santo", Date: e.AddDate(0, 0, -2)},
		{Name: "Sábado Santo", Date: e.AddDate(0, 0, -1)},
		{Name: "Día Nacional del Trabajo", Date: day(year, time.May, 1)},
		{Name: "Día de las Glorias Navales", Date: day(year, time.May, 21)},
		{Name: "San Pedro y San Pablo", Date: monday(day(year, time.June, 29))},
		{Name: "Día de la Virgen del Carmen", Date: day(year, time.July, 16)},
		{Name: "Asunción de la Virgen", Date: day(year, time.August, 15)},
		{Name: "Independencia Nacional", Date: day(year, time.September, 18)},
		{Name: "Día de las Glorias del Ejército", Date: day(year, time.September, 19)},
		{Name: "Encuentro de Dos Mundos", Date: monday(day(year, time.October, 12))},
		{Name: "Día de Todos los Santos", Date: day(year, time.November, 1)},
		{Name: "Inmaculada Concepción", Date: day(year, time.December, 8)},
		{Name: "Navidad", Date: day(year, time.December, 25)},
	}
	if year >= 2017 && day(year, time.January, 1).Weekday() == time.Sunday {
		hs = append(hs, Holiday{Name: "Feriado adicional de Año Nuevo", Date: day(year, time.January, 2)})
	}
	if s, ok := chileSolstice[year]; ok {
		hs = append(hs, Holiday{Name: "Día Nacional de los Pueblos Indígenas", Date: day(year, time.June, s)})
	}
	oct31 := day(year, time.October, 31)
	switch oct31.Weekday() {
	case time.Tuesday:
		oct31 = oct31.AddDate(0, 0, -4)
	case time.Wednesday:
		oct31 = oct31.AddDate(0, 0, 2)
	}
	hs = append(hs, Holiday{Name: "Día de las Iglesias Evangélicas y Protestantes", Date: oct31})
	switch day(year, time.September, 18).Weekday() {
	case time.Saturday:
		hs = append(hs, Holiday{Name: "Feriado adicional de Fiestas Patrias", Date: day(year, time.September, 17)})
	case time.Tuesday:
		hs = append(hs, Holiday{Name: "Feriado adicional de Fiestas Patrias", Date: day(year, time.September, 17)})
	case time.Wednesday:
		hs = append(hs, Holiday{Name: "Feriado adicional de Fiestas Patrias", Date: day(year, time.September, 20)})
	}
	return sortHolidays(hs)
}

// boliviaMoves are the changes the executive decrees to the standing calendar for one year: a holiday moved to another day, and days
// added. 2026 is Decreto Supremo 5521 of 13 January 2026 (Gaceta Oficial del Estado Plurinacional de Bolivia, norm 5521): 22 January moved
// to Friday 23 January, 21 June moved to Monday 22 June, and Friday 5 June and Friday 7 August added beside Corpus Christi and Independence
// Day. A year with no row follows the standing calendar; 2027 has no decree yet.
var boliviaMoves = map[int]struct {
	move map[string]string // from "MM-DD" to "MM-DD"
	add  []Holiday
}{
	2026: {
		move: map[string]string{"01-22": "01-23", "06-21": "06-22"},
		add: []Holiday{
			{Name: "Día adicional de Corpus Christi", Date: day(2026, time.June, 5)},
			{Name: "Día adicional de la Independencia de Bolivia", Date: day(2026, time.August, 7)},
		},
	},
}

// BoliviaFederal are the national holidays of a year in the standing calendar of Decreto Supremo 2750 of 1 May 2016: 1 January, 22 January
// (Día del Estado Plurinacional), the Monday and Tuesday of Carnival, Good Friday, 1 May, Corpus Christi (the Thursday sixty days after
// Easter), 21 June (Año Nuevo Andino Amazónico Chaqueño), 6 August, 2 November and 25 December, with the changes the executive decrees
// for the year (boliviaMoves). 27 September (Día de la Integración Boliviana, DS 5521) is commemorated without a day off and is not here.
func BoliviaFederal(year int) []Holiday {
	e := easter(year)
	mk := func(name string, d time.Time) Holiday { return Holiday{Name: name, Date: d} }
	hs := []Holiday{
		mk("Año Nuevo", day(year, time.January, 1)),
		mk("Día del Estado Plurinacional", day(year, time.January, 22)),
		mk("Carnaval", e.AddDate(0, 0, -48)),
		mk("Carnaval", e.AddDate(0, 0, -47)),
		mk("Viernes Santo", e.AddDate(0, 0, -2)),
		mk("Día del Trabajo", day(year, time.May, 1)),
		mk("Corpus Christi", e.AddDate(0, 0, 60)),
		mk("Año Nuevo Andino Amazónico Chaqueño", day(year, time.June, 21)),
		mk("Día de la Independencia de Bolivia", day(year, time.August, 6)),
		mk("Día de Todos los Difuntos", day(year, time.November, 2)),
		mk("Navidad", day(year, time.December, 25)),
	}
	if m, ok := boliviaMoves[year]; ok {
		for i, h := range hs {
			if to, moved := m.move[h.Date.Format("01-02")]; moved {
				t, _ := time.ParseInLocation("2006-01-02", h.Date.Format("2006")+"-"+to, time.Local)
				hs[i].Date = t
			}
		}
		hs = append(hs, m.add...)
	}
	return sortHolidays(hs)
}
