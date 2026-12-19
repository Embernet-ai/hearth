package sheets

import (
	"bytes"
	"encoding/json"
	"testing"
)

func tabbed(t *testing.T) *Grid {
	t.Helper()
	g := New()
	g.Cells["A1"] = &Cell{V: "10"}
	g.Cells["A2"] = &Cell{V: "20"}
	for _, op := range []string{
		`{"t":"addtab","id":"t2","name":"Costs"}`,
		`{"t":"addtab","id":"t3","name":"My Data"}`,
		`{"t":"set","tab":"t2","cells":[{"c":"A1","v":"5"},{"c":"A2","v":"7"}]}`,
		`{"t":"set","tab":"t3","cells":[{"c":"B1","v":"=Sheet1!A1+Costs!A2"},{"c":"B2","v":"=SUM(Sheet1!A1:A2)*Costs!A1"}]}`,
		`{"t":"set","cells":[{"c":"C1","v":"='My Data'!B1"},{"c":"C2","v":"=Costs!A1+Nope!A1"}]}`,
	} {
		var o Op
		if err := json.Unmarshal([]byte(op), &o); err != nil {
			t.Fatal(err)
		}
		if err := g.Apply(o); err != nil {
			t.Fatalf("%s: %v", op, err)
		}
	}
	return g
}

func TestTabsCrossRefs(t *testing.T) {
	g := tabbed(t)
	main := NewEval(g)
	if got := main.Cell("C1").Text(); got != "17" {
		t.Errorf("C1 = %q, want 17", got)
	}
	if got := main.Cell("C2").Text(); got != "#REF!" {
		t.Errorf("C2 = %q, want #REF!", got)
	}
	e3 := NewTabEval(g, "t3")
	if got := e3.Cell("B1").Text(); got != "17" {
		t.Errorf("B1 = %q, want 17", got)
	}
	if got := e3.Cell("B2").Text(); got != "150" {
		t.Errorf("B2 = %q, want 150", got)
	}
	v := TabValues(g)
	if v[""]["C1"].Text() != "17" || v["t3"]["B2"].Text() != "150" {
		t.Errorf("TabValues = %v", v)
	}
}

func TestTabsCycleAcrossSheets(t *testing.T) {
	g := tabbed(t)
	apply(t, g, `{"t":"set","cells":[{"c":"D1","v":"=Costs!D1"}]}`)
	apply(t, g, `{"t":"set","tab":"t2","cells":[{"c":"D1","v":"=Sheet1!D1"}]}`)
	if got := NewEval(g).Cell("D1").Text(); got != "#CIRC!" {
		t.Errorf("D1 = %q, want #CIRC!", got)
	}
}

func apply(t *testing.T, g *Grid, op string) {
	t.Helper()
	var o Op
	if err := json.Unmarshal([]byte(op), &o); err != nil {
		t.Fatal(err)
	}
	if err := g.Apply(o); err != nil {
		t.Fatalf("%s: %v", op, err)
	}
}

func TestTabsRenameFollowsFormulas(t *testing.T) {
	g := tabbed(t)
	apply(t, g, `{"t":"rntab","tab":"t2","name":"Spend 2026"}`)
	if got := g.Cells["C2"].V; got != "=Costs!A1+Nope!A1" && got != "='Spend 2026'!A1+Nope!A1" {
		t.Errorf("C2 = %q", got)
	}
	if got := g.Cells["C2"].V; got != "='Spend 2026'!A1+Nope!A1" {
		t.Errorf("rename did not follow: %q", got)
	}
	if got := NewEval(g).Cell("C1").Text(); got != "17" {
		t.Errorf("C1 after rename = %q", got)
	}
	var o Op
	_ = json.Unmarshal([]byte(`{"t":"rntab","tab":"t3","name":"spend 2026"}`), &o)
	if err := g.Apply(o); err == nil {
		t.Errorf("two tabs got one name")
	}
}

func TestTabsInsertRowsShiftOtherTabsReferences(t *testing.T) {
	g := tabbed(t)
	apply(t, g, `{"t":"ins","axis":"r","at":0,"n":1}`) // a row above A1 on the first tab
	if got := g.Tab("t3").Cells["B1"].V; got != "=Sheet1!A2+Costs!A2" {
		t.Errorf("B1 = %q", got)
	}
	if got := g.Tab("t3").Cells["B2"].V; got != "=SUM(Sheet1!A2:A3)*Costs!A1" {
		t.Errorf("B2 = %q", got)
	}
	if got := NewTabEval(g, "t3").Cell("B1").Text(); got != "17" {
		t.Errorf("value after insert = %q", got)
	}
	apply(t, g, `{"t":"ins","axis":"r","at":0,"n":1,"tab":"t2"}`) // and one on Costs
	if got := g.Tab("t3").Cells["B1"].V; got != "=Sheet1!A2+Costs!A3" {
		t.Errorf("after Costs insert B1 = %q", got)
	}
	if got := g.Cells["C3"].V; got != "=Costs!A2+Nope!A1" {
		t.Errorf("first tab C3 = %q", got)
	}
}

