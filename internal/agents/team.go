package agents

// People and reporting lines, for the tools a manager's assistant uses.
//
// Who a person reports to is principals.approver_id, the one reporting line Hearth keeps: the same one the Tasks Team view
// (core.TeamScopeOK), the people page and time-off approval read. A department's managers are space_managers. Nothing here
// decides who may see a task: that stays in the query (core.TaskScopeFor), and this file only widens the subject set the
// way the toggle does, for one call, so a manager's assistant reads a report's work through the same rule the page uses.

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/google/uuid"

	"github.com/Embernet-ai/hearth/internal/core"
)

// ErrPerson is returned when a person named in a call cannot be found, or the name fits more than one.
var ErrPerson = errors.New("no such person")

// PersonRow is one line of people_list.
type PersonRow struct {
	ID, Name, Email, Title string
	ManagerID, ManagerName string
	Departments, Manages   []string
}

// TaskMeta is who made a document and who touched it last, and everybody it is assigned to.
type TaskMeta struct {
	CreatedBy, UpdatedBy string
	Assignees            []string
}

// Wide returns the subject set a call should run as, and the person's level on the task toggle. A manager (a department manager,
// or anybody somebody reports to) runs as if the toggle were on My departments, and an executive who is not a super admin as
// if it were on Everyone, for this call only: nothing is saved, so their own Tasks page keeps the choice they made there.
// Everybody else, and every agent token, runs as they are.
func (s *Service) Wide(ctx context.Context, orgID string, subj core.Subjects) (core.Subjects, core.TeamLevel, error) {
	me := subj.Principal()
	if me == "" {
		return subj, core.TeamNone, nil
	}
	var exec, mgr, mem bool
	if err := s.db.QueryRow(ctx, core.TeamLevelSQL, orgID, me).Scan(&exec, &mgr, &mem); err != nil {
		return subj, core.TeamNone, fmt.Errorf("agents: team level: %w", err)
	}
	level := core.TeamLevelOf(subj.Super(), exec, mgr, mem)
	if !subj.TaskScoped() || subj.Scope() != "" {
		return subj, level, nil
	}
	out := append(core.Subjects(nil), subj...)
	switch level {
	case core.TeamManager:
		out = append(out, core.Subject{Kind: core.SubjectScope, ID: core.ScopeTeam})
	case core.TeamAll:
		out = append(out, core.Subject{Kind: core.SubjectScope, ID: core.ScopeAll})
	}
	return out, level, nil
}

// Resolve turns a person named in a call (an id, an email, or a name) into their id and name. A name that fits two people is
// refused with both, so the caller picks rather than the tool guessing.
func (s *Service) Resolve(ctx context.Context, orgID, ref string) (id, name string, err error) {
	ref = strings.TrimSpace(ref)
	if ref == "" {
		return "", "", fmt.Errorf("%w: nobody named", ErrPerson)
	}
	var q string
	var arg any = ref
	switch {
	case func() bool { _, e := uuid.Parse(ref); return e == nil }():
		// An id is taken as given, whatever kind of principal it is: an agent can be assigned work too.
		q = `p.id = $2::uuid`
	case strings.Contains(ref, "@"):
		q = `(EXISTS (SELECT 1 FROM local_credentials lc WHERE lc.principal_id = p.id AND lower(lc.email::text) = lower($2))
		   OR EXISTS (SELECT 1 FROM user_identities ui WHERE ui.principal_id = p.id AND lower(ui.email::text) = lower($2)))`
	default:
		q = `(lower(p.display_name) = lower($2) OR lower(p.display_name) LIKE lower($2) || ' %')`
	}
	rows, err := s.db.Query(ctx, `SELECT p.id::text, p.display_name FROM principals p
		WHERE p.org_id = $1 AND p.status = 'active' AND (p.kind = 'user' OR $2 ~* '^[0-9a-f-]{36}$') AND `+q+` ORDER BY p.display_name LIMIT 5`, orgID, arg)
	if err != nil {
		return "", "", fmt.Errorf("agents: find person: %w", err)
	}
	defer rows.Close()
	var ids, names []string
	for rows.Next() {
		var i, n string
		if err := rows.Scan(&i, &n); err != nil {
			return "", "", err
		}
		ids, names = append(ids, i), append(names, n)
	}
	if err := rows.Err(); err != nil {
		return "", "", err
	}
	switch len(ids) {
	case 0:
		return "", "", fmt.Errorf("%w: nobody called %s. people_list shows who is here", ErrPerson, ref)
	case 1:
		return ids[0], names[0], nil
	}
	var both []string
	for i := range ids {
		both = append(both, names[i]+" ("+ids[i]+")")
	}
	return "", "", fmt.Errorf("%w: %s fits more than one person: %s. Give the email or id", ErrPerson, ref, strings.Join(both, ", "))
}

