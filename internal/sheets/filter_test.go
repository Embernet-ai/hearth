package sheets

import (
	"encoding/json"
	"reflect"
	"sort"
	"testing"
)

func keys(m map[int]bool) []int {
	var out []int
	for k := range m {
		out = append(out, k)
	}
	sort.Ints(out)
	return out
}

func TestHideAndShow(t *testing.T) {
	g := New()
	must := func(op Op) {
		t.Helper()
		if err := g.Apply(op); err != nil {
			t.Fatal(err)
		}
	}
	must(Op{T: "hide", Axis: "r", At: 2, N: 2})
	must(Op{T: "hide", Axis: "r", At: 4, N: 1}) // touching runs join
	must(Op{T: "hide", Axis: "c", At: 1, N: 1})
	if !reflect.DeepEqual(g.Hide, []Span{{"c", 1, 1}, {"r", 2, 4}}) {
		t.Fatalf("%+v", g.Hide)
	}
	must(Op{T: "hide", Un: true, Axis: "r", At: 3, N: 1}) // showing one row inside splits the run
	if !reflect.DeepEqual(keys(g.HiddenAxis("r")), []int{2, 4}) {
		t.Fatalf("%v", keys(g.HiddenAxis("r")))
	}
	// rows inserted above move the hidden rows, and a delete of one removes it from the run
	must(Op{T: "ins", Axis: "r", At: 0, N: 3})
	if !reflect.DeepEqual(keys(g.HiddenAxis("r")), []int{5, 7}) {
		t.Fatalf("after insert %v", keys(g.HiddenAxis("r")))
	}
	must(Op{T: "del", Axis: "r", At: 5, N: 1})
	if !reflect.DeepEqual(keys(g.HiddenAxis("r")), []int{6}) {
		t.Fatalf("after delete %v", keys(g.HiddenAxis("r")))
	}
	must(Op{T: "del", Axis: "c", At: 1, N: 1})
	for _, s := range g.Hide {
		if s.Ax == "c" {
			t.Fatalf("a deleted column stays hidden: %+v", g.Hide)
		}
	}
	if g.Apply(Op{T: "hide", Axis: "r", At: 0, N: 0}) == nil {
		t.Fatal("an empty run was taken")
	}
}

func TestGroups(t *testing.T) {
	g := New()
	for _, op := range []Op{
		{T: "group", Axis: "r", At: 1, N: 5},
		{T: "group", Axis: "r", At: 2, N: 2},
		{T: "group", Axis: "r", At: 2, N: 2}, // again: nothing new
		{T: "group", Axis: "c", At: 0, N: 2},
	} {
		if err := g.Apply(op); err != nil {
			t.Fatal(err)
		}
	}
	if len(g.Groups) != 3 || g.depthAt("r", 2, 3) != 2 {
		t.Fatalf("%+v", g.Groups)
	}
	g.Apply(Op{T: "fold", Axis: "r", At: 2, N: 2})
	if !reflect.DeepEqual(keys(g.HiddenAxis("r")), []int{2, 3}) {
		t.Fatalf("a folded group hides its rows: %v", keys(g.HiddenAxis("r")))
	}
	g.Apply(Op{T: "fold", Axis: "r", At: 1, N: 5})
	if len(g.HiddenAxis("r")) != 5 {
		t.Fatalf("the outer group folded: %v", keys(g.HiddenAxis("r")))
	}
	g.Apply(Op{T: "fold", Axis: "r", At: 1, N: 5, Un: true})
	g.Apply(Op{T: "ins", Axis: "r", At: 0, N: 1})
	if g.Groups[1].A != 2 || g.Groups[2].A != 3 || !g.Groups[2].Fold {
		t.Fatalf("groups move with their rows: %+v", g.Groups)
	}
	// ungroup takes the innermost group holding the run
	g.Apply(Op{T: "group", Un: true, Axis: "r", At: 4, N: 1})
	if len(g.Groups) != 2 {
		t.Fatalf("%+v", g.Groups)
	}
	for i := 0; i < 12; i++ {
		g.Apply(Op{T: "group", Axis: "c", At: 5, N: 1 + i})
	}
	if g.deepest("c", 5, 20) > MaxDepth {
		t.Fatal("deeper than eight levels")
	}
}

func filterSheet() *Grid {
	g := grid(map[string]string{
		"A1": "Name", "B1": "Qty", "C1": "Status",
		"A2": "apple", "B2": "5", "C2": "open",
		"A3": "fig", "B3": "12", "C3": "closed",
		"A4": "pear", "B4": "7", "C4": "open",
		"A5": "lime", "B5": "", "C5": "closed",
		"A6": "kiwi", "B6": "=B2*3", "C6": "open",
	})
	return g
}

