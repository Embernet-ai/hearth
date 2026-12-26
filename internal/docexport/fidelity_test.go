package docexport

import (
	"fmt"
	"os"
	"strings"
	"testing"
)

// OFFICEFIDELITY: a Word file opens looking the way Word showed it, and saving it writes that look back. feature.docx is made by LibreOffice from
// testdata/office/feature.fodt (the generator is mk.py there): an unknown font, a floating picture and an inline one, line spacing and a first-line
// indent, a table with a narrow and a wide column and shaded merged cells, a text box, a page number field in the footer and a landscape A4 page.

type resImgs struct{ r *Result }

func (n resImgs) Fetch(src string) ([]byte, string, bool) {
	var i int
	if _, err := fmt.Sscanf(src, "import:%d", &i); err == nil && i < len(n.r.Images) {
		return n.r.Images[i].Data, n.r.Images[i].Type, true
	}
	return nil, "", false
}

func walkNodes(n *Node, f func(*Node)) {
	f(n)
	for _, c := range n.Content {
		walkNodes(c, f)
	}
}

func readFeature(t *testing.T) *Result {
	t.Helper()
	b, err := os.ReadFile("testdata/office/feature.docx")
	if err != nil {
		t.Fatal(err)
	}
	r, err := FromDOCX(b)
	if err != nil {
		t.Fatal(err)
	}
	return r
}

type seen struct {
	images       []*Node
	fonts        map[string]bool
	centered     *Node
	table        *Node
	textBox      bool
	footer, head string
}

func survey(doc *Node) seen {
	s := seen{fonts: map[string]bool{}}
	walkNodes(doc, func(n *Node) {
		switch n.Type {
		case "image":
			s.images = append(s.images, n)
		case "table":
			if s.table == nil {
				s.table = n
			}
		case "paragraph":
			if n.str("textAlign") == "center" {
				s.centered = n
			}
		case "text":
			if strings.Contains(n.Text, "Text box content") {
				s.textBox = true
			}
			for _, m := range n.Marks {
				if m.Type == "textStyle" && m.str("fontFamily") != "" {
					s.fonts[m.str("fontFamily")] = true
				}
			}
		}
	})
	if p, ok := doc.Attrs["page"].(map[string]any); ok {
		if f, ok := p["footer"].(map[string]any); ok {
			s.footer, _ = f["text"].(string)
		}
		if h, ok := p["header"].(map[string]any); ok {
			s.head, _ = h["text"].(string)
		}
	}
	return s
}

func checkFeature(t *testing.T, label string, doc *Node) {
	t.Helper()
	s := survey(doc)
	if len(s.images) != 2 {
		t.Errorf("%s: want the floating and the inline picture, got %d", label, len(s.images))
	}
	var floating, inline bool
	for _, im := range s.images {
		w, _ := im.Attrs["width"].(string)
		if w == "" || !strings.HasSuffix(w, "%") {
			t.Errorf("%s: a picture lost its size on the line: %v", label, im.Attrs)
		}
		if im.str("wrap") == "left" || im.str("wrap") == "right" {
			floating = true
		} else {
			inline = true
		}
	}
	if !floating || !inline {
		t.Errorf("%s: want one floating and one inline picture, floating=%v inline=%v", label, floating, inline)
	}
	if !s.fonts["Zapfino Custom"] {
		t.Errorf("%s: the font the file names was dropped, fonts seen %v", label, s.fonts)
	}
	if !s.textBox {
		t.Errorf("%s: the words of the text box were dropped", label)
	}
	if s.centered == nil || s.centered.num("lineHeight", 0) < 1.45 || s.centered.num("lineHeight", 0) > 1.55 {
		t.Errorf("%s: line spacing of 1.5 was lost: %v", label, s.centered)
	} else if s.centered.num("firstLine", -1) < 0.29 || s.centered.num("firstLine", -1) > 0.31 {
		t.Errorf("%s: the first-line indent was lost: %v", label, s.centered.Attrs)
	}
	if s.table == nil {
		t.Fatalf("%s: no table", label)
	}
	// the wide column is 3.5 times the narrow one (LibreOffice stretched the table to the line, so the widths are the file's, not the 1 and 3.5 inches typed)
	var narrow, wide float64
	walkNodes(s.table, func(n *Node) {
		if n.Type != "tableCell" {
			return
		}
		if cw, ok := n.Attrs["colwidth"].([]any); ok && len(cw) == 1 {
			if narrow == 0 {
				narrow = cw[0].(float64)
			} else if wide == 0 {
				wide = cw[0].(float64)
			}
		}
		if n.Attrs["shade"] == nil {
			t.Errorf("%s: a cell lost its shading: %v", label, n.Attrs)
		}
	})
	if narrow <= 0 || wide/narrow < 3.3 || wide/narrow > 3.7 {
		t.Errorf("%s: column widths were lost: narrow %v wide %v px", label, narrow, wide)
	}
	if strings.Contains(s.footer, "{page}1") || strings.Contains(s.head, "{page}1") || !strings.Contains(s.footer, "{pages}") {
		t.Errorf("%s: a page field was read with its stored answer: header %q footer %q", label, s.head, s.footer)
	}
}

func TestDocxFidelityRead(t *testing.T) {
	checkFeature(t, "read", readFeature(t).Doc)
}

// opening and saving must not change what the file looks like: read the exported file again and the same things are there.
func TestDocxFidelityRoundTrip(t *testing.T) {
	r := readFeature(t)
	out, err := DOCX(r.Doc, "feature", resImgs{r})
	if err != nil {
		t.Fatal(err)
	}
	r2, err := FromDOCX(out)
	if err != nil {
		t.Fatal(err)
	}
	checkFeature(t, "round trip", r2.Doc)
}
