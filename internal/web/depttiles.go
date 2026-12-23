package web

// The numbers at the top of a department's page.
//
// A department page used to open on a list. It now opens on the few numbers the people who run the department read first, as the
// same tiles the person dashboard uses (statTile), each linking to the exact list it counts. Every value is computed here, on the
// server, as the viewer: tasks, work orders and daily reports through the document queries the lists use, deals through the CRM's
// own access rule, and hours, time off, training and approvals through deptmetrics for the department's managers and for admins.
// A tile whose source is not there for this viewer is left out, never drawn as a zero.

import (
	"context"
	"fmt"
	"net/url"
	"strings"
	"time"

	"github.com/Embernet-ai/hearth/internal/auth"
	"github.com/Embernet-ai/hearth/internal/authz"
	"github.com/Embernet-ai/hearth/internal/crm"
	"github.com/Embernet-ai/hearth/internal/deptmetrics"
	"github.com/Embernet-ai/hearth/internal/docs"
)

type deptKind string

const (
	deptExecutive  deptKind = "executive"
	deptFinance    deptKind = "finance"
	deptHR         deptKind = "hr"
	deptOperations deptKind = "operations"
	deptSales      deptKind = "sales"
	deptMarketing  deptKind = "marketing"
	deptPipeline   deptKind = "pipeline"
	deptTeam       deptKind = "team"
)

// deptKindOf names which set of tiles a department gets, from its name and its parent's: the shape Patrick set on 2026-12-17
// (Executive holding Finance, Operations and HR; Sales holding Marketing and Sales Pipeline; Engineering holding Red Team and
// White Team). A space that is none of them has no tiles.
func deptKindOf(name, parent string) (deptKind, bool) {
	n, p := strings.ToLower(strings.TrimSpace(name)), strings.ToLower(strings.TrimSpace(parent))
	switch {
	case n == "executive" && p == "":
		return deptExecutive, true
	case n == "finance" && p == "executive":
		return deptFinance, true
	case n == "hr" && p == "executive":
		return deptHR, true
	case n == "operations" && p == "executive":
		return deptOperations, true
	case n == "sales" && p == "":
		return deptSales, true
	case n == "marketing" && p == "sales":
		return deptMarketing, true
	case n == "sales pipeline" && p == "sales":
		return deptPipeline, true
	case (n == "red team" || n == "white team") && p == "engineering":
		return deptTeam, true
	}
	return "", false
}

// deptHave says which sources this viewer has for this department. A tile is built only for a source that is present.
type deptHave uint

const (
	haveWork    deptHave = 1 << iota // tasks and work orders, through the viewer's own document access
	haveReports                      // daily reports the viewer may read
	haveMetrics                      // approvals, time off and training: a manager of the department, or an admin
	haveHours                        // hours as well, which takes the everyone's time permission or an admin
	haveDeals                        // the CRM, for somebody who works sales
	haveAll     = haveWork | haveReports | haveMetrics | haveHours | haveDeals
)

// deptData is every number a department's tiles read, already counted.
type deptData struct {
	Have    deptHave
	SpaceID string
	// WeekFrom and WeekTo are the days of this week (Sunday to Saturday), the week the person dashboard uses.
	WeekFrom, WeekTo string
	// Today is the day Past due is measured against, and Cut the instant just before this week began, which "finished this week"
	// reads from. The tile counts and its link carry the same two values.
	Today, Cut string

	InFlight, PastDue, Finished       int
	WorkOrdersOpen, WorkOrdersAll     int
	ReportsWeek, ReportsWaiting       int
	OutToday, TimeOffPending          int
	TrainingPastDue, CoursesCompleted int
	HoursWeekMinutes                  int

	OpenCents, ProposalCents, WonCents, ScreeningCents, MeetingCents int64
	OpenDeals, ProposalDeals, WonDeals, ScreeningDeals, MeetingDeals int
}

func (d deptData) has(h deptHave) bool { return d.Have&h == h }

func moneyShort(cents int64) string {
	short, _ := compactSums([]crm.Sum{{Currency: "USD", Cents: cents}})
	return short
}

func dealsHref(extra string) string { return "/deals?view=table" + extra }

