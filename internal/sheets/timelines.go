package sheets

import "strings"

// Timeline views (Insert > Timeline; Google's help 12935277 and 12934572). A timeline is a sheet object over a block of
// data, header row first: each row becomes a card with a title, a start date and an end date (or a start and a duration
// in days), optionally a color, a detail line and a group that puts several cards on one row. The cards come from the
// cells, so the timeline never holds a copy: change the cell and the card moves.

// Timeline is one timeline view on a tab. The column fields are column letters of the sheet, empty for none.
type Timeline struct {
	ID         string `json:"id"`
	Name       string `json:"name"`
	Range      string `json:"range"` // the data, one block, header row first
	Title      string `json:"title"`
	Start      string `json:"start"`
	End        string `json:"end,omitempty"`
	Duration   string `json:"dur,omitempty"` // days as a number, or hh:mm:ss; used when there is no End
	Color      string `json:"color,omitempty"`
	Detail     string `json:"detail,omitempty"`
	Group      string `json:"group,omitempty"`
	NoWeekends bool   `json:"nowe,omitempty"` // a Duration counts weekdays only
	Interval   string `json:"iv,omitempty"`   // days, weeks, months, quarters, years or multiyear; empty is weeks
	Mode       string `json:"mode,omitempty"` // comfortable, condensed or collapsed; empty is comfortable
	Zoom       int    `json:"zoom,omitempty"` // percent, 25 to 400; empty is 100
	Clip       bool   `json:"clip,omitempty"` // text clip instead of overflow
}

// MaxTimelines bounds the timeline views on one tab.
const MaxTimelines = 20

func (t Timeline) block() (rect, bool) {
	rs := parseRanges(t.Range)
	if len(rs) != 1 || strings.Contains(t.Range, ",") || rs[0].r2 <= rs[0].r1 || rs[0].c2 < rs[0].c1 {
		return rect{}, false
	}
	return rs[0], true
}

func (t Timeline) colIn(l string, b rect, need bool) bool {
	if l == "" {
		return !need
	}
	i := ColIndex(strings.ToUpper(l))
	return i >= b.c1 && i <= b.c2 && ColName(i) == strings.ToUpper(l)
}

func (t Timeline) valid() bool {
	b, ok := t.block()
	if !ok || strings.TrimSpace(t.Name) == "" || len(t.Name) > 100 || b.r2 >= MaxRows || b.c2 >= MaxCols {
		return false
	}
	if !t.colIn(t.Title, b, true) || !t.colIn(t.Start, b, true) || !t.colIn(t.End, b, false) || !t.colIn(t.Duration, b, false) || !t.colIn(t.Color, b, false) || !t.colIn(t.Detail, b, false) || !t.colIn(t.Group, b, false) {
		return false
	}
	if t.End == "" && t.Duration == "" {
		return false // a card needs an end date or a duration
	}
	switch t.Interval {
	case "", "days", "weeks", "months", "quarters", "years", "multiyear":
	default:
		return false
	}
	switch t.Mode {
	case "", "comfortable", "condensed", "collapsed":
	default:
		return false
	}
	return t.Zoom == 0 || (t.Zoom >= 25 && t.Zoom <= 400)
}

func (g *Grid) setTimeline(op Op) error {
	id := op.ID
	if op.Timeline != nil && id == "" {
		id = op.Timeline.ID
	}
	if id == "" || len(id) > 40 {
		return ErrBad
	}
	if op.Timeline != nil {
		t := *op.Timeline
		t.ID = id
		t.Name = strings.TrimSpace(t.Name)
		if !t.valid() {
			return ErrBad
		}
		*op.Timeline = t
	}
	var out []Timeline
	replaced := false
	for _, x := range g.Timelines {
		if x.ID != id {
			out = append(out, x)
			continue
		}
		replaced = true
		if op.Timeline != nil {
			out = append(out, *op.Timeline)
		}
	}
	if !replaced && op.Timeline != nil {
		if len(out) >= MaxTimelines {
			return ErrBad
		}
		out = append(out, *op.Timeline)
	}
	g.Timelines = out
	return nil
}

// shiftTimeline moves a timeline's block and column letters with the rows and columns; ok is false when its data is gone.
func shiftTimeline(t Timeline, row, del bool, at, n int) (Timeline, bool) {
	if t.Range = shiftRanges(t.Range, row, del, at, n); t.Range == "" {
		return t, false
	}
	if row {
		return t, true
	}
	move := func(l string, need bool) (string, bool) {
		if l == "" {
			return "", true
		}
		a, ok := ShiftCell(l+"1", false, del, at, n)
		if !ok {
			return "", !need
		}
		_, c, _ := ParseAddr(a)
		return ColName(c), true
	}
	var ok bool
	if t.Title, ok = move(t.Title, true); !ok {
		return t, false
	}
	if t.Start, ok = move(t.Start, true); !ok {
		return t, false
	}
	t.End, _ = move(t.End, false)
	t.Duration, _ = move(t.Duration, false)
	t.Color, _ = move(t.Color, false)
	t.Detail, _ = move(t.Detail, false)
	t.Group, _ = move(t.Group, false)
	return t, t.valid()
}

func (g *Grid) moveTimelines(row bool, op Op) {
	var out []Timeline
	for _, t := range g.Timelines {
		if nt, ok := shiftTimeline(t, row, op.T == "del", op.At, op.N); ok {
			out = append(out, nt)
		}
	}
	g.Timelines = out
}
