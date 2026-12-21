package slides

import (
	"bytes"
	"fmt"
	"image"
	_ "image/gif" // pictures in a deck may be gif, jpeg or png
	_ "image/jpeg"
	_ "image/png"
	"math"
	"strings"

	"github.com/go-pdf/fpdf"
	"golang.org/x/image/font/gofont/gobold"
	"golang.org/x/image/font/gofont/gobolditalic"
	"golang.org/x/image/font/gofont/goitalic"
	"golang.org/x/image/font/gofont/goregular"
)

// pxPt is a pixel of the slide in PDF points: the page is the slide at 96 dots to the inch.
const pxPt = 0.75

type pdfDraw struct {
	pdf  *fpdf.Fpdf
	nImg int
}

func rgb(c, def string) (int, int, int) {
	if !colorRE.MatchString(c) {
		c = def
	}
	var r, g, b int
	fmt.Sscanf(c[1:], "%02x%02x%02x", &r, &g, &b)
	return r, g, b
}

// PDF writes the deck as a PDF file: one page per slide, the slide's own size, with its background, master, text, shapes, lines, connectors, tables,
// charts (as tables) and pictures. The text is real text, so the file can be searched and selected.
func (d *Deck) PDF(title string) ([]byte, error) {
	if len(d.Slides) == 0 {
		return nil, fmt.Errorf("the deck has no slides")
	}
	w, h := d.W, d.H
	if w <= 0 || h <= 0 {
		w, h = Width, Height
	}
	pdf := fpdf.NewCustom(&fpdf.InitType{OrientationStr: "L", UnitStr: "pt", Size: fpdf.SizeType{Wd: float64(w) * pxPt, Ht: float64(h) * pxPt}})
	pdf.AddUTF8FontFromBytes("Go", "", goregular.TTF)
	pdf.AddUTF8FontFromBytes("Go", "B", gobold.TTF)
	pdf.AddUTF8FontFromBytes("Go", "I", goitalic.TTF)
	pdf.AddUTF8FontFromBytes("Go", "BI", gobolditalic.TTF)
	pdf.SetTitle(title, true)
	pdf.SetMargins(0, 0, 0)
	pdf.SetAutoPageBreak(false, 0)
	o := &pdfDraw{pdf: pdf}
	for i, sl := range d.Slides {
		pdf.AddPage()
		bgs := sl
		if sl.Bg == "" && sl.Bg2 == "" && sl.BgImg == "" && d.Master != nil {
			bgs = *d.Master
		}
		o.background(bgs, w, h)
		if d.Master != nil {
			for _, e := range d.Master.Els {
				e.Text = strings.ReplaceAll(e.Text, "{n}", fmt.Sprint(i+1))
				e.Runs = nil
				o.el(e, i+1)
			}
		}
		for _, e := range sl.Els {
			o.el(e, i+1)
		}
	}
	var buf bytes.Buffer
	if err := pdf.Output(&buf); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

func (o *pdfDraw) background(s Slide, w, h int) {
	p := o.pdf
	W, H := float64(w)*pxPt, float64(h)*pxPt
	r, g, b := rgb(s.Bg, "#ffffff")
	if s.Bg2 != "" && (s.BgK == "linear" || s.BgK == "radial") {
		r2, g2, b2 := rgb(s.Bg2, "#ffffff")
		if s.BgK == "radial" {
			p.RadialGradient(0, 0, W, H, r, g, b, r2, g2, b2, 0.5, 0.5, 0.5, 0.5, 0.75)
		} else {
			a := s.BgA * math.Pi / 180
			dx, dy := math.Cos(a)/2, math.Sin(a)/2
			p.LinearGradient(0, 0, W, H, r, g, b, r2, g2, b2, 0.5-dx, 0.5-dy, 0.5+dx, 0.5+dy)
		}
	} else {
		p.SetFillColor(r, g, b)
		p.Rect(0, 0, W, H, "F")
	}
	if s.BgImg != "" {
		o.image(El{Src: s.BgImg, W: float64(w), H: float64(h), Cr: ""})
	}
}

func (o *pdfDraw) image(e El) {
	_, data, ok := dataURL(e.Src)
	if !ok {
		return
	}
	cfg, kind, err := image.DecodeConfig(bytes.NewReader(data))
	if err != nil || cfg.Width == 0 {
		return
	}
	typ := map[string]string{"png": "PNG", "jpeg": "JPG", "gif": "GIF"}[kind]
	if typ == "" {
		return
	}
	o.nImg++
	name := fmt.Sprintf("img%d", o.nImg)
	o.pdf.RegisterImageOptionsReader(name, fpdf.ImageOptions{ImageType: typ}, bytes.NewReader(data))
	if o.pdf.Err() {
		o.pdf.ClearError()
		return
	}
	x, y, w, h := e.X*pxPt, e.Y*pxPt, e.W*pxPt, e.H*pxPt
	// cover the box, cut to it, by the stored crop
	l, t, r, b := 0.0, 0.0, 0.0, 0.0
	if e.Cr != "" {
		fmt.Sscanf(e.Cr, "%f,%f,%f,%f", &l, &t, &r, &b)
	}
	cw, ch := 1-l-r, 1-t-b
	if cw <= 0 || ch <= 0 {
		return
	}
	iw, ih := w/cw, h/ch
	// keep the picture's own shape: fill the box and let the overflow be clipped
	ar := float64(cfg.Width) / float64(cfg.Height)
	if e.Cr == "" {
		if iw/ih > ar {
			ih = iw / ar
		} else {
			iw = ih * ar
		}
	}
	o.pdf.ClipRect(x, y, w, h, false)
	o.pdf.ImageOptions(name, x-l*iw+(w-iw*cw)/2*boolf(e.Cr == ""), y-t*ih+(h-ih*ch)/2*boolf(e.Cr == ""), iw, ih, false, fpdf.ImageOptions{ImageType: typ}, 0, "")
	o.pdf.ClipEnd()
}

func boolf(b bool) float64 {
	if b {
		return 1
	}
	return 0
}

func (o *pdfDraw) paint(e El) string {
	p := o.pdf
	style := ""
	if e.Fill != "" {
		r, g, b := rgb(e.Fill, "#ffffff")
		p.SetFillColor(r, g, b)
		style = "F"
	}
	if e.Stroke != "" && e.SW > 0 {
		r, g, b := rgb(e.Stroke, "#000000")
		p.SetDrawColor(r, g, b)
		p.SetLineWidth(e.SW * pxPt)
		style += "D"
	}
	return style
}

func (o *pdfDraw) el(e El, num int) {
	p := o.pdf
	e = mediaText(e)
	p.SetAlpha(opacity(e.Op), "Normal")
	defer p.SetAlpha(1, "Normal")
	if e.Rot != 0 {
		p.TransformBegin()
		p.TransformRotate(-e.Rot, (e.X+e.W/2)*pxPt, (e.Y+e.H/2)*pxPt)
		defer p.TransformEnd()
	}
	x, y, w, h := e.X*pxPt, e.Y*pxPt, e.W*pxPt, e.H*pxPt
	gradient := func(fn func()) bool {
		if e.GK == "" || e.Fill2 == "" || e.Fill == "" {
			return false
		}
		fn()
		return true
	}
	switch e.T {
	case "rect", "round", "ellipse":
		if gradient(func() {
			r, g, b := rgb(e.Fill, "#ffffff")
			r2, g2, b2 := rgb(e.Fill2, "#ffffff")
			if e.GK == "radial" {
				p.RadialGradient(x, y, w, h, r, g, b, r2, g2, b2, 0.5, 0.5, 0.5, 0.5, 0.75)
			} else {
				a := e.GA * math.Pi / 180
				dx, dy := math.Cos(a)/2, math.Sin(a)/2
				p.LinearGradient(x, y, w, h, r, g, b, r2, g2, b2, 0.5-dx, 0.5-dy, 0.5+dx, 0.5+dy)
			}
		}) {
			if e.Stroke != "" && e.SW > 0 {
				r, g, b := rgb(e.Stroke, "#000000")
				p.SetDrawColor(r, g, b)
				p.SetLineWidth(e.SW * pxPt)
				p.Rect(x, y, w, h, "D")
			}
		} else if st := o.paint(e); st != "" {
			switch e.T {
			case "ellipse":
				p.Ellipse(x+w/2, y+h/2, w/2, h/2, 0, st)
			case "round":
				p.RoundedRect(x, y, w, h, math.Min(w, h)*0.16, "1234", st)
			default:
				p.Rect(x, y, w, h, st)
			}
		}
	case "line", "arrow":
		x1, y1, x2, y2 := e.ConnectorEnds()
		o.stroke(e)
		p.Line(x1*pxPt, y1*pxPt, x2*pxPt, y2*pxPt)
		o.heads(e, x1, y1, x2, y2)
		return
	case "elbow", "curve":
		o.stroke(e)
		pts := e.ConnectorPath()
		if e.T == "curve" {
			p.CurveBezierCubic(pts[0][0]*pxPt, pts[0][1]*pxPt, pts[1][0]*pxPt, pts[1][1]*pxPt, pts[2][0]*pxPt, pts[2][1]*pxPt, pts[3][0]*pxPt, pts[3][1]*pxPt, "D")
		} else {
			for i := 1; i < len(pts); i++ {
				p.Line(pts[i-1][0]*pxPt, pts[i-1][1]*pxPt, pts[i][0]*pxPt, pts[i][1]*pxPt)
			}
		}
		x1, y1, x2, y2 := pts[len(pts)-2][0], pts[len(pts)-2][1], pts[len(pts)-1][0], pts[len(pts)-1][1]
		o.heads(e, pts[0][0], pts[0][1], x2, y2)
		_, _ = x1, y1
		return
	case "img":
		o.image(e)
		return
	case "table":
		o.table(e)
		return
	default:
		if pts := polyPoints(e.T, e.X, e.Y, e.W, e.H); pts != "" {
			var xy []fpdf.PointType
			for _, pt := range strings.Fields(pts) {
				var a, b float64
				fmt.Sscanf(pt, "%f,%f", &a, &b)
				xy = append(xy, fpdf.PointType{X: a * pxPt, Y: b * pxPt})
			}
			if st := o.paint(e); st != "" {
				p.Polygon(xy, st)
			}
		} else if e.T == "text" && e.Fill != "" {
			r, g, b := rgb(e.Fill, "#ffffff")
			p.SetFillColor(r, g, b)
			p.Rect(x, y, w, h, "F")
		}
	}
	if e.Text != "" || len(e.Runs) > 0 {
		o.text(e, num)
	}
}

func (o *pdfDraw) stroke(e El) {
	r, g, b := rgb(e.Stroke, "#000000")
	o.pdf.SetDrawColor(r, g, b)
	sw := e.SW
	if sw <= 0 {
		sw = 2
	}
	o.pdf.SetLineWidth(sw * pxPt)
	switch e.Dash {
	case "dash":
		o.pdf.SetDashPattern([]float64{sw * 3 * pxPt, sw * 2 * pxPt}, 0)
	case "dot":
		o.pdf.SetDashPattern([]float64{sw * pxPt, sw * 2 * pxPt}, 0)
	default:
		o.pdf.SetDashPattern([]float64{}, 0)
	}
}

func (o *pdfDraw) heads(e El, x1, y1, x2, y2 float64) {
	if e.AH || (e.T == "arrow" && !e.AT) {
		o.head(e, x1, y1, x2, y2)
	}
	if e.AT {
		o.head(e, x2, y2, x1, y1)
	}
	o.pdf.SetDashPattern([]float64{}, 0)
}

// head draws an arrowhead at (x2, y2) for a line that comes from (x1, y1).
func (o *pdfDraw) head(e El, x1, y1, x2, y2 float64) {
	sw := e.SW
	if sw <= 0 {
		sw = 2
	}
	a := math.Atan2(y2-y1, x2-x1)
	l := sw*4 + 6
	r, g, b := rgb(e.Stroke, "#000000")
	o.pdf.SetFillColor(r, g, b)
	pt := func(da float64, d float64) fpdf.PointType {
		return fpdf.PointType{X: (x2 - d*math.Cos(a+da)) * pxPt, Y: (y2 - d*math.Sin(a+da)) * pxPt}
	}
	o.pdf.Polygon([]fpdf.PointType{{X: x2 * pxPt, Y: y2 * pxPt}, pt(0.4, l), pt(-0.4, l)}, "F")
}

func (o *pdfDraw) table(e El) {
	t, err := ParseTable(e.Tbl)
	if err != nil || len(t.Rows) == 0 {
		return
	}
	p := o.pdf
	rows, cols := len(t.Rows), len(t.Rows[0])
	cw := make([]float64, cols)
	tot := 0.0
	for i := range cw {
		cw[i] = 1
		if len(t.CW) == cols {
			cw[i] = t.CW[i]
		}
		tot += cw[i]
	}
	size := e.Size
	if size <= 0 {
		size = 20
	}
	rhs := make([]float64, rows)
	var rtot float64
	for i := range rhs {
		rhs[i] = 1
		if len(t.RH) == rows {
			rhs[i] = t.RH[i]
		}
		rtot += rhs[i]
	}
	for i := range rhs {
		rhs[i] = e.H * rhs[i] / rtot
	}
	bcol, bw, _ := t.borders(orStr(e.Stroke, "#868e96"))
	r, g, b := rgb(bcol, "#868e96")
	p.SetDrawColor(r, g, b)
	p.SetLineWidth(math.Max(bw, 0.01) * pxPt)
	y := e.Y
	for ri, row := range t.Rows {
		x := e.X
		for ci := range row {
			w := e.W * cw[ci] / tot
			if _, _, covered := t.mergeAt(ri, ci); covered {
				x += w
				continue
			}
			cwid, chgt := w, rhs[ri]
			if m, opens, _ := t.mergeAt(ri, ci); opens {
				cwid, chgt = 0, 0
				for k := ri; k < ri+m[2]; k++ {
					chgt += rhs[k]
				}
				for k := ci; k < ci+m[3]; k++ {
					cwid += e.W * cw[k] / tot
				}
			}
			style := "D"
			if bw <= 0 {
				style = ""
			}
			if f, ok := t.FL[fmt.Sprintf("%d,%d", ri, ci)]; ok {
				fr, fg, fb := rgb(f, "#ffffff")
				p.SetFillColor(fr, fg, fb)
				style = map[bool]string{true: "FD", false: "F"}[bw > 0]
			} else if t.Head && ri == 0 {
				p.SetFillColor(233, 236, 239)
				style = map[bool]string{true: "FD", false: "F"}[bw > 0]
			}
			if style != "" {
				p.Rect(x*pxPt, y*pxPt, cwid*pxPt, chgt*pxPt, style)
			}
			cell := El{T: "text", X: x + 8, Y: y + 4, W: cwid - 16, H: chgt - 8, Text: row[ci], Size: size, C: e.C, B: t.Head && ri == 0, Font: e.Font, VA: t.VA[fmt.Sprintf("%d,%d", ri, ci)]}
			o.text(cell, 0)
			x += w
		}
		y += rhs[ri]
	}
}

type word struct {
	text string
	st   El
	w    float64
}

func (o *pdfDraw) font(e El, size float64) {
	st := ""
	if e.B {
		st += "B"
	}
	if e.I {
		st += "I"
	}
	o.pdf.SetFont("Go", st, size*pxPt)
	r, g, b := rgb(e.C, "#000000")
	o.pdf.SetTextColor(r, g, b)
}

// text lays the item's words out in its box: wrapped, aligned, in the item's own and each run's style, with bullets, spacing and indents.
func (o *pdfDraw) text(e El, num int) {
	p := o.pdf
	base := e.Size
	if base <= 0 {
		base = 24
	}
	e.Text = strings.ReplaceAll(e.Text, "{n}", fmt.Sprint(num))
	lines := e.Segments()
	ls := e.LS
	if ls <= 0 {
		ls = 1.2
	}
	type vline struct {
		words []word
		width float64
		h     float64
		x0    float64 // indent
		avail float64
		last  bool // the last line of its paragraph
		gapB  float64
	}
	var out []vline
	n := 0
	for _, segs := range lines {
		n++
		bullet := ""
		if e.List == "ul" {
			bullet = "\u2022 "
		} else if e.List == "ol" {
			bullet = fmt.Sprintf("%d. ", n)
		}
		li := e.LI
		if e.List != "" {
			li += 30
		}
		first := li + e.FI
		var ws []word
		if bullet != "" {
			s := segs
			ws = append(ws, word{text: bullet, st: e})
			_ = s
		}
		for _, sg := range segs {
			size := sg.El.Size
			if size <= 0 {
				size = base
			}
			parts := strings.SplitAfter(sg.Text, " ")
			for _, t := range parts {
				if t != "" {
					ws = append(ws, word{text: t, st: sg.El})
				}
			}
		}
		measure := func(wd *word) {
			size := wd.st.Size
			if size <= 0 {
				size = base
			}
			if wd.st.BL != "" {
				size *= 0.7
			}
			o.font(wd.st, size)
			wd.w = p.GetStringWidth(wd.text)
		}
		for i := range ws {
			measure(&ws[i])
		}
		cur := vline{x0: first, avail: e.W*pxPt - first*pxPt}
		if first < 0 {
			cur.x0 = 0
			cur.avail = e.W * pxPt
		}
		cur.gapB = e.PB
		maxSize := base
		flush := func(last bool) {
			cur.h = maxSize * ls * pxPt
			cur.last = last
			out = append(out, cur)
			cur = vline{x0: li, avail: e.W*pxPt - li*pxPt}
			maxSize = base
		}
		for _, wd := range ws {
			if cur.width+wd.w > cur.avail && len(cur.words) > 0 {
				flush(false)
			}
			cur.words = append(cur.words, wd)
			cur.width += wd.w
			if s := wd.st.Size; s > maxSize {
				maxSize = s
			}
		}
		flush(true)
	}
	total := 0.0
	for _, l := range out {
		total += l.h
		if l.last {
			total += e.PA * pxPt
		}
		total += l.gapB * pxPt
	}
	y := e.Y * pxPt
	switch e.VA {
	case "m":
		y += (e.H*pxPt - total) / 2
	case "b":
		y += e.H*pxPt - total
	default:
		if e.T != "text" && e.VA == "" {
			y += (e.H*pxPt - total) / 2
		}
	}
	if e.Fit == "shrink" && total > e.H*pxPt {
		// the same idea as the page: the text shrinks until it fits, so keep it inside the box by clipping instead of spilling over
		p.ClipRect(e.X*pxPt, e.Y*pxPt, e.W*pxPt, e.H*pxPt, false)
		defer p.ClipEnd()
	}
	for _, l := range out {
		y += l.gapB * pxPt
		x := e.X*pxPt + l.x0*pxPt
		off := 0.0
		switch e.Al {
		case "c":
			off = (l.avail - l.width) / 2
		case "r":
			off = l.avail - l.width
		}
		if off < 0 {
			off = 0
		}
		x += off
		for _, wd := range l.words {
			size := wd.st.Size
			if size <= 0 {
				size = base
			}
			dy := 0.0
			switch wd.st.BL {
			case "sup":
				size *= 0.7
				dy = -size * 0.45
			case "sub":
				size *= 0.7
				dy = size * 0.25
			}
			o.font(wd.st, size)
			base0 := y + l.h*0.8 + dy*pxPt
			p.Text(x, base0, wd.text)
			if wd.st.U || wd.st.Link != "" {
				p.SetDrawColor(0, 0, 0)
				p.SetLineWidth(0.6)
				p.Line(x, base0+1.5, x+wd.w, base0+1.5)
			}
			if wd.st.St {
				p.SetLineWidth(0.6)
				p.Line(x, base0-size*pxPt*0.3, x+wd.w, base0-size*pxPt*0.3)
			}
			if wd.st.Link != "" && !strings.HasPrefix(wd.st.Link, "#slide:") {
				p.LinkString(x, y, wd.w, l.h, wd.st.Link)
			}
			x += wd.w
		}
		y += l.h
		if l.last {
			y += e.PA * pxPt
		}
	}
	p.SetTextColor(0, 0, 0)
}
