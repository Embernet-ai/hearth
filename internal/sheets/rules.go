package sheets

import (
	"fmt"
	"math"
	"sort"
	"strconv"
	"strings"
	"time"
)

// Conditional formatting and data validation. A rule holds a range (or several, separated by commas) and what to do
// with the cells in it. Both live on a tab, move with its rows and columns, and are worked out here so the page and the
// server agree.

// CondRule is one conditional formatting rule.
type CondRule struct {
	ID    string  `json:"id"`
	Range string  `json:"range"`
	Kind  string  `json:"kind"` // gt gte lt lte eq ne between nbetween contains ncontains begins ends is empty nempty formula scale dateis datebefore dateafter (V1 is today, tomorrow, yesterday, week, month, year or exact; V2 the exact date)
	V1    string  `json:"v1,omitempty"`
	V2    string  `json:"v2,omitempty"`
	Look  *Format `json:"look,omitempty"`  // bg, fg, b, i, u and st are used
	Scale []Stop  `json:"scale,omitempty"` // two or three stops: min, optional mid, max
	Stop  bool    `json:"stop,omitempty"`  // later rules do not apply to a cell this one matched
}

// Stop is one end of a color scale: a kind (min, max, num, percent, percentile), a value for the last three, and a color.
type Stop struct {
	K string `json:"k"`
	V string `json:"v,omitempty"`
	C string `json:"c"`
}

// Valid is one data validation rule.
type Valid struct {
	ID      string   `json:"id"`
	Range   string   `json:"range"`
	Kind    string   `json:"kind"`         // list, listrange, number, text, date, email, url, checkbox, custom
	Op      string   `json:"op,omitempty"` // gt gte lt lte eq ne between nbetween contains ncontains eq (for text and date too)
	V1      string   `json:"v1,omitempty"`
	V2      string   `json:"v2,omitempty"`
	Items   []string `json:"items,omitempty"`
	Strict  bool     `json:"strict,omitempty"` // refuse bad input; otherwise it is accepted and marked
	Help    string   `json:"help,omitempty"`
	NoDrop  bool     `json:"nodrop,omitempty"` // a list without its arrow
	Checked string   `json:"on,omitempty"`     // checkbox values, TRUE and FALSE when empty
	Off     string   `json:"off,omitempty"`
}

type rect struct{ r1, c1, r2, c2 int }

func parseRanges(s string) []rect {
	var out []rect
	for _, p := range strings.Split(s, ",") {
		p = strings.TrimSpace(strings.ReplaceAll(p, "$", ""))
		a, b, two := strings.Cut(p, ":")
		r1, c1, ok := ParseAddr(strings.ToUpper(a))
		if !ok {
			continue
		}
		r2, c2 := r1, c1
		if two {
			var ok2 bool
			if r2, c2, ok2 = ParseAddr(strings.ToUpper(b)); !ok2 {
				continue
			}
		}
		out = append(out, rect{min(r1, r2), min(c1, c2), max(r1, r2), max(c1, c2)})
	}
	return out
}

func inRanges(rs []rect, r, c int) (rect, bool) {
	for _, x := range rs {
		if r >= x.r1 && r <= x.r2 && c >= x.c1 && c <= x.c2 {
			return x, true
		}
	}
	return rect{}, false
}

// shiftRange moves each range of a rule for a row or column insert or delete; "" when nothing is left of it.
func shiftRanges(s string, row, del bool, at, n int) string {
	var keep []string
	for _, p := range strings.Split(s, ",") {
		q := RewriteRefs(strings.TrimSpace(p), row, del, at, n)
		if q != "" && !strings.Contains(q, "#REF!") {
			keep = append(keep, q)
		}
	}
	return strings.Join(keep, ",")
}

func (g *Grid) shiftRules(row bool, op Op) {
	del := op.T == "del"
	var cond []CondRule
	for _, c := range g.Cond {
		if c.Range = shiftRanges(c.Range, row, del, op.At, op.N); c.Range != "" {
			cond = append(cond, c)
		}
	}
	g.Cond = cond
	var val []Valid
	for _, v := range g.Valid {
		if v.Range = shiftRanges(v.Range, row, del, op.At, op.N); v.Range != "" {
			val = append(val, v)
		}
	}
	g.Valid = val
}

