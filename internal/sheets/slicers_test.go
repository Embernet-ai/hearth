package sheets

import "testing"

func TestSlicerDrivesPivot(t *testing.T) {
	g := salesSheet()
	p := Pivot{ID: "p1", Src: "A1:D7", Rows: []PField{{Col: 0}}, Vals: []PVal{{Col: 2, Fn: "SUM"}}}
	whole := pivotText(t, g, p)
	if len(whole) < 4 {
		t.Fatalf("whole pivot %v", whole)
	}
	// hide West and the pivot loses it
	if err := g.Apply(Op{T: "slicer", ID: "s1", Slicer: &Slicer{ID: "s1", Title: "Region", Range: "A1:D7", Crit: Crit{Col: 0, Hide: []string{"West"}}}}); err != nil {
		t.Fatal(err)
	}
	got := pivotText(t, g, p)
	for _, row := range got {
		if row[0] == "West" {
			t.Errorf("West survived the slicer: %v", got)
		}
	}
	if len(got) != len(whole)-1 {
		t.Errorf("rows %d, want %d: %v", len(got), len(whole)-1, got)
	}
	// a slicer pointed at another pivot leaves this one alone
	g.Slicers[0].Apply = []string{"other"}
	if again := pivotText(t, g, p); len(again) != len(whole) {
		t.Errorf("a slicer for another object changed this pivot: %v", again)
	}
	// a condition slicer: sales above 60 keeps East/Pump 100 and West/Pump 70
	g.Slicers[0].Apply = nil
	g.Slicers[0].Crit = Crit{Col: 2, Kind: "gt", V1: "60"}
	e := NewEval(g)
	hid := e.SlicerHidden("p1", rect{0, 0, 6, 3})
	if len(hid) != 4 || hid[1] || hid[3] || !hid[2] || !hid[4] {
		t.Errorf("hidden rows %v", hid)
	}
	if g.Apply(Op{T: "slicer", ID: "x", Slicer: &Slicer{ID: "x", Range: "A1:D7", Crit: Crit{Col: 9}}}) == nil {
		t.Error("a column outside the data was taken")
	}
	// a column insert before the data moves the slicer with it; deleting its column removes it
	g.Slicers[0].Crit = Crit{Col: 1, Hide: []string{"Valve"}}
	if err := g.Apply(Op{T: "ins", Axis: "c", At: 0, N: 1}); err != nil {
		t.Fatal(err)
	}
	if s := g.Slicers[0]; s.Range != "B1:E7" || s.Crit.Col != 2 {
		t.Errorf("after insert %+v", s)
	}
	g.Apply(Op{T: "del", Axis: "c", At: 2, N: 1})
	if len(g.Slicers) != 0 {
		t.Errorf("slicer outlived its column: %+v", g.Slicers)
	}
}
