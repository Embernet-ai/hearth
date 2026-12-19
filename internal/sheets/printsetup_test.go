//go:build !(js && wasm)

package sheets

import (
	"bytes"
	"os"
	"regexp"
	"strconv"
	"testing"
)

func pdfPages(t *testing.T, g *Grid) (int, []byte) {
	t.Helper()
	b, err := g.PDF("Budget")
	if err != nil {
		t.Fatal(err)
	}
	m := regexp.MustCompile(`/Count (\d+)`).FindSubmatch(b)
	if m == nil {
		t.Fatalf("no page count in %d bytes", len(b))
	}
	n, _ := strconv.Atoi(string(m[1]))
	return n, b
}

func TestPrintSetup(t *testing.T) {
	cells := map[string]string{}
	for r := 1; r <= 120; r++ {
		for _, c := range []string{"A", "B", "C", "D"} {
			cells[c+strconv.Itoa(r)] = "cell " + c + strconv.Itoa(r)
		}
	}
	g := grid(cells)
	g.W = map[string]int{"A": 400, "B": 400, "C": 400, "D": 400}
	base, _ := pdfPages(t, g)
	g.Print = &PrintSetup{Orient: "p", Paper: "letter", Fit: "width"}
	fit, b := pdfPages(t, g)
	if !bytes.HasPrefix(b, []byte("%PDF-")) || fit >= base {
		t.Fatalf("fit to width should give fewer pages than the 4 wide bands: %d against %d", fit, base)
	}
	g.Print = &PrintSetup{Pct: 50, Margins: "narrow", NoGrid: true, Numbers: true, Header: "{title} - {tab}", Repeat: true}
	g.Fr = 1
	half, _ := pdfPages(t, g)
	if half >= base {
		t.Fatalf("half size should give fewer pages: %d against %d", half, base)
	}
	if out := os.Getenv("PDF_OUT"); out != "" {
		g2 := grid(map[string]string{"A1": "Quarterly report across four columns", "A2": "Item", "B2": "Q1", "C2": "Q2", "D2": "Q3", "A3": "Pumps", "B3": "10", "C3": "12", "D3": "14", "A4": "Tall merged cell over two rows", "B4": "x"})
		g2.Merges = []Merge{{R1: 0, C1: 0, R2: 0, C2: 3}, {R1: 3, C1: 0, R2: 4, C2: 0}}
		g2.Cells["A1"].F = &Format{B: true, Bg: "#ffec99", Al: "c"}
		g2.Cells["A3"].F = &Format{Bb: "thick #c92a2a"}
		g2.Print = &PrintSetup{Orient: "p", Numbers: true, Header: "{title} - {tab}"}
		b, err := g2.PDF("Budget")
		if err != nil {
			t.Fatal(err)
		}
		_ = os.WriteFile(out, b, 0o644)
	}
	var k Kind
	if _, err := k.Apply(grid(nil).String(), opJSON(t, Op{T: "print", PrintSetup: &PrintSetup{Paper: "tabloid"}})); err == nil {
		t.Fatal("an unknown paper is refused")
	}
	body, err := k.Apply(grid(nil).String(), opJSON(t, Op{T: "print", PrintSetup: &PrintSetup{Orient: "p", Paper: "legal"}}))
	if err != nil {
		t.Fatal(err)
	}
	if back, _ := Parse(body); back.Print == nil || back.Print.Paper != "legal" {
		t.Fatalf("print setup kept: %+v", back.Print)
	}
}
