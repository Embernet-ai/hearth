package docs_test

import (
	"context"
	"errors"
	"sort"
	"strings"
	"testing"

	"github.com/google/uuid"

	"github.com/Embernet-ai/hearth/internal/core"
	"github.com/Embernet-ai/hearth/internal/docs"
)

// The Team view is for managers. The executive team and super admins see every task (Executive's own tasks only to the people filed
// under Executive); a department manager sees their department and the people who report to them; an engineer, or David, is refused.
func TestTheTeamViewIsForManagersOnly(t *testing.T) {
	f := setup(t)
	ctx := context.Background()
	exec := func(q string, args ...any) {
		t.Helper()
		if _, err := f.pools.Web.Exec(ctx, q, args...); err != nil {
			t.Fatalf("%s: %v", q, err)
		}
	}
	person := func(name string) string {
		id := uuid.NewString()
		exec(`INSERT INTO principals (id, org_id, kind, display_name) VALUES ($1,$2,'user',$3)`, id, f.org, name)
		return id
	}
	space := func(name string, parent *string, members bool) string {
		id := uuid.NewString()
		exec(`INSERT INTO spaces (id, org_id, parent_id, name, created_by, is_department, members_only) VALUES ($1,$2,$3,$4,$5,true,$6)`,
			id, f.org, parent, name, f.alice, members)
		return id
	}
	task := func(title string, in string, assignee string) string {
		id := uuid.NewString()
		exec(`INSERT INTO documents (id, org_id, space_id, kind, title, owner_id, created_by, updated_by) VALUES ($1,$2,$3,'task',$4,$5,$5,$5)`,
			id, f.org, in, title, f.alice)
		var a any
		if assignee != "" {
			a = assignee
		}
		exec(`INSERT INTO task_fields (document_id, status, assignee_id) VALUES ($1,'todo',$2)`, id, a)
		return id
	}

	yessid, salesMgr, boss, report, engineer, david, rep, plainSuper, eng := person("Yessid"), person("Sales Mgr"), person("Boss"), person("Report"),
		person("Engineer"), person("David"), person("Rep"), person("Super"), person("Eng Two")
	_ = eng
	executive := space("Executive", nil, true)
	finance := space("Finance", &executive, false)
	sales := space("Sales", nil, false)
	engineering := space("Engineering", nil, false)
	exec(`INSERT INTO principal_departments (org_id, principal_id, space_id) VALUES ($1,$2,$3)`, f.org, yessid, executive)
	exec(`INSERT INTO principal_departments (org_id, principal_id, space_id) VALUES ($1,$2,$3)`, f.org, david, finance)
	exec(`INSERT INTO space_managers (org_id, space_id, principal_id) VALUES ($1,$2,$3)`, f.org, sales, salesMgr)
	exec(`UPDATE principals SET approver_id = $1 WHERE id = $2`, boss, report)
	exec(`INSERT INTO capability_grants (org_id, principal_id, capability, granted_by) VALUES ($1,$2,'super_admin',$2)`, f.org, plainSuper)

	tSales := task("Sales follow-up", sales, rep)
	tEng := task("Fix the build", engineering, engineer)
	tExec := task("Board pack", executive, yessid)
	tReport := task("Report's task in engineering", engineering, report)

	team := func(who string) ([]string, error) {
		t.Helper()
		v, err := f.svc.Team(ctx, f.org, f.subj(t, who), docs.TeamFilter{})
		if err != nil {
			return nil, err
		}
		var titles []string
		for _, x := range v.Tasks {
			titles = append(titles, x.Title)
		}
		sort.Strings(titles)
		return titles, nil
	}
	want := func(who string, got []string, titles ...string) {
		t.Helper()
		sort.Strings(titles)
		if strings.Join(got, "|") != strings.Join(titles, "|") {
			t.Errorf("%s sees %v, want %v", who, got, titles)
		}
	}

	// the executive team: everything
	got, err := team(yessid)
	if err != nil {
		t.Fatal(err)
	}
	want("an Executive member", got, "Sales follow-up", "Fix the build", "Board pack", "Report's task in engineering")
	// a super admin who is not filed under Executive: everything but Executive's own tasks
	got, err = team(plainSuper)
	if err != nil {
		t.Fatal(err)
	}
	want("a super admin outside Executive", got, "Sales follow-up", "Fix the build", "Report's task in engineering")
	// a department manager: their department and nothing else
	got, err = team(salesMgr)
	if err != nil {
		t.Fatal(err)
	}
	want("the Sales manager", got, "Sales follow-up")
	// the person somebody reports to: that person's tasks wherever they are filed
	got, err = team(boss)
	if err != nil {
		t.Fatal(err)
	}
	want("a report's manager", got, "Report's task in engineering")
	// an engineer and David are refused
	for name, who := range map[string]string{"engineer": engineer, "David": david, "a report": report} {
		if _, err := f.svc.Team(ctx, f.org, f.subj(t, who), docs.TeamFilter{}); !errors.Is(err, docs.ErrNoTeam) {
			t.Errorf("%s was not refused: %v", name, err)
		}
	}

	// filters: by person and by department, and counts per person
	v, err := f.svc.Team(ctx, f.org, f.subj(t, plainSuper), docs.TeamFilter{Dept: engineering})
	if err != nil || len(v.Tasks) != 2 {
		t.Fatalf("department filter: %v %+v", err, v)
	}
	v, err = f.svc.Team(ctx, f.org, f.subj(t, plainSuper), docs.TeamFilter{Person: report})
	if err != nil || len(v.Tasks) != 1 || v.Tasks[0].Title != "Report's task in engineering" {
		t.Fatalf("person filter: %v %+v", err, v)
	}
	counts := map[string]int{}
	for _, p := range v.People {
		counts[p.Name] = p.Open
	}
	if counts["Rep"] != 1 || counts["Engineer"] != 1 || counts["Report"] != 1 {
		t.Errorf("counts per person: %v", counts)
	}

	// reassigning: inside the team only, by someone allowed to assign
	if err := f.svc.TeamReassign(ctx, f.org, f.subj(t, salesMgr), tSales, engineer); err != nil {
		t.Errorf("the Sales manager could not reassign a Sales task: %v", err)
	}
	if err := f.svc.TeamReassign(ctx, f.org, f.subj(t, salesMgr), tEng, rep); !errors.Is(err, docs.ErrNotFound) {
		t.Errorf("the Sales manager reassigned an Engineering task: %v", err)
	}
	if err := f.svc.TeamReassign(ctx, f.org, f.subj(t, engineer), tEng, rep); !errors.Is(err, docs.ErrNoTeam) {
		t.Errorf("an engineer reassigned through the Team view: %v", err)
	}
	if err := f.svc.TeamReassign(ctx, f.org, f.subj(t, boss), tReport, rep); err != nil {
		t.Errorf("the manager of a report could not hand on the report's task: %v", err)
	}
	if err := f.svc.TeamReassign(ctx, f.org, f.subj(t, plainSuper), tExec, rep); !errors.Is(err, docs.ErrNotFound) {
		t.Errorf("a super admin outside Executive reassigned an Executive task: %v", err)
	}

	// the manager's own task list is not widened by managing people: the report's task still is not theirs under the list's rule
	var ok bool
	if err := f.pools.Web.QueryRow(ctx, `SELECT `+core.TaskScopeOK("$1::uuid", "$2"), tReport, boss).Scan(&ok); err != nil {
		t.Fatal(err)
	}
	if ok {
		t.Error("TaskScopeOK now lets a manager see a report's task in their own list")
	}
}
