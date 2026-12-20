package sheets

import "testing"

func TestRangeValues(t *testing.T) {
	g := &Grid{Rows: 10, Cols: 5, Cells: map[string]*Cell{"A1": {V: "2"}, "B1": {V: "3"}, "C1": {V: "=A1+B1"}}}
	rows, err := g.RangeValues("", "a1:c1")
	if err != nil || len(rows) != 1 || rows[0][2] != "5" {
		t.Fatalf("rows=%v err=%v", rows, err)
	}
	if _, err := g.RangeValues("", "A1:ZZ9999"); err == nil {
		t.Fatal("a huge range must be refused")
	}
	if _, err := g.RangeValues("Nope", "A1"); err == nil {
		t.Fatal("an unknown tab must be refused")
	}
}
