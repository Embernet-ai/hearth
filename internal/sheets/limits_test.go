package sheets

import (
	"strconv"
	"testing"
	"time"
)

// A sheet holds 100,000 rows by 702 columns (A to ZZ), the shape Google's default limit allows for a normal sheet (support.google.com/docs/answer/37603, "Files you can store in Google Drive", sheets section).
func TestSheetHoldsAHundredThousandRows(t *testing.T) {
	if MaxRows != 100000 || MaxCols != 702 {
		t.Fatalf("limits are %d by %d", MaxRows, MaxCols)
	}
	g := New()
	for _, c := range []struct {
		a  string
		ok bool
	}{{"ZZ100000", true}, {"A100001", false}, {"AAA1", false}, {"ZZ1", true}} {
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
