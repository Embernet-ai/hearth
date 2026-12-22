package timelog_test

// Salaried staff: time that approves itself once a super admin turns it on, and
// every entry of theirs after that, whatever date it is for.

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/Embernet-ai/hearth/internal/authz"
	"github.com/Embernet-ai/hearth/internal/timelog"
)

type decision struct {
	approved bool
	decided  bool
	by       string
	note     string
	auto     bool
}

func (f *fx) decisionOf(t *testing.T, entryID string) decision {
	t.Helper()
	var d decision
	var approved *bool
	var by *string
	var decidedAt *time.Time
	if err := f.pools.Web.QueryRow(context.Background(), `
		SELECT approved, decided_at, decided_by::text, decided_note, auto_approved
		  FROM time_entries WHERE id = $1`, entryID).Scan(&approved, &decidedAt, &by, &d.note, &d.auto); err != nil {
		t.Fatalf("read decision: %v", err)
	}
	d.approved, d.decided = approved != nil && *approved, decidedAt != nil
	if by != nil {
		d.by = *by
	}
	return d
}

func TestTimeAutoApproveCoversEveryEntryOnceSwitchedOn(t *testing.T) {
	f := setup(t)
	extra(t, f)
	ctx := context.Background()
	f.superAdmin(t, f.bob)
	alice := f.subj(t, f.alice)
	if err := f.az.SetApprover(ctx, f.org, f.bob, f.alice, f.bob); err != nil {
		t.Fatal(err)
	}

	// Off by default: everything waits.
	e0, err := f.svc.LogOwn(ctx, f.org, alice, "", 30, time.Now(), "before the switch")
	if err != nil {
		t.Fatal(err)
	}
	if d := f.decisionOf(t, e0.ID); d.decided || d.auto {
		t.Fatalf("an entry was decided with the setting off: %+v", d)
	}
	// A timer started before the switch and stopped after it approves itself too.
	if _, err := f.svc.Start(ctx, f.org, alice, "", "timer across the switch"); err != nil {
		t.Fatal(err)
	}

	// Only a super admin may set it, and a refusal changes nothing.
	if err := f.az.SetTimeAutoApprove(ctx, f.org, f.alice, f.alice, true); !errors.Is(err, authz.ErrNotSuperAdmin) {
		t.Fatalf("a person turning it on for themselves: %v, want ErrNotSuperAdmin", err)
	}
	if err := f.az.SetTimeAutoApprove(ctx, f.org, f.bob, f.alice, true); err != nil {
		t.Fatalf("super admin turning it on: %v", err)
	}
	// Setting it again changes nothing and keeps the original moment.
	var since1, since2 time.Time
	_ = f.pools.Web.QueryRow(ctx, `SELECT time_auto_approve_since FROM principals WHERE id=$1`, f.alice).Scan(&since1)
	if err := f.az.SetTimeAutoApprove(ctx, f.org, f.bob, f.alice, true); err != nil {
		t.Fatal(err)
	}
	_ = f.pools.Web.QueryRow(ctx, `SELECT time_auto_approve_since FROM principals WHERE id=$1`, f.alice).Scan(&since2)
	if !since1.Equal(since2) {
		t.Fatalf("turning it on twice moved the moment: %v then %v", since1, since2)
	}

	stopped, err := f.svc.Stop(ctx, f.org, f.alice)
	if err != nil {
		t.Fatal(err)
	}
	if d := f.decisionOf(t, stopped.ID); !d.approved || !d.auto {
		t.Fatalf("a timer started before the switch was left pending: %+v", d)
	}

	// Entries dated before the switch approve themselves too. Danny's manual entries
	// that start at midnight on the day the switch was turned on went to Patrick's
	// queue (2026-12-22).
	back, err := f.svc.LogOwn(ctx, f.org, alice, "", 60, time.Now().Add(-48*time.Hour), "last week's work")
	if err != nil {
		t.Fatal(err)
	}
	if d := f.decisionOf(t, back.ID); !d.approved || !d.auto {
		t.Fatalf("a backdated entry was left pending: %+v", d)
	}

	// New time approves itself, stamped as the system's decision.
	now, err := f.svc.LogOwn(ctx, f.org, alice, "", 45, time.Now().Add(time.Second), "after the switch")
	if err != nil {
		t.Fatal(err)
	}
	if d := f.decisionOf(t, now.ID); !d.approved || !d.auto || d.by != f.alice || !strings.Contains(d.note, "Auto-approved by the system") {
		t.Fatalf("an entry after the switch = %+v", d)
	}
	if _, err := f.svc.Start(ctx, f.org, alice, "", "timer after the switch"); err != nil {
		t.Fatal(err)
	}
	timed, err := f.svc.Stop(ctx, f.org, f.alice)
	if err != nil {
		t.Fatal(err)
	}
	if d := f.decisionOf(t, timed.ID); !d.approved || !d.auto {
		t.Fatalf("a timer after the switch = %+v", d)
	}
	// Nobody else is touched.
	other, err := f.svc.LogOwn(ctx, f.org, f.subj(t, f.bob), "", 20, time.Now().Add(time.Second), "bob")
	if err != nil {
		t.Fatal(err)
	}
	if d := f.decisionOf(t, other.ID); d.decided {
		t.Fatalf("somebody else's entry was approved: %+v", d)
	}
	// The queue still has the pending ones for an approver and not the auto ones.
	pend, err := f.svc.Pending(ctx, f.org, f.bob)
	if err != nil {
		t.Fatal(err)
	}
	ids := map[string]bool{}
	for _, p := range pend {
		ids[p.ID] = true
	}
	if !ids[e0.ID] || ids[stopped.ID] || ids[back.ID] || ids[now.ID] || ids[timed.ID] {
		t.Fatalf("pending queue = %v", ids)
	}

	// Off again: new entries wait again. Two audit rows record the two changes.
	if err := f.az.SetTimeAutoApprove(ctx, f.org, f.bob, f.alice, false); err != nil {
		t.Fatal(err)
	}
	later, err := f.svc.LogOwn(ctx, f.org, alice, "", 10, time.Now().Add(2*time.Second), "after off")
	if err != nil {
		t.Fatal(err)
	}
	if d := f.decisionOf(t, later.ID); d.decided {
		t.Fatalf("an entry after turning it off was approved: %+v", d)
	}
	var audits int
	if err := f.pools.Web.QueryRow(ctx, `SELECT count(*) FROM audit_log WHERE org_id=$1 AND action='person.time_auto_approve' AND entity_id=$2 AND actor_id=$3`,
		f.org, f.alice, f.bob).Scan(&audits); err != nil || audits != 2 {
		t.Fatalf("audit rows = %d %v, want 2", audits, err)
	}
}

