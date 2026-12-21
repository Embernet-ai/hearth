package docs_test

// A person who is not an admin sees only the tasks assigned to them. Every read path is held to it: the list, the count, the
// plain listing, the document by id (a 404, never "forbidden"), and the access check every edit goes through. Each task here is
// shared with the whole organisation, so the grant is not what is being tested: the assignment is.

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/google/uuid"

	"github.com/Embernet-ai/hearth/internal/core"
	"github.com/Embernet-ai/hearth/internal/docs"
	"github.com/Embernet-ai/hearth/migrations"
)

type scopeFx struct {
	*fx
	assignedBob, assignedDave, extraDave, unassigned, plainDoc string
	carol, sam                                                 string
}

func setupScope(t *testing.T) *scopeFx {
	t.Helper()
	f := setup(t)
	ctx := context.Background()
	s := &scopeFx{fx: f, carol: uuid.NewString(), sam: uuid.NewString()}
	for _, p := range []string{s.carol, s.sam} {
		if _, err := f.pools.Web.Exec(ctx, `INSERT INTO principals (id, org_id, kind, display_name) VALUES ($1,$2,'user','x')`, p, f.org); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := f.pools.Web.Exec(ctx, `INSERT INTO capability_grants (org_id, principal_id, capability, granted_by) VALUES ($1,$2,'super_admin',$2)`, f.org, s.sam); err != nil {
		t.Fatal(err)
	}
	alice := f.subj(t, f.alice)
	mk := func(kind, title string, task *docs.TaskFields) string {
		d, err := f.svc.Create(ctx, f.org, alice, docs.CreateParams{Kind: kind, Title: title, Task: task})
		if err != nil {
			t.Fatalf("create %s: %v", title, err)
		}
		if err := f.az.Grant(ctx, f.org, core.Ref{Type: core.EntityDocument, ID: d.ID},
			core.Subject{Kind: core.SubjectOrg, ID: f.org}, core.AccessEdit, f.alice); err != nil {
			t.Fatal(err)
		}
		return d.ID
	}
	bob, dave := f.bob, f.dave
	s.assignedBob = mk(docs.KindTask, "Bob's task", &docs.TaskFields{Status: docs.StatusTodo, AssigneeID: &bob})
	s.assignedDave = mk(docs.KindTask, "Dave's task", &docs.TaskFields{Status: docs.StatusTodo, AssigneeID: &dave})
	s.extraDave = mk(docs.KindTask, "Shared with Dave", &docs.TaskFields{Status: docs.StatusTodo})
	if err := f.svc.SetAssignees(ctx, s.extraDave, []string{f.dave}, ""); err != nil {
		t.Fatal(err)
	}
	s.unassigned = mk(docs.KindTask, "Nobody yet", &docs.TaskFields{Status: docs.StatusTodo})
	s.plainDoc = mk(docs.KindDoc, "A plain document", nil)
	return s
}

func rowIDs(rows []*docs.Row) map[string]bool {
	out := map[string]bool{}
	for _, r := range rows {
		out[r.ID] = true
	}
	return out
}

func sameSet(t *testing.T, what string, got map[string]bool, want ...string) {
	t.Helper()
	if len(got) != len(want) {
		t.Errorf("%s: got %d rows %v, want %v", what, len(got), got, want)
		return
	}
	for _, w := range want {
		if !got[w] {
			t.Errorf("%s: missing %s (got %v)", what, w, got)
		}
	}
}

func TestANonAdminSeesOnlyTheTasksAssignedToThem(t *testing.T) {
	s := setupScope(t)
	ctx := context.Background()

	cases := []struct {
		name string
		who  string
		want []string // tasks and the plain document, which the rule never touches
	}{
		{"assigned as the primary", s.bob, []string{s.assignedBob, s.plainDoc}},
		{"assigned as an extra assignee", s.dave, []string{s.assignedDave, s.extraDave, s.plainDoc}},
		{"not assigned anything", s.carol, []string{s.plainDoc}},
		{"made them all, so keeps them after handing them over", s.alice, []string{s.assignedBob, s.assignedDave, s.extraDave, s.unassigned, s.plainDoc}},
		{"an admin sees everything", s.sam, []string{s.assignedBob, s.assignedDave, s.extraDave, s.unassigned, s.plainDoc}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			who := s.subj(t, c.who)

			rows, err := s.svc.Search(ctx, s.org, who, docs.Query{})
			if err != nil {
				t.Fatal(err)
			}
			sameSet(t, "search", rowIDs(rows), c.want...)

			n, err := s.svc.Count(ctx, s.org, who, docs.Query{})
			if err != nil {
				t.Fatal(err)
			}
			if n != len(c.want) {
				t.Errorf("count = %d, want %d (the count must agree with the rows)", n, len(c.want))
			}

			listed, err := s.svc.List(ctx, s.org, who, docs.ListParams{})
			if err != nil {
				t.Fatal(err)
			}
			got := map[string]bool{}
			for _, d := range listed {
				got[d.ID] = true
			}
			sameSet(t, "list", got, c.want...)

			// Opening each one by its address: the ones that are theirs open, every other task is a 404.
			for _, id := range []string{s.assignedBob, s.assignedDave, s.extraDave, s.unassigned, s.plainDoc} {
				_, err := s.svc.Get(ctx, s.org, who, id)
				open := err == nil
				if open != hasID(c.want, id) {
					t.Errorf("get %s: opened=%v err=%v, want opened=%v", id, open, err, hasID(c.want, id))
				}
				if !open && !errors.Is(err, docs.ErrNotFound) {
					t.Errorf("get %s: err = %v, want a 404 (ErrNotFound)", id, err)
				}
				// The check every edit and comment goes through says the same.
				lvl, err := s.az.LevelFor(ctx, who, core.Ref{Type: core.EntityDocument, ID: id})
				if err != nil {
					t.Fatal(err)
				}
				if (lvl != core.AccessNone) != hasID(c.want, id) {
					t.Errorf("level for %s = %q, want access=%v", id, lvl, hasID(c.want, id))
				}
			}
		})
	}
}