// deptTaskQuery is the query a work tile counts and links to: a kind of document inside the department and everything beneath it,
// for everybody (a department page is read as the whole department, so the Viewing picker's "Me" does not narrow it).
func deptTaskQuery(kind, space string, f ...docs.Filter) docs.Query {
	return docs.Query{Kind: kind, SpaceID: &space, Everyone: true, Filters: f}
}

func listHref(q docs.Query) string { return "/documents?" + q.Encode().Encode() }

// buildDeptTiles lays out one department's tiles in the order and with the labels Patrick signed off.
func buildDeptTiles(kind deptKind, d deptData) []statTile {
	week := "this week"
	flightQ := deptTaskQuery(docs.KindTask, d.SpaceID, docs.Filter{Field: docs.Col("status"), Op: docs.OpAnyOf, Values: deptOpen})
	pastQ := deptTaskQuery(docs.KindTask, d.SpaceID, docs.Filter{Field: docs.Col("status"), Op: docs.OpAnyOf, Values: deptOpen},
		docs.Filter{Field: docs.Col("due"), Op: docs.OpBefore, Values: []string{d.today()}})
	doneQ := deptTaskQuery(docs.KindTask, d.SpaceID, docs.Filter{Field: docs.Col("status"), Op: docs.OpIs, Values: []string{docs.StatusDone}},
		docs.Filter{Field: docs.Col("completed"), Op: docs.OpAfter, Values: []string{d.cut()}})
	doneQ.Closed = true
	woQ := deptTaskQuery(docs.KindWorkOrder, d.SpaceID, docs.Filter{Field: docs.Col("status"), Op: docs.OpAnyOf, Values: deptOpen})

	work := d.has(haveWork)
	inFlight := statTile{Label: "Work in flight", Value: fmt.Sprint(d.InFlight), Period: "open tasks right now", Href: listHref(flightQ)}
	pastDue := func(label string) statTile {
		t := statTile{Label: label, Value: fmt.Sprint(d.PastDue), Period: "open, due before today", Href: listHref(pastQ), Tone: toneIf(d.PastDue > 0)}
		return t
	}
	pastDueOf := func() statTile {
		t := pastDue("Past due")
		t.Of = fmt.Sprint(d.InFlight)
		return t
	}
	reports := statTile{Label: "Reports filed this week", Value: fmt.Sprint(d.ReportsWeek), Period: week,
		Href: "/reports/daily?" + url.Values{"space": {d.SpaceID}, "from": {d.WeekFrom}, "to": {d.WeekTo}}.Encode()}
	finished := statTile{Label: "Finished this week", Value: fmt.Sprint(d.Finished), Period: week, Href: listHref(doneQ)}
	outToday := statTile{Label: "Out today", Value: fmt.Sprint(d.OutToday), Period: "approved time off covering today", Href: "/time-off"}
	hours := statTile{Label: "Hours logged this week", Value: hoursAndMinutes(d.HoursWeekMinutes), Period: week,
		Href: "/reports/time?" + url.Values{"space": {d.SpaceID}, "from": {d.WeekFrom}, "to": {d.WeekTo}}.Encode()}
	waiting := statTile{Label: "Waiting for your approval", Value: fmt.Sprint(d.ReportsWaiting), Period: "daily reports to approve", Href: "/reports/daily/approvals",
		Tone: toneIf(d.ReportsWaiting > 0)}

	var out []statTile
	add := func(ok bool, t statTile) {
		if ok {
			out = append(out, t)
		}
	}
	switch kind {
	case deptExecutive:
		add(work, inFlight)
		add(work, pastDue("Past due, needs a hand"))
		add(d.has(haveReports), reports)
		add(d.has(haveMetrics), waiting)
		add(d.has(haveMetrics), outToday)
	case deptFinance:
		add(work, inFlight)
		add(work, pastDue("Past due"))
		add(d.has(haveReports), reports)
		add(d.has(haveMetrics|haveHours), hours)
	case deptHR:
		add(d.has(haveMetrics), statTile{Label: "Training past due", Value: fmt.Sprint(d.TrainingPastDue), Period: "open courses past their due date",
			Href: "/university", Tone: toneIf(d.TrainingPastDue > 0)})
		add(d.has(haveMetrics), statTile{Label: "Courses completed", Value: fmt.Sprint(d.CoursesCompleted), Period: "to date", Href: "/university"})
		add(d.has(haveMetrics), statTile{Label: "Time off waiting for a decision", Value: fmt.Sprint(d.TimeOffPending), Period: "requests to decide",
			Href: "/time-off", Tone: toneIf(d.TimeOffPending > 0)})
		add(work, inFlight)
		add(work, pastDue("Past due"))
	case deptOperations:
		add(work, statTile{Label: "Work orders still open", Value: fmt.Sprint(d.WorkOrdersOpen), Of: fmt.Sprint(d.WorkOrdersAll),
			Period: "right now", Href: listHref(woQ)})
		add(work, pastDueOf())
		add(d.has(haveMetrics), outToday)
		add(d.has(haveReports), reports)
	case deptSales:
		add(d.has(haveDeals), statTile{Label: "Open pipeline", Value: moneyShort(d.OpenCents), Detail: plural(d.OpenDeals, "open deal", "open deals"),
			Period: "right now", Href: dealsHref("&open=1"), Exact: crm.Money(d.OpenCents, "USD")})
		add(d.has(haveDeals), statTile{Label: "Proposals out", Value: fmt.Sprint(d.ProposalDeals), Detail: moneyShort(d.ProposalCents),
			Period: "right now", Href: dealsHref("&stage=proposal")})
		add(d.has(haveDeals), statTile{Label: "Won to date", Value: fmt.Sprint(d.WonDeals), Detail: moneyShort(d.WonCents),
			Period: "all time", Href: dealsHref("&stage=won")})
		add(work, pastDueOf())
		add(d.has(haveReports), reports)
	case deptMarketing, deptTeam:
		add(work, inFlight)
		add(work, pastDue("Past due"))
		add(work, finished)
		add(d.has(haveReports), reports)
	case deptPipeline:
		add(d.has(haveDeals), statTile{Label: "Deals in screening", Value: fmt.Sprint(d.ScreeningDeals), Detail: moneyShort(d.ScreeningCents),
			Period: "right now", Href: dealsHref("&stage=screening")})
		add(d.has(haveDeals), statTile{Label: "Deals in meeting", Value: fmt.Sprint(d.MeetingDeals), Detail: moneyShort(d.MeetingCents),
			Period: "right now", Href: dealsHref("&stage=meeting")})
		add(work, pastDueOf())
	}
	return out
}

