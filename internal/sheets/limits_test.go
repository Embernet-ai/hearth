package sheets

import (
	"strconv"
	"testing"
	"time"
)

// A sheet holds 100,000 rows by 18,278 columns (A to ZZZ), the column count Google Sheets allows (support.google.com/docs/answer/37603, "Files you can store in Google Drive", sheets section).
func TestSheetHoldsAHundredThousandRows(t *testing.T) {
	if MaxRows != 100000 || MaxCols != 18278 {
		t.Fatalf("limits are %d by %d", MaxRows, MaxCols)
	}
	g := New()
	for _, c := range []struct {
		a  string
		ok bool
	}{{"ZZZ100000", true}, {"A100001", false}, {"AAAA1", false}, {"ZZZ1", true}, {"AAB1", true}} {
		v := "1"
		err := g.Apply(Op{T: "set", Cells: []SetCell{{C: c.a, V: &v}}})
		if (err == nil) != c.ok {
			t.Errorf("set %s: ok=%v want %v (%v)", c.a, err == nil, c.ok, err)
		}
	}
}

func TestHundredThousandRowRecalc(t *testing.T) {
	g := New()
	g.Rows = MaxRows
	for r := 1; r <= MaxRows; r++ {
		s := strconv.Itoa(r)
		g.Cells["A"+s] = &Cell{V: s}
		g.Cells["B"+s] = &Cell{V: "=A" + s + "*2"}
	}
	g.Cells["D1"] = &Cell{V: "=SUM(B1:B100000)"}
	g.Cells["D2"] = &Cell{V: "=VLOOKUP(99999,A1:B100000,2,FALSE)"}
	t0 := time.Now()
	e := NewEval(g)
	for k := range g.Cells {
		e.Cell(k)
	}
	d := time.Since(t0)
	t.Logf("recalc of %d cells: %s", len(g.Cells), d)
	if got := e.Cell("D1").Text(); got != "10000100000" {
		t.Errorf("D1 = %s", got)
	}
	if got := e.Cell("D2").Text(); got != "199998" {
		t.Errorf("D2 = %s", got)
	}
	if d > 10*time.Second {
		t.Errorf("recalc of 100,000 rows took %s", d)
	}
}

// A formula reaches column ZZZ, and a sort and a save and load keep it.
func TestColumnZZZFormulaSortAndRoundTrip(t *testing.T) {
	g := New()
	for i, v := range []string{"3", "1", "2"} {
		r := strconv.Itoa(i + 1)
		v := v
		if err := g.Apply(Op{T: "set", Cells: []SetCell{{C: "ZZZ" + r, V: &v}, {C: "A" + r, V: &v}}}); err != nil {
			t.Fatal(err)
		}
	}
	f := "=SUM(A1:ZZZ3)"
	if err := g.Apply(Op{T: "set", Cells: []SetCell{{C: "ZZZ5", V: &f}}}); err != nil {
		t.Fatal(err)
	}
	if got := NewEval(g).Cell("ZZZ5").Text(); got != "12" {
		t.Fatalf("ZZZ5 = %s", got)
	}
	if err := g.Apply(Op{T: "sort", Merge: &Merge{R1: 0, C1: 0, R2: 2, C2: MaxCols - 1}, Keys: []SortKey{{Col: MaxCols - 1}}}); err != nil {
		t.Fatal(err)
	}
	h, err := Parse(g.String())
	if err != nil {
		t.Fatal(err)
	}
	for i, want := range []string{"1", "2", "3"} {
		if got := NewEval(h).Cell("ZZZ" + strconv.Itoa(i+1)).Text(); got != want {
			t.Errorf("ZZZ%d after sort and reload = %s, want %s", i+1, got, want)
		}
	}
	if got := NewEval(h).Cell("ZZZ5").Text(); got != "12" {
		t.Errorf("ZZZ5 after reload = %s", got)
	}
	if ColName(MaxCols-1) != "ZZZ" || g.Cols != MaxCols {
		t.Fatalf("cols %d last %s", g.Cols, ColName(MaxCols-1))
	}
}
