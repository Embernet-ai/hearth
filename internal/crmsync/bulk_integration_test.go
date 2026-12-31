package crmsync_test

// The people of the Leads read in bulk must give the answers the one-at-a-time read gives, with a fraction of the calls.

import (
	"context"
	"strings"
	"testing"

	"github.com/Embernet-ai/hearth/internal/crmsync"
	"github.com/Embernet-ai/hearth/internal/emberops"
)

// failingList makes the list of one doctype fail, the way a field a site does not have does (a 417).
type failingList struct {
	crmsync.Ops
	doctype string
}

func (f failingList) ListAll(ctx context.Context, lq emberops.ListQuery, max int) ([]emberops.Row, error) {
	if lq.Doctype == f.doctype {
		return nil, context.DeadlineExceeded
	}
	return f.Ops.ListAll(ctx, lq, max)
}

func verbs(rep *crmsync.Report) map[string]int {
	out := map[string]int{}
	for _, a := range rep.Actions {
		if a.What == "contact" || a.What == "lead" {
			out[a.What+" "+a.Verb]++
		}
	}
	return out
}

func equalCounts(t *testing.T, what string, a, b map[string]int) {
	t.Helper()
	for k, v := range a {
		if b[k] != v {
			t.Errorf("%s: %q is %d one at a time and %d in bulk\n one at a time: %v\n bulk: %v", what, k, v, b[k], a, b)
		}
	}
	for k, v := range b {
		if a[k] != v {
			t.Errorf("%s: %q is %d in bulk and %d one at a time", what, k, v, a[k])
		}
	}
}

func TestTheBulkReadOfPeopleGivesTheSameAnswersWithFarFewerCalls(t *testing.T) {
	defer crmsync.SetBulkCheck(crmsync.SetBulkCheck(3))
	ctx, _, org, contacts, ops, db, f, _ := placeFixture(t, 40)
	// the first run sends everybody
	if rep, err := crmsync.New(db, ops, org).Run(ctx, crmsync.Options{Write: true, Prospects: true}); err != nil || rep.Failed() {
		t.Fatalf("first run: %v", err)
	}
	// then EmberOps and Hearth drift: one person changed in EmberOps (an overwrite), one gone from EmberOps (would create), the rest unchanged
	if _, err := ops.Update(ctx, "Contact", mustName(t, ctx, ops, contacts[3]), map[string]any{"first_name": "ChangedInEmberOps"}); err != nil {
		t.Fatal(err)
	}
	if err := ops.DeleteByHearthID(ctx, "Contact", contacts[7]); err != nil {
		t.Fatal(err)
	}

	before := f.CallCount("get_by_hearth_id")
	single, err := crmsync.New(db, ops, org).Run(ctx, crmsync.Options{Prospects: true, NoBulkContacts: true})
	if err != nil {
		t.Fatal(err)
	}
	singleCalls := f.CallCount("get_by_hearth_id") - before

	before = f.CallCount("get_by_hearth_id")
	var said []string
	bulk, err := crmsync.New(db, ops, org).Run(ctx, crmsync.Options{Prospects: true, Progress: func(m string) { said = append(said, m) }})
	if err != nil {
		t.Fatal(err)
	}
	bulkCalls := f.CallCount("get_by_hearth_id") - before

	equalCounts(t, "dry run", verbs(single), verbs(bulk))
	if verbs(bulk)["contact would update"] != 1 || verbs(bulk)["contact would create"] != 1 || verbs(bulk)["contact same"] != 38 {
		t.Errorf("the drift was not seen: %v", verbs(bulk))
	}
	if single.Count("contact", "overwrite")+single.Count("contact", "would overwrite") != bulk.Count("contact", "overwrite")+bulk.Count("contact", "would overwrite") {
		t.Errorf("overwrites differ between the two reads")
	}
	// 40 people one at a time is 40 lookups; in bulk only the 3 checked ones are read singly
	if singleCalls < 40 || bulkCalls > 10 {
		t.Errorf("lookups of people: %d one at a time, %d in bulk (want 40 and at most 10)", singleCalls, bulkCalls)
	}
	joined := strings.Join(said, "\n")
	if !strings.Contains(joined, "bulk read of Contacts: 39 people") || !strings.Contains(joined, "they agree") {
		t.Errorf("the run did not say what the bulk read did:\n%s", joined)
	}
	t.Logf("lookups of people: %d one at a time, %d in bulk", singleCalls, bulkCalls)
}

func TestABulkReadThatCannotBeMadeFallsBackToOneAtATime(t *testing.T) {
	ctx, _, org, _, ops, db, f, _ := placeFixture(t, 10)
	if rep, err := crmsync.New(db, ops, org).Run(ctx, crmsync.Options{Write: true, Prospects: true}); err != nil || rep.Failed() {
		t.Fatalf("first run: %v", err)
	}
	before := f.CallCount("get_by_hearth_id")
	var said []string
	rep, err := crmsync.New(db, failingList{Ops: ops, doctype: "Contact Phone"}, org).Run(ctx, crmsync.Options{Prospects: true, Progress: func(m string) { said = append(said, m) }})
	if err != nil {
		t.Fatal(err)
	}
	if rep.Count("contact", "same") != 10 {
		t.Errorf("with the bulk read failing, every person must still read the same: %v", verbs(rep))
	}
	if n := f.CallCount("get_by_hearth_id") - before; n < 10 {
		t.Errorf("only %d lookups: the fallback must read each person", n)
	}
	if !strings.Contains(strings.Join(said, "\n"), "reading one at a time") {
		t.Errorf("the run must say it fell back: %v", said)
	}
}

func mustName(t *testing.T, ctx context.Context, ops *emberops.Client, hearthID string) string {
	t.Helper()
	n, err := ops.Resolve(ctx, "Contact", hearthID)
	if err != nil || n == "" {
		t.Fatalf("resolve %s: %q %v", hearthID, n, err)
	}
	return n
}
