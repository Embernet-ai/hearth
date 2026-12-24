package docs

// The task toggle: Mine, or a wider view for the people who may have one.
//
// Who gets which (decided here, on the server, and nowhere in the page):
//
//	Everyone         a super admin, and anybody filed directly under a members_only department (Executive).
//	My departments   a manager of one or more departments, and anybody somebody reports to (principals.approver_id).
//	My department    anybody filed in a department: their peers' tasks at their level, and any task a manager opened with the eyeball.
//	nothing          everybody else: no toggle, and a forged scope is refused.
//
// Everybody starts on Mine. The choice is kept per person (principals.task_scope) and read back in authz.SubjectsFor, so the list, an
// opened task and a search agree. The wider view is enforced in the query by core.TaskScopeFor and core.TeamScopeOK.

import (
	"context"
	"errors"
	"fmt"

	"github.com/jackc/pgx/v5"

	"github.com/Embernet-ai/hearth/internal/audit"
	"github.com/Embernet-ai/hearth/internal/core"
)

// ErrNoTeam is returned to somebody who has no wider view to switch to.
var ErrNoTeam = errors.New("docs: no team view for this person")

// ErrNotYours is returned to somebody who may not flip a task's eyeball.
var ErrNotYours = errors.New("docs: not allowed to change who can see this task")

// TeamLevel is core.TeamLevel, named here for the callers of this package.
type TeamLevel = core.TeamLevel

const (
	TeamNone    = core.TeamNone
	TeamMember  = core.TeamMember
	TeamManager = core.TeamManager
	TeamAll     = core.TeamAll
)

// TeamAccess works out which wider view somebody may switch to. It is the one place the rule lives.
func (s *Service) TeamAccess(ctx context.Context, orgID string, subj core.Subjects) (TeamLevel, error) {
	me := subj.Principal()
	if me == "" {
		return TeamNone, nil
	}
	var exec, mgr, mem bool
	if err := s.db.QueryRow(ctx, core.TeamLevelSQL, orgID, me).Scan(&exec, &mgr, &mem); err != nil {
		return TeamNone, fmt.Errorf("docs: team access: %w", err)
	}
	return core.TeamLevelOf(subj.Super(), exec, mgr, mem), nil
}

// ScopeOf is the person's saved toggle choice, or "" for Mine. A choice they are no longer entitled to reads as Mine.
func (s *Service) ScopeOf(ctx context.Context, orgID string, subj core.Subjects) (string, error) {
	me := subj.Principal()
	if me == "" {
		return "", nil
	}
	var scope string
	if err := s.db.QueryRow(ctx, `SELECT task_scope FROM principals WHERE id = $1::uuid AND org_id = $2`, me, orgID).Scan(&scope); err != nil {
		return "", fmt.Errorf("docs: read task scope: %w", err)
	}
	level, err := s.TeamAccess(ctx, orgID, subj)
	if err != nil {
		return "", err
	}
	if !core.ScopeValidFor(level, scope) {
		return "", nil
	}
	return scope, nil
}

// SetScope saves the person's toggle choice: "" for Mine, core.ScopeAll or core.ScopeTeam. It refuses a choice the person's level does
// not allow with ErrNoTeam, which is what a forged scope parameter meets.
func (s *Service) SetScope(ctx context.Context, orgID string, subj core.Subjects, scope string) error {
	level, err := s.TeamAccess(ctx, orgID, subj)
	if err != nil {
		return err
	}
	if !core.ScopeValidFor(level, scope) {
		return ErrNoTeam
	}
	if _, err := s.db.Exec(ctx, `UPDATE principals SET task_scope = $3 WHERE id = $1::uuid AND org_id = $2`, subj.Principal(), orgID, scope); err != nil {
		return fmt.Errorf("docs: save task scope: %w", err)
	}
	return nil
}

// MayEyeball reports whether the actor may turn a task's eyeball on or off: a super admin, the executive team, a manager of the
// department the task is filed in or any department above it, or the task's creator when they manage that department.
func (s *Service) MayEyeball(ctx context.Context, orgID string, actor core.Subjects, docID string) (bool, error) {
	if actor.Super() {
		return true, nil
	}
	me := actor.Principal()
	if me == "" {
		return false, nil
	}
	var ok bool
	err := s.db.QueryRow(ctx, `
		SELECT d.kind = 'task' AND `+eyeMaySQL+`
		  FROM documents d WHERE d.id = $1::uuid AND d.org_id = $2 AND d.deleted_at IS NULL`, docID, orgID, me, false).Scan(&ok)
	if errors.Is(err, pgx.ErrNoRows) {
		return false, nil
	}
	if err != nil {
		return false, fmt.Errorf("docs: may eyeball: %w", err)
	}
	return ok, nil
}

