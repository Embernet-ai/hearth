package docs_test

// A person who is not an admin sees only the tasks assigned to them. Every read path is held to it: the list, the count, the
// plain listing, the document by id (a 404, never "forbidden"), and the access check every edit goes through. Each task here is
// shared with the whole organisation, so the grant is not what is being tested: the assignment is.

import (
	"context"
	"errors"
	"testing"

	"github.com/google/uuid"

	"github.com/Embernet-ai/hearth/internal/core"
	"github.com/Embernet-ai/hearth/internal/docs"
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
		{"made a task and has not assigned it yet", s.alice, []string{s.unassigned, s.plainDoc}},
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

// Assigning a task to somebody else hands it over: the person who made it stops seeing it.
func TestAssigningATaskHandsItOver(t *testing.T) {
	s := setupScope(t)
	ctx := context.Background()
	alice := s.subj(t, s.alice)
	if _, err := s.svc.Get(ctx, s.org, alice, s.unassigned); err != nil {
		t.Fatalf("creator cannot open an unassigned task: %v", err)
	}
	carol := s.carol
	if _, err := s.pools.Web.Exec(ctx, `UPDATE task_fields SET assignee_id=$2 WHERE document_id=$1`, s.unassigned, carol); err != nil {
		t.Fatal(err)
	}
	if _, err := s.svc.Get(ctx, s.org, alice, s.unassigned); !errors.Is(err, docs.ErrNotFound) {
		t.Fatalf("creator still opens a task assigned to somebody else: %v", err)
	}
	if _, err := s.svc.Get(ctx, s.org, s.subj(t, carol), s.unassigned); err != nil {
		t.Fatalf("the assignee cannot open it: %v", err)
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
