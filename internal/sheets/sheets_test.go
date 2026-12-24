package sheets

import (
	"encoding/json"
	"math/rand"
	"os"
	"strconv"
	"testing"
)

func grid(cells map[string]string) *Grid {
	g := New()
	for k, v := range cells {
		g.Cells[k] = &Cell{V: v}
	}
	return g
}

type formulaCase struct {
	Cells map[string]string `json:"cells"`
	Cell  string            `json:"cell"`
	Want  string            `json:"want"`
}

var formulaCases = []formulaCase{
	{map[string]string{"A1": "2", "A2": "3", "A3": "=A1+A2*2"}, "A3", "8"},
	{map[string]string{"A1": "1", "A2": "2", "A3": "3", "B1": "=SUM(A1:A3)"}, "B1", "6"},
	{map[string]string{"A1": "1", "A2": "2", "A3": "x", "B1": "=AVERAGE(A1:A3)"}, "B1", "1.5"},
	{map[string]string{"A1": "=1/0"}, "A1", "#DIV/0!"},
	{map[string]string{"A1": "=B1", "B1": "=A1"}, "A1", "#CIRC!"},
	{map[string]string{"A1": `=IF(2>1,"yes","no")`}, "A1", "yes"},
	{map[string]string{"A1": `="a"&"b"&1`}, "A1", "ab1"},
	{map[string]string{"A1": "=2^3^2"}, "A1", "64"},
	{map[string]string{"A1": "=-2^2"}, "A1", "4"},
	{map[string]string{"A1": "=50%"}, "A1", "0.5"},
	{map[string]string{"A1": "5", "A2": "7", "A3": "9", "B1": `=COUNTIF(A1:A3,">5")`}, "B1", "2"},
	{map[string]string{"A1": "5", "A2": "7", "A3": "9", "B1": `=SUMIF(A1:A3,">5")`}, "B1", "16"},
	{map[string]string{"A1": "a", "B1": "1", "A2": "b", "B2": "2", "C1": `=VLOOKUP("b",A1:B2,2,FALSE)`}, "C1", "2"},
	{map[string]string{"A1": "=ROUND(2.345,2)"}, "A1", "2.35"},
	{map[string]string{"A1": "=UPPER(LEFT(\"hello\",2))"}, "A1", "HE"},
	{map[string]string{"A1": "=NOPE(1)"}, "A1", "#NAME?"},
	{map[string]string{"A1": "=1+"}, "A1", "#ERROR!"},
	{map[string]string{"A1": "=IFERROR(1/0,\"n/a\")"}, "A1", "n/a"},
	{map[string]string{"A1": "=MEDIAN(1,5,3,9)"}, "A1", "4"},
	{map[string]string{"A1": "TRUE", "A2": "=AND(A1,1<2)"}, "A2", "TRUE"},
	{map[string]string{"A1": "=MID(\"spreadsheet\",7,5)"}, "A1", "sheet"},
}

func TestFormulas(t *testing.T) {
	for _, c := range formulaCases {
		got := NewEval(grid(c.Cells)).Cell(c.Cell).Text()
		if got != c.Want {
			t.Errorf("%v %s = %q, want %q", c.Cells, c.Cell, got, c.Want)
		}
	}
}

func TestDisplay(t *testing.T) {
	for in, want := range map[string]string{"0.00|1234.5": "1234.50", "#,##0.00|1234.5": "1,234.50", "0%|0.256": "26%", "$#,##0.00|-1234.5": "-$1,234.50"} {
		var f, v string
		for i := range in {
			if in[i] == '|' {
				f, v = in[:i], in[i+1:]
			}
		}
		if got := Display(FromTyped(v), &Format{Fmt: f}); got != want {
			t.Errorf("%s: %q want %q", in, got, want)
		}
	}
}

