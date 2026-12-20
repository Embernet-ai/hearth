package slides

import (
	"fmt"
	"html"
	"math"
	"regexp"
	"strings"
)

var hexColor = regexp.MustCompile(`^#[0-9a-fA-F]{3,8}$`)

func color(c, def string) string {
	if hexColor.MatchString(c) {
		return c
	}
	return def
}

var dataImage = regexp.MustCompile(`^data:image/(png|jpeg|gif|webp);base64,[A-Za-z0-9+/=]+$`)

// SlideSVG draws one slide (n counts from 1) as a standalone SVG: its background, what the master puts behind it, and its text, shapes,
// lines and pictures. It is the picture a document shows for a slide it links to, so it is always the slide as it is now. Text is wrapped by
// an estimate of the letter width, and tables, charts and media are drawn as simple boxes. Every value is checked, so the file holds no script
// and nothing outside the slide.
func (d *Deck) SlideSVG(n int) (string, error) {
	if n < 1 || n > len(d.Slides) {
		return "", fmt.Errorf("the deck has %d slides", len(d.Slides))
	}
	s := d.Slides[n-1]
	w, h := d.W, d.H
	if w <= 0 || h <= 0 {
		w, h = Width, Height
	}
	var b strings.Builder
	fmt.Fprintf(&b, `<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 %d %d" width="%d" height="%d">`, w, h, w, h)
	bgs := s
	if s.Bg == "" && s.Bg2 == "" && s.BgImg == "" && d.Master != nil {
		bgs = *d.Master
	}
	bgSVG(&b, bgs, w, h)
	draw := func(els []El, num int) {
		for _, e := range els {
			drawEl(&b, e, num)
		}
	}
	if d.Master != nil {
		draw(d.Master.Els, n)
	}
	draw(s.Els, n)
	b.WriteString(`</svg>`)
	return b.String(), nil
}

// bgSVG paints a slide's background: its color, a gradient from that color to a second, and a picture over them.
func bgSVG(b *strings.Builder, s Slide, w, h int) {
	c1 := color(s.Bg, "#ffffff")
	if s.Bg2 != "" && (s.BgK == "linear" || s.BgK == "radial") {
		c2 := color(s.Bg2, "#ffffff")
		if s.BgK == "radial" {
			fmt.Fprintf(b, `<defs><radialGradient id="bgg"><stop offset="0" stop-color="%s"/><stop offset="1" stop-color="%s"/></radialGradient></defs>`, c1, c2)
		} else {
			a := s.BgA * math.Pi / 180
			dx, dy := math.Cos(a)/2, math.Sin(a)/2
			fmt.Fprintf(b, `<defs><linearGradient id="bgg" x1="%s" y1="%s" x2="%s" y2="%s"><stop offset="0" stop-color="%s"/><stop offset="1" stop-color="%s"/></linearGradient></defs>`, fnum(0.5-dx), fnum(0.5-dy), fnum(0.5+dx), fnum(0.5+dy), c1, c2)
		}
		fmt.Fprintf(b, `<rect width="%d" height="%d" fill="url(#bgg)"/>`, w, h)
	} else {
		fmt.Fprintf(b, `<rect width="%d" height="%d" fill="%s"/>`, w, h, c1)
	}
	if dataImage.MatchString(s.BgImg) {
		fmt.Fprintf(b, `<image x="0" y="0" width="%d" height="%d" preserveAspectRatio="xMidYMid slice" href="%s"/>`, w, h, s.BgImg)
	}
}

// recolorMatrix is the color matrix a recolor name stands for, in the order feColorMatrix reads it.
var recolorMatrix = map[string]string{
	"sepia":  "0.393 0.769 0.189 0 0  0.349 0.686 0.168 0 0  0.272 0.534 0.131 0 0  0 0 0 1 0",
	"invert": "-1 0 0 0 1  0 -1 0 0 1  0 0 -1 0 1  0 0 0 1 0",
	"blue":   "0.2 0.2 0.2 0 0  0.3 0.3 0.3 0 0.1  0.5 0.5 0.5 0 0.3  0 0 0 1 0",
	"red":    "0.6 0.6 0.6 0 0.2  0.15 0.15 0.15 0 0  0.1 0.1 0.1 0 0  0 0 0 1 0",
	"green":  "0.15 0.15 0.15 0 0  0.6 0.6 0.6 0 0.2  0.15 0.15 0.15 0 0  0 0 0 1 0",
	"purple": "0.5 0.5 0.5 0 0.1  0.15 0.15 0.15 0 0  0.6 0.6 0.6 0 0.2  0 0 0 1 0",
	"warm":   "1.1 0 0 0 0.05  0 1 0 0 0  0 0 0.85 0 0  0 0 0 1 0",
	"cool":   "0.85 0 0 0 0  0 1 0 0 0  0 0 1.1 0 0.05  0 0 0 1 0",
}

