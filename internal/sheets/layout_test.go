package sheets

import (
	"encoding/json"
	"testing"
)

func str(s string) *string { return &s }

func TestFreezeAndMerge(t *testing.T) {
	g := New()
	set := func(a, v string) {
		if err := g.Apply(Op{T: "set", Cells: []SetCell{{C: a, V: str(v)}}}); err != nil {
			t.Fatal(err)
		}
	}
	set("A1", "keep")
	set("B1", "gone")
	set("A2", "gone too")
	if err := g.Apply(Op{T: "merge", Merge: &Merge{R1: 0, C1: 0, R2: 1, C2: 1}}); err != nil {
		t.Fatal(err)
	}
	if len(g.Merges) != 1 || g.Cells["A1"].V != "keep" || g.Cells["B1"] != nil || g.Cells["A2"] != nil {
		t.Fatalf("merge: %+v %+v", g.Merges, g.Cells)
	}
	// a row inserted above moves the block down
	if err := g.Apply(Op{T: "ins", Axis: "r", At: 0, N: 2}); err != nil {
		t.Fatal(err)
	}
	if m := g.Merges[0]; m.R1 != 2 || m.R2 != 3 {
		t.Fatalf("after insert %+v", m)
	}
	// a delete of every row of it takes the block away
	if err := g.Apply(Op{T: "del", Axis: "r", At: 2, N: 2}); err != nil {
		t.Fatal(err)
	}
	if len(g.Merges) != 0 {
		t.Fatalf("after delete %+v", g.Merges)
	}
	if err := g.Apply(Op{T: "freeze", Rows: 2, Cols: 1}); err != nil || g.Fr != 2 || g.Fc != 1 {
		t.Fatalf("freeze %v %d %d", err, g.Fr, g.Fc)
	}
	g.Apply(Op{T: "ins", Axis: "r", At: 1, N: 3})
	if g.Fr != 5 {
		t.Fatalf("an insert inside the frozen rows grows them: %d", g.Fr)
	}
	g.Apply(Op{T: "del", Axis: "r", At: 0, N: 2})
	if g.Fr != 3 {
		t.Fatalf("a delete inside shrinks them: %d", g.Fr)
	}
	if err := g.Apply(Op{T: "freeze", Rows: 999}); err == nil {
		t.Fatal("too many frozen rows accepted")
	}
	// unmerge
	g.Apply(Op{T: "merge", Merge: &Merge{R1: 5, C1: 5, R2: 6, C2: 6}})
	g.Apply(Op{T: "merge", Un: true, Merge: &Merge{R1: 6, C1: 6, R2: 6, C2: 6}})
	if len(g.Merges) != 0 {
		t.Fatalf("unmerge %+v", g.Merges)
	}
}

func TestLayoutFormatRoundTrip(t *testing.T) {
	g := New()
	f := `{"b":true,"wr":"wrap","va":"m","sz":14,"ff":"Georgia","st":true,"ind":2,"rot":90,"bt":"thin #000000","bl":"double #ff0000","fmt":"#,##0.00"}`
	if err := g.Apply(Op{T: "set", Cells: []SetCell{{C: "A1", V: str("hello"), F: json.RawMessage(f)}}}); err != nil {
		t.Fatal(err)
	}
	g2, err := Parse(g.String())
	if err != nil {
		t.Fatal(err)
	}
	got := g2.Cells["A1"].F
	if got.Wr != "wrap" || got.Sz != 14 || got.Bt != "thin #000000" || got.Bl != "double #ff0000" || !got.St || got.Ind != 2 || got.Rot != 90 || got.Va != "m" || got.Ff != "Georgia" {
		t.Fatalf("%+v", got)
	}
}

func TestTransformMergeOverInsert(t *testing.T) {
	a := Op{T: "merge", Merge: &Merge{R1: 3, C1: 0, R2: 4, C2: 1}}
	b := Op{T: "ins", Axis: "r", At: 0, N: 2}
	got := TransformOp(a, b)
	if got.Merge.R1 != 5 || got.Merge.R2 != 6 {
		t.Fatalf("%+v", got.Merge)
	}
	if TransformOp(a, Op{T: "del", Axis: "r", At: 3, N: 2}).T != "noop" {
		t.Fatal("a merge of deleted rows should drop")
	}
}
