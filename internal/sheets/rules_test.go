package sheets

import (
	"strings"
	"testing"
)

func TestConditionalFormatting(t *testing.T) {
	g := grid(map[string]string{"A1": "5", "A2": "50", "A3": "500", "B1": "late", "B2": "ok", "C1": "1", "C2": "2", "C3": "3"})
	must := func(op Op) {
		if err := g.Apply(op); err != nil {
			t.Fatal(err)
		}
	}
	must(Op{T: "cf", Cond: &CondRule{ID: "r1", Range: "A1:A3", Kind: "gt", V1: "10", Look: &Format{Bg: "#ffc9c9", B: true}}})
	must(Op{T: "cf", Cond: &CondRule{ID: "r2", Range: "B1:B2", Kind: "contains", V1: "LAT", Look: &Format{Fg: "#c92a2a"}}})
	must(Op{T: "cf", Cond: &CondRule{ID: "r3", Range: "A1:A3", Kind: "formula", V1: "=$A1=500", Look: &Format{Bg: "#000000"}}})
	must(Op{T: "cf", Cond: &CondRule{ID: "r4", Range: "C1:C3", Kind: "scale", Scale: []Stop{{K: "min", C: "#ffffff"}, {K: "max", C: "#ff0000"}}}})
	e := NewEval(g)
	if l := e.Look("A1"); l != nil {
		t.Errorf("A1 should not match: %+v", l)
	}
	if l := e.Look("A2"); l == nil || l.Bg != "#ffc9c9" || !l.B {
		t.Errorf("A2: %+v", l)
	}
	if l := e.Look("A3"); l == nil || l.Bg != "#ffc9c9" { // the first rule's color wins, the formula rule matches too
		t.Errorf("A3: %+v", l)
	}
	if l := e.Look("B1"); l == nil || l.Fg != "#c92a2a" {
		t.Errorf("B1: %+v", l)
	}
	if l := e.Look("C1"); l == nil || l.Bg != "#ffffff" {
		t.Errorf("C1 scale low: %+v", l)
	}
	if l := e.Look("C2"); l == nil || l.Bg != "#ff8080" {
		t.Errorf("C2 scale mid: %+v", l)
	}
	if l := e.Look("C3"); l == nil || l.Bg != "#ff0000" {
		t.Errorf("C3 scale high: %+v", l)
	}
	// rows moving carry the rules, and deleting them all drops the rule
	must(Op{T: "ins", Axis: "r", At: 0, N: 2})
	if g.Cond[0].Range != "A3:A5" {
		t.Errorf("range after insert %q", g.Cond[0].Range)
	}
	must(Op{T: "del", Axis: "r", At: 4, N: 1})
	if g.Cond[0].Range != "A3:A4" {
		t.Errorf("range after delete %q", g.Cond[0].Range)
	}
	must(Op{T: "del", Axis: "r", At: 2, N: 3})
	for _, c := range g.Cond {
		if c.ID == "r1" {
			t.Errorf("rule kept after its rows went: %+v", c)
		}
	}
	must(Op{T: "cf", ID: "r2"})
	if len(g.Cond) != 0 {
		t.Errorf("rules left: %d", len(g.Cond))
	}
}

