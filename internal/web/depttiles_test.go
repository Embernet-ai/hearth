package web

import (
	"strings"
	"testing"
)

func labels(ts []statTile) []string {
	out := make([]string, len(ts))
	for i, t := range ts {
		out[i] = t.Label
	}
	return out
}

func find(ts []statTile, label string) *statTile {
	for i := range ts {
		if ts[i].Label == label {
			return &ts[i]
		}
	}
	return nil
}

// The tile labels are the ones Patrick signed off in the proposal, department by department, in that order.
func TestDeptTileLabelsAreTheSignedOffOnes(t *testing.T) {
	d := deptData{Have: haveAll}
	cases := []struct {
		kind deptKind
		want []string
	}{
		{deptExecutive, []string{"Work in flight", "Past due, needs a hand", "Reports filed this week", "Waiting for your approval", "Out today"}},
		{deptFinance, []string{"Work in flight", "Past due", "Reports filed this week", "Hours logged this week"}},
		{deptHR, []string{"Training past due", "Courses completed", "Time off waiting for a decision", "Work in flight", "Past due"}},
		{deptOperations, []string{"Work orders still open", "Past due", "Out today", "Reports filed this week"}},
		{deptSales, []string{"Open pipeline", "Proposals out", "Won to date", "Past due", "Reports filed this week"}},
		{deptMarketing, []string{"Work in flight", "Past due", "Finished this week", "Reports filed this week"}},
		{deptPipeline, []string{"Deals in screening", "Deals in meeting", "Past due"}},
		{deptTeam, []string{"Work in flight", "Past due", "Finished this week", "Reports filed this week"}},
	}
	for _, c := range cases {
		got := labels(buildDeptTiles(c.kind, d))
		if strings.Join(got, "|") != strings.Join(c.want, "|") {
			t.Errorf("%s: tiles %v, want %v", c.kind, got, c.want)
		}
	}
}

func TestDeptKindFollowsTheOrgShape(t *testing.T) {
	cases := []struct {
		name, parent string
		kind         deptKind
		ok           bool
	}{
		{"Executive", "", deptExecutive, true},
		{"Finance", "Executive", deptFinance, true},
		{"HR", "Executive", deptHR, true},
		{"Operations", "Executive", deptOperations, true},
		{"Sales", "", deptSales, true},
		{"Marketing", "Sales", deptMarketing, true},
		{"Sales Pipeline", "Sales", deptPipeline, true},
		{"Red Team", "Engineering", deptTeam, true},
		{"White Team", "Engineering", deptTeam, true},
		{"Line 3", "Plant", "", false},
		{"Finance", "Plant", "", false},
	}
	for _, c := range cases {
		k, ok := deptKindOf(c.name, c.parent)
		if k != c.kind || ok != c.ok {
			t.Errorf("%q under %q: %v %v, want %v %v", c.name, c.parent, k, ok, c.kind, c.ok)
		}
	}
}

// A number whose source is not there for this viewer is left out, never shown as a fake zero.
func TestDeptTilesLeaveOutWhatTheViewerHasNoSourceFor(t *testing.T) {
	d := deptData{Have: haveWork | haveReports}
	got := labels(buildDeptTiles(deptExecutive, d))
	if strings.Join(got, "|") != "Work in flight|Past due, needs a hand|Reports filed this week" {
		t.Errorf("executive without the approval and time off sources: %v", got)
	}
	if got := labels(buildDeptTiles(deptSales, d)); strings.Join(got, "|") != "Past due|Reports filed this week" {
		t.Errorf("sales without deals: %v", got)
	}
	if got := labels(buildDeptTiles(deptFinance, d)); strings.Contains(strings.Join(got, "|"), "Hours") {
		t.Errorf("finance shows hours with no hours source: %v", got)
	}
}

func TestDeptTilesCarryValuesAndLinks(t *testing.T) {
	d := deptData{Have: haveAll, SpaceID: "sp1", InFlight: 76, PastDue: 26, WorkOrdersOpen: 40, WorkOrdersAll: 436,
		ReportsWeek: 6, Finished: 3, ReportsWaiting: 2, OutToday: 1, HoursWeekMinutes: 600,
		OpenCents: 2_580_000_000, OpenDeals: 198, ProposalCents: 1_560_000_000, ProposalDeals: 43, WonCents: 266_000_000, WonDeals: 18,
		ScreeningDeals: 28, ScreeningCents: 528_000_000, MeetingDeals: 109, MeetingCents: 436_000_000,
		TrainingPastDue: 4, CoursesCompleted: 9, TimeOffPending: 3, WeekFrom: "2026-12-20", WeekTo: "2026-12-26"}

	ops := buildDeptTiles(deptOperations, d)
	wo := find(ops, "Work orders still open")
	if wo.Value != "40" || wo.Of != "436" || !strings.HasPrefix(wo.Href, "/documents?") || !strings.Contains(wo.Href, "kind=work_order") || !strings.Contains(wo.Href, "space=sp1") {
		t.Errorf("work orders tile: %+v", wo)
	}
	pd := find(ops, "Past due")
	if pd.Value != "26" || pd.Of != "76" || pd.Tone != "bad" || !strings.Contains(pd.Href, "who=all") {
		t.Errorf("past due tile: %+v", pd)
	}

	sales := buildDeptTiles(deptSales, d)
	op := find(sales, "Open pipeline")
	if op.Value != "$25.80M" || op.Detail != "198 open deals" || !strings.HasPrefix(op.Href, "/deals?") {
		t.Errorf("open pipeline tile: %+v", op)
	}
	if p := find(sales, "Proposals out"); p.Value != "43" || p.Detail != "$15.60M" || !strings.Contains(p.Href, "stage=proposal") {
		t.Errorf("proposals tile: %+v", p)
	}
	if w := find(sales, "Won to date"); w.Value != "18" || !strings.Contains(w.Href, "stage=won") {
		t.Errorf("won tile: %+v", w)
	}

	hr := buildDeptTiles(deptHR, d)
	if tp := find(hr, "Training past due"); tp.Value != "4" || tp.Tone != "bad" || tp.Href != "/university" {
		t.Errorf("training tile: %+v", tp)
	}
	if to := find(hr, "Time off waiting for a decision"); to.Value != "3" || to.Href != "/time-off" {
		t.Errorf("time off tile: %+v", to)
	}

	fin := buildDeptTiles(deptFinance, d)
	if h := find(fin, "Hours logged this week"); h.Value != "10h" || !strings.Contains(h.Href, "/reports/time?") || !strings.Contains(h.Href, "space=sp1") {
		t.Errorf("hours tile: %+v", h)
	}
	exec := buildDeptTiles(deptExecutive, d)
	if w := find(exec, "Waiting for your approval"); w.Value != "2" || w.Href != "/reports/daily/approvals" {
		t.Errorf("approval tile: %+v", w)
	}
	if r := find(exec, "Reports filed this week"); r.Value != "6" || !strings.Contains(r.Href, "/reports/daily?") || !strings.Contains(r.Href, "from=2026-12-20") {
		t.Errorf("reports tile: %+v", r)
	}
}
