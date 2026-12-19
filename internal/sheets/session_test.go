package sheets

import (
	"strconv"
	"strings"
	"testing"
)

func shapeOf(g *Grid) string {
	return `{"rows":` + strconv.Itoa(g.Rows) + `,"cols":` + strconv.Itoa(g.Cols) + `}`
}

func compactOf(g *Grid) string {
	var b strings.Builder
	for k, c := range g.Cells {
		b.WriteString(string(sepField) + k + string(sepField) + c.V + string(sepRecord))
	}
	return b.String()
}

// A session answers every cell the way the whole sheet worked out at once does, before and after a patch.
func TestSessionMatchesFormulaValues(t *testing.T) {
	g := perfSheet()
	g.Cells["H1"] = &Cell{V: "=SEQUENCE(3,2)"}
	g.Cells["J1"] = &Cell{V: "=SUM(H1:I3)"}
	s, _ := Open(shapeOf(g), compactOf(g))
	check := func() {
		want := FormulaValues(s.root)
		for a, v := range want {
			e := Val{K: v.K, N: v.N, S: v.S}
			got := s.Get("", a)
			var exp string
			switch e.K {
			case 'n':
				exp = "n" + strconv.FormatFloat(e.N, 'g', -1, 64)
			case 's':
				exp = "s" + e.S
			case 'b':
				exp = "b" + map[bool]string{true: "1", false: "0"}[e.N != 0]
			case 'e':
				exp = "e" + e.S
			}
			if got != exp {
				t.Fatalf("%s: session %q, whole sheet %q", a, got, exp)
			}
		}
	}
	check()
	if s.Spills() != 5 {
		t.Errorf("spills = %d", s.Spills())
	}
	s.Patch(string(sepField) + "A5" + string(sepField) + "100" + string(sepRecord) + string(sepField) + "H1" + string(sepField) + string(sepRecord))
	if s.Get("", "B5") != "n200" || s.Get("", "C5") != "n"+strconv.Itoa(2*(1+2+3+4)+200) || s.Spills() != 0 {
		t.Errorf("after patch B5=%s C5=%s spills=%d", s.Get("", "B5"), s.Get("", "C5"), s.Spills())
	}
	check()
}

func TestCompactEscapes(t *testing.T) {
	s, _ := Open(`{"rows":10,"cols":10}`, string(sepField)+"A1"+string(sepField)+"x"+string(escOne)+"2y"+string(escOne)+"1z"+string(escOne)+"0"+string(sepRecord))
	if got := s.root.Cells["A1"].V; got != "x\x1fy\x1ez\x1d" {
		t.Errorf("got %q", got)
	}
}

func BenchmarkSessionOpenAndPaint(b *testing.B) {
	g := perfSheet()
	for k := range g.Cells {
		if k[0] == 'F' {
			delete(g.Cells, k)
		}
	}
	text := compactOf(g)
	b.ReportAllocs()
	for i := 0; i < b.N; i++ {
		s, _ := Open(shapeOf(g), text)
		for r := 1; r <= 50; r++ {
			for _, c := range "ABCD" {
				s.Get("", string(c)+strconv.Itoa(r))
			}
		}
	}
}

func BenchmarkSessionEdit(b *testing.B) {
	g := perfSheet()
	for k := range g.Cells {
		if k[0] == 'F' {
			delete(g.Cells, k)
		}
	}
	s, _ := Open(shapeOf(g), compactOf(g))
	b.ReportAllocs()
	for i := 0; i < b.N; i++ {
		s.Patch(string(sepField) + "A3" + string(sepField) + strconv.Itoa(i) + string(sepRecord))
		for r := 1; r <= 50; r++ {
			for _, c := range "ABCD" {
				s.Get("", string(c)+strconv.Itoa(r))
			}
		}
	}
}

func BenchmarkSessionOpenOnly(b *testing.B) {
	g := perfSheet()
	text := compactOf(g)
	b.ReportAllocs()
	for i := 0; i < b.N; i++ {
		Open(shapeOf(g), text)
	}
}

// A session works across tabs: a formula on the first tab reads a tab by name, and an edit to that tab reaches it.
func TestSessionTabs(t *testing.T) {
	f, r := string(sepField), string(sepRecord)
	s, err := Open(`{"rows":5,"cols":5,"tabs":[{"id":"t2","name":"Data","rows":5,"cols":5}]}`, f+"A1"+f+"=Data!A1*2"+r+"t2"+f+"A1"+f+"5"+r)
	if err != nil {
		t.Fatal(err)
	}
	if got := s.Get("", "A1"); got != "n10" {
		t.Fatalf("A1 = %q", got)
	}
	s.Patch("t2" + f + "A1" + f + "7" + r)
	if got := s.Get("", "A1"); got != "n14" {
		t.Fatalf("after patch A1 = %q", got)
	}
	if got := s.GetMany("", "A1 B1"); got != "n14"+r+r {
		t.Fatalf("many = %q", got)
	}
}