// ---- conditional formatting ----

// shiftFormula moves every relative reference in a formula by dr rows and dc columns, the way a formula copied down or
// across moves; a reference with a $ stays.
func shiftFormula(f string, dr, dc int) string {
	return refRE.ReplaceAllStringFunc(f, func(m string) string {
		sub := refRE.FindStringSubmatch(m)
		mv := func(ca, col, ra, row string) string {
			r, _ := strconv.Atoi(row)
			ci := ColIndex(strings.ToUpper(col))
			if ca == "" {
				ci += dc
			}
			if ra == "" {
				r += dr
			}
			if ci < 0 || r < 1 {
				return "#REF!"
			}
			return ca + ColName(ci) + ra + strconv.Itoa(r)
		}
		out := mv(sub[1], sub[2], sub[3], sub[4])
		if sub[6] != "" {
			out += ":" + mv(sub[5], sub[6], sub[7], sub[8])
		}
		return out
	})
}

func numOf(s string) (float64, bool) {
	t := strings.TrimSpace(s)
	if isNumber(t) {
		f, err := strconv.ParseFloat(t, 64)
		return f, err == nil
	}
	if d, ok := dateOf(t); ok {
		return d, true
	}
	return 0, false
}

func (e *Eval) cond(rule CondRule, r, c int, v Val, rr rect) bool {
	text := v.Text()
	n1, ok1 := numOf(rule.V1)
	n2, ok2 := numOf(rule.V2)
	isNum := v.K == 'n'
	switch rule.Kind {
	case "empty":
		return v.K == 0 || text == ""
	case "nempty":
		return !(v.K == 0 || text == "")
	case "gt":
		return isNum && ok1 && v.N > n1
	case "gte":
		return isNum && ok1 && v.N >= n1
	case "lt":
		return isNum && ok1 && v.N < n1
	case "lte":
		return isNum && ok1 && v.N <= n1
	case "eq", "is":
		if ok1 && isNum {
			return v.N == n1
		}
		return strings.EqualFold(text, rule.V1)
	case "ne":
		if ok1 && isNum {
			return v.N != n1
		}
		return !strings.EqualFold(text, rule.V1)
	case "between":
		return isNum && ok1 && ok2 && v.N >= min(n1, n2) && v.N <= max(n1, n2)
	case "nbetween":
		return isNum && ok1 && ok2 && (v.N < min(n1, n2) || v.N > max(n1, n2))
	case "contains":
		return rule.V1 != "" && strings.Contains(strings.ToLower(text), strings.ToLower(rule.V1))
	case "ncontains":
		return !strings.Contains(strings.ToLower(text), strings.ToLower(rule.V1))
	case "begins":
		return strings.HasPrefix(strings.ToLower(text), strings.ToLower(rule.V1))
	case "ends":
		return strings.HasSuffix(strings.ToLower(text), strings.ToLower(rule.V1))
	case "formula":
		f := strings.TrimPrefix(strings.TrimSpace(rule.V1), "=")
		return truthy(e.formula(shiftFormula(f, r-rr.r1, c-rr.c1)))
	case "dateis", "datebefore", "dateafter":
		var day float64
		switch {
		case isNum:
			day = math.Floor(v.N)
		default:
			d, ok := dateOf(strings.TrimSpace(text))
			if !ok {
				return false
			}
			day = d
		}
		lo, hi, ok := dateWindow(rule.V1, rule.V2, time.Now().UTC())
		if !ok {
			return false
		}
		switch rule.Kind {
		case "dateis":
			return day >= lo && day <= hi
		case "datebefore":
			return day < lo
		}
		return day > hi
	}
	return false
}

// dateWindow is the run of days a date rule names, first and last as day numbers: today, tomorrow, yesterday, in the past
// week, month or year, or one exact date (Google Sheets, "Use conditional formatting rules": Date is, Date is before,
// Date is after, https://support.google.com/docs/answer/78413).
func dateWindow(when, exact string, now time.Time) (lo, hi float64, ok bool) {
	t := math.Floor(serial(now))
	switch when {
	case "today", "":
		return t, t, true
	case "tomorrow":
		return t + 1, t + 1, true
	case "yesterday":
		return t - 1, t - 1, true
	case "week":
		return t - 7, t, true
	case "month":
		return math.Floor(serial(now.AddDate(0, -1, 0))), t, true
	case "year":
		return math.Floor(serial(now.AddDate(-1, 0, 0))), t, true
	case "exact":
		d, ok := dateOf(strings.TrimSpace(exact))
		return d, d, ok
	}
	return 0, 0, false
}