func TestSettingAnApproverIsAudited(t *testing.T) {
	f := setup(t)
	extra(t, f)
	ctx := context.Background()
	f.superAdmin(t, f.bob)
	if err := f.az.SetApprover(ctx, f.org, f.bob, f.alice, f.bob); err != nil {
		t.Fatal(err)
	}
	if err := f.az.SetApprover(ctx, f.org, f.bob, f.alice, f.bob); err != nil { // no change, no row
		t.Fatal(err)
	}
	var n int
	if err := f.pools.Web.QueryRow(ctx, `SELECT count(*) FROM audit_log WHERE org_id=$1 AND action='person.approver' AND entity_id=$2`,
		f.org, f.alice).Scan(&n); err != nil || n != 1 {
		t.Fatalf("audit rows = %d %v, want 1", n, err)
	}
	// And the queue is theirs: alice's pending entry shows for bob as approver.
	e, err := f.svc.LogOwn(ctx, f.org, f.subj(t, f.alice), "", 15, time.Now(), "x")
	if err != nil {
		t.Fatal(err)
	}
	pend, _ := f.svc.Pending(ctx, f.org, f.bob)
	found := false
	for _, p := range pend {
		found = found || p.ID == e.ID
	}
	if !found {
		t.Fatal("the approver's queue does not list the entry")
	}
}

// A back end that keeps entries elsewhere reads the setting through AutoApproveSince
// and records its bulk approvals through AuditApproveMany.
func TestTimeAutoApproveSinceAndBulkAuditForAnotherBackEnd(t *testing.T) {
	f := setup(t)
	extra(t, f)
	ctx := context.Background()
	f.superAdmin(t, f.bob)

	if since, err := f.svc.AutoApproveSince(ctx, f.org, f.alice); err != nil || since != nil {
		t.Fatalf("setting off: %v %v", since, err)
	}
	if err := f.az.SetTimeAutoApprove(ctx, f.org, f.bob, f.alice, true); err != nil {
		t.Fatal(err)
	}
	since, err := f.svc.AutoApproveSince(ctx, f.org, f.alice)
	if err != nil || since == nil || time.Since(*since) > time.Minute {
		t.Fatalf("setting on: %v %v", since, err)
	}
	if since, err := f.svc.AutoApproveSince(ctx, f.org, "00000000-0000-0000-0000-000000000000"); err != nil || since != nil {
		t.Fatalf("unknown person: %v %v", since, err)
	}

	ids := []string{"11111111-1111-1111-1111-111111111111", "22222222-2222-2222-2222-222222222222"}
	if err := f.svc.AuditApproveMany(ctx, f.org, f.bob, ids); err != nil {
		t.Fatal(err)
	}
	var n int
	if err := f.pools.Web.QueryRow(ctx, `SELECT count(*) FROM audit_log WHERE action = 'time.approve.bulk' AND actor_id = $1
		AND after->>'approved' = '2'`, f.bob).Scan(&n); err != nil || n != 1 {
		t.Fatalf("audit rows: %d %v", n, err)
	}
}