func TestValidation(t *testing.T) {
	g := grid(map[string]string{"A1": "x", "D1": "red", "D2": "green"})
	set := func(v Valid) {
		if err := g.Apply(Op{T: "dv", Rule: &v}); err != nil {
			t.Fatal(err)
		}
	}
	set(Valid{ID: "v1", Range: "B1:B5", Kind: "list", Items: []string{"Open", "Closed"}, Strict: true})
	set(Valid{ID: "v2", Range: "C1:C5", Kind: "number", Op: "between", V1: "1", V2: "10"})
	set(Valid{ID: "v3", Range: "E1", Kind: "listrange", V1: "D1:D2"})
	set(Valid{ID: "v4", Range: "F1", Kind: "email"})
	set(Valid{ID: "v5", Range: "G1", Kind: "checkbox"})
	set(Valid{ID: "v6", Range: "H1:H3", Kind: "custom", V1: "=LEN(H1)<4"})
	set(Valid{ID: "v7", Range: "I1", Kind: "date", Op: "gt", V1: "2023-01-01"})
	e := NewEval(g)
	for _, c := range []struct {
		a, v string
		ok   bool
	}{
		{"B2", "open", true}, {"B2", "Other", false}, {"C1", "5", true}, {"C1", "11", false}, {"C1", "abc", false},
		{"E1", "Green", true}, {"E1", "blue", false}, {"F1", "a@b.co", true}, {"F1", "nope", false},
		{"G1", "TRUE", true}, {"G1", "yes", false}, {"H2", "abc", true}, {"H2", "abcd", false},
		{"I1", "2024-05-01", true}, {"I1", "2022-05-01", false}, {"A1", "anything", true}, {"B1", "", true},
	} {
		if ok, _ := e.Check(c.a, c.v); ok != c.ok {
			t.Errorf("%s <- %q: %v, want %v", c.a, c.v, ok, c.ok)
		}
	}
	if items := e.Items(*g.RuleAt("E1")); len(items) != 2 || items[0] != "red" {
		t.Errorf("items %v", items)
	}
}

func TestSortBlock(t *testing.T) {
	g := grid(map[string]string{"A1": "Name", "B1": "Qty", "A2": "pear", "B2": "3", "A3": "apple", "B3": "10", "A4": "fig", "A5": "kiwi", "B5": "7", "C2": "=B2*2", "C3": "=B3*2", "C5": "=B5*2"})
	if err := g.Apply(Op{T: "sort", Header: true, Merge: &Merge{R1: 0, C1: 0, R2: 4, C2: 2}, Keys: []SortKey{{Col: 1, Desc: true}}}); err != nil {
		t.Fatal(err)
	}
	var names []string
	for r := 0; r <= 4; r++ {
		c := g.Cells[Addr(r, 0)]
		names = append(names, c.V)
	}
	if got := strings.Join(names, ","); got != "Name,apple,kiwi,pear,fig" { // the empty Qty goes last even high to low
		t.Fatalf("order %s", got)
	}
	if g.Cells["C2"].V != "=B2*2" || g.Cells["C3"].V != "=B3*2" || g.Cells["C4"].V != "=B4*2" {
		t.Fatalf("formulas follow their rows: %q %q %q", g.Cells["C2"].V, g.Cells["C3"].V, g.Cells["C4"].V)
	}
	if err := g.Apply(Op{T: "sort", Merge: &Merge{R1: 0, C1: 0, R2: 4, C2: 2}, Keys: []SortKey{{Col: 9}}}); err == nil {
		t.Fatal("a key outside the block was accepted")
	}
}

func TestSparklineAndImage(t *testing.T) {
	g := grid(map[string]string{"A1": "1", "A2": "3", "A3": "2", "B1": `=SPARKLINE(A1:A3,{"charttype","column";"color","red";"ymax",5})`, "B2": "=SPARKLINE(A1:A3)",
		"C1": `=IMAGE("https://example.com/a.png",4,20,30)`, "C2": `=IMAGE("javascript:alert(1)")`, "C3": "=LEN(B2)"})
	e := NewEval(g)
	d, ok := DrawnOf(e.Cell("B1").S)
	if !ok || d.T != "column" || len(d.V) != 3 || d.C != "red" || d.Hi == nil || *d.Hi != 5 {
		t.Fatalf("B1 %+v %v", d, ok)
	}
	if d, ok := DrawnOf(e.Cell("B2").S); !ok || d.T != "line" || d.V[1] != 3 {
		t.Fatalf("B2 %+v", d)
	}
	if d, ok := DrawnOf(e.Cell("C1").S); !ok || d.T != "image" || d.U != "https://example.com/a.png" || d.M != 4 || d.H != 20 || d.X != 30 {
		t.Fatalf("C1 %+v", d)
	}
	if v := e.Cell("C2"); v.K != 'e' {
		t.Fatalf("a script address was accepted: %+v", v)
	}
	if got := e.Cell("B2").Text(); got != "" {
		t.Fatalf("a sparkline reads as %q", got)
	}
	if got := e.Cell("C1").Text(); got != "https://example.com/a.png" {
		t.Fatalf("an image reads as %q", got)
	}
}
