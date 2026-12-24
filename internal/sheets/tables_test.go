package sheets

import "testing"

func TestTables(t *testing.T) {
	g := grid(map[string]string{"A1": "Item", "B1": "Qty", "A2": "pear", "B2": "3"})
	must := func(op Op) {
		t.Helper()
		if err := g.Apply(op); err != nil {
			t.Fatalf("%+v: %v", op, err)
		}
	}
	bad := func(op Op) {
		t.Helper()
		if err := g.Apply(op); err == nil {
			t.Fatalf("%+v should be refused", op)
		}
	}
	must(Op{T: "table", ID: "t1", Table: &Table{ID: "t1", Name: "Stock", Range: "A1:B2"}})
	if len(g.Tables) != 1 || g.Tables[0].Name != "Stock" {
		t.Fatalf("table not set: %+v", g.Tables)
	}
	bad(Op{T: "table", ID: "t2", Table: &Table{ID: "t2", Name: "stock", Range: "D1:E2"}}) // name already taken, any case
	bad(Op{T: "table", ID: "t3", Table: &Table{ID: "t3", Name: "Over", Range: "B2:C3"}})  // overlaps t1
	bad(Op{T: "table", ID: "t4", Table: &Table{ID: "t4", Name: "", Range: "D1:E2"}})
	bad(Op{T: "table", ID: "t5", Table: &Table{ID: "t5", Name: "Two", Range: "D1:E2,G1:H2"}})
	bad(Op{T: "table", ID: "t6", Table: &Table{ID: "t6", Name: "Hue", Range: "D1:E2", Color: "red"}})
	must(Op{T: "table", ID: "t1", Table: &Table{ID: "t1", Name: "Stock", Range: "A1:B4", NoBand: true}}) // grows in place
	if g.Tables[0].Range != "A1:B4" || !g.Tables[0].NoBand {
		t.Fatalf("not replaced: %+v", g.Tables)
	}
	must(Op{T: "ins", Axis: "r", At: 0, N: 2})
	if g.Tables[0].Range != "A3:B6" {
		t.Fatalf("rows did not carry the table: %q", g.Tables[0].Range)
	}
	must(Op{T: "del", Axis: "r", At: 2, N: 4})
	if len(g.Tables) != 0 {
		t.Fatalf("a table whose rows are gone stays: %+v", g.Tables)
	}
	must(Op{T: "table", ID: "t1", Table: &Table{ID: "t1", Name: "Stock", Range: "A1:B2"}})
	must(Op{T: "table", ID: "t1"})
	if len(g.Tables) != 0 {
		t.Fatalf("not removed")
	}
}
