//go:build !(js && wasm)

package sheets

import (
	"bytes"
	"encoding/json"
	"reflect"
	"strings"
	"testing"
)

func TestXLSXRoundTrip(t *testing.T) {
	g := grid(map[string]string{"A1": "Item", "B1": "Cost", "A2": "Pump", "B2": "12.5", "B3": "=B2*2", "C1": "TRUE"})
	g.Cells["A1"].F = &Format{B: true, Bg: "#ffec99", Al: "c"}
	g.Cells["B2"].F = &Format{Fmt: "#,##0.00", Fg: "#c92a2a"}
	data, err := g.XLSX()
	if err != nil {
		t.Fatal(err)
	}
	back, err := FromXLSX(bytes.NewReader(data))
	if err != nil {
		t.Fatal(err)
	}
	for _, k := range []string{"A1", "B1", "A2", "B2", "B3"} {
		if back.Cells[k] == nil || back.Cells[k].V != g.Cells[k].V {
			t.Fatalf("%s: got %+v want %q", k, back.Cells[k], g.Cells[k].V)
		}
	}
	if f := back.Cells["A1"].F; f == nil || !f.B || f.Bg != "#ffec99" || f.Al != "c" {
		t.Fatalf("look of A1 lost: %+v", f)
	}
	if f := back.Cells["B2"].F; f == nil || f.Fmt != "#,##0.00" || f.Fg != "#c92a2a" {
		t.Fatalf("look of B2 lost: %+v", f)
	}
}

func TestCSV(t *testing.T) {
	g, err := FromCSV([]byte("Item;Cost\nPump;12.5\nTotal;=B2*2\n"))
	if err != nil {
		t.Fatal(err)
	}
	if g.Cells["B3"].V != "=B2*2" {
		t.Fatalf("%+v", g.Cells)
	}
	out, err := g.CSV()
	if err != nil {
		t.Fatal(err)
	}
	if string(out) != "Item,Cost\nPump,12.5\nTotal,25\n" {
		t.Fatalf("%q", out)
	}
	g.Cells["A1"].V = `="="&"1+1"`
	out, _ = g.CSV()
	if !bytes.HasPrefix(out, []byte("'=1+1")) {
		t.Fatalf("a cell that starts like a formula should be quoted: %q", out)
	}
}

// Merges, frozen panes, borders, wrap, fonts and custom number formats go out to Excel and come back.
func TestXLSXLayoutRoundTrip(t *testing.T) {
	g := grid(map[string]string{"A1": "Title", "A3": "45000", "B3": "7"})
	g.Merges = []Merge{{R1: 0, C1: 0, R2: 0, C2: 2}}
	g.Fr, g.Fc = 1, 1
	g.Cells["A1"].F = &Format{Wr: "wrap", Va: "m", Sz: 16, Ff: "Georgia", St: true, Bt: "thin #ff0000", Bb: "double #00ff00", Ind: 2}
	g.Cells["A3"].F = &Format{Fmt: "dd mmm yyyy"}
	g.Cells["B3"].F = &Format{Fmt: "[h]:mm:ss", Rot: 90}
	data, err := g.XLSX()
	if err != nil {
		t.Fatal(err)
	}
	back, err := FromXLSX(bytes.NewReader(data))
	if err != nil {
		t.Fatal(err)
	}
	if len(back.Merges) != 1 || back.Merges[0] != g.Merges[0] {
		t.Fatalf("merges %+v", back.Merges)
	}
	if back.Fr != 1 || back.Fc != 1 {
		t.Fatalf("freeze %d %d", back.Fr, back.Fc)
	}
	f := back.Cells["A1"].F
	if f == nil || f.Wr != "wrap" || f.Va != "m" || f.Sz != 16 || f.Ff != "Georgia" || !f.St || f.Bt != "thin #ff0000" || f.Bb != "double #00ff00" || f.Ind != 2 {
		t.Fatalf("A1 look %+v", f)
	}
	if f := back.Cells["A3"].F; f == nil || f.Fmt != "dd mmm yyyy" {
		t.Fatalf("A3 look %+v", f)
	}
	if f := back.Cells["B3"].F; f == nil || f.Fmt != "[h]:mm:ss" || f.Rot != 90 {
		t.Fatalf("B3 look %+v", f)
	}
}