var deptOpen = []string{docs.StatusTodo, docs.StatusInProgress, docs.StatusBlocked}

func (d deptData) today() string {
	if d.Today == "" {
		return dayStr(officeNow())
	}
	return d.Today
}

func (d deptData) cut() string {
	if d.Cut == "" {
		return officeNow().Add(-time.Second).UTC().Format(time.RFC3339)
	}
	return d.Cut
}

// deptTiles reads one department's numbers as the viewer and returns its tiles, nil when the space is not a department that has
// them or the viewer may not read its numbers.
func (s *Server) deptTiles(ctx context.Context, id *auth.Identity, spaceID string) []statTile {
	if s.plant == nil || s.docs == nil {
		return nil
	}
	// The viewer must be able to open the department at all. Who may is the space tree's own rule, so a department a person
	// cannot see (Executive, for anybody outside it) gets no numbers however the address was typed.
	tree, err := s.plant.SpaceTree(ctx, id.OrgID, id.Subjects)
	if err != nil {
		s.log.WarnContext(ctx, "dept tiles: space tree", "error", err)
		return nil
	}
	if ws, err := s.plant.WorkspaceFor(ctx, id.OrgID, id.Subjects); err == nil {
		tree = ws.Filter(tree)
	}
	found := false
	for _, sp := range tree {
		if sp.ID == spaceID {
			found = true
			break
		}
	}
	if !found || s.deptm == nil {
		return nil
	}
	name, parent, err := s.deptm.Names(ctx, id.OrgID, spaceID)
	if err != nil {
		s.log.WarnContext(ctx, "dept tiles: names", "error", err)
		return nil
	}
	kind, ok := deptKindOf(name, parent)
	if !ok {
		return nil
	}

	now := officeNow()
	weekFrom := sundayOf(now)
	weekTo := weekFrom.AddDate(0, 0, 6)
	d := deptData{SpaceID: spaceID, WeekFrom: dayStr(weekFrom), WeekTo: dayStr(weekTo), Have: haveWork | haveReports,
		Today: dayStr(startOfDay(now)), Cut: weekFrom.Add(-time.Second).UTC().Format(time.RFC3339)}
	count := func(q docs.Query) int {
		n, err := s.docs.Count(ctx, id.OrgID, id.Subjects, q)
		if err != nil {
			s.log.WarnContext(ctx, "dept tiles: count", "error", err, "dept", name)
			d.Have &^= haveWork
		}
		return n
	}
	open := docs.Filter{Field: docs.Col("status"), Op: docs.OpAnyOf, Values: deptOpen}
	d.InFlight = count(deptTaskQuery(docs.KindTask, spaceID, open))
	d.PastDue = count(deptTaskQuery(docs.KindTask, spaceID, open,
		docs.Filter{Field: docs.Col("due"), Op: docs.OpBefore, Values: []string{d.Today}}))
	d.Finished = count(deptTaskQuery(docs.KindTask, spaceID,
		docs.Filter{Field: docs.Col("status"), Op: docs.OpIs, Values: []string{docs.StatusDone}},
		docs.Filter{Field: docs.Col("completed"), Op: docs.OpAfter, Values: []string{d.Cut}}))
	if kind == deptOperations {
		d.WorkOrdersOpen = count(deptTaskQuery(docs.KindWorkOrder, spaceID, open))
		d.WorkOrdersAll = count(deptTaskQuery(docs.KindWorkOrder, spaceID))
	}

	if entries, err := s.docs.Reports(ctx, id.OrgID, id.Subjects, docs.ReportFilter{
		SpaceID: spaceID, From: dayStr(weekFrom), To: dayStr(weekTo), DaysOnly: true}); err != nil {
		s.log.WarnContext(ctx, "dept tiles: reports", "error", err, "dept", name)
		d.Have &^= haveReports
	} else {
		d.ReportsWeek = len(entries)
	}

	var held authz.Held
	if s.az != nil {
		if h, err := s.az.Capabilities(ctx, id.OrgID, id.PrincipalID); err == nil {
			held = h
		}
	}
	admin := id.Subjects.Super()
	if s.deptm != nil {
		manages := admin
		if !manages {
			if ok, err := s.deptm.Manages(ctx, id.OrgID, spaceID, id.PrincipalID); err == nil {
				manages = ok
			}
		}
		if manages {
			if n, err := s.deptm.Read(ctx, deptmetrics.Ask{OrgID: id.OrgID, SpaceID: spaceID, ViewerID: id.PrincipalID, Admin: admin,
				Today: startOfDay(now), WeekFrom: weekFrom, WeekTo: weekFrom.AddDate(0, 0, 7)}); err != nil {
				s.log.WarnContext(ctx, "dept tiles: metrics", "error", err, "dept", name)
			} else {
				d.Have |= haveMetrics
				d.ReportsWaiting, d.OutToday, d.TimeOffPending = n.ReportsWaiting, n.OutToday, n.TimeOffPending
				d.TrainingPastDue, d.CoursesCompleted = n.TrainingPastDue, n.CoursesCompleted
				if admin || held.Has(authz.TimeAll) {
					d.Have |= haveHours
					d.HoursWeekMinutes = n.HoursWeekMinutes
				}
			}
		}
	}

	if (kind == deptSales || kind == deptPipeline) && s.sales != nil && s.worksSales(ctx, id) {
		if st, err := s.sales.Stats(ctx, id.OrgID, id.Subjects); err != nil {
			s.log.WarnContext(ctx, "dept tiles: deals", "error", err, "dept", name)
		} else {
			d.Have |= haveDeals
			for _, k := range []string{crm.StageNew, crm.StageScreening, crm.StageMeeting, crm.StageProposal} {
				d.OpenDeals += st.ByStage[k].Count
				d.OpenCents += st.ByStage[k].ValueCents
			}
			d.ProposalDeals, d.ProposalCents = st.ByStage[crm.StageProposal].Count, st.ByStage[crm.StageProposal].ValueCents
			d.WonDeals, d.WonCents = st.ByStage[crm.StageWon].Count, st.ByStage[crm.StageWon].ValueCents
			d.ScreeningDeals, d.ScreeningCents = st.ByStage[crm.StageScreening].Count, st.ByStage[crm.StageScreening].ValueCents
			d.MeetingDeals, d.MeetingCents = st.ByStage[crm.StageMeeting].Count, st.ByStage[crm.StageMeeting].ValueCents
		}
	}
	return buildDeptTiles(kind, d)
}