func TestInsertRowMovesFormulas(t *testing.T) {
	g := grid(map[string]string{"A1": "1", "A2": "2", "A3": "=SUM(A1:A2)+A2"})
	if err := g.Apply(Op{T: "ins", Axis: "r", At: 1, N: 1}); err != nil {
		t.Fatal(err)
	}
	if g.Cells["A4"].V != "=SUM(A1:A3)+A3" {
		t.Fatalf("got %q", g.Cells["A4"].V)
	}
	if got := NewEval(g).Cell("A4").Text(); got != "5" {
		t.Fatal(got)
	}
	if err := g.Apply(Op{T: "del", Axis: "r", At: 2, N: 1}); err != nil {
		t.Fatal(err)
	}
	if g.Cells["A3"].V != "=SUM(A1:A2)+#REF!" {
		t.Fatalf("got %q", g.Cells["A3"].V)
	}
}

func TestSetOverlapsInsert(t *testing.T) {
	a := Op{T: "set", Cells: []SetCell{{C: "B3", V: ptr("x")}}}
	b := Op{T: "ins", Axis: "r", At: 0, N: 2}
	if got := TransformOp(a, b).Cells[0].C; got != "B5" {
		t.Fatal(got)
	}
	del := Op{T: "del", Axis: "r", At: 2, N: 1}
	if got := TransformOp(a, del).Cells; len(got) != 0 {
		t.Fatal("a cell in a removed row should drop")
	}
}

func ptr(s string) *string { return &s }

