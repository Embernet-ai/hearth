//go:build !(js && wasm)

package sheets

import (
	"bytes"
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
