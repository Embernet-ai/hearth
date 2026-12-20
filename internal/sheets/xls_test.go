//go:build !(js && wasm)

package sheets

import (
	"os"
	"strings"
	"testing"
)

// sample.xls was made by saving an exported Hearth sheet as Excel 97 to 2003 in LibreOffice Calc.
func TestFromXLS(t *testing.T) {
	fh, err := os.Open("testdata/sample.xls")
	if err != nil {
		t.Fatal(err)
	}
	defer fh.Close()
	g, err := FromXLS(fh)
	if err != nil {
		t.Fatal(err)
	}
	if g.Name != "Sheet1" || len(g.Tabs) != 1 || g.Tabs[0].Name != "Second" || g.Tabs[0].Cells["A1"].V != "two" {
		t.Fatalf("tabs: %q %+v", g.Name, g.Tabs)
	}
	for a, want := range map[string]string{"A1": "Item", "B2": "1234.567", "C2": "44927", "B3": "0.125", "A2": "Pump"} {
		if c := g.Cells[a]; c == nil || c.V != want {
			t.Errorf("%s = %+v, want %q (the number itself, not the text its format draws)", a, c, want)
		}
	}
	if c := g.Cells["B4"]; c == nil || c.V != "2469.134" {
		t.Errorf("B4 = %+v, want the value of =B2*2", c)
	}
	if f := g.Cells["A1"].F; f == nil || !f.B || f.Al != "c" {
		t.Errorf("A1 format %+v", f)
	}
	if f := g.Cells["B2"].F; f == nil || !f.I || !strings.Contains(f.Fmt, "$") {
		t.Errorf("B2 format %+v", f)
	}
	if f := g.Cells["B3"].F; f == nil || f.Fmt != "0.0%" {
		t.Errorf("B3 format %+v", f)
	}
	if f := g.Cells["C2"].F; f == nil || !strings.Contains(strings.ToLower(f.Fmt), "yyyy") {
		t.Errorf("C2 format %+v", f)
	}
	if f := g.Cells["A4"].F; f == nil || f.Hr != "https://example.com/a" {
		t.Errorf("A4 link %+v", f)
	}
	if f := g.Cells["A5"].F; f == nil || f.Rot != 45 || f.Wr != "wrap" {
		t.Errorf("A5 format %+v", f)
	}
	if len(g.Merges) != 1 || g.Merges[0] != (Merge{R1: 5, C1: 0, R2: 5, C2: 2}) {
		t.Errorf("merges %+v", g.Merges)
	}
}

func TestFromXLSRefusesNonXLS(t *testing.T) {
	if _, err := FromXLS(strings.NewReader("not an excel file")); err == nil {
		t.Fatal("read a text file as a workbook")
	}
}

func TestTabColorAndLinksRoundTrip(t *testing.T) {
	g := grid(map[string]string{"A1": "site", "A2": "x"})
	g.Cells["A1"].F = &Format{Hr: "https://example.com/x", B: true}
	g.Cells["A2"].F = &Format{Hr: "#Other"}
	if err := g.Apply(Op{T: "tabcolor", Color: "#2f9e44"}); err != nil {
		t.Fatal(err)
	}
	if g.Color != "#2f9e44" {
		t.Fatalf("color %q", g.Color)
	}
	if err := g.Apply(Op{T: "tabcolor", Color: "green"}); err == nil {
		t.Error("a color that is not #rrggbb was taken")
	}
	b, err := g.XLSX()
	if err != nil {
		t.Fatal(err)
	}
	back, err := FromXLSX(strings.NewReader(string(b)))
	if err != nil {
		t.Fatal(err)
	}
	if back.Color != "#2f9e44" {
		t.Errorf("tab color after xlsx: %q", back.Color)
	}
	if f := back.Cells["A1"].F; f == nil || f.Hr != "https://example.com/x" || !f.B {
		t.Errorf("A1 link after xlsx: %+v", f)
	}
	if f := back.Cells["A2"].F; f == nil || f.Hr != "#Other" {
		t.Errorf("A2 link after xlsx: %+v", f)
	}
}

func TestLinkAndChipFormatsAreChecked(t *testing.T) {
	g := New()
	for _, f := range []string{`{"hr":"javascript:alert(1)"}`, `{"chip":"robot"}`} {
		err := g.Apply(Op{T: "set", Cells: []SetCell{{C: "A1", V: str("x"), F: []byte(f)}}})
		if err == nil {
			t.Errorf("%s was taken", f)
		}
	}
	if err := g.Apply(Op{T: "set", Cells: []SetCell{{C: "A1", V: str("Ann"), F: []byte(`{"hr":"mailto:ann@x.org","chip":"person"}`)}}}); err != nil {
		t.Fatal(err)
	}
}
