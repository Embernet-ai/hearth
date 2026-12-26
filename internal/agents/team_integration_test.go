package agents_test

// A manager's assistant over the protocol: who reports to whom, whose tasks it may read and re-date, and what a refusal says.
// The rules are the Tasks Team view's (core.TeamScopeOK): a manager sees their reports' work and their departments', an executive
// sees all, and everybody else sees what is assigned to them.

import (
	"context"
	"strings"
	"testing"

	"github.com/google/uuid"

	"github.com/Embernet-ai/hearth/internal/agents"
	"github.com/Embernet-ai/hearth/internal/core"
)

type teamFx struct {
	*fx
	jeff, isaac, nia, rep, yessid, maker string
	phinia, sensata, other, niaTask      string
}

func setupTeam(t *testing.T) *teamFx {
	t.Helper()
	f := &teamFx{fx: setup(t, false)}
	ctx := context.Background()
	exec := func(q string, args ...any) {
		t.Helper()
		if _, err := f.pools.Web.Exec(ctx, q, args...); err != nil {
			t.Fatalf("%s: %v", q, err)
		}
	}
	t.Cleanup(func() {
		for _, q := range []string{
			`UPDATE principals SET approver_id = NULL WHERE org_id=$1`,
			`DELETE FROM document_assignees WHERE document_id IN (SELECT id FROM documents WHERE org_id=$1)`,
			`DELETE FROM principal_departments WHERE org_id=$1`,
			`DELETE FROM spaces WHERE org_id=$1`,
			`DELETE FROM user_identities WHERE principal_id IN (SELECT id FROM principals WHERE org_id=$1)`,
		} {
			_, _ = f.pools.Web.Exec(context.Background(), q, f.org)
		}
	})
	person := func(name, email string) string {
		id := uuid.NewString()
		exec(`INSERT INTO principals (id, org_id, kind, display_name) VALUES ($1,$2,'user',$3)`, id, f.org, name)
		exec(`INSERT INTO user_identities (principal_id, issuer, subject, email) VALUES ($1,'https://vord.test',$2,$3)`, id, "sub-"+id, email)
		return id
	}
	f.jeff, f.isaac, f.nia = person("Jeff Ryan", "jeff@team.test"), person("Isaac Vilchis", "isaac@team.test"), person("Nia Park", "nia@team.test")
	f.rep, f.yessid, f.maker = person("Rep Sales", "rep@team.test"), person("Yessid Vargas", "yessid@team.test"), person("Maker", "maker@team.test")
	// Isaac reports to Jeff, Jeff to Yessid. Nia reports to nobody Jeff knows.
	exec(`UPDATE principals SET approver_id = $2 WHERE id = $1`, f.isaac, f.jeff)
	exec(`UPDATE principals SET approver_id = $2 WHERE id = $1`, f.jeff, f.yessid)
	space := func(name string, members bool) string {
		id := uuid.NewString()
		exec(`INSERT INTO spaces (id, org_id, name, created_by, is_department, members_only) VALUES ($1,$2,$3,$4,true,$5)`, id, f.org, name, f.alice, members)
		return id
	}
	quote, support, executive := space("Quotation Engineering", false), space("Support", false), space("Executive", true)
	exec(`INSERT INTO principal_departments (org_id, principal_id, space_id) VALUES ($1,$2,$3)`, f.org, f.yessid, executive)
	exec(`INSERT INTO principal_departments (org_id, principal_id, space_id) VALUES ($1,$2,$3)`, f.org, f.nia, support)
	task := func(title, in, assignee, status string) string {
		id := uuid.NewString()
		exec(`INSERT INTO documents (id, org_id, space_id, kind, title, owner_id, created_by, updated_by) VALUES ($1,$2,$3,'task',$4,$5,$5,$5)`,
			id, f.org, in, title, f.maker)
		exec(`INSERT INTO task_fields (document_id, status, assignee_id) VALUES ($1,$2,$3)`, id, status, assignee)
		// What assigning does: the assignee holds edit on it. Nobody else is granted anything.
		exec(`INSERT INTO grants (id, org_id, entity_type, entity_id, subject_key, level, granted_by) VALUES (gen_random_uuid(), $1,'document',$2,$3,'edit',$4)`,
			f.org, id, "principal:"+assignee, f.maker)
		return id
	}
	f.phinia = task("Quote PHINIA Delphi USA", quote, f.isaac, "in_progress")
	f.sensata = task("Sensata 27583 budgetary", quote, f.isaac, "done")
	f.niaTask = task("Nia's ticket", support, f.nia, "todo")
	f.other = task("Rep's call list", quote, f.rep, "todo")
	return f
}

