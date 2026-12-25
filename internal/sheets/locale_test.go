package sheets

import "testing"

func TestLocaleDatesAndMoney(t *testing.T) {
	day := 46085.0 // 2026-03-04, a Wednesday
	for _, c := range []struct {
		code, loc string
		x         float64
		want      string
	}{
		{"m/d/yyyy", "", day, "3/4/2026"},
		{"m/d/yyyy", "en-US", day, "3/4/2026"},
		{"m/d/yyyy", "en-GB", day, "04/03/2026"},
		{"m/d/yyyy", "de-DE", day, "04.03.2026"},
		{"m/d/yyyy", "ja-JP", day, "2026/03/04"},
		{"m/d/yyyy", "sv-SE", day, "2026-03-04"},
		{"mmmm d, yyyy", "de-DE", day, "März 4, 2026"},
		{"dddd", "fr-FR", day, "mercredi"},
		{"ddd mmm", "es-ES", day, "mié mar"},
		{"mmmm", "ru-RU", day, "март"},
		{"$#,##0.00", "", 1234.5, "$1,234.50"},
		{"$#,##0.00", "en-GB", 1234.5, "£1,234.50"},
		{"$#,##0.00", "de-DE", 1234.5, "1.234,50\u00a0€"},
		{"$#,##0", "ja-JP", 1234.5, "¥1,235"},
		{"$#,##0.00", "ru-RU", 1234.5, "р.1\u00a0234,50"},
		{"h:mm:ss AM/PM", "ko-KR", 0.75, "오후 6:00:00"},
		{"h:mm:ss AM/PM", "fi-FI", 0.125, "klo 3.00.00"},
		{"$#,##0.00", "pt-BR", 1234.5, "R$\u00a01.234,50"},
		{"#,##0.00", "de-DE", 1234.5, "1.234,50"},
		{"#,##0.00", "fr-FR", 1234.5, "1\u202f234,50"},
		{"h:mm:ss AM/PM", "de-DE", 0.75, "18:00:00"},
		{"m/d/yyyy h:mm:ss", "de-DE", day + 0.5, "04.03.2026 12:00:00"},
	} {
		got, _ := FormatNumberIn(c.code, c.x, c.loc)
		if got != c.want {
			t.Errorf("%s in %q: %q, want %q", c.code, c.loc, got, c.want)
		}
	}
}

func TestLocaleParsesDatesAndTEXT(t *testing.T) {
	g := grid(map[string]string{"A1": "4.3.2026", "B1": "=DATEVALUE(A1)", "C1": `=TEXT(B1,"dddd d. mmmm yyyy")`, "D1": `=DATEVALUE("4 März 2026")`})
	g.Apply(Op{T: "settings", Settings: &Settings{Locale: "de-DE"}})
	e := NewEval(g)
	if v := e.Cell("B1"); v.K != 'n' || v.N != 46085 {
		t.Errorf("DATEVALUE de-DE: %+v", v)
	}
	if v := e.Cell("C1"); v.Text() != "Mittwoch 4. März 2026" {
		t.Errorf("TEXT de-DE: %q", v.Text())
	}
	if v := e.Cell("D1"); v.K != 'n' || v.N != 46085 {
		t.Errorf("DATEVALUE with a German month: %+v", v)
	}
	g.Apply(Op{T: "settings", Settings: &Settings{Locale: "en-GB"}})
	g.Apply(Op{T: "set", Cells: []SetCell{{C: "A1", V: str("04/03/2026")}}})
	if v := NewEval(g).Cell("B1"); v.K != 'n' || v.N != 46085 {
		t.Errorf("DATEVALUE en-GB: %+v", v)
	}
	g.Apply(Op{T: "settings", Settings: nil})
	g.Apply(Op{T: "set", Cells: []SetCell{{C: "A1", V: str("3/4/2026")}}})
	if v := NewEval(g).Cell("B1"); v.K != 'n' || v.N != 46085 {
		t.Errorf("DATEVALUE en-US: %+v", v)
	}
}
