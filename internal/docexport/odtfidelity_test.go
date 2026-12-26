package docexport

import (
	"os"
	"testing"
)

// OFFICEFIDELITY: an OpenDocument text file opens the way LibreOffice showed it. feature.odt is made from testdata/office/feature.fodt.
func TestOdtFidelityRead(t *testing.T) {
	b, err := os.ReadFile("testdata/office/feature.odt")
	if err != nil {
		t.Fatal(err)
	}
	r, err := FromODT(b)
	if err != nil {
		t.Fatal(err)
	}
	var heading, quote *Node
	walkNodes(r.Doc, func(n *Node) {
		if n.Type == "heading" && heading == nil {
			heading = n
		}
		if n.Type == "paragraph" && n.Attrs["pb"] != nil {
			quote = n
		}
	})
	if heading == nil || heading.num("level", 0) != 1 {
		t.Errorf("a paragraph in the Heading 1 style was not read as a heading")
	}
	if quote == nil {
		t.Errorf("the left border of the quote was lost")
	}
	s := survey(r.Doc)
	if !s.fonts["Zapfino Custom"] {
		t.Errorf("the font the file names was dropped: %v", s.fonts)
	}
	if len(s.images) != 2 {
		t.Fatalf("want 2 pictures, got %d", len(s.images))
	}
	for _, im := range s.images {
		if w, _ := im.Attrs["width"].(string); w == "" {
			t.Errorf("a picture lost its size on the line: %v", im.Attrs)
		}
	}
	if s.centered == nil || s.centered.num("lineHeight", 0) < 1.45 || s.centered.num("lineHeight", 0) > 1.55 || s.centered.num("firstLine", -1) < 0.29 || s.centered.num("firstLine", -1) > 0.31 {
		t.Errorf("line spacing or the first-line indent was lost: %v", s.centered)
	}
	var narrow, wide float64
	walkNodes(s.table, func(n *Node) {
		if cw, ok := n.Attrs["colwidth"].([]any); ok && n.Type == "tableCell" && len(cw) == 1 {
			if narrow == 0 {
				narrow = cw[0].(float64)
			} else if wide == 0 {
				wide = cw[0].(float64)
			}
		}
	})
	if narrow <= 0 || wide/narrow < 3.3 || wide/narrow > 3.7 {
		t.Errorf("column widths were lost: %v %v", narrow, wide)
	}
}
