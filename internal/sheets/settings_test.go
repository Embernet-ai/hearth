package sheets

import "testing"

func TestSettingsOp(t *testing.T) {
	g := New()
	if err := g.Apply(Op{T: "settings", Settings: &Settings{Locale: "de-DE", Zone: "Asia/Tokyo", Calc: "manual", Theme: &Theme{Font: "Georgia", Colors: []string{"#112233"}}}}); err != nil {
		t.Fatal(err)
	}
	if g.Settings.Calc != "manual" || g.Settings.Zone != "Asia/Tokyo" {
		t.Fatalf("%+v", g.Settings)
	}
	for _, bad := range []Settings{{Locale: "xx"}, {Zone: "Mars/Base"}, {Calc: "sometimes"}, {Theme: &Theme{Colors: []string{"red"}}}, {Theme: &Theme{Font: "a;b"}}} {
		b := bad
		if g.Apply(Op{T: "settings", Settings: &b}) == nil {
			t.Errorf("accepted %+v", bad)
		}
	}
	if err := g.Apply(Op{T: "settings"}); err != nil || g.Settings != nil {
		t.Errorf("reset: %v %+v", err, g.Settings)
	}
	if err := g.Apply(Op{T: "dir", Dir: "rtl"}); err != nil || g.Dir != "rtl" {
		t.Errorf("dir %v", err)
	}
	if g.Apply(Op{T: "dir", Dir: "up"}) == nil {
		t.Error("bad dir")
	}
	if got := LocalizeNumber("1,234.50", "de-DE"); got != "1.234,50" {
		t.Errorf("de %q", got)
	}
	if got := LocalizeNumber("1,234.50", "en-GB"); got != "1,234.50" {
		t.Errorf("en %q", got)
	}
}

func TestTimeZoneNow(t *testing.T) {
	g := grid(map[string]string{"A1": "=NOW()"})
	utc := NewEval(g).Cell("A1").N
	g.Settings = &Settings{Zone: "Pacific/Kiritimati"} // UTC+14
	far := NewEval(g).Cell("A1").N
	if d := far - utc; d < 13.9/24 || d > 14.1/24 {
		t.Errorf("NOW moved by %v days, want 14 hours", d)
	}
}

func TestNamedFunctions(t *testing.T) {
	g := grid(map[string]string{"A1": "10", "A2": "20", "A3": "30", "B1": "=MARKUP(A1, 0.5)", "B2": "=TOTALX(A1:A3)", "B3": "=FACTO(5)", "B4": "=NOPE(1)", "B5": "=MARKUP(1,2,3)"})
	for _, f := range []NamedFunc{
		{ID: "f1", Name: "MARKUP", Args: []string{"price", "pct"}, Body: "price*(1+pct)"},
		{ID: "f2", Name: "TOTALX", Args: []string{"r"}, Body: "SUM(r)*2"},
		{ID: "f3", Name: "FACTO", Args: []string{"n"}, Body: "IF(n<=1,1,n*FACTO(n-1))"},
	} {
		f := f
		if err := g.Apply(Op{T: "func", ID: f.ID, Func: &f}); err != nil {
			t.Fatal(err)
		}
	}
	e := NewEval(g)
	for a, want := range map[string]float64{"B1": 15, "B2": 120, "B3": 120} {
		if v := e.Cell(a); v.K != 'n' || v.N != want {
			t.Errorf("%s = %+v, want %v", a, v, want)
		}
	}
	if v := e.Cell("B4"); v.K != 'e' || v.S != ErrName {
		t.Errorf("unknown function: %+v", v)
	}
	if v := e.Cell("B5"); v.K != 'e' {
		t.Errorf("too many arguments: %+v", v)
	}
	if g.Apply(Op{T: "func", ID: "x", Func: &NamedFunc{ID: "x", Name: "SUM", Body: "1"}}) == nil {
		t.Error("a built in's name was taken")
	}
	g.Apply(Op{T: "func", ID: "f1"})
	if len(g.Funcs) != 2 {
		t.Errorf("remove: %d", len(g.Funcs))
	}
}