func TestXLSXHiddenGroupsFilter(t *testing.T) {
	g := filterSheet()
	g.Apply(Op{T: "hide", Axis: "r", At: 1, N: 1})
	g.Apply(Op{T: "hide", Axis: "c", At: 1, N: 1})
	g.Apply(Op{T: "group", Axis: "r", At: 2, N: 3})
	g.Apply(Op{T: "group", Axis: "r", At: 3, N: 1})
	g.Apply(Op{T: "group", Axis: "c", At: 0, N: 2})
	g.Apply(Op{T: "filter", Filter: &Filter{R1: 0, C1: 0, R2: 5, C2: 2, Cols: []Crit{{Col: 2, Hide: []string{"closed"}}}}})
	data, err := g.XLSX()
	if err != nil {
		t.Fatal(err)
	}
	back, err := FromXLSX(bytes.NewReader(data))
	if err != nil {
		t.Fatal(err)
	}
	// the file shows what the sheet showed: rows 2 (hidden by hand), 3 and 5 (the filter turned away closed ones... rows 3 and 5)
	want := keys(g.HiddenRows(NewEval(g)))
	if got := keys(back.HiddenAxis("r")); !reflect.DeepEqual(got, want) {
		t.Fatalf("hidden rows %v want %v", got, want)
	}
	if got := keys(back.HiddenAxis("c")); !reflect.DeepEqual(got, []int{1}) {
		t.Fatalf("hidden columns %v", got)
	}
	var rows, cols []Group
	for _, x := range back.Groups {
		if x.Ax == "r" {
			rows = append(rows, x)
		} else {
			cols = append(cols, x)
		}
	}
	if !reflect.DeepEqual(rows, []Group{{"r", 2, 4, false}, {"r", 3, 3, false}}) || !reflect.DeepEqual(cols, []Group{{"c", 0, 1, false}}) {
		t.Fatalf("groups %+v", back.Groups)
	}
}

func exportSheet() *Grid {
	g := grid(map[string]string{"A1": "Item", "B1": "Cost", "A2": "Pump", "B2": "12.5", "B3": "=B2*2", "A4": "a \"quoted\"\ttab", "C1": "TRUE"})
	g.Cells["A1"].F = &Format{B: true, Bg: "#ffec99", Fg: "#c92a2a"}
	g.Cells["B2"].F = &Format{Fmt: "$#,##0.00"}
	g.Merges = []Merge{{R1: 5, C1: 0, R2: 5, C2: 2}}
	g.Cells["A6"] = &Cell{V: "Merged title"}
	g.Apply(Op{T: "hide", Axis: "r", At: 1, N: 1})
	g.Apply(Op{T: "hide", Axis: "c", At: 2, N: 1})
	return g
}

func TestExportFormats(t *testing.T) {
	g := exportSheet()
	tsv, err := g.TSV()
	if err != nil || !bytes.Contains(tsv, []byte("Pump\t$12.50")) || bytes.Contains(tsv, []byte("\"")) && !bytes.Contains(tsv, []byte(`a "quoted" tab`)) {
		t.Fatalf("tsv %q %v", tsv, err)
	}
	h, _ := g.HTML("Budget")
	hs := string(h)
	if !strings.Contains(hs, "font-weight:bold") || !strings.Contains(hs, "background:#ffec99") || !strings.Contains(hs, `colspan="2"`) || strings.Contains(hs, "Pump") || strings.Contains(hs, ">TRUE<") || !strings.Contains(hs, ">25<") {
		t.Fatalf("html: %s", hs)
	}
	p, err := g.PDF("Budget")
	if err != nil || !bytes.HasPrefix(p, []byte("%PDF-")) || len(p) < 1500 {
		t.Fatalf("pdf %d %v", len(p), err)
	}
}

