package docs_test

// The task toggle. Everybody starts on Mine. The executive team and super admins can switch to Everyone, managers to My departments,
// and anybody filed in a department to My department. Each wider view is decided in the query, a plain person who forges one is
// refused, and the eyeball is the only way a task from above a person's department reaches them.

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

type toggleFx struct {
	*fx
	// people
	yessid, plainSuper, jeff, boss, report, rep, repInside, nobody, maker string
	// departments
	executive, finance, sales, inside, engineering string
	// tasks by title
	tasks map[string]string
}

func setupToggle(t *testing.T) *toggleFx {
	t.Helper()
	f := &toggleFx{fx: setup(t), tasks: map[string]string{}}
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
	f.yessid, f.plainSuper, f.jeff, f.boss, f.report = person("Yessid"), person("Super"), person("Jeff"), person("Boss"), person("Report")
	f.rep, f.repInside, f.nobody, f.maker = person("Rep"), person("Rep Inside"), person("Nobody"), person("Maker")
	f.executive = space("Executive", nil, true)
	f.finance = space("Finance", &f.executive, false)
	f.sales = space("Sales", nil, false)
	f.inside = space("Inside Sales", &f.sales, false)
	f.engineering = space("Engineering", nil, false)
	member := func(p, sp string) {
		exec(`INSERT INTO principal_departments (org_id, principal_id, space_id) VALUES ($1,$2,$3)`, f.org, p, sp)
	}
	member(f.yessid, f.executive)
	member(f.rep, f.sales)
	member(f.repInside, f.inside)
	exec(`INSERT INTO space_managers (org_id, space_id, principal_id) VALUES ($1,$2,$3)`, f.org, f.sales, f.jeff)
	exec(`UPDATE principals SET approver_id = $1 WHERE id = $2`, f.boss, f.report)
	exec(`INSERT INTO capability_grants (org_id, principal_id, capability, granted_by) VALUES ($1,$2,'super_admin',$2)`, f.org, f.plainSuper)

	task := func(title, in, assignee string) {
		id := uuid.NewString()
		exec(`INSERT INTO documents (id, org_id, space_id, kind, title, owner_id, created_by, updated_by) VALUES ($1,$2,$3,'task',$4,$5,$5,$5)`,
			id, f.org, in, title, f.maker)
		var a any
		if assignee != "" {
			a = assignee
		}
		exec(`INSERT INTO task_fields (document_id, status, assignee_id) VALUES ($1,'todo',$2)`, id, a)
		// Shared with the whole organisation, so a grant is never what is being tested.
		if err := f.az.Grant(ctx, f.org, core.Ref{Type: core.EntityDocument, ID: id}, core.Subject{Kind: core.SubjectOrg, ID: f.org}, core.AccessEdit, f.maker); err != nil {
			t.Fatal(err)
		}
		f.tasks[title] = id
	}
	task("Sales follow-up", f.sales, f.rep)         // a peer's task in Sales
	task("Sales planning", f.sales, "")             // a Sales task nobody has
	task("Inside call list", f.inside, f.repInside) // beneath Sales
	task("Fix the build", f.engineering, f.nobody)  // another department
	task("Board pack", f.executive, f.yessid)       // closed to everybody outside Executive
	task("Report's task", f.engineering, f.report)  // a report's task in another department
	return f
}

func (f *toggleFx) titles(t *testing.T, who string, q docs.Query) []string {
	t.Helper()
	rows, err := f.svc.Search(context.Background(), f.org, f.subj(t, who), q)
	if err != nil {
		t.Fatal(err)
	}
	var out []string
	for _, r := range rows {
		out = append(out, r.Title)
	}
	sort.Strings(out)
	return out
}

func want(t *testing.T, what string, got []string, titles ...string) {
	t.Helper()
	sort.Strings(titles)
	if strings.Join(got, "|") != strings.Join(titles, "|") {
		t.Errorf("%s: sees %v, want %v", what, got, titles)
	}
}