func hexRGB(h string) (int, int, int, bool) {
	h = strings.TrimPrefix(h, "#")
	if len(h) != 6 {
		return 0, 0, 0, false
	}
	v, err := strconv.ParseUint(h, 16, 32)
	if err != nil {
		return 0, 0, 0, false
	}
	return int(v >> 16), int(v >> 8 & 255), int(v & 255), true
}

func mix(a, b string, t float64) string {
	r1, g1, b1, ok1 := hexRGB(a)
	r2, g2, b2, ok2 := hexRGB(b)
	if !ok1 || !ok2 {
		return a
	}
	f := func(x, y int) int { return int(math.Round(float64(x) + (float64(y)-float64(x))*t)) }
	return fmt.Sprintf("#%02x%02x%02x", f(r1, r2), f(g1, g2), f(b1, b2))
}

// scaleColor is the color a number takes in a color scale over a range's numbers.
func scaleColor(stops []Stop, nums []float64, x float64) string {
	if len(stops) < 2 || len(nums) == 0 {
		return ""
	}
	sorted := append([]float64(nil), nums...)
	sort.Float64s(sorted)
	lo, hi := sorted[0], sorted[len(sorted)-1]
	at := func(s Stop) float64 {
		v, _ := strconv.ParseFloat(strings.TrimSpace(s.V), 64)
		switch s.K {
		case "min":
			return lo
		case "max":
			return hi
		case "percent":
			return lo + (hi-lo)*v/100
		case "percentile":
			i := int(math.Round(v / 100 * float64(len(sorted)-1)))
			return sorted[max(0, min(i, len(sorted)-1))]
		}
		return v
	}
	pts := make([]float64, len(stops))
	for i, s := range stops {
		pts[i] = at(s)
	}
	switch {
	case x <= pts[0]:
		return stops[0].C
	case x >= pts[len(pts)-1]:
		return stops[len(stops)-1].C
	}
	for i := 1; i < len(pts); i++ {
		if x <= pts[i] {
			if pts[i] == pts[i-1] {
				return stops[i].C
			}
			return mix(stops[i-1].C, stops[i].C, (x-pts[i-1])/(pts[i]-pts[i-1]))
		}
	}
	return ""
}

// Look is the extra look conditional formatting gives one cell, or nil: rules are tried in order; the first match wins
// for each property a later one would also set, and a rule marked Stop ends the list.
func (e *Eval) Look(a string) *Format {
	g := e.g
	if len(g.Cond) == 0 {
		return nil
	}
	r, c, ok := ParseAddr(a)
	if !ok {
		return nil
	}
	var out *Format
	set := func(l *Format) {
		if out == nil {
			out = &Format{}
		}
		if out.Bg == "" {
			out.Bg = l.Bg
		}
		if out.Fg == "" {
			out.Fg = l.Fg
		}
		out.B = out.B || l.B
		out.I = out.I || l.I
		out.U = out.U || l.U
		out.St = out.St || l.St
	}
	v := e.Cell(a)
	for _, rule := range g.Cond {
		rr, hit := inRanges(parseRanges(rule.Range), r, c)
		if !hit {
			continue
		}
		if rule.Kind == "scale" {
			if v.K != 'n' {
				continue
			}
			var nums []float64
			for i := rr.r1; i <= rr.r2; i++ {
				for j := rr.c1; j <= rr.c2; j++ {
					if x := e.Cell(Addr(i, j)); x.K == 'n' {
						nums = append(nums, x.N)
					}
				}
			}
			if col := scaleColor(rule.Scale, nums, v.N); col != "" {
				set(&Format{Bg: col})
			}
			continue
		}
		if e.cond(rule, r, c, v, rr) {
			if rule.Look != nil {
				set(rule.Look)
			}
			if rule.Stop {
				break
			}
		}
	}
	return out
}

// ---- data validation ----