// Names reads display names for a set of principal ids.
func (s *Service) Names(ctx context.Context, orgID string, ids []string) map[string]string {
	out := map[string]string{}
	if len(ids) == 0 {
		return out
	}
	rows, err := s.db.Query(ctx, `SELECT id::text, display_name FROM principals WHERE org_id = $1 AND id = ANY($2::uuid[])`, orgID, uuidsOnly(ids))
	if err != nil {
		return out
	}
	defer rows.Close()
	for rows.Next() {
		var id, n string
		if rows.Scan(&id, &n) == nil {
			out[id] = n
		}
	}
	return out
}

func uuidsOnly(ids []string) []string {
	out := make([]string, 0, len(ids))
	for _, id := range ids {
		if _, err := uuid.Parse(id); err == nil {
			out = append(out, id)
		}
	}
	return out
}

// Meta reads who made each document, who last changed it, and everybody it is assigned to (the primary and the extras).
func (s *Service) Meta(ctx context.Context, orgID string, docIDs []string) map[string]TaskMeta {
	out := map[string]TaskMeta{}
	if len(docIDs) == 0 {
		return out
	}
	rows, err := s.db.Query(ctx, `SELECT d.id::text, COALESCE(d.created_by::text, ''), COALESCE(d.updated_by::text, ''),
		COALESCE((SELECT array_agg(a::text) FROM (
		    SELECT tf.assignee_id AS a FROM task_fields tf WHERE tf.document_id = d.id AND tf.assignee_id IS NOT NULL
		    UNION SELECT da.principal_id FROM document_assignees da WHERE da.document_id = d.id) x), '{}')
		FROM documents d WHERE d.org_id = $1 AND d.id = ANY($2::uuid[])`, orgID, uuidsOnly(docIDs))
	if err != nil {
		return out
	}
	defer rows.Close()
	for rows.Next() {
		var id string
		var m TaskMeta
		if rows.Scan(&id, &m.CreatedBy, &m.UpdatedBy, &m.Assignees) == nil {
			out[id] = m
		}
	}
	return out
}

// DirectReports are the active people whose approver is this person: the people who report to them.
func (s *Service) DirectReports(ctx context.Context, orgID, managerID string) ([]string, error) {
	if _, err := uuid.Parse(managerID); err != nil {
		return nil, nil
	}
	rows, err := s.db.Query(ctx, `SELECT id::text FROM principals WHERE org_id = $1 AND approver_id = $2::uuid AND kind = 'user' AND status = 'active' ORDER BY display_name`, orgID, managerID)
	if err != nil {
		return nil, fmt.Errorf("agents: direct reports: %w", err)
	}
	defer rows.Close()
	var out []string
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			return nil, err
		}
		out = append(out, id)
	}
	return out, rows.Err()
}