func (f *teamFx) person(t *testing.T, id, name string) *agents.Caller {
	t.Helper()
	return &agents.Caller{OrgID: f.org, AgentID: id, AgentName: name, Person: true,
		Scopes: []string{agents.ScopeRead, agents.ScopeSuggest, agents.ScopeWrite}, Subjects: f.subj(t, id)}
}

func TestAManagersAssistantReadsAndRedatesItsReportsWorkOnTheServer(t *testing.T) {
	f := setupTeam(t)
	jeff, rep, yessid := f.person(t, f.jeff, "Jeff"), f.person(t, f.rep, "Rep"), f.person(t, f.yessid, "Yessid")

	has := func(what, got string, keep []string, drop []string) {
		t.Helper()
		for _, k := range keep {
			if !strings.Contains(got, k) {
				t.Errorf("%s: missing %q in:\n%s", what, k, got)
			}
		}
		for _, d := range drop {
			if strings.Contains(got, d) {
				t.Errorf("%s: should not include %q in:\n%s", what, d, got)
			}
		}
	}

	// Without a filter Jeff sees nothing of Isaac's: Mine is the default, and the toggle was never flipped.
	got, _ := f.call(t, jeff, "list", map[string]any{"kind": "task"})
	has("jeff default list", got, nil, []string{"PHINIA"})

	// By email, by id, by name, and by "my reports": the report's open task, with who it is assigned to, who made it and who touched it.
	for _, args := range []map[string]any{
		{"kind": "task", "assignee": "isaac@team.test"}, {"kind": "task", "assignee": f.isaac},
		{"kind": "task", "assignee": "Isaac Vilchis"}, {"kind": "task", "my_reports": true},
	} {
		got, isErr := f.call(t, jeff, "list", args)
		has("jeff list "+strings.Join(keys(args), ","), got, []string{"Quote PHINIA", "assignee: Isaac Vilchis (" + f.isaac + ")", "created by: Maker (" + f.maker + ")", "updated: ", " by Maker"},
			[]string{"Sensata", "Rep's call list", "Nia's ticket"})
		if isErr {
			t.Errorf("%v refused: %s", args, got)
		}
	}
	// The closed task shows with status=all, which is why a done task "does not come up" by default.
	got, _ = f.call(t, jeff, "list", map[string]any{"kind": "task", "my_reports": true, "status": "all"})
	has("closed tasks of reports", got, []string{"Quote PHINIA", "Sensata 27583"}, nil)

	// Somebody who does not report to Jeff: nothing, and the answer says why.
	got, _ = f.call(t, jeff, "list", map[string]any{"kind": "task", "assignee": "nia@team.test", "status": "all"})
	has("a non-report", got, []string{"do not report to you"}, []string{"Nia's ticket"})

	// A plain member asking for Isaac's tasks gets nothing, and never learns they exist.
	got, _ = f.call(t, rep, "list", map[string]any{"kind": "task", "assignee": "isaac@team.test"})
	has("a member filtering by a colleague", got, nil, []string{"PHINIA"})
	got, isErr := f.call(t, rep, "read", map[string]any{"id": f.phinia})
	if !isErr || !strings.Contains(got, "no such entity") || strings.Contains(got, "no access") {
		t.Errorf("a member must get the one answer for missing and not theirs: %q", got)
	}

	// Read: a report's task opens for the manager, with assignee, creator and last editor. Somebody else's task is told apart from a
	// missing one, for the manager only.
	got, isErr = f.call(t, jeff, "read", map[string]any{"id": f.phinia})
	if isErr {
		t.Fatalf("a manager could not read a report's task: %s", got)
	}
	has("read a report's task", got, []string{"assignee: Isaac Vilchis (" + f.isaac + ")", "created by: Maker", "updated: "}, nil)
	got, isErr = f.call(t, jeff, "read", map[string]any{"id": f.niaTask})
	if !isErr || !strings.HasPrefix(got, "no access:") {
		t.Errorf("a manager reading a task outside their view should be told it exists and is not theirs: %q", got)
	}
	got, isErr = f.call(t, jeff, "read", map[string]any{"id": uuid.NewString()})
	if !isErr || !strings.Contains(got, "no such entity") {
		t.Errorf("a missing id should read as missing: %q", got)
	}

	// Re-date and assign: the manager sets a due date on the report's task and hands it to a colleague by email.
	if got, isErr = f.call(t, jeff, "update", map[string]any{"id": f.phinia, "due_date": "2027-01-15"}); isErr {
		t.Fatalf("a manager could not re-date a report's task: %s", got)
	}
	got, _ = f.call(t, jeff, "read", map[string]any{"id": f.phinia})
	has("re-dated", got, []string{"due: 2027-01-15"}, nil)
	if got, isErr = f.call(t, jeff, "update", map[string]any{"id": f.phinia, "assignee": "nia@team.test"}); isErr {
		t.Fatalf("a manager could not hand a report's task on: %s", got)
	}
	// ...and the title and body stay with the people who hold edit.
	if got, isErr = f.call(t, jeff, "update", map[string]any{"id": f.sensata, "title": "Renamed"}); !isErr {
		t.Errorf("a manager renamed a report's task without edit: %s", got)
	}
	// Somebody who is not a manager of anybody cannot re-date it.
	if got, isErr = f.call(t, rep, "update", map[string]any{"id": f.sensata, "due_date": "2027-02-01"}); !isErr {
		t.Errorf("a plain member re-dated somebody's task: %s", got)
	}
	// And Jeff cannot re-date a task that is neither a report's nor in his departments.
	if got, isErr = f.call(t, jeff, "update", map[string]any{"id": f.niaTask, "due_date": "2027-02-01"}); !isErr || !strings.HasPrefix(got, "no access:") {
		t.Errorf("a manager re-dated a task outside their view: %q", got)
	}

	// Executive sees all, for this call, without having flipped anything. A department's tasks carry the department's grants in
	// production, so these two are shared with the organisation the way a department's would be: Everyone lifts the task rule, not
	// the grants.
	for _, id := range []string{f.niaTask, f.other, f.phinia} {
		if err := f.az.Grant(context.Background(), f.org, core.Ref{Type: core.EntityDocument, ID: id}, core.Subject{Kind: core.SubjectOrg, ID: f.org}, core.AccessEdit, f.maker); err != nil {
			t.Fatal(err)
		}
	}
	got, _ = f.call(t, yessid, "list", map[string]any{"kind": "task", "assignee": "nia@team.test"})
	has("executive reads anybody", got, []string{"Nia's ticket", "assignee: Nia Park"}, nil)
	got, _ = f.call(t, yessid, "read", map[string]any{"id": f.phinia})
	has("reassigned", got, []string{"assignee: Nia Park (" + f.nia + ")"}, nil)
	got, _ = f.call(t, yessid, "read", map[string]any{"id": f.other})
	has("executive reads any task", got, []string{"Rep's call list"}, nil)
}

