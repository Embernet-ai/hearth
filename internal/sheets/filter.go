package sheets

import (
	"sort"
	"strings"
)

// Hidden rows and columns, row and column groups, the filter and the saved filter views. All of them are properties of
// a tab that move with its rows and columns, and the page and the server work them out by the same rules (the page's
// copy is in sheets.js, held to this one by the vectors).

// Span is a run of rows or columns, zero based and inclusive; Ax is "r" or "c".
type Span struct {
	Ax string `json:"ax"`
	A  int    `json:"a"`
	B  int    `json:"b"`
}

// Group is a run of rows or columns that can be folded out of the way. Groups nest, and a folded group hides its run.
type Group struct {
	Ax   string `json:"ax"`
	A    int    `json:"a"`
	B    int    `json:"b"`
	Fold bool   `json:"fold,omitempty"`
}

// Crit is what one column of a filter lets through. Every part that is set must hold. Hide lists the shown texts that are
// turned off in the value list, Kind is a condition of the kind conditional formatting has, and Bg and Fg keep only cells
// with that fill or text color ("none" keeps the cells with none).
type Crit struct {
	Col  int      `json:"c"`
	Hide []string `json:"hide,omitempty"`
	Kind string   `json:"kind,omitempty"`
	V1   string   `json:"v1,omitempty"`
	V2   string   `json:"v2,omitempty"`
	Bg   string   `json:"bg,omitempty"`
	Fg   string   `json:"fg,omitempty"`
}

// Filter is a block whose first row is the header and whose other rows are shown or hidden by what each column's
// criteria let through. The sheet's own filter has no ID; a filter view has an ID and a name and is for one person at a
// time, who chooses it on their own screen.
type Filter struct {
	ID   string `json:"id,omitempty"`
	Name string `json:"name,omitempty"`
	R1   int    `json:"r1"`
	C1   int    `json:"c1"`
	R2   int    `json:"r2"`
	C2   int    `json:"c2"`
	Cols []Crit `json:"cols,omitempty"`
}

// Limits that keep one sheet a size a page can hold.
const (
	MaxHide   = 2000
	MaxGroups = 500
	MaxDepth  = 8
	MaxViews  = 50
	MaxHidden = 20000 // values in one filter column's list
)

func spanOf(op Op) (Span, bool) {
	if (op.Axis != "r" && op.Axis != "c") || op.At < 0 || op.N < 1 {
		return Span{}, false
	}
	lim := MaxCols
	if op.Axis == "r" {
		lim = MaxRows
	}
	if op.At+op.N > lim {
		return Span{}, false
	}
	return Span{op.Axis, op.At, op.At + op.N - 1}, true
}

// normSpans sorts spans and joins those that touch or overlap.
func normSpans(in []Span) []Span {
	s := append([]Span(nil), in...)
	sort.Slice(s, func(i, j int) bool {
		if s[i].Ax != s[j].Ax {
			return s[i].Ax < s[j].Ax
		}
		return s[i].A < s[j].A
	})
	var out []Span
	for _, x := range s {
		if n := len(out); n > 0 && out[n-1].Ax == x.Ax && x.A <= out[n-1].B+1 {
			out[n-1].B = max(out[n-1].B, x.B)
			continue
		}
		out = append(out, x)
	}
	return out
}

// hideSpan hides a run of rows or columns, or with un shows it again.
func (g *Grid) hideSpan(op Op) error {
	sp, ok := spanOf(op)
	if !ok {
		return ErrBad
	}
	var out []Span
	if !op.Un {
		out = append(append(out, g.Hide...), sp)
		if g.Hide == nil {
			out = []Span{sp}
		}
	} else {
		for _, x := range g.Hide {
			if x.Ax != sp.Ax || x.B < sp.A || x.A > sp.B {
				out = append(out, x)
				continue
			}
			if x.A < sp.A {
				out = append(out, Span{x.Ax, x.A, sp.A - 1})
			}
			if x.B > sp.B {
				out = append(out, Span{x.Ax, sp.B + 1, x.B})
			}
		}
	}
	out = normSpans(out)
	if len(out) > MaxHide {
		return ErrBad
	}
	g.Hide = out
	return nil
}

func (g *Grid) depthAt(ax string, a, b int) int {
	n := 0
	for _, x := range g.Groups {
		if x.Ax == ax && x.A <= a && x.B >= b {
			n++
		}
	}
	return n
}

