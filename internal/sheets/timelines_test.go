package sheets

import "testing"

func TestTimelineView(t *testing.T) {
	g := grid(map[string]string{"A1": "Task", "B1": "Start", "C1": "End", "D1": "Team", "A2": "Plan", "B2": "2026-01-05", "C2": "2026-01-09", "D2": "Red"})
	tl := Timeline{ID: "t1", Name: "Plan", Range: "A1:D5", Title: "A", Start: "B", End: "C", Group: "D", Interval: "weeks", Mode: "condensed", Zoom: 150}
	if err := g.Apply(Op{T: "tview", ID: "t1", Timeline: &tl}); err != nil {
		t.Fatal(err)
	}
	for _, bad := range []Timeline{
		{ID: "x", Name: "n", Range: "A1:D5", Title: "A", Start: "B"},                                   // no end or duration
		{ID: "x", Name: "n", Range: "A1:D5", Title: "A", Start: "Z", End: "C"},                         // a column outside the data
		{ID: "x", Name: "", Range: "A1:D5", Title: "A", Start: "B", End: "C"},                          // no name
		{ID: "x", Name: "n", Range: "A1:D5", Title: "A", Start: "B", End: "C", Interval: "fortnights"}, // not an interval
		{ID: "x", Name: "n", Range: "A1:D5", Title: "A", Start: "B", End: "C", Zoom: 9},                // zoom out of range
		{ID: "x", Name: "n", Range: "A1:D1", Title: "A", Start: "B", End: "C"},                         // header only
	} {
		b := bad
		if g.Apply(Op{T: "tview", ID: "x", Timeline: &b}) == nil {
			t.Errorf("accepted %+v", bad)
		}
	}
	if err := g.Apply(Op{T: "ins", Axis: "c", At: 0, N: 1}); err != nil {
		t.Fatal(err)
	}
	if got := g.Timelines[0]; got.Range != "B1:E5" || got.Title != "B" || got.Start != "C" || got.End != "D" || got.Group != "E" {
		t.Errorf("after insert %+v", got)
	}
	g.Apply(Op{T: "del", Axis: "c", At: 3, N: 1}) // the End column goes: End is optional only with a duration, so the view goes
	if len(g.Timelines) != 0 {
		t.Errorf("a timeline with no end survived: %+v", g.Timelines)
	}
}
