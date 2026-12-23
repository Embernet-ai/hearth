package docs

// The Team view: every task a manager may see, counted and grouped by person and by department.
//
// Who gets it (decided here, on the server, and nowhere in the page):
//
//	everything  a super admin, and anybody filed directly under a members_only department (Executive). They see every task, except
//	            what sits in a members_only department they are not filed under, the same line the rest of Hearth draws.
//	their team  a manager of one or more departments, and anybody somebody reports to (principals.approver_id, which the EmberOps
//	            Employee reports_to line sets). They see the tasks filed in the departments they manage, and below them, and the
//	            tasks assigned to the people who report to them (core.TeamScopeOK).
//	nothing     everybody else. An engineer, or David, is refused: the page is a 403 and the link is not drawn.
//
// The Team view is something a manager picks. Nobody lands on it, and nobody's own task list changes because they can open it.

import (
	"context"
	"errors"
	"fmt"
	"sort"
	"strings"
	"time"

	"github.com/Embernet-ai/hearth/internal/core"
)

// ErrNoTeam is returned to somebody who is not a manager.
var ErrNoTeam = errors.New("docs: no team view for this person")

// TeamLevel says how much of the task list the Team view opens to somebody.
type TeamLevel string

const (
	TeamNone    TeamLevel = ""
	TeamManager TeamLevel = "manager"
	TeamAll     TeamLevel = "all"
)

// TeamAccess works out who may open the Team view and how much of it. It is the one place the rule lives.
func (s *Service) TeamAccess(ctx context.Context, orgID string, subj core.Subjects) (TeamLevel, error) {
	me := subj.Principal()
	if me == "" {
		return TeamNone, nil
	}
	if subj.Super() {
		return TeamAll, nil
	}
	var executive, manager bool
	err := s.db.QueryRow(ctx, `
		SELECT EXISTS (SELECT 1 FROM principal_departments pd JOIN spaces sp ON sp.id = pd.space_id
		                WHERE pd.principal_id = $2::text::uuid AND pd.org_id = $1 AND sp.members_only AND sp.deleted_at IS NULL),
		       EXISTS (SELECT 1 FROM space_managers m WHERE m.principal_id = $2::text::uuid AND m.org_id = $1)
		    OR EXISTS (SELECT 1 FROM principals r WHERE r.org_id = $1 AND r.approver_id = $2::text::uuid AND r.status = 'active')`,
		orgID, me).Scan(&executive, &manager)
	if err != nil {
		return TeamNone, fmt.Errorf("docs: team access: %w", err)
	}
	switch {
	case executive:
		return TeamAll, nil
	case manager:
		return TeamManager, nil
	}
	return TeamNone, nil
}

// TeamFilter narrows the Team view.
type TeamFilter struct {
	Person string // a person's id, "none" for the unassigned
	Dept   string // a department's id, "none" for tasks in no department
	Closed bool   // include done and cancelled
	Due    string // "overdue" or "week"
	Limit  int
}

// TeamCount is open, overdue and due this week for one person or one department.
type TeamCount struct {
	ID, Name            string
	Open, Overdue, Week int
}

// TeamTask is one row of the list.
type TeamTask struct {
	ID, Title, Status, AssigneeID, Assignee, DeptID, Dept string
	Priority                                              int
	Due                                                   *time.Time
	Overdue                                               bool
	CanAssign                                             bool
}

// TeamView is everything the page shows.
type TeamView struct {
	Level   TeamLevel
	People  []TeamCount // the people whose tasks are in scope, most open first
	Depts   []TeamCount
	Tasks   []TeamTask
	Total   int // tasks matching the filter, which can be more than Tasks holds
	Capped  bool
	Open    int
	Overdue int
	Week    int
}

// teamScopeSQL is the WHERE fragment that keeps a task to what the caller's team level allows. $1 org, $2 the caller; d is the task.
func teamScopeSQL(level TeamLevel) string {
	restricted := core.RestrictedOK(core.EntityDocument, "d.id", "$2::text")
	if level == TeamAll {
		return restricted
	}
	return restricted + " AND " + core.TeamScopeOK("d.id", "$2")
}