// deepest is the most groups that cover one row or column of a run.
func (g *Grid) deepest(ax string, a, b int) int {
	best := 0
	pts := []int{a}
	for _, x := range g.Groups {
		if x.Ax == ax && x.A > a && x.A <= b {
			pts = append(pts, x.A)
		}
	}
	for _, p := range pts {
		if n := g.depthAt(ax, p, p); n > best {
			best = n
		}
	}
	return best
}

// groupSpan groups a run, or with un removes the group that is exactly it, else the innermost one holding it, else the
// groups inside it. A group beyond the depth Sheets allows, or one that is already there, changes nothing.
func (g *Grid) groupSpan(op Op) error {
	sp, ok := spanOf(op)
	if !ok {
		return ErrBad
	}
	if !op.Un {
		for _, x := range g.Groups {
			if x.Ax == sp.Ax && x.A == sp.A && x.B == sp.B {
				return nil
			}
		}
		if g.deepest(sp.Ax, sp.A, sp.B) >= MaxDepth || len(g.Groups) >= MaxGroups {
			return nil
		}
		g.Groups = append(g.Groups, Group{sp.Ax, sp.A, sp.B, false})
		g.sortGroups()
		return nil
	}
	best := -1
	for i, x := range g.Groups {
		if x.Ax != sp.Ax || x.A > sp.A || x.B < sp.B {
			continue
		}
		if x.A == sp.A && x.B == sp.B {
			best = i
			break
		}
		if best < 0 || x.B-x.A < g.Groups[best].B-g.Groups[best].A {
			best = i
		}
	}
	var out []Group
	if best >= 0 {
		out = append(out, g.Groups[:best]...)
		out = append(out, g.Groups[best+1:]...)
	} else {
		for _, x := range g.Groups {
			if x.Ax == sp.Ax && x.A >= sp.A && x.B <= sp.B {
				continue
			}
			out = append(out, x)
		}
	}
	g.Groups = out
	return nil
}

func (g *Grid) sortGroups() {
	sort.SliceStable(g.Groups, func(i, j int) bool {
		a, b := g.Groups[i], g.Groups[j]
		if a.Ax != b.Ax {
			return a.Ax < b.Ax
		}
		if a.A != b.A {
			return a.A < b.A
		}
		return a.B > b.B
	})
}

// foldGroup folds the group that is exactly the run, or with un opens it.
func (g *Grid) foldGroup(op Op) error {
	sp, ok := spanOf(op)
	if !ok {
		return ErrBad
	}
	for i, x := range g.Groups {
		if x.Ax == sp.Ax && x.A == sp.A && x.B == sp.B {
			g.Groups[i].Fold = !op.Un
		}
	}
	return nil
}

func (f *Filter) valid() bool {
	if f == nil || f.R1 < 0 || f.C1 < 0 || f.R2 < f.R1 || f.C2 < f.C1 || f.R2 >= MaxRows || f.C2 >= MaxCols || len(f.Cols) > MaxCols {
		return false
	}
	for _, c := range f.Cols {
		if c.Col < f.C1 || c.Col > f.C2 || len(c.Hide) > MaxHidden {
			return false
		}
	}
	return true
}

// setFilter sets the sheet's filter, or with none removes it.
func (g *Grid) setFilter(op Op) error {
	if op.Filter == nil {
		g.Filter = nil
		return nil
	}
	if !op.Filter.valid() {
		return ErrBad
	}
	f := *op.Filter
	f.ID, f.Name = "", ""
	g.Filter = &f
	return nil
}

// setView sets or replaces the filter view with an ID, or with no filter removes it.
func (g *Grid) setView(op Op) error {
	id := op.ID
	if op.Filter != nil {
		id = op.Filter.ID
		if op.ID != "" {
			id = op.ID
		}
	}
	if id == "" || len(id) > 40 {
		return ErrBad
	}
	if op.Filter != nil && (!op.Filter.valid() || len(op.Filter.Name) > 100) {
		return ErrBad
	}
	var out []Filter
	replaced := false
	for _, v := range g.Views {
		if v.ID != id {
			out = append(out, v)
			continue
		}
		replaced = true
		if op.Filter != nil {
			nv := *op.Filter
			nv.ID = id
			out = append(out, nv)
		}
	}
	if !replaced && op.Filter != nil {
		if len(out) >= MaxViews {
			return ErrBad
		}
		nv := *op.Filter
		nv.ID = id
		out = append(out, nv)
	}
	g.Views = out
	return nil
}

