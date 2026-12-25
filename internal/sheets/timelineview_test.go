//go:build !(js && wasm)

package sheets

import (
	"strings"
	"testing"
)

func TestTimelineLayoutAndSVG(t *testing.T) {
	g := grid(map[string]string{"A1": "Task", "B1": "Start", "C1": "End", "D1": "Team", "A2": "Ship", "B2": "2026-03-02", "C2": "2026-03-06", "D2": "Red", "A3": "Test <b>", "B3": "2026-03-04", "C3": "2026-03-10", "D3": "Blue", "A4": "No date", "B4": "", "C4": ""})
	tl := Timeline{ID: "t", Name: "Plan", Range: "A1:D4", Title: "A", Start: "B", End: "C", Color: "D", Interval: "weeks"}
	if err := g.Apply(Op{T: "tview", ID: "t", Timeline: &tl}); err != nil {
		t.Fatal(err)
	}
	e := NewEval(g)
	now := 46083 // 2026-03-02
	l := g.TimelineLayout(e, tl, now, nil)
	if len(l.Cards) != 2 || l.Lanes != 2 {
		t.Fatalf("cards %+v lanes %d", l.Cards, l.Lanes)
	}
	if l.Cards[0].End-l.Cards[0].Start != 4 || l.Cards[0].Fill == l.Cards[1].Fill {
		t.Errorf("cards %+v", l.Cards)
	}
	if len(l.Ticks) == 0 || l.Ticks[0].Label == "" || l.Width < 300 {
		t.Errorf("axis %+v", l.Ticks)
	}
	svg := string(TimelineSVG(l, "Plan"))
	if !strings.HasPrefix(svg, "<svg") || !strings.Contains(svg, "Test &lt;b&gt;") || strings.Contains(svg, "<b>") {
		t.Errorf("svg %s", svg)
	}
	// a duration instead of an end, in weekdays
	g2 := grid(map[string]string{"A1": "T", "B1": "S", "C1": "D", "A2": "x", "B2": "2026-03-06", "C2": "3"})
	tl2 := Timeline{ID: "t", Name: "P", Range: "A1:C2", Title: "A", Start: "B", Duration: "C", NoWeekends: true}
	l2 := g2.TimelineLayout(NewEval(g2), tl2, 46085, nil)
	if len(l2.Cards) != 1 || l2.Cards[0].End-l2.Cards[0].Start != 4 { // Fri, then Mon and Tue
		t.Errorf("weekday duration %+v", l2.Cards)
	}
}