func TestFilter(t *testing.T) {
	g := filterSheet()
	set := func(f *Filter) {
		t.Helper()
		if err := g.Apply(Op{T: "filter", Filter: f}); err != nil {
			t.Fatal(err)
		}
	}
	hidden := func() []int { return keys(g.HiddenRows(NewEval(g))) }
	set(&Filter{R1: 0, C1: 0, R2: 5, C2: 2, Cols: []Crit{{Col: 2, Hide: []string{"closed"}}}})
	if !reflect.DeepEqual(hidden(), []int{2, 4}) {
		t.Fatalf("values: %v", hidden())
	}
	set(&Filter{R1: 0, C1: 0, R2: 5, C2: 2, Cols: []Crit{{Col: 1, Kind: "gt", V1: "6"}}})
	if !reflect.DeepEqual(hidden(), []int{1, 4}) { // 5 and the empty one go; 12, 7 and =B2*3 (15) stay
		t.Fatalf("condition: %v", hidden())
	}
	set(&Filter{R1: 0, C1: 0, R2: 5, C2: 2, Cols: []Crit{{Col: 2, Hide: []string{"closed"}}, {Col: 0, Kind: "contains", V1: "p"}}})
	if !reflect.DeepEqual(hidden(), []int{2, 4, 5}) { // two columns both have to let a row through
		t.Fatalf("two columns: %v", hidden())
	}
	// a formula's shown value is what the value list is matched against
	set(&Filter{R1: 0, C1: 0, R2: 5, C2: 2, Cols: []Crit{{Col: 1, Hide: []string{"15", ""}}}})
	if !reflect.DeepEqual(hidden(), []int{4, 5}) {
		t.Fatalf("shown values: %v", hidden())
	}
	// by color
	g.Apply(Op{T: "set", Cells: []SetCell{{C: "A3", F: json.RawMessage(`{"bg":"#FFC9C9"}`)}}})
	set(&Filter{R1: 0, C1: 0, R2: 5, C2: 2, Cols: []Crit{{Col: 0, Bg: "#ffc9c9"}}})
	if !reflect.DeepEqual(hidden(), []int{1, 3, 4, 5}) {
		t.Fatalf("color: %v", hidden())
	}
	// rows inserted above the block move it; the criteria follow their column
	set(&Filter{R1: 0, C1: 0, R2: 5, C2: 2, Cols: []Crit{{Col: 2, Hide: []string{"closed"}}}})
	g.Apply(Op{T: "ins", Axis: "r", At: 0, N: 2})
	g.Apply(Op{T: "ins", Axis: "c", At: 0, N: 1})
	if g.Filter.R1 != 2 || g.Filter.R2 != 7 || g.Filter.C1 != 1 || g.Filter.Cols[0].Col != 3 {
		t.Fatalf("%+v", g.Filter)
	}
	g.Apply(Op{T: "del", Axis: "c", At: 3, N: 1})
	if len(g.Filter.Cols) != 0 {
		t.Fatalf("a deleted column's criteria stay: %+v", g.Filter.Cols)
	}
	g.Apply(Op{T: "del", Axis: "r", At: 2, N: 6})
	if g.Filter != nil {
		t.Fatal("a filter whose rows are all deleted stays")
	}
	if g.Apply(Op{T: "filter", Filter: &Filter{R1: 3, R2: 1}}) == nil {
		t.Fatal("a backwards block was taken")
	}
}

func TestFilterViews(t *testing.T) {
	g := filterSheet()
	v := &Filter{ID: "v1", Name: "Open", R1: 0, C1: 0, R2: 5, C2: 2, Cols: []Crit{{Col: 2, Hide: []string{"closed"}}}}
	if err := g.Apply(Op{T: "fview", ID: "v1", Filter: v}); err != nil {
		t.Fatal(err)
	}
	if len(g.Views) != 1 || g.Views[0].Name != "Open" || g.Filter != nil {
		t.Fatalf("%+v", g.Views)
	}
	// a view does not hide anything on its own
	if len(g.HiddenRows(NewEval(g))) != 0 {
		t.Fatal("a saved view hid rows for everyone")
	}
	if got := keys(NewEval(g).FilterHidden(&g.Views[0])); !reflect.DeepEqual(got, []int{2, 4}) {
		t.Fatalf("%v", got)
	}
	v2 := *v
	v2.Name = "Open only"
	g.Apply(Op{T: "fview", ID: "v1", Filter: &v2})
	if len(g.Views) != 1 || g.Views[0].Name != "Open only" {
		t.Fatalf("%+v", g.Views)
	}
	g.Apply(Op{T: "ins", Axis: "r", At: 0, N: 1})
	if g.Views[0].R1 != 1 {
		t.Fatalf("a view moves with its rows: %+v", g.Views[0])
	}
	g.Apply(Op{T: "fview", ID: "v1"})
	if len(g.Views) != 0 {
		t.Fatal("remove")
	}
}

func TestTransformLayoutOps(t *testing.T) {
	a := Op{T: "hide", Axis: "r", At: 4, N: 2}
	if got := TransformOp(a, Op{T: "ins", Axis: "r", At: 0, N: 3}); got.At != 7 || got.N != 2 {
		t.Fatalf("%+v", got)
	}
	if got := TransformOp(a, Op{T: "ins", Axis: "c", At: 0, N: 3}); got.At != 4 {
		t.Fatalf("a column insert moved a row run: %+v", got)
	}
	if got := TransformOp(a, Op{T: "del", Axis: "r", At: 3, N: 5}); got.T != "noop" {
		t.Fatalf("%+v", got)
	}
	f := Op{T: "filter", Filter: &Filter{R1: 2, C1: 0, R2: 8, C2: 3, Cols: []Crit{{Col: 2}}}}
	got := TransformOp(f, Op{T: "ins", Axis: "c", At: 1, N: 1})
	if got.Filter.C2 != 4 || got.Filter.Cols[0].Col != 3 || f.Filter.C2 != 3 {
		t.Fatalf("%+v (and the original must not change: %+v)", got.Filter, f.Filter)
	}
}

// cellsText is the typed content of every cell, for the vectors the browser's copy is held to.
func (g *Grid) cellsText() map[string]string {
	out := map[string]string{}
	for k, c := range g.Cells {
		out[k] = c.V
	}
	return out
}