// Time from before the setting is approved by the setting, never by a person, and
// the audit row names nobody.
func TestTimeAutoApproveManyDecidesBySetting(t *testing.T) {
	f := setup(t)
	extra(t, f)
	ctx := context.Background()
	f.superAdmin(t, f.bob)
	alice := f.subj(t, f.alice)
	why := "salaried, approved by the setting at his request"

	old, err := f.svc.LogOwn(ctx, f.org, alice, "", 30, time.Now().Add(-48*time.Hour), "old")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := f.svc.AutoApproveMany(ctx, f.org, f.alice, []string{old.ID}, why); !errors.Is(err, timelog.ErrAutoApproveOff) {
		t.Fatalf("setting off: %v", err)
	}
	if err := f.az.SetTimeAutoApprove(ctx, f.org, f.bob, f.alice, true); err != nil {
		t.Fatal(err)
	}
	if _, err := f.svc.AutoApproveMany(ctx, f.org, f.bob, []string{old.ID}, why); !errors.Is(err, timelog.ErrAutoApproveOff) {
		t.Fatalf("somebody whose setting is off: %v", err)
	}
	if n, err := f.svc.AutoApproveMany(ctx, f.org, f.alice, []string{old.ID}, why); err != nil || n != 1 {
		t.Fatalf("auto approve many: %d %v", n, err)
	}
	if d := f.decisionOf(t, old.ID); !d.approved || !d.auto || d.by != f.alice || d.note != why {
		t.Fatalf("decision = %+v", d)
	}
	if _, err := f.svc.AutoApproveMany(ctx, f.org, f.alice, []string{old.ID}, why); !errors.Is(err, timelog.ErrBatchRefused) {
		t.Fatalf("deciding twice: %v", err)
	}
	var n int
	if err := f.pools.Web.QueryRow(ctx, `SELECT count(*) FROM audit_log WHERE action = 'time.approve.bulk' AND actor_id IS NULL
		AND after->>'person' = $1 AND after->>'reason' = $2`, f.alice, why).Scan(&n); err != nil || n != 1 {
		t.Fatalf("audit rows: %d %v", n, err)
	}
}

// Salaried people whose time has always been approved by standing order are switched on from a chosen day, so an entry
// dated before the switch was thrown is covered too, and moving the day is audited.
func TestTimeAutoApproveFromAChosenDayCoversBackdatedEntries(t *testing.T) {
	f := setup(t)
	extra(t, f)
	ctx := context.Background()
	f.superAdmin(t, f.bob)
	alice := f.subj(t, f.alice)
	from := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)

	if err := f.az.SetTimeAutoApproveFrom(ctx, f.org, f.bob, f.alice, false, &from); err == nil {
		t.Fatal("a start day with the setting off was accepted")
	}
	if err := f.az.SetTimeAutoApprove(ctx, f.org, f.bob, f.alice, true); err != nil {
		t.Fatal(err)
	}
	if err := f.az.SetTimeAutoApproveFrom(ctx, f.org, f.bob, f.alice, true, &from); err != nil {
		t.Fatalf("moving the day: %v", err)
	}
	var since time.Time
	_ = f.pools.Web.QueryRow(ctx, `SELECT time_auto_approve_since FROM principals WHERE id=$1`, f.alice).Scan(&since)
	if !since.Equal(from) {
		t.Fatalf("the day is %v, want %v", since, from)
	}
	back, err := f.svc.LogOwn(ctx, f.org, alice, "", 60, time.Now().Add(-48*time.Hour), "last week's work")
	if err != nil {
		t.Fatal(err)
	}
	if d := f.decisionOf(t, back.ID); !d.decided || !d.approved || !d.auto {
		t.Fatalf("a backdated entry after the day was not approved by the setting: %+v", d)
	}
	var n int
	if err := f.pools.Web.QueryRow(ctx, `SELECT count(*) FROM audit_log WHERE org_id=$1 AND action='person.time_auto_approve' AND entity_id=$2 AND actor_id=$3`,
		f.org, f.alice, f.bob).Scan(&n); err != nil || n < 2 {
		t.Fatalf("turning it on and moving the day left %d audit rows (%v), want 2", n, err)
	}
}

