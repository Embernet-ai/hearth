//go:build !(js && wasm)

package sheets

import (
	"fmt"
	"math"
	"regexp"
	"strconv"
	"strings"
	"time"
)

// A timeline drawn outside the page: the layout the page works out (cards on lanes along a date axis), written as a picture
// for download, print, publish and the PDF of a sheet.

// TLCard is one card of a timeline.
type TLCard struct {
	Row        int
	Title      string
	Detail     string
	Group      string
	Start, End int // day serials
	Fill       string
	Lane       int
	X, Y, W, H float64
}

// TLTick is one mark on the date axis.
type TLTick struct {
	At    int
	X     float64
	Label string
}

// TLLayout is a timeline laid out.
type TLLayout struct {
	Name          string
	Cards         []TLCard
	Ticks         []TLTick
	Lo, Hi        int
	Lanes         int
	Width, Height float64
	TodayX        float64
	Interval      string
}

var tlPPD = map[string]float64{"days": 44, "weeks": 16, "months": 4.2, "quarters": 1.4, "years": 0.36, "multiyear": 0.08}

var tlDefaultColors = []string{"#1c7ed6", "#d9480f", "#2f9e44", "#ae3ec9", "#e67700", "#0b7285", "#c2255c", "#5c940d"}

var hmsRE = regexp.MustCompile(`^(\d+):(\d{1,2}):(\d{1,2})$`)

func (e *Eval) tlDate(a string) (int, bool) {
	v := e.Cell(a)
	switch v.K {
	case 'n':
		return int(math.Floor(v.N)), true
	case 's':
		if d, ok := parseDateIn(strings.TrimSpace(v.S), e.locale()); ok {
			return int(math.Floor(d)), true
		}
	}
	return 0, false
}

func (e *Eval) tlDays(a string) (float64, bool) {
	v := e.Cell(a)
	switch v.K {
	case 'n':
		return v.N, true
	case 's':
		t := strings.TrimSpace(v.S)
		if m := hmsRE.FindStringSubmatch(t); m != nil {
			h, _ := strconv.Atoi(m[1])
			mi, _ := strconv.Atoi(m[2])
			s, _ := strconv.Atoi(m[3])
			return float64(h*3600+mi*60+s) / 86400, true
		}
		if f, err := strconv.ParseFloat(t, 64); err == nil {
			return f, true
		}
	}
	return 0, false
}

func weekday(serial int) int { return int(serialTime(float64(serial)).Weekday()) }

func addWorkdays(start int, n float64) int {
	d, left := start, int(math.Max(0, math.Ceil(n)-1))
	for left > 0 {
		d++
		if w := weekday(d); w != 0 && w != 6 {
			left--
		}
	}
	return d
}

