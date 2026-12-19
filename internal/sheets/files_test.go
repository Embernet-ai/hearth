//go:build !(js && wasm)

package sheets

import (
	"bytes"
	"reflect"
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