func dateOf(s string) (float64, bool) {
	for _, lay := range []string{"2006-01-02", "1/2/2006", "01/02/2006"} {
		if t, err := time.Parse(lay, s); err == nil {
			return serial(t), true
		}
	}
	return 0, false
}

// Items is the list a dropdown offers: the typed items, or the cells of a range.
func (e *Eval) Items(v Valid) []string {
	if v.Kind == "list" {
		return v.Items
	}
	if v.Kind != "listrange" {
		return nil
	}
	var out []string
	for _, rr := range parseRanges(v.V1) {
		for i := rr.r1; i <= rr.r2; i++ {
			for j := rr.c1; j <= rr.c2; j++ {
				if t := e.Cell(Addr(i, j)).Text(); t != "" {
					out = append(out, t)
				}
			}
		}
	}
	return out
}

// RuleAt is the validation rule that covers a cell, or nil.
func (g *Grid) RuleAt(a string) *Valid {
	r, c, ok := ParseAddr(a)
	if !ok {
		return nil
	}
	for i := range g.Valid {
		if _, hit := inRanges(parseRanges(g.Valid[i].Range), r, c); hit {
			return &g.Valid[i]
		}
	}
	return nil
}

// Check says whether text typed into a cell passes the cell's validation rule, and the rule that decided it.
func (e *Eval) Check(a, text string) (bool, *Valid) {
	rule := e.g.RuleAt(a)
	if rule == nil || text == "" {
		return true, rule
	}
	if strings.HasPrefix(text, "=") && rule.Kind != "custom" {
		return true, rule
	}
	t := strings.TrimSpace(text)
	switch rule.Kind {
	case "list", "listrange":
		for _, it := range e.Items(*rule) {
			if strings.EqualFold(it, t) {
				return true, rule
			}
		}
		return false, rule
	case "checkbox":
		on, off := rule.Checked, rule.Off
		if on == "" {
			on = "TRUE"
		}
		if off == "" {
			off = "FALSE"
		}
		return strings.EqualFold(t, on) || strings.EqualFold(t, off), rule
	case "email":
		at := strings.IndexByte(t, '@')
		return at > 0 && strings.Contains(t[at:], ".") && !strings.ContainsAny(t, " ,;"), rule
	case "url":
		return strings.HasPrefix(t, "http://") || strings.HasPrefix(t, "https://") || strings.HasPrefix(t, "ftp://"), rule
	case "number", "date":
		var x float64
		var ok bool
		if rule.Kind == "date" {
			x, ok = dateOf(t)
		} else if isNumber(t) {
			x, _ = strconv.ParseFloat(t, 64)
			ok = true
		}
		if !ok {
			return false, rule
		}
		a1, _ := numOf(rule.V1)
		a2, _ := numOf(rule.V2)
		switch rule.Op {
		case "gt":
			return x > a1, rule
		case "gte":
			return x >= a1, rule
		case "lt":
			return x < a1, rule
		case "lte":
			return x <= a1, rule
		case "eq":
			return x == a1, rule
		case "ne":
			return x != a1, rule
		case "between":
			return x >= min(a1, a2) && x <= max(a1, a2), rule
		case "nbetween":
			return x < min(a1, a2) || x > max(a1, a2), rule
		}
		return true, rule
	case "text":
		l, v1 := strings.ToLower(t), strings.ToLower(rule.V1)
		switch rule.Op {
		case "contains":
			return strings.Contains(l, v1), rule
		case "ncontains":
			return !strings.Contains(l, v1), rule
		case "eq":
			return l == v1, rule
		}
		return true, rule
	case "custom":
		// the rule reads the cell as it would be after the edit, so work it out on a copy that holds the new text
		r, c, _ := ParseAddr(a)
		rr, _ := inRanges(parseRanges(rule.Range), r, c)
		f := strings.TrimPrefix(strings.TrimSpace(rule.V1), "=")
		old, had := e.g.Cells[a]
		e.g.Cells[a] = &Cell{V: text}
		ne := NewEval(e.g)
		ok := truthy(ne.formula(shiftFormula(f, r-rr.r1, c-rr.c1)))
		if had {
			e.g.Cells[a] = old
		} else {
			delete(e.g.Cells, a)
		}
		return ok, rule
	}
	return true, rule
}
