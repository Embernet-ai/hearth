package university_test

import (
	"context"
	"errors"
	"testing"

	"github.com/google/uuid"

	"github.com/Embernet-ai/hearth/internal/university"
)

// Who sees what on the University screen, and whom each may assign.
type accessFx struct {
	*fx
	t   *testing.T
	ctx context.Context
}

func (a *accessFx) exec(q string, args ...any) {
	a.t.Helper()
	if _, err := a.pools.Web.Exec(a.ctx, q, args...); err != nil {
		a.t.Fatalf("setup: %v", err)
	}
}

func (a *accessFx) person(name, email string) string {
	id := uuid.NewString()
	a.exec(`INSERT INTO principals (id, org_id, kind, display_name, handle) VALUES ($1,$2,'user',$3,$4)`, id, a.org, name, name+"-"+id[:8])
	a.exec(`INSERT INTO local_credentials (principal_id, org_id, email, password_hash) VALUES ($1,$2,$3,'x')`, id, a.org, email)
	return id
}

func (a *accessFx) space(parent, name string) string {
	id := uuid.NewString()
	var p any
	if parent != "" {
		p = parent
	}
	a.exec(`INSERT INTO spaces (id, org_id, parent_id, name, kind, created_by) VALUES ($1,$2,$3,$4,'area',$5)`, id, a.org, p, name, a.boss)
	return id
}

func newAccessFx(t *testing.T) *accessFx {
	f := setup(t)
	a := &accessFx{fx: f, t: t, ctx: context.Background()}
	t.Cleanup(func() {
		c := context.Background()
		for _, q := range []string{`DELETE FROM university_assignments WHERE org_id=$1`, `DELETE FROM university_assigners WHERE org_id=$1`, `DELETE FROM space_managers WHERE org_id=$1`,
			`DELETE FROM principal_departments WHERE org_id=$1`, `DELETE FROM grants WHERE org_id=$1`, `DELETE FROM spaces WHERE org_id=$1 AND parent_id IS NOT NULL`,
			`DELETE FROM spaces WHERE org_id=$1`} {
			_, _ = f.pools.Web.Exec(c, q, f.org)
		}
	})
	return a
}

func TestAPersonSeesOnlyTheirOwnTraining(t *testing.T) {
	a := newAccessFx(t)
	acc, err := a.svc.AccessOf(a.ctx, a.org, a.emp)
	if err != nil {
		t.Fatal(err)
	}
	if acc.Level() != "person" || acc.SeesPeople() || acc.Assign || acc.Global {
		t.Fatalf("a person got %+v (%s)", acc, acc.Level())
	}
	if _, err := a.svc.Assign(a.ctx, university.AssignInput{OrgID: a.org, AssignerID: a.emp, People: []string{a.emp}, Course: "safety-101"}, a.task(t)); !errors.Is(err, university.ErrNotAssigner) {
		t.Fatalf("a person assigned: %v", err)
	}
}

func TestAManagerSeesTheirDepartmentAndCannotAssignUnlessNamed(t *testing.T) {
	a := newAccessFx(t)
	sales := a.space("", "Sales")
	east := a.space(sales, "East")
	mgr := a.person("Mgr", "mgr@example.invalid")
	rep := a.person("Rep", "rep@example.invalid")
	outsider := a.person("Out", "out@example.invalid")
	a.exec(`INSERT INTO principal_departments (org_id, principal_id, space_id) VALUES ($1,$2,$3)`, a.org, rep, east) // a sub-department counts
	a.exec(`INSERT INTO space_managers (org_id, space_id, principal_id) VALUES ($1,$2,$3)`, a.org, sales, mgr)

	acc, err := a.svc.AccessOf(a.ctx, a.org, mgr)
	if err != nil {
		t.Fatal(err)
	}
	if acc.Level() != "manager" || !acc.Manager || acc.Global || acc.Assign || !acc.Team[rep] || acc.Team[outsider] || !acc.SeesPeople() {
		t.Fatalf("a manager got %+v (%s)", acc, acc.Level())
	}
	// Somebody Patrick names for the department may assign its people, and nobody else.
	_ = a.svc.SeedAssigners(a.ctx, a.org, []string{"boss@example.invalid"})
	if err := a.svc.AddAssignerScoped(a.ctx, a.org, a.boss, mgr, university.ScopeDepartment); err != nil {
		t.Fatal(err)
	}
	res, err := a.svc.Assign(a.ctx, university.AssignInput{OrgID: a.org, AssignerID: mgr, People: []string{rep, outsider}, Course: "safety-101", CourseTitle: "Safety 101"}, a.task(t))
	if err != nil {
		t.Fatal(err)
	}
	if res[0].Err != nil || res[0].PersonID != rep {
		t.Fatalf("the department's own person was not assigned: %+v", res[0])
	}
	if !errors.Is(res[1].Err, university.ErrOutOfScope) {
		t.Fatalf("a person outside the department was assigned: %+v", res[1])
	}
	people, _ := a.svc.PeopleFor(a.ctx, a.org, mgr, mustAccess(t, a, mgr))
	got := map[string]bool{}
	for _, p := range people {
		got[p.ID] = true
	}
	if !got[rep] || got[outsider] || !got[mgr] {
		t.Fatalf("the picker for a department assigner lists %v", got)
	}
	// The manager's view reads their people's assignments and nobody else's.
	rows, err := a.svc.ForPeople(a.ctx, a.org, []string{rep})
	if err != nil || len(rows) != 1 || rows[0].PrincipalID != rep || rows[0].CourseTitle != "Safety 101" {
		t.Fatalf("the people's view: %v %+v", err, rows)
	}
	// A department assigner cannot name another assigner.
	if err := a.svc.AddAssignerScoped(a.ctx, a.org, mgr, outsider, university.ScopeAll); !errors.Is(err, university.ErrNotAssigner) {
		t.Fatalf("a department assigner named an assigner: %v", err)
	}
}

