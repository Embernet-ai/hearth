package sheets

import (
	"encoding/json"
	"testing"
)

func TestNotesFollowTheirCell(t *testing.T) {
	var k Kind
	body := grid(map[string]string{"A1": "1", "B3": "2"}).String()
	var err error
	if body, err = k.Apply(body, opJSON(t, Op{T: "note", ID: "b3", Note: "check this"})); err != nil {
		t.Fatal(err)
	}
	g, _ := Parse(body)
	if len(g.Notes) != 1 || g.Notes[0].Cell != "B3" || g.Notes[0].Text != "check this" {
		t.Fatalf("note: %+v", g.Notes)
	}
	// a row put above moves it down, a column before moves it right
	if body, err = k.Apply(body, opJSON(t, Op{T: "ins", Axis: "r", At: 0, N: 2})); err != nil {
		t.Fatal(err)
	}
	if body, err = k.Apply(body, opJSON(t, Op{T: "ins", Axis: "c", At: 0, N: 1})); err != nil {
		t.Fatal(err)
	}
	g, _ = Parse(body)
	if len(g.Notes) != 1 || g.Notes[0].Cell != "C5" {
		t.Fatalf("moved: %+v", g.Notes)
	}
	// a concurrent note edit is rebased over a row insert
	r, err := k.Transform(opJSON(t, Op{T: "note", ID: "C5", Note: "x"}), opJSON(t, Op{T: "ins", Axis: "r", At: 0, N: 1}))
	if err != nil {
		t.Fatal(err)
	}
	var op Op
	_ = json.Unmarshal(r, &op)
	if op.ID != "C6" {
		t.Fatalf("transform: %+v", op)
	}
	// deleting its row takes it; lifting with empty text also works
	if body, err = k.Apply(body, opJSON(t, Op{T: "del", Axis: "r", At: 4, N: 1})); err != nil {
		t.Fatal(err)
	}
	g, _ = Parse(body)
	if len(g.Notes) != 0 {
		t.Fatalf("gone: %+v", g.Notes)
	}
	if c, ok := ShiftCell("B3", true, false, 1, 2); !ok || c != "B5" {
		t.Fatalf("shift: %s %v", c, ok)
	}
	if _, ok := ShiftCell("B3", true, true, 2, 1); ok {
		t.Fatal("deleted row keeps cell")
	}
}
