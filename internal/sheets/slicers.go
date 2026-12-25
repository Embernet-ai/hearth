package sheets

import "strings"

// Slicers (Data > Add a slicer; Google's help 9245556). A slicer is a sheet object over one column of a block of data: it
// keeps the rows whose value in that column passes what the slicer lets through (the values ticked in its list, or a
// condition), and every chart and pivot table made from that data draws from those rows only. It never touches the
// cells or the formulas of the sheet. Apply names the charts and pivot tables it drives; with none named, it drives every
// one whose data overlaps the slicer's own.

// Slicer is one slicer on a tab.
type Slicer struct {
	ID    string   `json:"id"`
	Title string   `json:"title,omitempty"`
	Range string   `json:"range"`           // the data, one block, header row first
	Crit  Crit     `json:"crit"`            // the column and what it lets through; Crit.Col is the column of the sheet
	Def   *Crit    `json:"def,omitempty"`   // "Set current filters as default": what Reset puts back
	Apply []string `json:"apply,omitempty"` // ids of the charts and pivot tables it drives
}

// MaxSlicers bounds the slicers on one tab.
const MaxSlicers = 50

func (s Slicer) block() (rect, bool) {
	rs := parseRanges(s.Range)
	if len(rs) != 1 || rs[0].r2 <= rs[0].r1 || rs[0].c2 < rs[0].c1 || strings.Contains(s.Range, ",") {
		return rect{}, false
	}
	return rs[0], true
}

func (s Slicer) filter() *Filter {
	b, ok := s.block()
	if !ok || (len(s.Crit.Hide) == 0 && s.Crit.Kind == "") {
		return nil
	}
	return &Filter{R1: b.r1, C1: b.c1, R2: b.r2, C2: b.c2, Cols: []Crit{s.Crit}}
}

// applies says whether the slicer drives the chart or pivot table with this id and data block.
func (s Slicer) applies(id string, data rect) bool {
	if len(s.Apply) > 0 {
		for _, a := range s.Apply {
			if a == id {
				return true
			}
		}
		return false
	}
	b, ok := s.block()
	return ok && rectsHit(b, data)
}

func critOK(c Crit) bool {
	if c.Col < 0 || c.Col >= MaxCols || len(c.Hide) > MaxHidden || len(c.V1) > 500 || len(c.V2) > 500 {
		return false
	}
	return c.Kind == "" || validCondKind(c.Kind)
}

func validCondKind(k string) bool { return k != "" && len(k) < 40 }

func (g *Grid) setSlicer(op Op) error {
	id := op.ID
	if op.Slicer != nil && op.ID == "" {
		id = op.Slicer.ID
	}
	if id == "" || len(id) > 40 {
		return ErrBad
	}
	if op.Slicer != nil {
		s := *op.Slicer
		s.ID = id
		b, ok := s.block()
		if !ok || len(s.Title) > 100 || b.r2 >= MaxRows || b.c2 >= MaxCols || s.Crit.Col < b.c1 || s.Crit.Col > b.c2 || !critOK(s.Crit) || len(s.Apply) > 100 {
			return ErrBad
		}
		if s.Def != nil && (!critOK(*s.Def) || s.Def.Col != s.Crit.Col) {
			return ErrBad
		}
		*op.Slicer = s
	}
	var out []Slicer
	replaced := false
	for _, x := range g.Slicers {
		if x.ID != id {
			out = append(out, x)
			continue
		}
		replaced = true
		if op.Slicer != nil {
			out = append(out, *op.Slicer)
		}
	}
	if !replaced && op.Slicer != nil {
		if len(out) >= MaxSlicers {
			return ErrBad
		}
		out = append(out, *op.Slicer)
	}
	g.Slicers = out
	return nil
}

// moveSlicers carries each slicer's block and column along with its rows and columns; a slicer whose data or column is gone goes.
func (g *Grid) moveSlicers(row bool, op Op) {
	var out []Slicer
	for _, s := range g.Slicers {
		if s.Range = shiftRanges(s.Range, row, op.T == "del", op.At, op.N); s.Range == "" {
			continue
		}
		if !row {
			col, ok := ShiftCell(Addr(0, s.Crit.Col), false, op.T == "del", op.At, op.N)
			if !ok {
				continue
			}
			_, c, _ := ParseAddr(col)
			s.Crit.Col = c
			if s.Def != nil {
				d := *s.Def
				d.Col = c
				s.Def = &d
			}
		}
		out = append(out, s)
	}
	g.Slicers = out
}

// SlicerHidden is the rows of the data block data that this tab's slicers keep out of the chart or pivot table with the
// id, worked out from what the cells show.
func (e *Eval) SlicerHidden(id string, data rect) map[int]bool {
	out := map[int]bool{}
	for _, s := range e.g.Slicers {
		if !s.applies(id, data) {
			continue
		}
		for r := range e.FilterHidden(s.filter()) {
			out[r] = true
		}
	}
	return out
}

// slicedSource drops from a pivot table's source the rows its slicers turn away.
func (e *Eval) slicedSource(p *Pivot, src *Arr) *Arr {
	if len(e.g.Slicers) == 0 || src == nil || src.R < 2 {
		return src
	}
	ref := afterBang(p.Src)
	if i := strings.IndexByte(p.Src, '!'); i >= 0 && !strings.EqualFold(strings.Trim(p.Src[:i], "'"), e.g.TabName()) {
		return src // data on another tab: that tab's slicers are not this tab's
	}
	rs := parseRanges(ref)
	if len(rs) != 1 {
		return src
	}
	hid := e.SlicerHidden(p.ID, rs[0])
	if len(hid) == 0 {
		return src
	}
	out := &Arr{C: src.C}
	for r := 0; r < src.R; r++ {
		if r > 0 && hid[rs[0].r1+r] {
			continue
		}
		out.V = append(out.V, rowOf(src, r)...)
		out.R++
	}
	return out
}
