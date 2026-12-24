package sheets

import "strings"

// Tables. Convert to table (Ctrl+Alt+T) turns a block into a named table: its first row is the header, the rows under it are
// banded, and each column has a filter button. A table is a property of a tab that moves with its rows and columns, the same
// way a protected range does, and the page and the server work it out by the same rules (the page's copy is in sheets.js, held
// to this one by the vectors). The filter buttons are the tab's filter over the same block, which the page sets in the same
// step, so sorting and filtering a table is the filter's own work.

// Table is one table on a tab. Range is one block, header row first. NoBand turns the banding off, and Color is the header
// fill.
type Table struct {
	ID     string `json:"id"`
	Name   string `json:"name"`
	Range  string `json:"range"`
	NoBand bool   `json:"noband,omitempty"`
	Color  string `json:"color,omitempty"`
}

// MaxTables bounds the tables on one tab.
const MaxTables = 50

func (t Table) block() (rect, bool) {
	rs := parseRanges(t.Range)
	if len(rs) != 1 || rs[0].r2 < rs[0].r1 || rs[0].c2 < rs[0].c1 {
		return rect{}, false
	}
	return rs[0], true
}

func validTableColor(c string) bool {
	if c == "" {
		return true
	}
	if len(c) != 7 || c[0] != '#' {
		return false
	}
	for _, ch := range c[1:] {
		if !(ch >= '0' && ch <= '9' || ch >= 'a' && ch <= 'f' || ch >= 'A' && ch <= 'F') {
			return false
		}
	}
	return true
}

// setTable sets, replaces or (with no table) removes the table with an ID. A table needs a name of 1 to 100 characters that no
// other table on the tab has, one block of at least a header row, and room that no other table takes.
func (g *Grid) setTable(op Op) error {
	id := op.ID
	if op.Table != nil {
		id = op.Table.ID
		if op.ID != "" {
			id = op.ID
		}
	}
	if id == "" || len(id) > 40 {
		return ErrBad
	}
	if op.Table != nil {
		t := *op.Table
		t.ID = id
		t.Name = strings.TrimSpace(t.Name)
		b, ok := t.block()
		if !ok || t.Name == "" || len(t.Name) > 100 || !validTableColor(t.Color) || b.r2 >= MaxRows || b.c2 >= MaxCols {
			return ErrBad
		}
		for _, x := range g.Tables {
			if x.ID == id {
				continue
			}
			if strings.EqualFold(x.Name, t.Name) {
				return ErrBad
			}
			if xb, ok := x.block(); ok && rectsHit(xb, b) {
				return ErrBad
			}
		}
		*op.Table = t
	}
	var out []Table
	replaced := false
	for _, x := range g.Tables {
		if x.ID != id {
			out = append(out, x)
			continue
		}
		replaced = true
		if op.Table != nil {
			out = append(out, *op.Table)
		}
	}
	if !replaced && op.Table != nil {
		if len(out) >= MaxTables {
			return ErrBad
		}
		out = append(out, *op.Table)
	}
	g.Tables = out
	return nil
}

// moveTables carries each table's block along with its rows and columns; a table whose block is gone goes too.
func (g *Grid) moveTables(row bool, op Op) {
	var out []Table
	for _, t := range g.Tables {
		if t.Range = shiftRanges(t.Range, row, op.T == "del", op.At, op.N); t.Range == "" {
			continue
		}
		out = append(out, t)
	}
	g.Tables = out
}