const teamCTE = `
	WITH RECURSIVE sd AS (
	    SELECT s.id AS space_id, s.id AS cur, s.parent_id, s.is_department, s.name FROM spaces s WHERE s.org_id = $1
	  UNION ALL
	    SELECT sd.space_id, p.id, p.parent_id, p.is_department, p.name FROM sd JOIN spaces p ON p.id = sd.parent_id WHERE NOT sd.is_department
	), dept AS (
	    SELECT DISTINCT ON (space_id) space_id, cur AS dept_id, name AS dept_name FROM sd WHERE is_department ORDER BY space_id
	)`

// Team reads the view for one caller. It refuses somebody who has no team.
func (s *Service) Team(ctx context.Context, orgID string, subj core.Subjects, f TeamFilter) (*TeamView, error) {
	level, err := s.TeamAccess(ctx, orgID, subj)
	if err != nil {
		return nil, err
	}
	if level == TeamNone {
		return nil, ErrNoTeam
	}
	me := subj.Principal()
	if f.Limit <= 0 || f.Limit > 500 {
		f.Limit = 300
	}
	rows, err := s.db.Query(ctx, teamCTE+`
		SELECT d.id::text, d.title, tf.status, tf.priority, tf.due_at,
		       COALESCE(tf.assignee_id::text, ''), COALESCE(NULLIF(p.display_name, ''), p.handle::text, ''),
		       COALESCE(dp.dept_id::text, ''), COALESCE(dp.dept_name, ''),
		       (d.owner_id = $2::text::uuid OR EXISTS (SELECT 1 FROM principals r WHERE r.id = tf.assignee_id AND r.approver_id = $2::text::uuid)
		        OR EXISTS (SELECT 1 FROM space_managers m WHERE m.principal_id = $2::text::uuid AND m.space_id IN (
		              WITH RECURSIVE up AS (SELECT d.space_id AS id WHERE d.space_id IS NOT NULL
		                UNION ALL SELECT s2.parent_id FROM spaces s2 JOIN up ON s2.id = up.id WHERE s2.parent_id IS NOT NULL)
		              SELECT id FROM up))) AS can_assign
		  FROM documents d
		  JOIN task_fields tf ON tf.document_id = d.id
		  LEFT JOIN principals p ON p.id = tf.assignee_id
		  LEFT JOIN dept dp ON dp.space_id = d.space_id
		 WHERE d.org_id = $1 AND d.kind = 'task' AND d.deleted_at IS NULL AND `+teamScopeSQL(level), orgID, me)
	if err != nil {
		return nil, fmt.Errorf("docs: team tasks: %w", err)
	}
	defer rows.Close()

	now := time.Now()
	weekEnd := now.AddDate(0, 0, 7)
	var all []TeamTask
	for rows.Next() {
		var t TeamTask
		var prio int16
		if err := rows.Scan(&t.ID, &t.Title, &t.Status, &prio, &t.Due, &t.AssigneeID, &t.Assignee, &t.DeptID, &t.Dept, &t.CanAssign); err != nil {
			return nil, fmt.Errorf("docs: scan team task: %w", err)
		}
		t.Priority = int(prio)
		t.CanAssign = t.CanAssign || subj.Super()
		t.Overdue = t.Due != nil && t.Due.Before(now) && teamOpen(t.Status)
		all = append(all, t)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}

	v := &TeamView{Level: level}
	people := map[string]*TeamCount{}
	depts := map[string]*TeamCount{}
	bump := func(m map[string]*TeamCount, id, name string, t TeamTask) {
		c := m[id]
		if c == nil {
			c = &TeamCount{ID: id, Name: name}
			m[id] = c
		}
		c.Open++
		if t.Overdue {
			c.Overdue++
		}
		if t.Due != nil && !t.Due.Before(now) && t.Due.Before(weekEnd) {
			c.Week++
		}
	}
	for _, t := range all {
		if !teamOpen(t.Status) {
			continue
		}
		pid, pname := t.AssigneeID, t.Assignee
		if pid == "" {
			pid, pname = "none", "Unassigned"
		}
		did, dname := t.DeptID, t.Dept
		if did == "" {
			did, dname = "none", "No department"
		}
		bump(people, pid, pname, t)
		bump(depts, did, dname, t)
		v.Open++
		if t.Overdue {
			v.Overdue++
		}
		if t.Due != nil && !t.Due.Before(now) && t.Due.Before(weekEnd) {
			v.Week++
		}
	}
	v.People = sortedCounts(people)
	v.Depts = sortedCounts(depts)

	for _, t := range all {
		if !f.Closed && !teamOpen(t.Status) {
			continue
		}
		if f.Person != "" {
			want := f.Person
			got := t.AssigneeID
			if got == "" {
				got = "none"
			}
			if got != want {
				continue
			}
		}
		if f.Dept != "" {
			got := t.DeptID
			if got == "" {
				got = "none"
			}
			if got != f.Dept {
				continue
			}
		}
		switch f.Due {
		case "overdue":
			if !t.Overdue {
				continue
			}
		case "week":
			if t.Due == nil || t.Due.Before(now) || !t.Due.Before(weekEnd) || !teamOpen(t.Status) {
				continue
			}
		}
		v.Tasks = append(v.Tasks, t)
	}
	sort.SliceStable(v.Tasks, func(i, j int) bool {
		a, b := v.Tasks[i], v.Tasks[j]
		if a.Overdue != b.Overdue {
			return a.Overdue
		}
		switch {
		case a.Due != nil && b.Due != nil:
			if !a.Due.Equal(*b.Due) {
				return a.Due.Before(*b.Due)
			}
		case a.Due != nil:
			return true
		case b.Due != nil:
			return false
		}
		return strings.ToLower(a.Title) < strings.ToLower(b.Title)
	})
	v.Total = len(v.Tasks)
	if len(v.Tasks) > f.Limit {
		v.Tasks = v.Tasks[:f.Limit]
		v.Capped = true
	}
	return v, nil
}