func TestPeopleListNamesWhoReportsToWhom(t *testing.T) {
	f := setupTeam(t)
	jeff := f.person(t, f.jeff, "Jeff")
	got, isErr := f.call(t, jeff, "people_list", map[string]any{"query": "isaac"})
	if isErr || !strings.Contains(got, "Isaac Vilchis <isaac@team.test> id="+f.isaac) || !strings.Contains(got, "reports to: Jeff Ryan ("+f.jeff+")") {
		t.Fatalf("people_list: %q", got)
	}
	got, _ = f.call(t, jeff, "people_list", map[string]any{"my_reports": true})
	if !strings.Contains(got, "Isaac Vilchis") || strings.Contains(got, "Nia Park") || strings.Contains(got, "Rep Sales") {
		t.Fatalf("my_reports: %q", got)
	}
	got, _ = f.call(t, jeff, "people_list", map[string]any{"manager": "Yessid Vargas"})
	if !strings.Contains(got, "Jeff Ryan") || strings.Contains(got, "Isaac") {
		t.Fatalf("manager filter: %q", got)
	}
	if got, isErr = f.call(t, jeff, "people_list", map[string]any{"manager": "Nobody Atall"}); !isErr {
		t.Fatalf("an unknown manager was accepted: %q", got)
	}
	// Somebody with no reports is told so rather than shown everybody's tasks.
	rep := f.person(t, f.rep, "Rep")
	got, _ = f.call(t, rep, "list", map[string]any{"my_reports": true})
	if !strings.Contains(got, "Nobody reports to you") {
		t.Fatalf("my_reports with no reports: %q", got)
	}
}

func keys(m map[string]any) []string {
	var out []string
	for k := range m {
		out = append(out, k)
	}
	return out
}
