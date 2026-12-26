package slides

import (
	"os"
	"strings"
	"testing"
)

// OFFICEFIDELITY: a PowerPoint deck opens in the colours PowerPoint drew it in. feature.pptx is made by LibreOffice from testdata/office/feature.fodp
// (generator mk.py): shapes, a table and a line coloured by theme slots (accent 1 and a darker shade of it), a run that links to a web address, and
// text in a font Hearth does not ship.

func readDeck(t *testing.T) *Deck {
	t.Helper()
	b, err := os.ReadFile("testdata/office/feature.pptx")
	if err != nil {
		t.Fatal(err)
	}
	d, _, err := FromPPTX(b)
	if err != nil {
		t.Fatal(err)
	}
	return d
}

func checkDeck(t *testing.T, label string, d *Deck) {
	t.Helper()
	if len(d.Slides) != 2 {
		t.Fatalf("%s: want 2 slides, got %d", label, len(d.Slides))
	}
	var ell, title *El
	for i := range d.Slides[0].Els {
		e := &d.Slides[0].Els[i]
		if e.T == "ellipse" {
			ell = e
		}
		if strings.HasPrefix(e.Text, "Title") {
			title = e
		}
	}
	if ell == nil {
		t.Fatalf("%s: the ellipse is gone", label)
	}
	if ell.Fill == "" || ell.Stroke == "" {
		t.Errorf("%s: a shape coloured by a theme slot lost its fill or its outline: fill %q stroke %q", label, ell.Fill, ell.Stroke)
	}
	if ell.Stroke != "" && ell.Stroke == ell.Fill {
		t.Errorf("%s: the outline is the darker shade of the fill, got %q for both", label, ell.Fill)
	}
	if title == nil || title.Font != "Zapfino Custom" {
		t.Errorf("%s: the title's font was dropped: %+v", label, title)
	}
	linked := false
	for _, e := range d.Slides[1].Els {
		for _, r := range e.Runs {
			if r.Link == "https://example.com/" {
				linked = true
			}
		}
	}
	if !linked {
		t.Errorf("%s: the link on a word of the second slide was dropped", label)
	}
	var tbl *El
	for i := range d.Slides[0].Els {
		if d.Slides[0].Els[i].T == "table" {
			tbl = &d.Slides[0].Els[i]
		}
	}
	if tbl == nil || !strings.Contains(tbl.Tbl, `"fl"`) {
		t.Errorf("%s: the table lost its cell colours: %v", label, tbl)
	}
}

func TestPptxFidelityRead(t *testing.T) { checkDeck(t, "read", readDeck(t)) }

func TestPptxFidelityRoundTrip(t *testing.T) {
	d := readDeck(t)
	out, err := d.PPTX()
	if err != nil {
		t.Fatal(err)
	}
	d2, _, err := FromPPTX(out)
	if err != nil {
		t.Fatal(err)
	}
	checkDeck(t, "round trip", d2)
}