// TimelineLayout works out where the cards of t go. now is today's serial; colors is the sheet's palette.
func (g *Grid) TimelineLayout(e *Eval, t Timeline, now int, colors []string) TLLayout {
	out := TLLayout{Name: t.Name}
	b, ok := t.block()
	if !ok {
		return out
	}
	if len(colors) == 0 {
		colors = tlDefaultColors
	}
	ci := func(l string) int {
		if l == "" {
			return -1
		}
		return ColIndex(l)
	}
	cT, cS, cE, cD, cC, cX, cG := ci(t.Title), ci(t.Start), ci(t.End), ci(t.Duration), ci(t.Color), ci(t.Detail), ci(t.Group)
	show := func(a string) string {
		v := e.Cell(a)
		if v.K == 0 {
			return ""
		}
		var f *Format
		if c := g.Cells[a]; c != nil {
			f = c.F
		}
		return DisplayIn(v, f, e.locale())
	}
	var cards []TLCard
	cvals := []string{}
	for r := b.r1 + 1; r <= b.r2; r++ {
		st, ok := e.tlDate(Addr(r, cS))
		if !ok {
			continue
		}
		en := st
		if cE >= 0 {
			if e2, ok := e.tlDate(Addr(r, cE)); ok && e2 >= st {
				en = e2
			}
		} else if cD >= 0 {
			if dd, ok := e.tlDays(Addr(r, cD)); ok && dd > 0 {
				if t.NoWeekends {
					en = addWorkdays(st, dd)
				} else {
					en = st + int(math.Ceil(dd)) - 1
				}
			}
		}
		c := TLCard{Row: r, Title: show(Addr(r, cT)), Start: st, End: en}
		cv := ""
		if cX >= 0 {
			c.Detail = show(Addr(r, cX))
		}
		if cG >= 0 {
			c.Group = show(Addr(r, cG))
		}
		if cC >= 0 {
			ca := Addr(r, cC)
			cv = show(ca)
			if cell := g.Cells[ca]; cell != nil && cell.F != nil {
				c.Fill = cell.F.Bg
			}
		}
		cards = append(cards, c)
		cvals = append(cvals, cv)
	}
	out.Interval = t.Interval
	if out.Interval == "" {
		out.Interval = "weeks"
	}
	if len(cards) == 0 {
		return out
	}
	zoom := t.Zoom
	if zoom == 0 {
		zoom = 100
	}
	ppd := tlPPD[out.Interval] * float64(zoom) / 100
	lo, hi := cards[0].Start, cards[0].End
	for _, c := range cards {
		lo, hi = min(lo, c.Start), max(hi, c.End)
	}
	lo, hi = min(lo, now)-3, max(hi, now)+7
	out.Lo, out.Hi = lo, hi
	mode := t.Mode
	lh := 34.0
	if mode == "condensed" {
		lh = 24
	}
	lanes, pal := map[string]int{}, map[string]string{}
	for i := range cards {
		c := &cards[i]
		key := ""
		switch {
		case mode == "collapsed" && t.Group != "":
			key = c.Group
		case mode == "collapsed":
		case t.Group != "":
			key = "g:" + c.Group
		default:
			key = "r:" + strconv.Itoa(c.Row)
		}
		l, ok := lanes[key]
		if !ok {
			l = len(lanes)
			lanes[key] = l
		}
		c.Lane = l
		if c.Fill == "" {
			ck := ""
			if t.Color != "" {
				ck = cvals[i]
			}
			if _, ok := pal[ck]; !ok {
				pal[ck] = colors[len(pal)%len(colors)]
			}
			c.Fill = pal[ck]
		}
		c.X, c.W = float64(c.Start-lo)*ppd, math.Max(10, float64(c.End-c.Start+1)*ppd)
		c.Y, c.H = 30+float64(l)*lh, lh-4
	}
	out.Cards, out.Lanes = cards, len(lanes)
	out.Width = math.Max(300, float64(hi-lo+1)*ppd)
	out.Height = 30 + float64(len(lanes))*lh
	out.TodayX = (float64(now-lo) + .5) * ppd
	ld := localeOf(e.locale())
	for _, at := range tlTicks(out.Interval, lo, hi) {
		out.Ticks = append(out.Ticks, TLTick{At: at, X: float64(at-lo) * ppd, Label: tlTickLabel(out.Interval, at, ld)})
	}
	return out
}

func tlSerial(y int, m time.Month, d int) int {
	return int(math.Floor(serial(time.Date(y, m, d, 0, 0, 0, 0, time.UTC))))
}

func tlTicks(iv string, lo, hi int) []int {
	var out []int
	d := serialTime(float64(lo))
	y, m := d.Year(), int(d.Month())-1
	ser := func(yy, mm, dd int) int { return tlSerial(yy, time.Month(mm+1), dd) }
	switch iv {
	case "days":
		for t := lo; t <= hi; t++ {
			out = append(out, t)
		}
	case "weeks":
		for t := lo - ((weekday(lo) + 6) % 7); t <= hi; t += 7 {
			out = append(out, t)
		}
	case "months":
		for t := ser(y, m, 1); t <= hi; m++ {
			out, t = append(out, t), ser(y, m+1, 1)
		}
	case "quarters":
		m = m / 3 * 3
		for t := ser(y, m, 1); t <= hi; m += 3 {
			out, t = append(out, t), ser(y, m+3, 1)
		}
	case "years":
		for t := ser(y, 0, 1); t <= hi; y++ {
			out, t = append(out, t), ser(y+1, 0, 1)
		}
	default:
		y = y / 5 * 5
		for t := ser(y, 0, 1); t <= hi; y += 5 {
			out, t = append(out, t), ser(y+5, 0, 1)
		}
	}
	return out
}