// A super admin who is not somebody's approver and manages none of their
// departments has none of that person's time in the queue or the badge, and can
// still decide it by id (Patrick 2026-12-22).
func TestSuperAdminQueueHoldsOnlyTheirOwnReports(t *testing.T) {
	f := setup(t)
	extra(t, f)
	ctx := context.Background()
	f.superAdmin(t, f.bob)
	e, err := f.svc.LogOwn(ctx, f.org, f.subj(t, f.alice), "", 30, time.Now(), "mine")
	if err != nil {
		t.Fatal(err)
	}
	if pend, _ := f.svc.Pending(ctx, f.org, f.bob); len(pend) != 0 {
		t.Fatalf("a super admin who is not the approver has %d entries queued", len(pend))
	}
	if n, _ := f.svc.PendingCount(ctx, f.org, f.bob); n != 0 {
		t.Fatalf("the super admin's badge counts %d", n)
	}
	if ok, err := f.svc.InQueue(ctx, f.org, f.bob, f.alice); err != nil || ok {
		t.Fatalf("InQueue = %v %v", ok, err)
	}
	if ok, err := f.svc.CanApprove(ctx, f.org, f.bob, f.alice); err != nil || !ok {
		t.Fatalf("a super admin lost the right to decide: %v %v", ok, err)
	}
	if err := f.az.SetApprover(ctx, f.org, f.bob, f.alice, f.bob); err != nil {
		t.Fatal(err)
	}
	pend, _ := f.svc.Pending(ctx, f.org, f.bob)
	if len(pend) != 1 || pend[0].ID != e.ID {
		t.Fatalf("the named approver's queue = %v", pend)
	}
}

// The sweep approves waiting time of everybody whose time approves itself, whatever
// way it arrived, leaves what a manager decided alone, and touches nobody else.
func TestSweepApprovesWaitingTimeOfSalariedPeopleOnly(t *testing.T) {
	f := setup(t)
	extra(t, f)
	ctx := context.Background()
	f.superAdmin(t, f.bob)
	alice, bob := f.subj(t, f.alice), f.subj(t, f.bob)

	waiting, err := f.svc.LogOwn(ctx, f.org, alice, "", 30, time.Now().Add(-72*time.Hour), "filed with the setting off")
	if err != nil {
		t.Fatal(err)
	}
	sent, err := f.svc.LogOwn(ctx, f.org, alice, "", 30, time.Now().Add(-48*time.Hour), "sent back")
	if err != nil {
		t.Fatal(err)
	}
	if err := f.svc.Decide(ctx, f.org, f.bob, sent.ID, false, "no"); err != nil {
		t.Fatal(err)
	}
	others, err := f.svc.LogOwn(ctx, f.org, bob, "", 20, time.Now().Add(-24*time.Hour), "not salaried")
	if err != nil {
		t.Fatal(err)
	}
	if err := f.az.SetTimeAutoApprove(ctx, f.org, f.bob, f.alice, true); err != nil {
		t.Fatal(err)
	}
	n, err := timelog.SweepAutoApprove(ctx, f.pools.Web, f.svc, time.Now())
	if err != nil || n != 1 {
		t.Fatalf("sweep approved %d, %v; want 1", n, err)
	}
	if d := f.decisionOf(t, waiting.ID); !d.approved || !d.auto || d.by != f.alice {
		t.Fatalf("waiting entry = %+v", d)
	}
	if d := f.decisionOf(t, sent.ID); d.approved || !d.decided {
		t.Fatalf("a sent back entry was changed: %+v", d)
	}
	if d := f.decisionOf(t, others.ID); d.decided {
		t.Fatalf("somebody without the setting was approved: %+v", d)
	}
	if n, err := timelog.SweepAutoApprove(ctx, f.pools.Web, f.svc, time.Now()); err != nil || n != 0 {
		t.Fatalf("second sweep approved %d, %v; want 0", n, err)
	}
}