func (f *toggleFx) flip(t *testing.T, who, scope string) {
	t.Helper()
	if err := f.svc.SetScope(context.Background(), f.org, f.subj(t, who), scope); err != nil {
		t.Fatalf("flip %s to %q: %v", who, scope, err)
	}
}

func TestEveryoneStartsOnMineAndTheToggleLevelsAreRight(t *testing.T) {
	f := setupToggle(t)
	ctx := context.Background()
	levels := map[string]struct {
		who  string
		want docs.TeamLevel
	}{
		"an Executive member":       {f.yessid, docs.TeamAll},
		"a super admin":             {f.plainSuper, docs.TeamAll},
		"a department manager":      {f.jeff, docs.TeamManager},
		"somebody with a report":    {f.boss, docs.TeamManager},
		"a department member":       {f.rep, docs.TeamMember},
		"somebody in no department": {f.nobody, docs.TeamNone},
	}
	for name, c := range levels {
		got, err := f.svc.TeamAccess(ctx, f.org, f.subj(t, c.who))
		if err != nil || got != c.want {
			t.Errorf("%s: level %q, want %q (%v)", name, got, c.want, err)
		}
		if sc, err := f.svc.ScopeOf(ctx, f.org, f.subj(t, c.who)); err != nil || sc != "" {
			t.Errorf("%s does not start on Mine: %q %v", name, sc, err)
		}
	}
}

// A plain person who forges a wider view is refused, and nothing is saved.
func TestAForgedScopeIsRefused(t *testing.T) {
	f := setupToggle(t)
	ctx := context.Background()
	for name, c := range map[string]struct{ who, scope string }{
		"a member asking for Everyone":     {f.rep, core.ScopeAll},
		"a manager asking for Everyone":    {f.jeff, core.ScopeAll},
		"a person in no department, team":  {f.nobody, core.ScopeTeam},
		"an executive asking for My depts": {f.yessid, core.ScopeTeam},
		"a nonsense scope":                 {f.rep, "everything"},
	} {
		if err := f.svc.SetScope(ctx, f.org, f.subj(t, c.who), c.scope); !errors.Is(err, docs.ErrNoTeam) {
			t.Errorf("%s was not refused: %v", name, err)
		}
		if sc, _ := f.svc.ScopeOf(ctx, f.org, f.subj(t, c.who)); sc != "" {
			t.Errorf("%s saved %q", name, sc)
		}
	}
}

// Patrick, Eric and Yessid: Everyone is every task, bar what sits closed in a department they are not filed under.
func TestEveryoneForTheExecutiveTeam(t *testing.T) {
	f := setupToggle(t)
	// On Mine, an Executive member who is not a super admin sees what is theirs.
	want(t, "Executive on Mine", f.titles(t, f.yessid, docs.Query{Kind: docs.KindTask}), "Board pack")
	f.flip(t, f.yessid, core.ScopeAll)
	want(t, "Executive on Everyone", f.titles(t, f.yessid, docs.Query{Kind: docs.KindTask, Everyone: true}),
		"Sales follow-up", "Sales planning", "Inside call list", "Fix the build", "Board pack", "Report's task")
	// A super admin outside Executive: everything but the closed department.
	f.flip(t, f.plainSuper, core.ScopeAll)
	want(t, "a super admin on Everyone", f.titles(t, f.plainSuper, docs.Query{Kind: docs.KindTask, Everyone: true}),
		"Sales follow-up", "Sales planning", "Inside call list", "Fix the build", "Report's task")
	// Flipping back is the whole of going back.
	f.flip(t, f.yessid, "")
	want(t, "Executive back on Mine", f.titles(t, f.yessid, docs.Query{Kind: docs.KindTask}), "Board pack")
}