func tlTickLabel(iv string, at int, ld *localeData) string {
	d := serialTime(float64(at))
	ms, ds := monthShort3(), dayShort3()
	if ld != nil {
		ms, ds = ld.MonthsShort[:], ld.DaysShort[:]
	}
	switch iv {
	case "days":
		return ds[d.Weekday()] + " " + strconv.Itoa(d.Day())
	case "weeks":
		return ms[d.Month()-1] + " " + strconv.Itoa(d.Day())
	case "months":
		return ms[d.Month()-1] + " " + strconv.Itoa(d.Year())
	case "quarters":
		return "Q" + strconv.Itoa(int(d.Month()-1)/3+1) + " " + strconv.Itoa(d.Year())
	case "years":
		return strconv.Itoa(d.Year())
	}
	return fmt.Sprintf("%d-%d", d.Year(), d.Year()+4)
}

func monthShort3() []string { return shorts(monthNames) }
func dayShort3() []string   { return shorts(dayNames) }

// TimelineSVG draws a laid out timeline as a standalone picture.
func TimelineSVG(l TLLayout, title string) []byte {
	var b strings.Builder
	w, h := l.Width+20, l.Height+30
	fmt.Fprintf(&b, `<svg xmlns="http://www.w3.org/2000/svg" width="%.0f" height="%.0f" viewBox="0 0 %.0f %.0f" font-family="sans-serif" font-size="12" role="img" aria-label="%s">`, w, h, w, h, xmlEsc(title))
	fmt.Fprintf(&b, `<rect width="%.0f" height="%.0f" fill="#fff"/><text x="10" y="18" font-size="14" font-weight="bold">%s</text><g transform="translate(10,24)">`, w, h, xmlEsc(title))
	for _, t := range l.Ticks {
		fmt.Fprintf(&b, `<line x1="%.1f" y1="16" x2="%.1f" y2="%.1f" stroke="#dee2e6"/><text x="%.1f" y="12" fill="#495057" font-size="11">%s</text>`, t.X, t.X, l.Height, t.X+3, xmlEsc(t.Label))
	}
	for _, c := range l.Cards {
		fmt.Fprintf(&b, `<g><title>%s</title><rect x="%.1f" y="%.1f" width="%.1f" height="%.1f" rx="3" fill="%s"/><clipPath id="c%d"><rect x="%.1f" y="%.1f" width="%.1f" height="%.1f"/></clipPath><text x="%.1f" y="%.1f" fill="%s" clip-path="url(#c%d)">%s</text></g>`,
			xmlEsc(c.Title), c.X, c.Y, c.W, c.H, safeFill(c.Fill), c.Row, c.X, c.Y, c.W, c.H, c.X+5, c.Y+c.H/2+4, textOn(c.Fill), c.Row, xmlEsc(c.Title))
	}
	fmt.Fprintf(&b, `<line x1="%.1f" y1="16" x2="%.1f" y2="%.1f" stroke="#e03131" stroke-width="2"/></g></svg>`, l.TodayX, l.TodayX, l.Height)
	return []byte(b.String())
}

func safeFill(c string) string {
	if isHex(c) {
		return c
	}
	return "#1c7ed6"
}

// textOn is black or white, whichever reads on the color.
func textOn(c string) string {
	if r, g, bl, ok := hexRGB(safeFill(c)); ok && (299*r+587*g+114*bl)/1000 > 150 {
		return "#111"
	}
	return "#fff"
}
