package sheets

import "strings"

// Notes are the plain text pinned to a cell, as Sheets keeps with "Insert note". They are not comments: nobody replies
// to one and it has no author thread, it is the cell's own margin. A note moves with its cell when rows or columns are
// inserted or deleted, and goes when its cell does.

// Note is one note.
type Note struct {
	Cell string `json:"c"`
	Text string `json:"t"`
}

// MaxNotes and MaxNote bound the notes on one tab and the length of one.
const (
	MaxNotes = 5000
	MaxNote  = 2000
)

// setNote sets, replaces or (with no text) lifts the note on the cell named by op.ID.
func (g *Grid) setNote(op Op) error {
	cell := strings.ToUpper(strings.TrimSpace(op.ID))
	r, c, ok := ParseAddr(cell)
	if !ok || r >= MaxRows || c >= MaxCols || len(op.Note) > MaxNote {
		return ErrBad
	}
	out := make([]Note, 0, len(g.Notes)+1)
	for _, n := range g.Notes {
		if n.Cell != cell {
			out = append(out, n)
		}
	}
	if strings.TrimSpace(op.Note) != "" {
		if len(out) >= MaxNotes {
			return ErrBad
		}
		out = append(out, Note{Cell: cell, Text: op.Note})
	}
	if len(out) == 0 {
		out = nil
	}
	g.Notes = out
	return nil
}

// moveNotes carries each note along with its cell; a note whose row or column is deleted goes.
func (g *Grid) moveNotes(row bool, op Op) {
	var out []Note
	for _, n := range g.Notes {
		cell := RewriteRefs(n.Cell, row, op.T == "del", op.At, op.N)
		if cell == "" || strings.Contains(cell, "#REF!") {
			continue
		}
		n.Cell = cell
		out = append(out, n)
	}
	g.Notes = out
}

// ShiftCell is where the cell addr is after rows (row) or columns are inserted or deleted at index at, n of them;
// ok is false when a delete takes the cell. It is how a comment pinned to a cell follows the cell.
func ShiftCell(addr string, row, del bool, at, n int) (string, bool) {
	cell := RewriteRefs(addr, row, del, at, n)
	if cell == "" || strings.Contains(cell, "#REF!") {
		return "", false
	}
	return cell, true
}