func TestTabsDeleteAndDuplicateAndMove(t *testing.T) {
	g := tabbed(t)
	apply(t, g, `{"t":"duptab","tab":"t2","id":"t4","name":"Costs copy"}`)
	if g.Tab("t4").Cells["A2"].V != "7" {
		t.Errorf("copy lost its cells")
	}
	apply(t, g, `{"t":"set","tab":"t4","cells":[{"c":"A2","v":"99"}]}`)
	if g.Tab("t2").Cells["A2"].V != "7" {
		t.Errorf("editing the copy changed the original")
	}
	apply(t, g, `{"t":"mvtab","tab":"t4","at":0}`)
	if g.Tabs[0].ID != "t4" {
		t.Errorf("tab did not move: %v", g.Tabs[0].ID)
	}
	apply(t, g, `{"t":"deltab","tab":"t2"}`)
	if got := g.Cells["C2"].V; got != "=#REF!+Nope!A1" {
		t.Errorf("C2 after delete = %q", got)
	}
	apply(t, g, `{"t":"set","tab":"t2","cells":[{"c":"A1","v":"1"}]}`) // an edit for a gone tab is dropped, not an error
	apply(t, g, `{"t":"deltab","tab":""}`)                             // the first tab goes: the next becomes the sheet
	if g.TabName() != "Costs copy" || g.Cells["A2"].V != "99" {
		t.Errorf("promotion: name %q cells %v", g.TabName(), g.Cells)
	}
	apply(t, g, `{"t":"deltab","tab":"t3"}`)
	var o Op
	_ = json.Unmarshal([]byte(`{"t":"deltab","tab":""}`), &o)
	if err := g.Apply(o); err == nil {
		t.Errorf("the last tab was removed")
	}
}

func TestTabsTransformAndJSON(t *testing.T) {
	a := Op{T: "set", Tab: "t2", Cells: []SetCell{{C: "B2"}}}
	if got := TransformOp(a, Op{T: "ins", Axis: "r", At: 0, N: 1}); got.Cells[0].C != "B2" {
		t.Errorf("an edit on another tab moved: %v", got)
	}
	if got := TransformOp(a, Op{T: "ins", Axis: "r", At: 0, N: 1, Tab: "t2"}); got.Cells[0].C != "B3" {
		t.Errorf("an edit on the same tab did not move: %v", got)
	}
	if got := TransformOp(a, Op{T: "deltab", Tab: "t2"}); got.T != "noop" {
		t.Errorf("an edit for a removed tab survived: %v", got)
	}
	// a sheet with no tabs writes exactly what it did before tabs
	g := New()
	g.Cells["A1"] = &Cell{V: "1"}
	if s := g.String(); s != `{"rows":100,"cols":26,"cells":{"A1":{"v":"1"}}}` {
		t.Errorf("single tab body changed: %s", s)
	}
	g2 := tabbed(t)
	back, err := Parse(g2.String())
	if err != nil || len(back.Tabs) != 2 || back.Tabs[1].Name != "My Data" {
		t.Errorf("round trip: %v %v", err, back)
	}
}

func TestTabsXLSXRoundTrip(t *testing.T) {
	g := tabbed(t)
	b, err := g.XLSX()
	if err != nil {
		t.Fatal(err)
	}
	back, err := FromXLSX(bytes.NewReader(b))
	if err != nil {
		t.Fatal(err)
	}
	if len(back.Tabs) != 2 || back.TabName() != "Sheet1" || back.Tabs[0].Name != "Costs" || back.Tabs[1].Name != "My Data" {
		t.Fatalf("tabs: %v", back.Tabs)
	}
	if got := NewEval(back).Cell("C1").Text(); got != "17" {
		t.Errorf("C1 after a round trip = %q", got)
	}
	if back.Tabs[1].Cells["B2"].V != "=SUM(Sheet1!A1:A2)*Costs!A1" {
		t.Errorf("formula on a later tab = %q", back.Tabs[1].Cells["B2"].V)
	}
}