func hasID(list []string, s string) bool {
	for _, x := range list {
		if x == s {
			return true
		}
	}
	return false
}

// The four people who keep a task they are not assigned to. Each test has a control who holds the same grant and sees nothing, so
// it fails without the exception it is named for.
func newPerson(t *testing.T, s *scopeFx, name string) string {
	t.Helper()
	id := uuid.NewString()
	if _, err := s.pools.Web.Exec(context.Background(), `INSERT INTO principals (id, org_id, kind, display_name) VALUES ($1,$2,'user',$3)`, id, s.org, name); err != nil {
		t.Fatal(err)
	}
	return id
}

func canOpen(t *testing.T, s *scopeFx, who, doc string) bool {
	t.Helper()
	_, err := s.svc.Get(context.Background(), s.org, s.subj(t, who), doc)
	if err != nil && !errors.Is(err, docs.ErrNotFound) {
		t.Fatal(err)
	}
	return err == nil
}

func TestADepartmentManagerKeepsTheirDepartmentsTasks(t *testing.T) {
	s := setupScope(t)
	ctx := context.Background()
	mgr, other := newPerson(t, s, "Mgr"), newPerson(t, s, "Other")
	parent, child := uuid.NewString(), uuid.NewString()
	for _, q := range [][]any{
		{`INSERT INTO spaces (id, org_id, name, created_by) VALUES ($1,$2,'Operations',$3)`, parent, s.org, s.alice},
		{`INSERT INTO spaces (id, org_id, name, parent_id, created_by) VALUES ($1,$2,'Line 3',$4,$3)`, child, s.org, s.alice, parent},
		{`INSERT INTO space_managers (org_id, space_id, principal_id) VALUES ($1,$2,$3)`, s.org, parent, mgr},
	} {
		if _, err := s.pools.Web.Exec(ctx, q[0].(string), q[1:]...); err != nil {
			t.Fatal(err)
		}
	}
	bob := s.bob
	d, err := s.svc.Create(ctx, s.org, s.subj(t, s.alice), docs.CreateParams{Kind: docs.KindTask, Title: "On the line", SpaceID: &child,
		Task: &docs.TaskFields{Status: docs.StatusTodo, AssigneeID: &bob}})
	if err != nil {
		t.Fatal(err)
	}
	for _, p := range []string{mgr, other} {
		if err := s.az.Grant(ctx, s.org, core.Ref{Type: core.EntityDocument, ID: d.ID}, core.Subject{Kind: core.SubjectPrincipal, ID: p}, core.AccessView, s.alice); err != nil {
			t.Fatal(err)
		}
	}
	if !canOpen(t, s, mgr, d.ID) {
		t.Error("a manager of the department above cannot open its task")
	}
	if canOpen(t, s, other, d.ID) {
		t.Error("somebody who does not manage it opened a task not assigned to them")
	}
}

func TestACreatorKeepsATaskAfterHandingItOver(t *testing.T) {
	s := setupScope(t)
	if !canOpen(t, s, s.alice, s.assignedBob) {
		t.Fatal("the creator lost a task the moment it was assigned to somebody else")
	}
	if canOpen(t, s, s.carol, s.assignedBob) {
		t.Fatal("a stranger opened it")
	}
}

func TestAStaffMemberItIsSharedWithKeepsIt(t *testing.T) {
	s := setupScope(t)
	ctx := context.Background()
	gina, hank := newPerson(t, s, "Gina"), newPerson(t, s, "Hank")
	if err := s.svc.ShareWith(ctx, s.org, s.subj(t, s.alice), s.assignedBob, gina, core.AccessView); err != nil {
		t.Fatal(err)
	}
	// Hank holds the same level, but through an ordinary grant, not a share.
	if err := s.az.Grant(ctx, s.org, core.Ref{Type: core.EntityDocument, ID: s.assignedBob}, core.Subject{Kind: core.SubjectPrincipal, ID: hank}, core.AccessView, s.alice); err != nil {
		t.Fatal(err)
	}
	if !canOpen(t, s, gina, s.assignedBob) {
		t.Error("a person a task was shared with cannot open it")
	}
	if canOpen(t, s, hank, s.assignedBob) {
		t.Error("an ordinary grant counted as a share")
	}
	// A share that has ended stops counting.
	if _, err := s.pools.Web.Exec(ctx, `UPDATE grants SET expires_at = now() - interval '1 minute' WHERE entity_id=$1 AND subject_key=$2`, s.assignedBob, "principal:"+gina); err != nil {
		t.Fatal(err)
	}
	if canOpen(t, s, gina, s.assignedBob) {
		t.Error("an ended share still opens the task")
	}
}

