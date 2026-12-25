package sheets

import (
	"encoding/json"
	"strings"
	"testing"
)

func TestConditionalNotifications(t *testing.T) {
	g := grid(map[string]string{"A1": "Task", "B1": "Status", "C1": "Owner", "A2": "Ship", "B2": "Open", "C2": "ann@example.com", "A3": "Test", "B3": "Open", "C3": "bob@example.com"})
	rule := NotifyRule{ID: "n1", Name: "Done tasks", Range: "B2:B3", Conds: []NotifyCond{{Range: "B2:B3", Kind: "eq", V1: "Done"}}, To: []string{"lead@example.com"}, ToRange: "C2:C3"}
	if err := g.Apply(Op{T: "notify", ID: "n1", Notify: &rule}); err != nil {
		t.Fatal(err)
	}
	old := mustClone(t, g)
	op := Op{T: "set", Cells: []SetCell{{C: "B2", V: str("Done")}, {C: "B3", V: str("Blocked")}, {C: "A2", V: str("Ship it")}}}
	if err := g.Apply(op); err != nil {
		t.Fatal(err)
	}
	ns := NoticesFor(old, g, op)
	if len(ns) != 1 {
		t.Fatalf("notices %+v", ns)
	}
	n := ns[0]
	if len(n.Changes) != 1 || n.Changes[0].Cell != "B2" || n.Changes[0].Old != "Open" || n.Changes[0].New != "Done" {
		t.Errorf("changes %+v", n.Changes)
	}
	if strings.Join(n.To, ",") != "ann@example.com,lead@example.com" {
		t.Errorf("recipients %v", n.To)
	}
	if body := n.Text("Pat", "Plan"); !strings.Contains(body, "Open -> Done") || !strings.Contains(body, "Ship it | Done") {
		t.Errorf("body %q", body)
	}
	// the same value again, or a change outside the range, sends nothing
	old2 := mustClone(t, g)
	op2 := Op{T: "set", Cells: []SetCell{{C: "B2", V: str("Done")}, {C: "A3", V: str("x")}}}
	g.Apply(op2)
	if ns := NoticesFor(old2, g, op2); len(ns) != 0 {
		t.Errorf("sent for nothing: %+v", ns)
	}
	// bad rules
	for _, bad := range []NotifyRule{{ID: "x", Name: "", Range: "B2:B3", To: []string{"a@b.co"}}, {ID: "x", Name: "n", Range: "B2:B3"}, {ID: "x", Name: "n", Range: "B2:B3", To: []string{"not an address"}}, {ID: "x", Name: "n", Range: "B2:B3", To: []string{"a@b.co"}, Conds: []NotifyCond{{Range: "B2:B9", Kind: "eq"}}}} {
		b := bad
		if g.Apply(Op{T: "notify", ID: "x", Notify: &b}) == nil {
			t.Errorf("accepted %+v", bad)
		}
	}
	// the rule follows its rows, and ApplyAs stamps who set it
	g.Apply(Op{T: "ins", Axis: "r", At: 0, N: 1})
	if g.Notify[0].Range != "B3:B4" || g.Notify[0].ToRange != "C3:C4" || g.Notify[0].Conds[0].Range != "B3:B4" {
		t.Errorf("rule after insert %+v", g.Notify[0])
	}
	body := g.String()
	raw, _ := json.Marshal(Op{T: "notify", ID: "n2", Notify: &NotifyRule{ID: "n2", Name: "two", Range: "B3:B4", To: []string{"a@b.co"}}})
	nb, err := Kind{}.ApplyAs(body, raw, "u-pat")
	if err != nil {
		t.Fatal(err)
	}
	g2, _ := Parse(nb)
	if len(g2.Notify) != 2 || g2.Notify[1].By != "u-pat" {
		t.Errorf("stamp %+v", g2.Notify)
	}
}

func mustClone(t *testing.T, g *Grid) *Grid {
	t.Helper()
	c, err := Parse(g.String())
	if err != nil {
		t.Fatal(err)
	}
	return c
}