// Jeff manages Sales: his departments only, never Executive's closed tasks, and nothing in his own list until he flips.
func TestMyDepartmentsForAManager(t *testing.T) {
	f := setupToggle(t)
	want(t, "Jeff on Mine", f.titles(t, f.jeff, docs.Query{Kind: docs.KindTask}), "Sales follow-up", "Sales planning", "Inside call list")
	f.flip(t, f.jeff, core.ScopeTeam)
	q := docs.Query{Kind: docs.KindTask, Everyone: true, TeamFor: f.jeff}
	want(t, "Jeff on My departments", f.titles(t, f.jeff, q), "Sales follow-up", "Sales planning", "Inside call list")
	// The boss of a report sees the report's task wherever it is filed, and nothing else.
	f.flip(t, f.boss, core.ScopeTeam)
	want(t, "a report's manager", f.titles(t, f.boss, docs.Query{Kind: docs.KindTask, Everyone: true, TeamFor: f.boss}), "Report's task")
	// And he can open it, because the toggle is in his subjects.
	if _, err := f.svc.Get(context.Background(), f.org, f.subj(t, f.boss), f.tasks["Report's task"]); err != nil {
		t.Errorf("a manager could not open a report's task from My departments: %v", err)
	}
}

// A member sees peers at their own level, not the department beneath them, and a manager's eyeball opens a task down the tree.
func TestMyDepartmentAndTheEyeball(t *testing.T) {
	f := setupToggle(t)
	ctx := context.Background()
	team := func(who string) []string {
		return f.titles(t, who, docs.Query{Kind: docs.KindTask, Everyone: true, TeamFor: who})
	}
	f.flip(t, f.rep, core.ScopeTeam)
	f.flip(t, f.repInside, core.ScopeTeam)
	want(t, "a Sales member", team(f.rep), "Sales follow-up", "Sales planning")
	want(t, "an Inside Sales member", team(f.repInside), "Inside call list")

	// A member cannot flip the eyeball; the manager of Sales can.
	if err := f.svc.SetTeamVisible(ctx, f.org, f.subj(t, f.rep), f.tasks["Sales planning"], true); !errors.Is(err, docs.ErrNotYours) {
		t.Errorf("a member flipped the eyeball: %v", err)
	}
	if err := f.svc.SetTeamVisible(ctx, f.org, f.subj(t, f.jeff), f.tasks["Sales planning"], true); err != nil {
		t.Fatalf("the Sales manager could not flip the eyeball: %v", err)
	}
	// The eyeballed parent-department task now shows to the sub-department member; the one that is not eyeballed still does not.
	want(t, "an Inside Sales member after the eyeball", team(f.repInside), "Inside call list", "Sales planning")
	if got := team(f.repInside); strings.Contains(strings.Join(got, "|"), "Sales follow-up") {
		t.Errorf("a task that is not eyeballed reached a sub-department member: %v", got)
	}
	// Eyeballs read back, and who may flip them.
	eyes, err := f.svc.Eyeballs(ctx, f.org, f.subj(t, f.jeff), []string{f.tasks["Sales planning"], f.tasks["Fix the build"]})
	if err != nil || !eyes[f.tasks["Sales planning"]].On || !eyes[f.tasks["Sales planning"]].Can || eyes[f.tasks["Fix the build"]].Can {
		t.Errorf("eyeballs for the Sales manager: %+v %v", eyes, err)
	}
	// It is audited.
	var n int
	if err := f.pools.Web.QueryRow(ctx, `SELECT count(*) FROM audit_log WHERE org_id = $1 AND action = 'task.eyeball' AND entity_id = $2`,
		f.org, f.tasks["Sales planning"]).Scan(&n); err != nil || n != 1 {
		t.Errorf("audit rows for the eyeball: %d %v", n, err)
	}
	// Turning it off closes it again.
	if err := f.svc.SetTeamVisible(ctx, f.org, f.subj(t, f.jeff), f.tasks["Sales planning"], false); err != nil {
		t.Fatal(err)
	}
	want(t, "an Inside Sales member after it is closed", team(f.repInside), "Inside call list")
}

