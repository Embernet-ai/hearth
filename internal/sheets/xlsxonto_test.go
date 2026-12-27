//go:build !(js && wasm)

package sheets

import (
	"bytes"
	"os"
	"testing"
)

func TestXLSXOntoLeavesAnUntouchedFileAlone(t *testing.T) {
	cur, err := os.ReadFile("testdata/office/py.xlsx")
	if err != nil {
		t.Fatal(err)
	}
	g, err := FromXLSX(bytes.NewReader(cur))
	if err != nil {
		t.Fatal(err)
	}
	g, err = Parse(g.String()) // stored and read back, as the server does
	if err != nil {
		t.Fatal(err)
	}
	out, err := g.XLSXOnto(cur)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(out, cur) {
		t.Fatal("a workbook nobody changed was rewritten")
	}
	g.Cells["A2"].V = "Edited"
	out, err = g.XLSXOnto(cur)
	if err != nil {
		t.Fatal(err)
	}
	if bytes.Equal(out, cur) {
		t.Fatal("an edit was not written")
	}
	back, err := FromXLSX(bytes.NewReader(out))
	if err != nil || back.Cells["A2"] == nil || back.Cells["A2"].V != "Edited" || back.Cells["B6"] == nil || back.Cells["B6"].V != "500" {
		t.Fatalf("read back: %v %+v", err, back.Cells["A2"])
	}
	// and the file written is itself left alone the next time it is saved untouched
	g2, _ := FromXLSX(bytes.NewReader(out))
	out2, _ := g2.XLSXOnto(out)
	if !bytes.Equal(out2, out) {
		t.Fatal("the second save rewrote the file")
	}
}
