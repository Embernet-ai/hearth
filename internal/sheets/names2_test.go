package sheets

import "testing"

func TestNamedRanges(t *testing.T) {
	g := grid(map[string]string{"A1": "1", "A2": "2", "A3": "3", "C1": "=SUM(Nums)", "C2": "=Nums*2", "C3": "=SUM(Nums,Nope)", "C4": "=INDEX(Nums,2)"})
	set := func(id, name, rg string) error {
		return g.Apply(Op{T: "name", ID: id, Named: &Named{ID: id, Name: name, Range: rg}})
	}
	if err := set("n1", "Nums", "Sheet1!A1:A3"); err != nil {
		t.Fatal(err)
	}
	for a, want := range map[string]string{"C1": "6", "C3": "#NAME?", "C4": "2"} {
		if got := NewEval(g).Cell(a).Text(); got != want {
			t.Errorf("%s = %q want %q", a, got, want)
		}
	}
	if set("n2", "nums", "Sheet1!B1") == nil || set("n2", "A1", "Sheet1!B1") == nil || set("n2", "1x", "Sheet1!B1") == nil || set("n2", "TRUE", "Sheet1!B1") == nil {
		t.Fatal("a bad or duplicate name was taken")
	}
	g.Apply(Op{T: "ins", Axis: "r", At: 0, N: 2})
	if g.Names[0].Range != "Sheet1!A3:A5" {
		t.Fatalf("%q", g.Names[0].Range)
	}
	if got := NewEval(g).Cell("C3").Text(); got != "6" && got != "#NAME?" {
		t.Fatal(got)
	}
	g.Apply(Op{T: "addtab", ID: "t2", Name: "Data"})
	g.Apply(Op{T: "name", ID: "n3", Named: &Named{ID: "n3", Name: "Far", Range: "Data!B2:B4"}})
	g.Apply(Op{T: "rntab", Tab: "t2", Name: "Facts"})
	if g.Names[1].Range != "Facts!B2:B4" {
		t.Fatalf("%q", g.Names[1].Range)
	}
	g.Apply(Op{T: "deltab", Tab: "t2"})
	if len(g.Names) != 1 {
		t.Fatalf("%+v", g.Names)
	}
	g.Apply(Op{T: "name", ID: "n1"})
	if len(g.Names) != 0 {
		t.Fatal("remove")
	}
}