// Reports says whether personID reports to managerID.
func (s *Service) Reports(ctx context.Context, orgID, personID, managerID string) bool {
	var ok bool
	if err := s.db.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM principals WHERE org_id = $1 AND id = $2::uuid AND approver_id = $3::uuid)`,
		orgID, personID, managerID).Scan(&ok); err != nil {
		return false
	}
	return ok
}

// TaskExists says whether a live task or work order with this id is in the org. It is what lets a manager be told "that exists but
// is not yours" rather than "no such thing"; it is only asked on behalf of somebody at manager level or above.
func (s *Service) TaskExists(ctx context.Context, orgID, id string) bool {
	if _, err := uuid.Parse(id); err != nil {
		return false
	}
	var ok bool
	if err := s.db.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM documents WHERE org_id = $1 AND id = $2::uuid AND deleted_at IS NULL AND kind IN ('task', 'work_order'))`,
		orgID, id).Scan(&ok); err != nil {
		return false
	}
	return ok
}

// PeopleList is people_list: the active people in the org with their email, title (the positions they are set up for), and who
// they report to. manager narrows it to one person's direct reports, and query to a name or email fragment. A contractor or
// guest account sees only itself.
func (s *Service) PeopleList(ctx context.Context, orgID string, actor core.Subjects, query, managerID string, limit int) ([]PersonRow, error) {
	if limit <= 0 || limit > 200 {
		limit = 100
	}
	me := actor.Principal()
	var restricted bool
	if me != "" {
		_ = s.db.QueryRow(ctx, `SELECT contractor OR guest FROM principals WHERE id = $1::uuid`, me).Scan(&restricted)
	}
	rows, err := s.db.Query(ctx, `
		SELECT p.id::text, p.display_name, COALESCE(e.email, ''),
		       COALESCE((SELECT string_agg(po.name, ', ' ORDER BY po.name) FROM principal_positions pp JOIN positions po ON po.id = pp.position_id
		                  WHERE pp.principal_id = p.id), ''),
		       COALESCE(p.approver_id::text, ''), COALESCE(ap.display_name, ''),
		       COALESCE((SELECT array_agg(sp.name ORDER BY sp.name) FROM principal_departments pd JOIN spaces sp ON sp.id = pd.space_id
		                  WHERE pd.principal_id = p.id AND sp.deleted_at IS NULL AND NOT sp.members_only), '{}'),
		       COALESCE((SELECT array_agg(sp.name ORDER BY sp.name) FROM space_managers m JOIN spaces sp ON sp.id = m.space_id
		                  WHERE m.principal_id = p.id AND sp.deleted_at IS NULL AND NOT sp.members_only), '{}')
		  FROM principals p
		  LEFT JOIN principals ap ON ap.id = p.approver_id
		  LEFT JOIN LATERAL (SELECT COALESCE(
		        (SELECT lc.email::text FROM local_credentials lc WHERE lc.principal_id = p.id),
		        (SELECT ui.email::text FROM user_identities ui WHERE ui.principal_id = p.id ORDER BY ui.updated_at DESC LIMIT 1)) AS email) e ON true
		 WHERE p.org_id = $1 AND p.kind = 'user' AND p.status = 'active' AND NOT p.guest AND NOT p.contractor
		   AND ($2 = '' OR p.display_name ILIKE '%' || $2 || '%' OR COALESCE(e.email, '') ILIKE '%' || $2 || '%')
		   AND ($3 = '' OR p.approver_id = NULLIF($3, '')::uuid)
		   AND (NOT $4 OR p.id = NULLIF($5, '')::uuid)
		 ORDER BY lower(p.display_name) LIMIT $6`, orgID, strings.TrimSpace(query), managerID, restricted, me, limit)
	if err != nil {
		return nil, fmt.Errorf("agents: people: %w", err)
	}
	defer rows.Close()
	var out []PersonRow
	for rows.Next() {
		var r PersonRow
		if err := rows.Scan(&r.ID, &r.Name, &r.Email, &r.Title, &r.ManagerID, &r.ManagerName, &r.Departments, &r.Manages); err != nil {
			return nil, err
		}
		out = append(out, r)
	}
	return out, rows.Err()
}

// stamp formats a time for a tool answer.
func stamp(t time.Time) string { return t.UTC().Format("2006-01-02 15:04") + "Z" }
