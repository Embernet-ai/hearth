package sheets

import (
	"errors"
	"strings"
)

// RangeValues is the cells of an A1 range as they show (formulas worked out, number formats applied), for a document that
// shows part of a sheet. tab names the tab; empty is the first. A range may be one cell ("B2") or a block ("A1:D10"),
// and is limited to 500 rows and 50 columns.
func (g *Grid) RangeValues(tab, a1 string) ([][]string, error) {
	t := g
	if tab != "" {
		if t = g.ByName(tab); t == nil {
			return nil, errors.New("no such tab")
		}
	}
	parts := strings.Split(strings.ToUpper(strings.TrimSpace(a1)), ":")
	if len(parts) < 1 || len(parts) > 2 || parts[0] == "" {
		return nil, errors.New("give a range such as A1:D10")
	}
	r1, c1, ok := ParseAddr(parts[0])
	if !ok {
		return nil, errors.New("give a range such as A1:D10")
	}
	r2, c2 := r1, c1
	if len(parts) == 2 {
		if r2, c2, ok = ParseAddr(parts[1]); !ok {
			return nil, errors.New("give a range such as A1:D10")
		}
	}
	if r2 < r1 {
		r1, r2 = r2, r1
	}
	if c2 < c1 {
		c1, c2 = c2, c1
	}
	if r2-r1 >= 500 || c2-c1 >= 50 {
		return nil, errors.New("that range is too large: 500 rows and 50 columns at most")
	}
	e := NewEval(t)
	out := make([][]string, 0, r2-r1+1)
	for r := r1; r <= r2; r++ {
		row := make([]string, 0, c2-c1+1)
		for c := c1; c <= c2; c++ {
			a := Addr(r, c)
			if cell := t.Cells[a]; cell != nil && cell.V != "" {
				row = append(row, DisplayIn(e.Cell(a), cell.F, e.locale()))
			} else {
				row = append(row, "")
			}
		}
		out = append(out, row)
	}
	return out, nil
}
