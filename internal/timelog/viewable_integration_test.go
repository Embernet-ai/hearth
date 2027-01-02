package timelog_test

import (
	"context"
	"testing"
)

// Whose hours a person may open on My time is decided here and nowhere else: a manager opens the people whose time is queued for them
// (they manage one of their departments, or are their approver), the Executive team and anybody granted everybody's hours open everyone,
// and anybody else gets an empty list, so the page draws no picker and the server refuses a person id.
func TestViewableIsTheManagersPeopleEveryoneOrNobody(t *testing.T) {
	f := setup(t)
	extra(t, f)
	ctx := context.Background()

	dept := f.department(t, "Press shop")
	mgr := f.person(t, "Mona Manager")
	ann := f.person(t, "Ann Operator")
	bea := f.person(t, "Bea Operator")
	outsider := f.person(t, "Olive Elsewhere")
	other := f.department(t, "Paint shop")
	f.manages(t, mgr, dept)
	f.putIn(t, ann, dept)
	f.putIn(t, bea, dept)
	f.putIn(t, outsider, other)

	ids := func(who string, all bool) map[string]bool {
		got, err := f.svc.Viewable(ctx, f.org, who, all)
		if err != nil {
			t.Fatalf("Viewable: %v", err)
		}
		m := map[string]bool{}
		for _, p := range got {
			m[p.ID] = true
			if p.Name == "" {
				t.Errorf("person %s has no name", p.ID)
			}
		}
		return m
	}

	got := ids(mgr, false)
	if !got[ann] || !got[bea] || got[outsider] || got[mgr] || len(got) != 2 {
		t.Errorf("the manager of Press shop may open %v, want Ann and Bea only", got)
	}
	if got := ids(ann, false); len(got) != 0 {
		t.Errorf("an operator who manages nobody may open %v, want nobody", got)
	}
	// an approver opens the people they approve even with no department
	f.pools.Web.Exec(ctx, `UPDATE principals SET approver_id=$1 WHERE id=$2`, ann, outsider)
	if got := ids(ann, false); !got[outsider] || len(got) != 1 {
		t.Errorf("an approver may open %v, want Olive", got)
	}
	// everybody: the Executive team and anybody granted everybody's hours
	all := ids(ann, true)
	if !all[mgr] || !all[bea] || !all[outsider] || all[ann] {
		t.Errorf("everybody list is %v, want everyone but the person", all)
	}
	// a suspended person is not offered
	f.pools.Web.Exec(ctx, `UPDATE principals SET status='suspended' WHERE id=$1`, bea)
	if got := ids(mgr, false); got[bea] {
		t.Errorf("a suspended person is offered: %v", got)
	}
}