func TestAParentTasksAssigneeSeesItsSubtasks(t *testing.T) {
	s := setupScope(t)
	ctx := context.Background()
	hal, ivy := newPerson(t, s, "Hal"), newPerson(t, s, "Ivy")
	alice := s.subj(t, s.alice)
	parent, err := s.svc.Create(ctx, s.org, alice, docs.CreateParams{Kind: docs.KindTask, Title: "Parent", Task: &docs.TaskFields{Status: docs.StatusTodo, AssigneeID: &hal}})
	if err != nil {
		t.Fatal(err)
	}
	bob := s.bob
	kid, err := s.svc.Create(ctx, s.org, alice, docs.CreateParams{Kind: docs.KindTask, Title: "Child", ParentID: &parent.ID, Task: &docs.TaskFields{Status: docs.StatusTodo, AssigneeID: &bob}})
	if err != nil {
		t.Fatal(err)
	}
	for _, p := range []string{hal, ivy} {
		if err := s.az.Grant(ctx, s.org, core.Ref{Type: core.EntityDocument, ID: kid.ID}, core.Subject{Kind: core.SubjectPrincipal, ID: p}, core.AccessView, s.alice); err != nil {
			t.Fatal(err)
		}
	}
	if !canOpen(t, s, hal, kid.ID) {
		t.Error("the parent's assignee cannot open its subtask")
	}
	if canOpen(t, s, ivy, kid.ID) {
		t.Error("somebody not on the parent opened the subtask")
	}
}

// An agent or bot is not a person; the rule is about people.
func TestServiceAccountsKeepTheirTasks(t *testing.T) {
	s := setupScope(t)
	ctx := context.Background()
	bot := uuid.NewString()
	if _, err := s.pools.Web.Exec(ctx, `INSERT INTO principals (id, org_id, kind, display_name) VALUES ($1,$2,'agent','bot')`, bot, s.org); err != nil {
		t.Fatal(err)
	}
	rows, err := s.svc.Search(ctx, s.org, s.subj(t, bot), docs.Query{Kind: docs.KindTask})
	if err != nil {
		t.Fatal(err)
	}
	if len(rows) != 4 {
		t.Fatalf("an agent sees %d tasks, want all 4", len(rows))
	}
}

// An admin's list of every kind can be narrowed to one person's tasks without touching what is not a task.
func TestTaskAssigneeNarrowsOnlyTheTasksInAListOfEverything(t *testing.T) {
	s := setupScope(t)
	rows, err := s.svc.Search(context.Background(), s.org, s.subj(t, s.sam), docs.Query{TaskAssignee: s.bob})
	if err != nil {
		t.Fatal(err)
	}
	sameSet(t, "tasks of bob", rowIDs(rows), s.assignedBob, s.plainDoc)
	n, err := s.svc.Count(context.Background(), s.org, s.subj(t, s.sam), docs.Query{TaskAssignee: s.bob})
	if err != nil || n != 2 {
		t.Fatalf("count = %d %v, want 2", n, err)
	}
}

// Migration 00150 keeps every share made before it: a person grant that already sits on a task counts as shared, so the person
// keeps seeing the task although it is not assigned to them.
func TestATaskSharedBeforeTheMigrationStaysVisible(t *testing.T) {
	s := setupScope(t)
	ctx := context.Background()
	gina := newPerson(t, s, "Gina")
	// How the old code wrote a share: a plain grant, no marker.
	if _, err := s.pools.Web.Exec(ctx, `INSERT INTO grants (id, org_id, entity_type, entity_id, subject_key, level, granted_by)
		VALUES (gen_random_uuid(), $1, 'document', $2, $3, 'view', $4)`, s.org, s.assignedBob, "principal:"+gina, s.alice); err != nil {
		t.Fatal(err)
	}
	if canOpen(t, s, gina, s.assignedBob) {
		t.Fatal("an unmarked grant opened a task before the backfill ran")
	}
	sqlText, err := migrations.FS.ReadFile("00150_grants_shared.sql")
	if err != nil {
		t.Fatal(err)
	}
	start := strings.Index(string(sqlText), "UPDATE grants")
	end := strings.Index(string(sqlText[start:]), ";")
	if start < 0 || end < 0 {
		t.Fatal("the backfill statement is missing from the migration")
	}
	// Scoped to this fixture's organisation, so the test touches nothing else.
	stmt := string(sqlText[start:start+end]) + " AND org_id = $1"
	if _, err := s.pools.Web.Exec(ctx, stmt, s.org); err != nil {
		t.Fatal(err)
	}
	if !canOpen(t, s, gina, s.assignedBob) {
		t.Fatal("a task shared before the migration is no longer visible to that person")
	}
}
