//go:build !(js && wasm)

package sheets

import (
	"bytes"
	"math"
	"strings"

	"github.com/go-pdf/fpdf"
	"golang.org/x/image/font/gofont/gobold"
	"golang.org/x/image/font/gofont/goregular"
)

// themeColors is the palette a sheet's charts and timeline cards draw from.
func (g *Grid) themeColors() []string {
	if g.Settings != nil && g.Settings.Theme != nil && len(g.Settings.Theme.Colors) > 0 {
		return g.Settings.Theme.Colors
	}
	return tlDefaultColors
}

// slicerSummary says what a slicer lets through, as a line of print.
func (e *Eval) slicerSummary(s Slicer) string {
	b, ok := s.block()
	head := ""
	if ok {
		head = Display(e.Cell(Addr(b.r1, s.Crit.Col)), nil)
	}
	if head == "" {
		head = ColName(s.Crit.Col)
	}
	title := s.Title
	if title == "" {
		title = head
	}
	what := "shows every value"
	switch {
	case s.Crit.Kind != "":
		what = "filters by condition: " + s.Crit.Kind + " " + strings.TrimSpace(s.Crit.V1+" "+s.Crit.V2)
	case len(s.Crit.Hide) > 0:
		what = "hides " + strings.Join(s.Crit.Hide, ", ")
	}
	return title + " (column " + head + " of " + s.Range + "): " + what
}

// drawTimeline draws a laid out timeline on the page at (x, y), scaled to width w, and answers the height it took.
func drawTimeline(pdf *fpdf.Fpdf, l TLLayout, x, y, w float64) float64 {
	if l.Width <= 0 || len(l.Cards) == 0 {
		pdf.SetFont("Go", "", 9)
		pdf.SetTextColor(90, 90, 90)
		pdf.Text(x, y+10, "No card has a start date yet.")
		return 16
	}
	k := math.Min(1, w/l.Width)
	if k < 0.05 {
		k = 0.05
	}
	size := math.Max(5, 9*k+2)
	pdf.SetFont("Go", "", size)
	for _, t := range l.Ticks {
		tx := x + t.X*k
		if tx > x+w {
			break
		}
		pdf.SetDrawColor(222, 226, 230)
		pdf.Line(tx, y+14*k+4, tx, y+l.Height*k)
		pdf.SetTextColor(73, 80, 87)
		pdf.Text(tx+2, y+size, printable(t.Label))
	}
	for _, c := range l.Cards {
		r, g, b, ok := hexRGB(safeFill(c.Fill))
		if !ok {
			r, g, b = 28, 126, 214
		}
		cx, cy, cw, ch := x+c.X*k, y+c.Y*k, c.W*k, c.H*k
		pdf.SetFillColor(r, g, b)
		pdf.Rect(cx, cy, cw, ch, "F")
		if textOn(c.Fill) == "#111" {
			pdf.SetTextColor(17, 17, 17)
		} else {
			pdf.SetTextColor(255, 255, 255)
		}
		t := printable(c.Title)
		for pdf.GetStringWidth(t) > cw-4 && len([]rune(t)) > 1 {
			rs := []rune(t)
			t = string(rs[:len(rs)-1])
		}
		pdf.Text(cx+2, cy+ch/2+size/3, t)
	}
	pdf.SetDrawColor(224, 49, 49)
	pdf.SetLineWidth(1)
	if tx := x + l.TodayX*k; tx <= x+w {
		pdf.Line(tx, y+14*k+4, tx, y+l.Height*k)
	}
	pdf.SetLineWidth(0.5)
	return l.Height*k + 6
}

// TimelinePDF is one timeline as a page of its own.
func (root *Grid) TimelinePDF(id string) ([]byte, error) {
	tab, tl, ok := root.timelineByID(id)
	if !ok {
		return nil, ErrBad
	}
	ts := &tabSet{root: root, ev: map[*Grid]*Eval{}}
	e := ts.eval(tab)
	l := tab.TimelineLayout(e, tl, int(math.Floor(serial(e.now()))), root.themeColors())
	pdf := fpdf.New("L", "pt", "A4", "")
	pdf.AddUTF8FontFromBytes("Go", "", goregular.TTF)
	pdf.AddUTF8FontFromBytes("Go", "B", gobold.TTF)
	pdf.SetAutoPageBreak(false, 0)
	pdf.AddPage()
	pw, _ := pdf.GetPageSize()
	pdf.SetFont("Go", "B", 12)
	pdf.SetTextColor(0, 0, 0)
	pdf.Text(36, 40, printable(tl.Name))
	drawTimeline(pdf, l, 36, 52, pw-72)
	var out bytes.Buffer
	if err := pdf.Output(&out); err != nil {
		return nil, err
	}
	return out.Bytes(), nil
}

// TimelineSVGFor is one timeline as a standalone picture.
func (root *Grid) TimelineSVGFor(id string) ([]byte, error) {
	tab, tl, ok := root.timelineByID(id)
	if !ok {
		return nil, ErrBad
	}
	ts := &tabSet{root: root, ev: map[*Grid]*Eval{}}
	e := ts.eval(tab)
	return TimelineSVG(tab.TimelineLayout(e, tl, int(math.Floor(serial(e.now()))), root.themeColors()), tl.Name), nil
}

func (root *Grid) timelineByID(id string) (*Grid, Timeline, bool) {
	for _, t := range root.All() {
		for _, tl := range t.Timelines {
			if tl.ID == id {
				return t, tl, true
			}
		}
	}
	return nil, Timeline{}, false
}

// pdfExtras prints a tab's slicers and timeline views after its cells, which are what the page shows under the grid.
func pdfExtras(pdf *fpdf.Fpdf, root, g *Grid, e *Eval, title string, mg float64) {
	if len(g.Slicers) == 0 && len(g.Timelines) == 0 {
		return
	}
	pw, ph := pdf.GetPageSize()
	pdf.AddPage()
	y := mg + 8
	pdf.SetFont("Go", "B", 12)
	pdf.SetTextColor(0, 0, 0)
	pdf.Text(mg, y, printable(title+" - "+g.TabName()+" - slicers and timelines"))
	y += 22
	pdf.SetFont("Go", "", 9)
	for _, s := range g.Slicers {
		pdf.SetTextColor(33, 37, 41)
		pdf.Text(mg, y, printable("Slicer: "+e.slicerSummary(s)))
		y += 14
	}
	for _, tl := range g.Timelines {
		l := g.TimelineLayout(e, tl, int(math.Floor(serial(e.now()))), root.themeColors())
		need := l.Height*math.Min(1, (pw-2*mg)/math.Max(l.Width, 1)) + 30
		if y+need > ph-mg {
			pdf.AddPage()
			y = mg + 8
		}
		pdf.SetFont("Go", "B", 10)
		pdf.SetTextColor(0, 0, 0)
		pdf.Text(mg, y+4, printable("Timeline: "+tl.Name))
		y += 14 + drawTimeline(pdf, l, mg, y+10, pw-2*mg)
		pdf.SetFont("Go", "", 9)
	}
}
