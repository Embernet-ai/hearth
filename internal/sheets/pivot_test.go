package sheets

import "testing"

func salesSheet() *Grid {
	return grid(map[string]string{
		"A1": "Region", "B1": "Product", "C1": "Sales", "D1": "Units",
		"A2": "East", "B2": "Pump", "C2": "100", "D2": "2",
		"A3": "East", "B3": "Valve", "C3": "50", "D3": "5",
		"A4": "West", "B4": "Pump", "C4": "70", "D4": "1",
		"A5": "West", "B5": "Pump", "C5": "30", "D5": "3",
		"A6": "West", "B6": "Valve", "C6": "20", "D6": "4",
		"A7": "North", "B7": "Pump", "C7": "10", "D7": "1",
	})
}

func pivotText(t *testing.T, g *Grid, p Pivot) [][]string {
	t.Helper()
	if err := g.Apply(Op{T: "pivot", Pivot: &p}); err != nil {
		t.Fatal(err)
	}
	g.Cells["F1"] = &Cell{V: `=PIVOTTABLE("` + p.ID + `")`}
	e := NewEval(g)
	e.Cell("F1")
	var out [][]string
	for r := 0; r < 20; r++ {
		var row []string
		empty := true
		for c := 5; c < 14; c++ {
			s := e.Cell(Addr(r, c)).Text()
			row = append(row, s)
			if s != "" {
				empty = false
			}
		}
		if empty {
			break
		}
		for len(row) > 0 && row[len(row)-1] == "" {
			row = row[:len(row)-1]
		}
		out = append(out, row)
	}
	return out
}

func eqTable(t *testing.T, got, want [][]string) {
	t.Helper()
	if len(got) != len(want) {
		t.Fatalf("rows %d want %d: %v", len(got), len(want), got)
	}
	for i := range want {
		if len(got[i]) != len(want[i]) {
			t.Fatalf("row %d: %v want %v", i, got[i], want[i])
		}
		for j := range want[i] {
			if got[i][j] != want[i][j] {
				t.Fatalf("row %d: %v want %v", i, got[i], want[i])
			}
		}
	}
}

func TestPivotRowsAndValues(t *testing.T) {
	g := salesSheet()
	got := pivotText(t, g, Pivot{ID: "p1", Src: "A1:D7", Rows: []PField{{Col: 0}}, Vals: []PVal{{Col: 2, Fn: "SUM"}}})
	eqTable(t, got, [][]string{{"Region", "SUM of Sales"}, {"East", "150"}, {"North", "10"}, {"West", "120"}, {"Grand Total", "280"}})
}

func TestPivotColumnsAndTotals(t *testing.T) {
	g := salesSheet()
	got := pivotText(t, g, Pivot{ID: "p1", Src: "A1:D7", Rows: []PField{{Col: 0}}, Cols: []PField{{Col: 1}}, Vals: []PVal{{Col: 2, Fn: "SUM"}}})
	eqTable(t, got, [][]string{
		{"", "Product"},
		{"Region", "Pump", "Valve", "Grand Total"},
		{"East", "100", "50", "150"},
		{"North", "10", "", "10"},
		{"West", "100", "20", "120"},
		{"Grand Total", "210", "70", "280"},
	})
}

func TestPivotSeveralValuesFiltersAndOrder(t *testing.T) {
	g := salesSheet()
	got := pivotText(t, g, Pivot{ID: "p1", Src: "A1:D7", Rows: []PField{{Col: 1, Desc: true}}, Vals: []PVal{{Col: 2, Fn: "SUM"}, {Col: 3, Fn: "AVERAGE"}}, Filters: []PFilter{{Col: 0, Hide: []string{"North"}}}})
	eqTable(t, got, [][]string{{"Product", "SUM of Sales", "AVERAGE of Units"}, {"Valve", "70", "4.5"}, {"Pump", "200", "2"}, {"Grand Total", "270", "3"}})
}

func TestPivotNestedRowsAndShare(t *testing.T) {
	g := salesSheet()
	got := pivotText(t, g, Pivot{ID: "p1", Src: "A1:D7", Rows: []PField{{Col: 0}, {Col: 1}}, Vals: []PVal{{Col: 2, Fn: "SUM"}}})
	eqTable(t, got, [][]string{
		{"Region", "Product", "SUM of Sales"},
		{"East", "Pump", "100"}, {"", "Valve", "50"}, {"East Total", "", "150"},
		{"North", "Pump", "10"}, {"North Total", "", "10"},
		{"West", "Pump", "100"}, {"", "Valve", "20"}, {"West Total", "", "120"},
		{"Grand Total", "", "280"},
	})
	g2 := salesSheet()
	got = pivotText(t, g2, Pivot{ID: "p2", Src: "A1:D7", Rows: []PField{{Col: 0}}, Vals: []PVal{{Col: 2, Fn: "SUM", Show: "all"}}})
	if got[1][1] != "53.57%" || got[4][1] != "100%" {
		t.Fatalf("share of the total: %v", got)
	}
}

func TestGetPivotData(t *testing.T) {
	g := salesSheet()
	pivotText(t, g, Pivot{ID: "p1", Src: "A1:D7", Rows: []PField{{Col: 0}}, Cols: []PField{{Col: 1}}, Vals: []PVal{{Col: 2, Fn: "SUM"}, {Col: 3, Fn: "COUNT"}}})
	for f, want := range map[string]string{
		`=GETPIVOTDATA("SUM of Sales",F1,"Region","West")`:                  "120",
		`=GETPIVOTDATA("SUM of Sales",F2,"Region","West","Product","Pump")`: "100",
		`=GETPIVOTDATA("Sales",F1)`:                                         "280",
		`=GETPIVOTDATA("COUNT of Units",F1,"Product","Valve")`:              "2",
		`=GETPIVOTDATA("SUM of Sales",A1)`:                                  "#REF!",
		`=GETPIVOTDATA("SUM of Sales",F1,"Region","South")`:                 "#REF!",
	} {
		g.Cells["K20"] = &Cell{V: f}
		if got := NewEval(g).Cell("K20").Text(); got != want {
			t.Errorf("%s = %q want %q", f, got, want)
		}
	}
}

func TestPivotMovesWithItsData(t *testing.T) {
	g := salesSheet()
	g.Apply(Op{T: "pivot", Pivot: &Pivot{ID: "p1", Src: "A1:D7", Rows: []PField{{Col: 0}}, Vals: []PVal{{Col: 2}}}})
	g.Apply(Op{T: "ins", Axis: "r", At: 3, N: 2})
	if g.Pivots[0].Src != "A1:D9" {
		t.Fatalf("%q", g.Pivots[0].Src)
	}
	if got := TransformOp(Op{T: "pivot", Pivot: &Pivot{ID: "p2", Src: "A1:D9"}}, Op{T: "ins", Axis: "r", At: 0, N: 1}).Pivot.Src; got != "A2:D10" {
		t.Fatalf("%q", got)
	}
	g.Apply(Op{T: "pivot", ID: "p1"})
	if len(g.Pivots) != 0 {
		t.Fatal("remove")
	}
	if g.Apply(Op{T: "pivot", Pivot: &Pivot{ID: "p", Src: "A1:B2", Vals: []PVal{{Col: 0, Fn: "NOPE"}}}}) == nil {
		t.Fatal("a made up summary was taken")
	}
}