func TestODSRoundTrip(t *testing.T) {
	g := exportSheet()
	g.Apply(Op{T: "addtab", ID: "t2", Name: "Other"})
	g.Apply(Op{T: "set", Tab: "t2", Cells: []SetCell{{C: "A1", V: str("=Sheet1!B2+1")}, {C: "A2", V: str(`=IF(A1>1,"big","small")`)}}})
	data, err := g.ODS()
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.HasPrefix(data, []byte("PK")) || !bytes.Contains(data[:120], []byte("mimetype")) {
		t.Fatal("not a zip led by mimetype")
	}
	back, err := FromODS(bytes.NewReader(data))
	if err != nil {
		t.Fatal(err)
	}
	if len(back.Tabs) != 1 || back.Tabs[0].Name != "Other" {
		t.Fatalf("tabs %+v", back.Tabs)
	}
	for a, want := range map[string]string{"A1": "Item", "B3": "=B2*2", "A4": "a \"quoted\"\ttab", "C1": "TRUE", "B2": "12.5"} {
		if c := back.Cells[a]; c == nil || c.V != want {
			t.Errorf("%s = %+v want %q", a, c, want)
		}
	}
	if back.Tabs[0].Cells["A1"].V != "=Sheet1!B2+1" || back.Tabs[0].Cells["A2"].V != `=IF(A1>1,"big","small")` {
		t.Fatalf("formulas %+v %+v", back.Tabs[0].Cells["A1"], back.Tabs[0].Cells["A2"])
	}
	if len(back.Merges) != 1 || back.Merges[0] != (Merge{R1: 5, C1: 0, R2: 5, C2: 2}) {
		t.Fatalf("merges %+v", back.Merges)
	}
	if got := keys(back.HiddenAxis("r")); len(got) != 1 || got[0] != 1 {
		t.Fatalf("hidden rows %v", got)
	}
	if got := keys(back.HiddenAxis("c")); len(got) != 1 || got[0] != 2 {
		t.Fatalf("hidden cols %v", got)
	}
}

func TestXLSXFreeAngleRotation(t *testing.T) {
	for _, rot := range []int{45, -30, 90, -90, 1, -1} {
		g := grid(map[string]string{"A1": "x"})
		g.Cells["A1"].F = &Format{Rot: rot}
		b, err := g.XLSX()
		if err != nil {
			t.Fatal(err)
		}
		back, err := FromXLSX(bytes.NewReader(b))
		if err != nil {
			t.Fatal(err)
		}
		if f := back.Cells["A1"].F; f == nil || f.Rot != rot {
			t.Fatalf("angle %d came back %+v", rot, f)
		}
	}
	var k Kind
	v := "x"
	bad := Op{T: "set", Cells: []SetCell{{C: "A1", V: &v, F: json.RawMessage(`{"rot":120}`)}}}
	if _, err := k.Apply(grid(nil).String(), opJSON(t, bad)); err == nil {
		t.Fatal("an angle past 90 is refused")
	}
}

// Conditional formatting and data validation go into the file and come back out of it.
func TestXLSXRulesRoundTrip(t *testing.T) {
	g := grid(map[string]string{"A1": "5", "A2": "50", "B1": "x", "C1": "yes"})
	g.Cond = []CondRule{
		{ID: "r1", Range: "A1:A9", Kind: "gt", V1: "10", Look: &Format{Bg: "#ffc9c9", Fg: "#c92a2a", B: true}},
		{ID: "r2", Range: "A1:A9", Kind: "between", V1: "1", V2: "5", Look: &Format{Bg: "#b2f2bb"}},
		{ID: "r3", Range: "B1:B9", Kind: "contains", V1: "x", Look: &Format{I: true}},
		{ID: "r4", Range: "A1:A9", Kind: "scale", Scale: []Stop{{K: "min", C: "#ffffff"}, {K: "max", C: "#2f9e44"}}},
		{ID: "r5", Range: "D1:D9", Kind: "formula", V1: "=$A1>3", Look: &Format{Bg: "#fff3bf"}},
	}
	g.Valid = []Valid{
		{ID: "v1", Range: "C1:C9", Kind: "list", Items: []string{"yes", "no", "maybe"}, Strict: true},
		{ID: "v2", Range: "A1:A9", Kind: "number", Op: "between", V1: "0", V2: "100", Strict: true},
		{ID: "v3", Range: "E1:E9", Kind: "listrange", V1: "=A1:A2"},
	}
	data, err := g.XLSX()
	if err != nil {
		t.Fatal(err)
	}
	back, err := FromXLSX(bytes.NewReader(data))
	if err != nil {
		t.Fatal(err)
	}
	kinds := map[string]CondRule{}
	for _, c := range back.Cond {
		kinds[c.Kind+"|"+c.Range] = c
	}
	if c := kinds["gt|A1:A9"]; c.V1 != "10" || c.Look == nil || c.Look.Bg != "#ffc9c9" || !c.Look.B || c.Look.Fg != "#c92a2a" {
		t.Fatalf("gt rule: %+v %+v", c, c.Look)
	}
	if c := kinds["between|A1:A9"]; c.V1 != "1" || c.V2 != "5" {
		t.Fatalf("between: %+v", c)
	}
	if c := kinds["contains|B1:B9"]; c.V1 != "x" || c.Look == nil || !c.Look.I {
		t.Fatalf("contains: %+v", c)
	}
	if c := kinds["scale|A1:A9"]; len(c.Scale) != 2 || c.Scale[1].C != "#2f9e44" || c.Scale[0].C != "#ffffff" {
		t.Fatalf("scale: %+v", c)
	}
	if c := kinds["formula|D1:D9"]; c.V1 != "=$A1>3" {
		t.Fatalf("formula: %+v", c)
	}
	if len(back.Valid) != 3 {
		t.Fatalf("validations: %+v", back.Valid)
	}
	got := map[string]Valid{}
	for _, v := range back.Valid {
		got[v.Kind] = v
	}
	if v := got["list"]; len(v.Items) != 3 || v.Items[2] != "maybe" || !v.Strict {
		t.Fatalf("list: %+v", v)
	}
	if v := got["number"]; v.Op != "between" || v.V1 != "0" || v.V2 != "100" {
		t.Fatalf("number: %+v", v)
	}
	if v := got["listrange"]; v.V1 != "=A1:A2" {
		t.Fatalf("listrange: %+v", v)
	}
}