// TestVectors writes, or checks, what the browser's copy of the sheet rules is held to (editor/test/collab.mjs).
func TestVectors(t *testing.T) {
	type apply struct {
		Cells map[string]string `json:"cells"`
		Op    Op                `json:"op"`
		Out   json.RawMessage   `json:"out"`
	}
	type over struct {
		A   Op `json:"a"`
		B   Op `json:"b"`
		Out Op `json:"out"`
	}
	type chain struct {
		Cells map[string]string `json:"cells"`
		Ops   []Op              `json:"ops"`
		Out   json.RawMessage   `json:"out"`
	}
	type filterCase struct {
		Cells  map[string]string `json:"cells"`
		Filter Filter            `json:"filter"`
		Hidden []int             `json:"hidden"`
	}
	type vec struct {
		Filters  []filterCase  `json:"filters"`
		Formulas []formulaCase `json:"formulas"`
		Applies  []apply       `json:"applies"`
		Over     []over        `json:"over"`
		Chains   []chain       `json:"chains"`
	}
	v := vec{Formulas: nil}
	for _, c := range formulaCases {
		c.Want = NewEval(grid(c.Cells)).Cell(c.Cell).Text()
		v.Formulas = append(v.Formulas, c)
	}
	fcells := filterSheet().cellsText()
	for _, f := range []Filter{
		{R1: 0, C1: 0, R2: 5, C2: 2, Cols: []Crit{{Col: 2, Hide: []string{"closed"}}}},
		{R1: 0, C1: 0, R2: 5, C2: 2, Cols: []Crit{{Col: 1, Kind: "gt", V1: "6"}}},
		{R1: 0, C1: 0, R2: 5, C2: 2, Cols: []Crit{{Col: 1, Kind: "between", V1: "6", V2: "13"}}},
		{R1: 0, C1: 0, R2: 5, C2: 2, Cols: []Crit{{Col: 0, Kind: "contains", V1: "P"}, {Col: 2, Kind: "ne", V1: "closed"}}},
		{R1: 0, C1: 0, R2: 5, C2: 2, Cols: []Crit{{Col: 1, Hide: []string{"15", ""}}}},
		{R1: 0, C1: 0, R2: 5, C2: 2, Cols: []Crit{{Col: 1, Kind: "empty"}}},
		{R1: 0, C1: 0, R2: 5, C2: 2, Cols: []Crit{{Col: 0, Kind: "begins", V1: "k"}}},
		{R1: 0, C1: 0, R2: 5, C2: 2, Cols: []Crit{{Col: 0, Kind: "ends", V1: "e"}}},
		{R1: 0, C1: 0, R2: 5, C2: 2, Cols: []Crit{{Col: 1, Kind: "formula", V1: "=B2>6"}}},
	} {
		f := f
		v.Filters = append(v.Filters, filterCase{fcells, f, keys(NewEval(filterSheet()).FilterHidden(&f))})
	}
	base := map[string]string{"A1": "1", "A2": "2", "A3": "=SUM(A1:A2)+A2", "B2": "=A2*2", "C3": `="A1"&A2`}
	all := []Op{
		{T: "ins", Axis: "r", At: 1, N: 1}, {T: "del", Axis: "r", At: 1, N: 1}, {T: "ins", Axis: "c", At: 0, N: 2}, {T: "del", Axis: "c", At: 0, N: 1},
		{T: "set", Cells: []SetCell{{C: "D4", V: ptr("hi")}, {C: "A1", F: json.RawMessage(`{"b":true}`)}}},
		{T: "w", Col: "B", Px: 200}, {T: "chart", ID: "c1", Chart: &Chart{ID: "c1", Type: "bar", Range: "A1:B2"}},
		{T: "ins", Axis: "r", At: 0, N: 3}, {T: "del", Axis: "r", At: 0, N: 2}, {T: "del", Axis: "c", At: 1, N: 3}, {T: "ins", Axis: "c", At: 1, N: 1},
		{T: "set", Cells: []SetCell{{C: "B3", V: ptr("=A1+A2")}}}, {T: "w", Col: "C", Px: 90},
		{T: "freeze", Rows: 2, Cols: 1}, {T: "merge", Merge: &Merge{R1: 1, C1: 0, R2: 2, C2: 1}},
		{T: "merge", Un: true, Merge: &Merge{R1: 1, C1: 1, R2: 1, C2: 1}}, {T: "merge", Merge: &Merge{R1: 0, C1: 2, R2: 0, C2: 4}},
		{T: "cf", Cond: &CondRule{ID: "k1", Range: "A1:A3", Kind: "gt", V1: "1", Look: &Format{Bg: "#ffc9c9"}}},
		{T: "dv", Rule: &Valid{ID: "d1", Range: "B2:B4", Kind: "list", Items: []string{"a", "b"}, Strict: true}},
		{T: "cf", ID: "k1"},
		{T: "sort", Merge: &Merge{R1: 0, C1: 0, R2: 2, C2: 2}, Keys: []SortKey{{Col: 0, Desc: true}}},
		{T: "sort", Header: true, Merge: &Merge{R1: 0, C1: 0, R2: 2, C2: 2}, Keys: []SortKey{{Col: 1}}},
		{T: "hide", Axis: "r", At: 1, N: 2}, {T: "hide", Un: true, Axis: "r", At: 2, N: 1}, {T: "hide", Axis: "c", At: 0, N: 1},
		{T: "group", Axis: "r", At: 0, N: 3}, {T: "group", Axis: "r", At: 1, N: 1}, {T: "group", Un: true, Axis: "r", At: 1, N: 1},
		{T: "fold", Axis: "r", At: 0, N: 3}, {T: "fold", Un: true, Axis: "r", At: 0, N: 3}, {T: "group", Axis: "c", At: 1, N: 2},
		{T: "filter", Filter: &Filter{R1: 0, C1: 0, R2: 2, C2: 2, Cols: []Crit{{Col: 1, Kind: "gt", V1: "1"}}}}, {T: "filter"},
		{T: "fview", ID: "v1", Filter: &Filter{ID: "v1", Name: "Big", R1: 0, C1: 0, R2: 2, C2: 2, Cols: []Crit{{Col: 0, Hide: []string{"1"}}}}}, {T: "fview", ID: "v1"},
		{T: "pivot", Pivot: &Pivot{ID: "p1", Src: "A1:C3", Rows: []PField{{Col: 0}}, Vals: []PVal{{Col: 1, Fn: "SUM"}}}}, {T: "pivot", ID: "p1"},
		{T: "name", ID: "n1", Named: &Named{ID: "n1", Name: "Nums", Range: "Sheet1!A1:A2"}}, {T: "name", ID: "n1"},
		{T: "protect", ID: "q1", Prot: &Protect{ID: "q1", Range: "A1:B2", Desc: "x"}}, {T: "protect", ID: "q1"}, {T: "protect", ID: "q2", Prot: &Protect{ID: "q2"}},
		{T: "table", ID: "t1", Table: &Table{ID: "t1", Name: "Sales", Range: "A1:C3"}}, {T: "table", ID: "t1"}, {T: "table", ID: "t2", Table: &Table{ID: "t2", Name: "Plain", Range: "B2:C3", NoBand: true, Color: "#1c7ed6"}},
	}
	for _, a := range all {
		for _, b := range all {
			v.Over = append(v.Over, over{a, b, TransformOp(a, b)})
		}
	}
	for _, op := range all {
		g := grid(base)
		_ = g.Apply(op)
		v.Applies = append(v.Applies, apply{base, op, json.RawMessage(g.String())})
	}
	// edits one after another, so a merged block and the frozen edge are carried along by the rows and columns that move
	for _, ops := range [][]Op{
		{{T: "freeze", Rows: 3, Cols: 2}, {T: "ins", Axis: "r", At: 1, N: 2}, {T: "del", Axis: "c", At: 0, N: 1}},
		{{T: "merge", Merge: &Merge{R1: 1, C1: 0, R2: 2, C2: 1}}, {T: "ins", Axis: "r", At: 0, N: 1}, {T: "ins", Axis: "c", At: 1, N: 2}, {T: "del", Axis: "r", At: 2, N: 1}},
		{{T: "merge", Merge: &Merge{R1: 0, C1: 0, R2: 1, C2: 1}}, {T: "del", Axis: "r", At: 0, N: 2}},
		{{T: "merge", Merge: &Merge{R1: 0, C1: 0, R2: 0, C2: 2}}, {T: "merge", Un: true, Merge: &Merge{R1: 0, C1: 1, R2: 0, C2: 1}}},
		{{T: "cf", Cond: &CondRule{ID: "k1", Range: "A1:A3,C2", Kind: "gt", V1: "1", Look: &Format{Bg: "#ffc9c9"}}}, {T: "ins", Axis: "r", At: 1, N: 2}, {T: "del", Axis: "c", At: 0, N: 1}},
		{{T: "dv", Rule: &Valid{ID: "d1", Range: "B2:B4", Kind: "list", Items: []string{"a", "b"}}}, {T: "del", Axis: "r", At: 1, N: 3}},
		{{T: "sort", Merge: &Merge{R1: 0, C1: 0, R2: 2, C2: 2}, Keys: []SortKey{{Col: 0, Desc: true}}}, {T: "ins", Axis: "r", At: 1, N: 1}},
		{{T: "hide", Axis: "r", At: 1, N: 2}, {T: "ins", Axis: "r", At: 0, N: 1}, {T: "del", Axis: "r", At: 2, N: 1}, {T: "hide", Un: true, Axis: "r", At: 3, N: 1}},
		{{T: "group", Axis: "r", At: 0, N: 3}, {T: "group", Axis: "r", At: 1, N: 1}, {T: "fold", Axis: "r", At: 1, N: 1}, {T: "ins", Axis: "r", At: 1, N: 2}, {T: "group", Un: true, Axis: "r", At: 2, N: 1}},
		{{T: "filter", Filter: &Filter{R1: 0, C1: 0, R2: 2, C2: 2, Cols: []Crit{{Col: 1, Kind: "gt", V1: "1"}, {Col: 2, Hide: []string{"x"}}}}}, {T: "ins", Axis: "c", At: 1, N: 1}, {T: "del", Axis: "c", At: 3, N: 1}, {T: "ins", Axis: "r", At: 0, N: 2}},
		{{T: "protect", ID: "q1", Prot: &Protect{ID: "q1", Range: "B2:C3"}}, {T: "ins", Axis: "r", At: 0, N: 2}, {T: "del", Axis: "c", At: 0, N: 2}},
		{{T: "table", ID: "t1", Table: &Table{ID: "t1", Name: "Sales", Range: "B2:C3"}}, {T: "ins", Axis: "r", At: 0, N: 2}, {T: "del", Axis: "c", At: 0, N: 1}, {T: "table", ID: "t2", Table: &Table{ID: "t2", Name: "Other", Range: "E1:F4"}}, {T: "del", Axis: "r", At: 3, N: 2}},
		{{T: "pivot", Pivot: &Pivot{ID: "p1", Src: "A1:C3", Rows: []PField{{Col: 0}}, Vals: []PVal{{Col: 1}}}}, {T: "ins", Axis: "r", At: 0, N: 2}, {T: "del", Axis: "c", At: 0, N: 1}},
		{{T: "name", ID: "n1", Named: &Named{ID: "n1", Name: "Nums", Range: "Sheet1!A1:B2"}}, {T: "ins", Axis: "r", At: 0, N: 2}, {T: "del", Axis: "c", At: 0, N: 1}, {T: "name", ID: "n2", Named: &Named{ID: "n2", Name: "Other", Range: "Sheet1!C1"}}},
		{{T: "fview", ID: "v1", Filter: &Filter{ID: "v1", Name: "A", R1: 0, C1: 0, R2: 2, C2: 2}}, {T: "del", Axis: "r", At: 0, N: 3}},
		{{T: "set", Cells: []SetCell{{C: "A1", V: str("Ann"), F: json.RawMessage(`{"hr":"mailto:ann@x.org","chip":"person"}`)}}}, {T: "tabcolor", Color: "#2f9e44"}, {T: "ins", Axis: "r", At: 0, N: 1}, {T: "tabcolor", Color: ""}, {T: "tabcolor", Color: "#1c7ed6"}},
		{{T: "cf", Cond: &CondRule{ID: "k1", Range: "A1:A3", Kind: "empty", Look: &Format{B: true}}}, {T: "cf", Cond: &CondRule{ID: "k1", Range: "A1:A3", Kind: "nempty", Look: &Format{B: true}}}, {T: "cf", ID: "k1"}},
	} {
		g := grid(base)
		for _, op := range ops {
			_ = g.Apply(op)
		}
		v.Chains = append(v.Chains, chain{base, ops, json.RawMessage(g.String())})
	}
	got, _ := json.MarshalIndent(v, "", " ")
	path := "../collab/testdata/sheet-vectors.json"
	if os.Getenv("UPDATE_VECTORS") != "" {
		if err := os.WriteFile(path, got, 0o644); err != nil {
			t.Fatal(err)
		}
		return
	}
	want, err := os.ReadFile(path)
	if err != nil || string(want) != string(got) {
		t.Fatalf("the vectors are out of date: run UPDATE_VECTORS=1 go test ./internal/sheets (%v)", err)
	}
}

