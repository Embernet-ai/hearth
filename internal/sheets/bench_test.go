package sheets

import (
	"strconv"
	"testing"
	"time"
)

// perfSheet is the fixed sample for the parity table: 10,000 rows, a number, a running total, a lookup and a text join.
func perfSheet() *Grid {
	g := New()
	g.Rows = 10000
	for r := 1; r <= 10000; r++ {
		s := strconv.Itoa(r)
		g.Cells["A"+s] = &Cell{V: s}
		g.Cells["B"+s] = &Cell{V: "=A" + s + "*2"}
		if r == 1 {
			g.Cells["C1"] = &Cell{V: "=B1"}
		} else {
			g.Cells["C"+s] = &Cell{V: "=C" + strconv.Itoa(r-1) + "+B" + s}
		}
		g.Cells["D"+s] = &Cell{V: "=IF(MOD(A" + s + ",2)=0,\"even\",\"odd\")"}
	}
	g.Cells["F1"] = &Cell{V: "=SUM(B1:B10000)"}
	g.Cells["F2"] = &Cell{V: "=SUMIF(D1:D10000,\"even\",B1:B10000)"}
	g.Cells["F3"] = &Cell{V: "=VLOOKUP(9999,A1:C10000,3,FALSE)"}
	g.Cells["F4"] = &Cell{V: "=XLOOKUP(5000,A1:A10000,C1:C10000)"}
	return g
}

func TestPerfSheet(t *testing.T) {
	g := perfSheet()
	t0 := time.Now()
	e := NewEval(g)
	for k := range g.Cells {
		e.Cell(k)
	}
	d := time.Since(t0)
	t.Logf("recalc of %d cells: %s", len(g.Cells), d)
	if got := e.Cell("F1").Text(); got != "100010000" {
		t.Errorf("F1 = %s", got)
	}
	if got := e.Cell("F3").Text(); got != "99990000" {
		t.Errorf("F3 = %s", got)
	}
	if d > 3*time.Second {
		t.Errorf("recalc of 10,000 rows took %s", d)
	}
}

func BenchmarkRecalc10k(b *testing.B) {
	g := perfSheet()
	for i := 0; i < b.N; i++ {
		e := NewEval(g)
		for k := range g.Cells {
			e.Cell(k)
		}
	}
}

func BenchmarkFormulaValues30k(b *testing.B) {
	g := perfSheet()
	for k := range g.Cells {
		if k[0] == 'F' {
			delete(g.Cells, k)
		}
	}
	b.ReportAllocs()
	for i := 0; i < b.N; i++ {
		FormulaValues(g)
	}
}
