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

func TestNotificationsOnSortsMovesAndImports(t *testing.T) {
	g := grid(map[string]string{"A1": "Task", "B1": "Status", "C1": "Owner", "A2": "Ship", "B2": "Open", "C2": "ann@example.com", "A3": "Test", "B3": "Done", "C3": "bob@example.com", "A4": "Doc", "B4": "Open", "C4": "cy@example.com"})
	r1 := NotifyRule{ID: "n1", Name: "Any status", Range: "B2:B4", To: []string{"lead@example.com"}}
	r2 := NotifyRule{ID: "n2", Name: "Task names", Range: "A2:A4", To: []string{"lead@example.com", "ops@example.com"}}
	for _, r := range []NotifyRule{r1, r2} {
		r := r
		if err := g.Apply(Op{T: "notify", ID: r.ID, Notify: &r}); err != nil {
			t.Fatal(err)
		}
	}
	// a sort that reorders rows fires both rules, and each person gets one mail
	old := mustClone(t, g)
	sortOp := Op{T: "sort", Merge: &Merge{R1: 0, C1: 0, R2: 3, C2: 2}, Header: true, Keys: []SortKey{{Col: 0}}}
	if err := g.Apply(sortOp); err != nil {
		t.Fatal(err)
	}
	ns := NoticesFor(old, g, sortOp)
	if len(ns) != 2 {
		t.Fatalf("sort notices %+v", ns)
	}
	ds := Digests(ns)
	if len(ds) != 2 || ds[0].To != "lead@example.com" || len(ds[0].Notices) != 2 || ds[1].To != "ops@example.com" || len(ds[1].Notices) != 1 {
		t.Fatalf("digests %+v", ds)
	}
	if sub := ds[0].Subject("Plan"); sub != "Plan: 2 notification rules fired" {
		t.Errorf("subject %q", sub)
	}
	if sub := ds[1].Subject("Plan"); sub != "Plan: Task names" {
		t.Errorf("subject %q", sub)
	}
	if body := ds[0].Text("Pat", "Plan"); !strings.Contains(body, "Rule: Any status") || !strings.Contains(body, "Rule: Task names") {
		t.Errorf("body %q", body)
	}
	// sorting a block that is already in order sends nothing
	old = mustClone(t, g)
	if err := g.Apply(sortOp); err != nil {
		t.Fatal(err)
	}
	if ns := NoticesFor(old, g, sortOp); len(ns) != 0 {
		t.Errorf("sent for an unchanged sort: %+v", ns)
	}
	// rows moving with an insert or a delete are not changes
	old = mustClone(t, g)
	ins := Op{T: "ins", Axis: "r", At: 1, N: 1}
	if err := g.Apply(ins); err != nil {
		t.Fatal(err)
	}
	if ns := NoticesFor(old, g, ins); len(ns) != 0 {
		t.Errorf("sent for a moved row: %+v", ns)
	}
	// a delete that takes a watched row away leaves the rows below where they were
	old = mustClone(t, g)
	del := Op{T: "del", Axis: "r", At: 2, N: 1}
	if err := g.Apply(del); err != nil {
		t.Fatal(err)
	}
	if ns := NoticesFor(old, g, del); len(ns) != 0 {
		t.Errorf("sent for a delete: %+v", ns)
	}
	// a paste or an import is a set of many cells and fires once for the lot
	old = mustClone(t, g)
	imp := Op{T: "set", Cells: []SetCell{{C: "A3", V: str("Pasted 1")}, {C: "A4", V: str("Pasted 2")}, {C: "B3", V: str("Late")}}}
	if err := g.Apply(imp); err != nil {
		t.Fatal(err)
	}
	ns = NoticesFor(old, g, imp)
	if len(ns) != 2 {
		t.Fatalf("import notices %+v", ns)
	}
	// a formula that stood on a deleted row shows the change it suffers
	g2 := grid(map[string]string{"A1": "5", "A2": "7", "B1": "=A1+A2"})
	rule := NotifyRule{ID: "f", Name: "Total", Range: "B1:B1", To: []string{"a@b.co"}}
	g2.Apply(Op{T: "notify", ID: "f", Notify: &rule})
	old = mustClone(t, g2)
	d2 := Op{T: "del", Axis: "r", At: 1, N: 1}
	g2.Apply(d2)
	if ns := NoticesFor(old, g2, d2); len(ns) != 1 || ns[0].Changes[0].New != "#REF!" {
		t.Errorf("formula after a delete: %+v", ns)
	}
}