func randOp(r *rand.Rand) Op {
	switch r.Intn(8) {
	case 0, 1:
		return Op{T: "ins", Axis: "r", At: r.Intn(7), N: r.Intn(2) + 1}
	case 2:
		return Op{T: "del", Axis: "r", At: r.Intn(6), N: r.Intn(2) + 1}
	case 3:
		return Op{T: "ins", Axis: "c", At: r.Intn(4), N: 1}
	case 4:
		return Op{T: "del", Axis: "c", At: r.Intn(3), N: 1}
	case 5:
		return Op{T: "w", Col: ColName(r.Intn(4)), Px: 50 + r.Intn(3)*10}
	}
	var cs []SetCell
	for k := r.Intn(2) + 1; k > 0; k-- {
		v := strconv.Itoa(r.Intn(9))
		if r.Intn(3) == 0 {
			v = "=A1+B2"
		}
		cs = append(cs, SetCell{C: Addr(r.Intn(6), r.Intn(4)), V: &v})
	}
	return Op{T: "set", Cells: cs}
}

// Whatever two people do at once, the server can rebase the second edit and apply it: it never fails on what was valid alone.
func TestARebasedEditAlwaysApplies(t *testing.T) {
	r := rand.New(rand.NewSource(3))
	for i := 0; i < 20000; i++ {
		g := grid(map[string]string{"A1": "1", "A2": "2", "A3": "3", "B2": "=A2+A3", "C4": "x", "D1": "=SUM(A1:A3)"})
		a, b := randOp(r), randOp(r)
		if g.Apply(b) != nil {
			continue
		}
		if err := g.Apply(TransformOp(a, b)); err != nil {
			t.Fatalf("a=%+v b=%+v: %v", a, b, err)
		}
	}
}