func fnum(f float64) string {
	if math.IsNaN(f) || math.IsInf(f, 0) {
		return "0"
	}
	return fmt.Sprintf("%.1f", f)
}

func drawEl(b *strings.Builder, e El, slideNo int) {
	open := fmt.Sprintf(`<g opacity="%s"`, fnum(opacity(e.Op)))
	if e.Rot != 0 {
		open += fmt.Sprintf(` transform="rotate(%s %s %s)"`, fnum(e.Rot), fnum(e.X+e.W/2), fnum(e.Y+e.H/2))
	}
	b.WriteString(open + `>`)
	defer b.WriteString(`</g>`)
	fill := "none"
	if e.Fill != "" {
		fill = color(e.Fill, "none")
	}
	stroke := ""
	if e.Stroke != "" {
		sw := e.SW
		if sw <= 0 {
			sw = 1
		}
		stroke = fmt.Sprintf(` stroke="%s" stroke-width="%s"`, color(e.Stroke, "#000000"), fnum(sw))
	}
	switch e.T {
	case "rect":
		fmt.Fprintf(b, `<rect x="%s" y="%s" width="%s" height="%s" fill="%s"%s/>`, fnum(e.X), fnum(e.Y), fnum(e.W), fnum(e.H), fill, stroke)
	case "ellipse":
		fmt.Fprintf(b, `<ellipse cx="%s" cy="%s" rx="%s" ry="%s" fill="%s"%s/>`, fnum(e.X+e.W/2), fnum(e.Y+e.H/2), fnum(e.W/2), fnum(e.H/2), fill, stroke)
	case "round":
		rr := math.Min(e.W, e.H) * 0.16
		fmt.Fprintf(b, `<rect x="%s" y="%s" width="%s" height="%s" rx="%s" fill="%s"%s/>`, fnum(e.X), fnum(e.Y), fnum(e.W), fnum(e.H), fnum(rr), fill, stroke)
	case "tri", "diamond", "star", "rarrow", "larrow", "pent", "hex", "oct", "plus", "chev", "uarrow", "darrow", "lrarrow", "trap", "para", "rtri", "star4", "star6", "call":
		fmt.Fprintf(b, `<polygon points="%s" fill="%s"%s/>`, polyPoints(e.T, e.X, e.Y, e.W, e.H), fill, stroke)
	case "line":
		x1, y1, x2, y2 := e.X, e.Y, e.X+e.W, e.Y+e.H
		if e.FX {
			x1, x2 = x2, x1
		}
		if e.FY {
			y1, y2 = y2, y1
		}
		if stroke == "" {
			stroke = ` stroke="#000000" stroke-width="2"`
		}
		fmt.Fprintf(b, `<line x1="%s" y1="%s" x2="%s" y2="%s"%s/>`, fnum(x1), fnum(y1), fnum(x2), fnum(y2), stroke)
	case "elbow", "curve":
		if stroke == "" {
			stroke = ` stroke="#000000" stroke-width="2"`
		}
		pts := e.ConnectorPath()
		d := fmt.Sprintf("M%s %s", fnum(pts[0][0]), fnum(pts[0][1]))
		if e.T == "curve" {
			d += fmt.Sprintf(" C%s %s %s %s %s %s", fnum(pts[1][0]), fnum(pts[1][1]), fnum(pts[2][0]), fnum(pts[2][1]), fnum(pts[3][0]), fnum(pts[3][1]))
		} else {
			for _, p := range pts[1:] {
				d += fmt.Sprintf(" L%s %s", fnum(p[0]), fnum(p[1]))
			}
		}
		fmt.Fprintf(b, `<path d="%s" fill="none"%s/>`, d, stroke)
	case "img":
		if dataImage.MatchString(e.Src) {
			filter := ""
			if m := recolorMatrix[e.Rc]; m != "" {
				fmt.Fprintf(b, `<filter id="rc%s"><feColorMatrix type="matrix" values="%s"/></filter>`, strings.Map(func(r rune) rune {
					if r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9' {
						return r
					}
					return -1
				}, e.ID), m)
				filter = fmt.Sprintf(` filter="url(#rc%s)"`, strings.Map(func(r rune) rune {
					if r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9' {
						return r
					}
					return -1
				}, e.ID))
			}
			fmt.Fprintf(b, `<image x="%s" y="%s" width="%s" height="%s" preserveAspectRatio="xMidYMid slice"%s href="%s"/>`, fnum(e.X), fnum(e.Y), fnum(e.W), fnum(e.H), filter, e.Src)
		}
	case "text":
		if e.Fill != "" {
			fmt.Fprintf(b, `<rect x="%s" y="%s" width="%s" height="%s" fill="%s"/>`, fnum(e.X), fnum(e.Y), fnum(e.W), fnum(e.H), fill)
		}
		size := e.Size
		if size <= 0 {
			size = 24
		}
		text := strings.ReplaceAll(e.Text, "{n}", fmt.Sprint(slideNo))
		lines := wrap(text, e.W, size)
		ls := e.LS
		if ls <= 0 {
			ls = 1.2
		}
		anchor, x := "start", e.X
		switch e.Al {
		case "c":
			anchor, x = "middle", e.X+e.W/2
		case "r":
			anchor, x = "end", e.X+e.W
		}
		total := float64(len(lines)) * size * ls
		y := e.Y + size
		switch e.VA {
		case "m":
			y = e.Y + (e.H-total)/2 + size
		case "b":
			y = e.Y + e.H - total + size
		}
		style := fmt.Sprintf(`font-family="sans-serif" font-size="%s" fill="%s"`, fnum(size), color(e.C, "#000000"))
		if e.B {
			style += ` font-weight="bold"`
		}
		if e.I {
			style += ` font-style="italic"`
		}
		if e.U || e.St {
			dec := ""
			if e.U {
				dec += "underline "
			}
			if e.St {
				dec += "line-through"
			}
			style += fmt.Sprintf(` text-decoration="%s"`, strings.TrimSpace(dec))
		}
		fmt.Fprintf(b, `<text x="%s" text-anchor="%s" %s>`, fnum(x), anchor, style)
		for i, l := range lines {
			fmt.Fprintf(b, `<tspan x="%s" y="%s">%s</tspan>`, fnum(x), fnum(y+float64(i)*size*ls), html.EscapeString(l))
		}
		b.WriteString(`</text>`)
	default:
		if pp := polyPoints(e.T, e.X, e.Y, e.W, e.H); pp != "" && galleryID[e.T] {
			fmt.Fprintf(b, `<polygon points="%s" fill="%s"%s/>`, pp, fill, stroke)
		} else {
			// tables, charts, video and anything else a picture of the slide cannot draw
			fmt.Fprintf(b, `<rect x="%s" y="%s" width="%s" height="%s" fill="#f2f2f2" stroke="#bbbbbb"/>`, fnum(e.X), fnum(e.Y), fnum(e.W), fnum(e.H))
		}
	}
}

func opacity(o float64) float64 {
	if o <= 0 || o > 1 {
		return 1
	}
	return o
}

// wrap breaks text into lines that fit a width, by an estimate of half the size per letter.
func wrap(text string, width, size float64) []string {
	per := int(width / (size * 0.52))
	if per < 4 {
		per = 4
	}
	var out []string
	for _, para := range strings.Split(text, "\n") {
		words := strings.Fields(para)
		if len(words) == 0 {
			out = append(out, "")
			continue
		}
		cur := ""
		for _, w := range words {
			switch {
			case cur == "":
				cur = w
			case len([]rune(cur))+1+len([]rune(w)) <= per:
				cur += " " + w
			default:
				out = append(out, cur)
				cur = w
			}
		}
		out = append(out, cur)
	}
	if len(out) > 60 {
		out = out[:60]
	}
	return out
}