func teamOpen(status string) bool { return status != "done" && status != "cancelled" }

func sortedCounts(m map[string]*TeamCount) []TeamCount {
	out := make([]TeamCount, 0, len(m))
	for _, c := range m {
		out = append(out, *c)
	}
	sort.Slice(out, func(i, j int) bool {
		// The unassigned and the unfiled go last whatever their count.
		ai, aj := out[i].ID == "none", out[j].ID == "none"
		if ai != aj {
			return aj
		}
		if out[i].Open != out[j].Open {
			return out[i].Open > out[j].Open
		}
		return strings.ToLower(out[i].Name) < strings.ToLower(out[j].Name)
	})
	return out
}

// TeamReassign hands a task in the caller's team to somebody else, from the Team view. The caller must be allowed to see the task in
// their Team view and to assign it (a super admin, its owner, a manager of its department, or the manager of its assignee).
func (s *Service) TeamReassign(ctx context.Context, orgID string, subj core.Subjects, docID, assignee string) error {
	level, err := s.TeamAccess(ctx, orgID, subj)
	if err != nil {
		return err
	}
	if level == TeamNone {
		return ErrNoTeam
	}
	var inScope bool
	if err := s.db.QueryRow(ctx, `
		SELECT EXISTS (SELECT 1 FROM documents d WHERE d.id = $3::text::uuid AND d.org_id = $1 AND d.kind = 'task' AND d.deleted_at IS NULL AND `+
		teamScopeSQL(level)+`)`, orgID, subj.Principal(), docID).Scan(&inScope); err != nil {
		return fmt.Errorf("docs: team scope: %w", err)
	}
	if !inScope {
		return ErrNotFound
	}
	var ids []string
	if assignee != "" {
		ids = []string{assignee}
	}
	return s.Assign(ctx, orgID, subj, docID, ids, assignee)
}
