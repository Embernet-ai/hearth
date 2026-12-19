package sheets

import (
	"encoding/json"
	"errors"
	"testing"
)

func opJSON(t *testing.T, op Op) json.RawMessage {
	b, err := json.Marshal(op)
	if err != nil {
		t.Fatal(err)
	}
	return b
}

func TestProtectedRanges(t *testing.T) {
	var k Kind
	body := grid(map[string]string{"A1": "1", "B2": "2", "C3": "3"}).String()
	apply := func(who string, op Op) (string, error) {
		return k.ApplyAs(body, opJSON(t, op), who)
	}
	var err error
	// Ann protects B1:C9 and the whole second tab is not protected
	body, err = apply("ann", Op{T: "protect", ID: "p1", Prot: &Protect{ID: "p1", Range: "B1:C9", Desc: "totals"}})
	if err != nil {
		t.Fatal(err)
	}
	g, _ := Parse(body)
	if len(g.Prot) != 1 || len(g.Prot[0].Editors) != 1 || g.Prot[0].Editors[0] != "ann" {
		t.Fatalf("the maker is the first editor: %+v", g.Prot)
	}
	set := func(a, v string) Op { return Op{T: "set", Cells: []SetCell{{C: a, V: &v}}} }
	if _, err := apply("bob", set("B2", "9")); !errors.Is(err, ErrProtected) {
		t.Fatalf("bob in the range: %v", err)
	}
	if _, err := apply("bob", set("A1", "9")); err != nil {
		t.Fatalf("bob outside: %v", err)
	}
	if _, err := apply("ann", set("B2", "9")); err != nil {
		t.Fatalf("ann: %v", err)
	}
	for name, op := range map[string]Op{
		"delete a row through it": {T: "del", Axis: "r", At: 1, N: 1},
		"insert inside it":        {T: "ins", Axis: "r", At: 1, N: 1}, // rows 1..9 hold B1:C9, row index 1 is inside
		"sort it":                 {T: "sort", Merge: &Merge{R1: 0, C1: 0, R2: 4, C2: 2}, Keys: []SortKey{{Col: 0}}},
		"merge across it":         {T: "merge", Merge: &Merge{R1: 0, C1: 0, R2: 0, C2: 1}},
		"lift the rule":           {T: "protect", ID: "p1"},
	} {
		if _, err := apply("bob", op); !errors.Is(err, ErrProtected) {
			t.Errorf("bob must not %s: %v", name, err)
		}
	}
	for name, op := range map[string]Op{
		"insert above it":            {T: "ins", Axis: "r", At: 0, N: 1},
		"delete a column left of it": {T: "del", Axis: "c", At: 0, N: 1},
		"widen a column":             {T: "w", Col: "B", Px: 120},
	} {
		if _, err := apply("bob", op); err != nil {
			t.Errorf("bob may %s: %v", name, err)
		}
	}
	// a warning rule refuses nobody
	body, _ = apply("ann", Op{T: "protect", ID: "p1", Prot: &Protect{ID: "p1", Range: "B1:C9", Warn: true}})
	if _, err := apply("bob", set("B2", "9")); err != nil {
		t.Fatalf("warn only: %v", err)
	}
	// rows moving carry the rule; a rule with the whole tab protected refuses any cell
	body, _ = apply("ann", Op{T: "protect", ID: "p2", Prot: &Protect{ID: "p2"}})
	if _, err := apply("bob", set("Z50", "1")); !errors.Is(err, ErrProtected) {
		t.Fatalf("whole tab: %v", err)
	}
	g, _ = Parse(body)
	g.Apply(Op{T: "ins", Axis: "r", At: 0, N: 2})
	if g.Prot[0].Range != "B3:C11" {
		t.Fatalf("%q", g.Prot[0].Range)
	}
	// no actor (code, the browser's copy) is never refused
	if g.Refuses(set("B3", "1"), "") {
		t.Fatal("refused with no actor")
	}
}