func TestXLSXChartsTravel(t *testing.T) {
	g := grid(map[string]string{"A1": "Month", "B1": "Sales", "C1": "Cost", "A2": "Jan", "B2": "5", "C2": "3", "A3": "Feb", "B3": "8", "C3": "4", "A4": "Mar", "B4": "6", "C4": "2"})
	g.Charts = []Chart{
		{ID: "c1", Type: "bar", Title: "Sales and cost", Range: "A1:C4", Colors: []string{"#1c7ed6", "#d9480f"}},
		{ID: "c2", Type: "pie", Range: "A1:B4"},
		{ID: "c3", Type: "stackarea", Range: "A1:C4"},
		{ID: "c4", Type: "tree", Range: "A1:B4"}, // Excel has no such chart here, so it stays out of the file
	}
	data, err := g.XLSX()
	if err != nil {
		t.Fatal(err)
	}
	back, err := FromXLSX(bytes.NewReader(data))
	if err != nil {
		t.Fatal(err)
	}
	if len(back.Charts) != 3 {
		t.Fatalf("charts after a round trip: %+v", back.Charts)
	}
	for i, want := range []Chart{{Type: "bar", Range: "A1:C4", Title: "Sales and cost"}, {Type: "pie", Range: "A1:B4"}, {Type: "stackarea", Range: "A1:C4"}} {
		got := back.Charts[i]
		if got.Type != want.Type || got.Range != want.Range || got.Title != want.Title {
			t.Fatalf("chart %d: got %+v want %+v", i, got, want)
		}
	}
	if c := back.Charts[0]; len(c.Colors) < 2 || c.Colors[0] != "#1c7ed6" || c.Colors[1] != "#d9480f" {
		t.Fatalf("series colors lost: %+v", c.Colors)
	}
}

func TestXLSXPicturesTravel(t *testing.T) {
	// a 1x1 png
	png := "iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAYAAAAfFcSJAAAADUlEQVR42mP8z8BQDwAEhQGAhKmMIQAAAABJRU5ErkJggg=="
	img := `=IMAGE("data:image/png;base64,` + png + `")`
	g := grid(map[string]string{"A1": "Logo", "B2": img, "C3": `=IMAGE("https://example.com/a.png")`})
	data, err := g.XLSX()
	if err != nil {
		t.Fatal(err)
	}
	back, err := FromXLSX(bytes.NewReader(data))
	if err != nil {
		t.Fatal(err)
	}
	if got := back.Cells["B2"]; got == nil || got.V != img {
		t.Fatalf("the picture on B2 did not come back: %+v", got)
	}
	if got := back.Cells["A1"]; got == nil || got.V != "Logo" {
		t.Fatalf("A1 changed: %+v", got)
	}
	if got := back.Cells["C3"]; got == nil || got.V != `=IMAGE("https://example.com/a.png")` {
		t.Fatalf("an address picture changed: %+v", got)
	}
	// a cell that holds something keeps it when a picture sits on it
	if ext, _, ok := pictureOf(`=IMAGE("data:image/svg+xml;base64,AAAA")`); !ok || ext != ".svg" {
		t.Fatal("an svg is a picture the file carries")
	}
}