// shiftFilter moves a filter for a row or column insert or delete; nil when a delete takes all of it.
func shiftFilter(f Filter, row, del bool, at, n int) *Filter {
	if row {
		lo, hi, ok := shiftSpan(f.R1, f.R2, del, at, n)
		if !ok {
			return nil
		}
		f.R1, f.R2 = lo, hi
		return &f
	}
	lo, hi, ok := shiftSpan(f.C1, f.C2, del, at, n)
	if !ok {
		return nil
	}
	var cols []Crit
	for _, c := range f.Cols {
		if del && c.Col >= at && c.Col < at+n {
			continue
		}
		if c.Col >= at {
			if del {
				c.Col -= n
			} else {
				c.Col += n
			}
		}
		cols = append(cols, c)
	}
	f.C1, f.C2, f.Cols = lo, hi, cols
	return &f
}

// moveLayout carries hidden runs, groups, the filter and the views along when rows or columns are inserted or deleted.
func (g *Grid) moveLayout(row bool, op Op) {
	ax := "c"
	if row {
		ax = "r"
	}
	del := op.T == "del"
	var hide []Span
	for _, s := range g.Hide {
		if s.Ax == ax {
			lo, hi, ok := shiftSpan(s.A, s.B, del, op.At, op.N)
			if !ok {
				continue
			}
			s.A, s.B = lo, hi
		}
		hide = append(hide, s)
	}
	g.Hide = normSpans(hide)
	if len(g.Hide) == 0 {
		g.Hide = nil
	}
	var groups []Group
	for _, x := range g.Groups {
		if x.Ax == ax {
			lo, hi, ok := shiftSpan(x.A, x.B, del, op.At, op.N)
			if !ok {
				continue
			}
			x.A, x.B = lo, hi
		}
		groups = append(groups, x)
	}
	g.Groups = groups
	g.sortGroups()
	if g.Filter != nil {
		g.Filter = shiftFilter(*g.Filter, row, del, op.At, op.N)
	}
	var views []Filter
	for _, v := range g.Views {
		if nv := shiftFilter(v, row, del, op.At, op.N); nv != nil {
			views = append(views, *nv)
		}
	}
	g.Views = views
}

// HiddenAxis is every row (or column) kept out of sight by a hidden run or a folded group.
func (g *Grid) HiddenAxis(ax string) map[int]bool {
	out := map[int]bool{}
	for _, s := range g.Hide {
		if s.Ax == ax {
			for i := s.A; i <= s.B; i++ {
				out[i] = true
			}
		}
	}
	for _, x := range g.Groups {
		if x.Ax == ax && x.Fold {
			for i := x.A; i <= x.B; i++ {
				out[i] = true
			}
		}
	}
	return out
}

// FilterHidden is the rows a filter turns away, worked out from what the cells show. The header row is always shown.
func (e *Eval) FilterHidden(f *Filter) map[int]bool {
	out := map[int]bool{}
	if f == nil || len(f.Cols) == 0 {
		return out
	}
	for r := f.R1 + 1; r <= f.R2; r++ {
		for _, c := range f.Cols {
			if !e.crit(f, c, r) {
				out[r] = true
				break
			}
		}
	}
	return out
}

func (e *Eval) crit(f *Filter, c Crit, r int) bool {
	a := Addr(r, c.Col)
	cell := e.g.Cells[a]
	var fm *Format
	if cell != nil {
		fm = cell.F
	}
	v := e.Cell(a)
	shown := ""
	if v.K != 0 {
		shown = DisplayIn(v, fm, e.locale())
	}
	for _, h := range c.Hide {
		if h == shown {
			return false
		}
	}
	if c.Bg != "" {
		have := "none"
		if fm != nil && fm.Bg != "" {
			have = strings.ToLower(fm.Bg)
		}
		if have != strings.ToLower(c.Bg) {
			return false
		}
	}
	if c.Fg != "" {
		have := "none"
		if fm != nil && fm.Fg != "" {
			have = strings.ToLower(fm.Fg)
		}
		if have != strings.ToLower(c.Fg) {
			return false
		}
	}
	if c.Kind != "" {
		if !e.cond(CondRule{Kind: c.Kind, V1: c.V1, V2: c.V2}, r, c.Col, v, rect{f.R1 + 1, c.Col, f.R2, c.Col}) {
			return false
		}
	}
	return true
}

// HiddenRows is every row the sheet shows nothing of: the hidden runs, the folded groups, and what its filter turns away.
func (g *Grid) HiddenRows(e *Eval) map[int]bool {
	out := g.HiddenAxis("r")
	for r := range e.FilterHidden(g.Filter) {
		out[r] = true
	}
	return out
}