// SetTeamVisible turns a task's eyeball on or off. On means every member of the task's department, and of the departments under it,
// sees it in their My department view. It is audited, and refused with ErrNotYours to anybody who may not.
func (s *Service) SetTeamVisible(ctx context.Context, orgID string, actor core.Subjects, docID string, on bool) error {
	if ok, err := s.MayEyeball(ctx, orgID, actor, docID); err != nil {
		return err
	} else if !ok {
		return ErrNotYours
	}
	tx, err := s.db.Begin(ctx)
	if err != nil {
		return fmt.Errorf("docs: eyeball: %w", err)
	}
	defer tx.Rollback(ctx)
	tag, err := tx.Exec(ctx, `UPDATE task_fields SET team_visible = $2 WHERE document_id = $1::uuid AND team_visible IS DISTINCT FROM $2`, docID, on)
	if err != nil {
		return fmt.Errorf("docs: eyeball: %w", err)
	}
	if tag.RowsAffected() == 0 {
		return tx.Commit(ctx)
	}
	if err := audit.Record(ctx, tx, audit.Entry{
		OrgID: orgID, ActorID: actor.Principal(), Action: audit.ActionTaskEyeball,
		EntityType: string(core.EntityDocument), EntityID: docID,
		After: map[string]any{"team_visible": on},
	}); err != nil {
		return err
	}
	return tx.Commit(ctx)
}

// EyeState is a task's eyeball as one row of a list shows it.
type EyeState struct {
	On  bool
	Can bool
}

// eyeMaySQL is the "may flip it" test for a task row d, the person $3 and the super flag $4; MayEyeball asks the same of one task.
const eyeMaySQL = `($4::boolean OR
		       EXISTS (SELECT 1 FROM principal_departments pd JOIN spaces sp ON sp.id = pd.space_id
		                WHERE pd.principal_id = $3::uuid AND pd.org_id = $2 AND sp.members_only AND sp.deleted_at IS NULL)
		    OR EXISTS (SELECT 1 FROM space_managers m WHERE m.principal_id = $3::uuid AND m.space_id IN (
		              WITH RECURSIVE up AS (SELECT d.space_id AS id WHERE d.space_id IS NOT NULL
		                UNION ALL SELECT s2.parent_id FROM spaces s2 JOIN up ON s2.id = up.id WHERE s2.parent_id IS NOT NULL)
		              SELECT id FROM up)))`

// Eyeballs reads the eyeball of each task in ids, and whether the actor may flip it, in one query.
func (s *Service) Eyeballs(ctx context.Context, orgID string, actor core.Subjects, ids []string) (map[string]EyeState, error) {
	out := map[string]EyeState{}
	me := actor.Principal()
	if len(ids) == 0 || me == "" {
		return out, nil
	}
	rows, err := s.db.Query(ctx, `
		SELECT d.id::text, tf.team_visible, `+eyeMaySQL+`
		  FROM documents d JOIN task_fields tf ON tf.document_id = d.id
		 WHERE d.id = ANY($1::uuid[]) AND d.org_id = $2 AND d.kind = 'task'`, ids, orgID, me, actor.Super())
	if err != nil {
		return nil, fmt.Errorf("docs: eyeballs: %w", err)
	}
	defer rows.Close()
	for rows.Next() {
		var id string
		var st EyeState
		if err := rows.Scan(&id, &st.On, &st.Can); err != nil {
			return nil, err
		}
		out[id] = st
	}
	return out, rows.Err()
}

// ReachesSpace reports whether a department's page is one the person's wider view applies to: a department they manage or belong
// to, or one beneath either. The executive team and super admins reach every department.
func (s *Service) ReachesSpace(ctx context.Context, orgID string, subj core.Subjects, spaceID string) (bool, error) {
	level, err := s.TeamAccess(ctx, orgID, subj)
	if err != nil {
		return false, err
	}
	switch level {
	case TeamAll:
		return true, nil
	case TeamNone:
		return false, nil
	}
	var ok bool
	err = s.db.QueryRow(ctx, `
		WITH RECURSIVE up AS (SELECT $1::uuid AS id UNION ALL SELECT s.parent_id FROM spaces s JOIN up ON s.id = up.id WHERE s.parent_id IS NOT NULL)
		SELECT EXISTS (SELECT 1 FROM space_managers m WHERE m.principal_id = $2::uuid AND m.space_id IN (SELECT id FROM up))
		    OR EXISTS (SELECT 1 FROM principal_departments pd WHERE pd.principal_id = $2::uuid AND pd.space_id IN (SELECT id FROM up))`,
		spaceID, subj.Principal()).Scan(&ok)
	if err != nil {
		return false, fmt.Errorf("docs: reaches space: %w", err)
	}
	return ok, nil
}