// Executive keeps its privacy: an eyeballed Executive task opens to Executive's members and nobody outside it.
func TestAnEyeballedExecutiveTaskStaysClosed(t *testing.T) {
	f := setupToggle(t)
	ctx := context.Background()
	if err := f.svc.SetTeamVisible(ctx, f.org, f.subj(t, f.plainSuper), f.tasks["Board pack"], true); err != nil {
		t.Fatal(err)
	}
	f.flip(t, f.rep, core.ScopeTeam)
	f.flip(t, f.jeff, core.ScopeTeam)
	for who, name := range map[string]string{f.rep: "a Sales member", f.jeff: "a Sales manager"} {
		got := f.titles(t, who, docs.Query{Kind: docs.KindTask, Everyone: true, TeamFor: who})
		if strings.Contains(strings.Join(got, "|"), "Board pack") {
			t.Errorf("%s saw an Executive task: %v", name, got)
		}
		if _, err := f.svc.Get(ctx, f.org, f.subj(t, who), f.tasks["Board pack"]); !errors.Is(err, docs.ErrNotFound) {
			t.Errorf("%s opened an Executive task: %v", name, err)
		}
	}
}

// The wider view widens only the people who switched it on: nobody else's list changes because somebody else did.
func TestTheToggleNeverWidensMine(t *testing.T) {
	f := setupToggle(t)
	var ok bool
	if err := f.pools.Web.QueryRow(context.Background(), `SELECT `+core.TaskScopeOK("$1::uuid", "$2"), f.tasks["Report's task"], f.boss).Scan(&ok); err != nil {
		t.Fatal(err)
	}
	if ok {
		t.Error("TaskScopeOK now lets a manager see a report's task in their own list")
	}
	want(t, "a member on Mine", f.titles(t, f.rep, docs.Query{Kind: docs.KindTask}), "Sales follow-up")
}

// The real shape of a department's tasks: nothing names the peer who looks. On My department they see their department's task and can
// open it to view, the other department's task stays closed, and back on Mine the task is closed again.
func TestAPeerOpensTheTeamTasksNoGrantNamesThem(t *testing.T) {
	f := setupToggle(t)
	ctx := context.Background()
	// Made by somebody else and granted to nobody who looks, which is how a department's tasks really are.
	ungranted := func(title, in string) string {
		id := uuid.NewString()
		if _, err := f.pools.Web.Exec(ctx, `INSERT INTO documents (id, org_id, space_id, kind, title, owner_id, created_by, updated_by) VALUES ($1,$2,$3,'task',$4,$5,$5,$5)`,
			id, f.org, in, title, f.maker); err != nil {
			t.Fatal(err)
		}
		if _, err := f.pools.Web.Exec(ctx, `INSERT INTO task_fields (document_id, status, assignee_id) VALUES ($1,'todo',$2)`, id, f.maker); err != nil {
			t.Fatal(err)
		}
		return id
	}
	id, other := ungranted("Ungranted Sales note", f.sales), ungranted("Ungranted Fix", f.engineering)
	titles := func(who string) string {
		return strings.Join(f.titles(t, who, docs.Query{Kind: docs.KindTask, Everyone: true, TeamFor: who}), "|")
	}
	f.flip(t, f.rep, core.ScopeTeam)
	if got := titles(f.rep); !strings.Contains(got, "Ungranted Sales note") || strings.Contains(got, "Ungranted Fix") {
		t.Errorf("a Sales member on My department sees %q", got)
	}
	if _, err := f.svc.Get(ctx, f.org, f.subj(t, f.rep), id); err != nil {
		t.Errorf("a Sales member could not open their department's task: %v", err)
	}
	if _, err := f.svc.Get(ctx, f.org, f.subj(t, f.rep), other); err == nil {
		t.Error("a Sales member opened an Engineering task")
	}
	if lvl, err := f.az.LevelFor(ctx, f.subj(t, f.rep), core.Ref{Type: core.EntityDocument, ID: id}); err != nil || lvl != core.AccessView {
		t.Errorf("the peer's level on the task is %q %v, want view only", lvl, err)
	}
	f.flip(t, f.rep, "")
	if _, err := f.svc.Get(ctx, f.org, f.subj(t, f.rep), id); err == nil {
		t.Error("the task stayed open on Mine")
	}
}

var _ = uuid.NewString