func mustAccess(t *testing.T, a *accessFx, who string) university.Access {
	t.Helper()
	acc, err := a.svc.AccessOf(a.ctx, a.org, who)
	if err != nil {
		t.Fatal(err)
	}
	return acc
}

func TestExecutiveAndKeepAndAllScopeSeeAndAssignEveryone(t *testing.T) {
	a := newAccessFx(t)
	ex := a.space("", "Executive")
	fin := a.space(ex, "Finance")
	exec := a.person("Exec", "exec@example.invalid")
	keeper := a.person("Keeper", "keeper@example.invalid")
	a.exec(`INSERT INTO grants (id, org_id, entity_type, entity_id, subject_key, level, granted_by) VALUES (gen_random_uuid(),$1,'space',$2,$3,'edit',$4)`, a.org, fin, "principal:"+exec, a.boss)
	svc := university.New(university.Config{DB: a.pools.Web, Platform: a.pl, Keep: []string{"KEEPER@example.invalid"}, CloseTask: func(context.Context, string, string, string) error { return nil }})
	for _, who := range []string{exec, keeper} {
		acc, err := svc.AccessOf(a.ctx, a.org, who)
		if err != nil {
			t.Fatal(err)
		}
		if acc.Level() != "executive" || !acc.Global || !acc.Assign || !acc.Covers(who, a.emp) {
			t.Fatalf("%s got %+v (%s)", who, acc, acc.Level())
		}
	}
	res, err := svc.Assign(a.ctx, university.AssignInput{OrgID: a.org, AssignerID: exec, People: []string{a.emp}, Course: "safety-101", CourseTitle: "Safety 101"}, a.task(t))
	if err != nil || res[0].Err != nil {
		t.Fatalf("an Executive could not assign anyone: %v %+v", err, res)
	}
	_ = svc.SeedAssigners(a.ctx, a.org, []string{"boss@example.invalid"})
	if acc := mustAccess(t, a, a.boss); !acc.Global {
		t.Fatalf("a seeded assigner (Patrick, Eric, Yessid) is not global: %+v", acc)
	}
}

func TestProgressIsKeptFromThePollAndTheOpenScreen(t *testing.T) {
	a := newAccessFx(t)
	_ = a.svc.SeedAssigners(a.ctx, a.org, []string{"boss@example.invalid"})
	if _, err := a.svc.Assign(a.ctx, university.AssignInput{OrgID: a.org, AssignerID: a.boss, People: []string{a.emp}, Course: "safety-101", CourseTitle: "Safety 101"}, a.task(t)); err != nil {
		t.Fatal(err)
	}
	read := func() university.Assignment {
		rows, err := a.svc.ForPerson(a.ctx, a.org, a.emp)
		if err != nil || len(rows) != 1 {
			t.Fatalf("read: %v %+v", err, rows)
		}
		return rows[0]
	}
	if got := read(); got.Progress != 0 {
		t.Fatalf("a new assignment starts at %v", got.Progress)
	}
	k := "emp@example.invalid|safety-101"
	a.pl.done[k] = university.Progress{User: "emp@example.invalid", Course: "safety-101", Enrolled: true, Progress: 40}
	if err := a.svc.Poll(a.ctx); err != nil {
		t.Fatal(err)
	}
	if got := read(); got.Progress != 40 || got.ProgressAt == nil || got.Status != university.StatusEnrolled {
		t.Fatalf("after the poll: %+v", got)
	}
	a.pl.done[k] = university.Progress{User: "emp@example.invalid", Course: "safety-101", Enrolled: true, Progress: 70}
	a.svc.RefreshPerson(a.ctx, a.org, a.emp)
	if got := read(); got.Progress != 70 {
		t.Fatalf("opening the screen did not refresh: %+v", got)
	}
	// A platform that is down leaves the last number.
	a.pl.statusErr = context.DeadlineExceeded
	a.svc.RefreshPerson(a.ctx, a.org, a.emp)
	if got := read(); got.Progress != 70 {
		t.Fatalf("a failed read changed the progress: %+v", got)
	}
	a.pl.statusErr = nil
	a.pl.done[k] = university.Progress{User: "emp@example.invalid", Course: "safety-101", Enrolled: true, Progress: 100, Completed: true, Certificate: "CERT-9", CompletedOn: "2026-12-21"}
	a.svc.RefreshPerson(a.ctx, a.org, a.emp)
	if got := read(); got.Status != university.StatusCompleted || got.Progress != 100 || got.Certificate != "CERT-9" || got.CompletedAt == nil {
		t.Fatalf("after finishing: %+v", got)
	}
}
