package university

// Who sees what on the University screen, and whom each person may assign.
//
//   - A person sees their own training.
//   - A manager (somebody who runs a department) also sees the people of that department and its sub-departments.
//   - Executive leadership, the people who may always assign (scope "all") and the keep list see everybody and may assign anybody.
//   - Somebody named to assign for their own department (scope "department") assigns the people of the departments they run and of their own.
//
// This is Hearth's own view of its people. It adds no permission to the learning platform, which still decides what each person may do there
// from their Vord sign-in.

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/jackc/pgx/v5"
)

// ErrOutOfScope is an assigner reaching past the people they may assign.
var ErrOutOfScope = errors.New("university: that person is outside the people you may assign")

// Assigner scopes.
const (
	ScopeAll        = "all"
	ScopeDepartment = "department"
)

// Access is what one person may see and do on the University screen.
type Access struct {
	// Global sees and may assign everybody: Executive leadership, an assigner whose scope is all, or somebody on the keep list.
	Global bool
	// Assign is true when they may assign at all (Global, or named an assigner).
	Assign bool
	// Team is the people they see besides themselves when they are not Global: the departments they run, and their own when they assign for it.
	Team map[string]bool
	// Manager is true when they run a department.
	Manager bool
}

// Level names the screen they get: "person", "manager" or "executive".
func (a Access) Level() string {
	switch {
	case a.Global:
		return "executive"
	case a.Manager || a.Assign:
		return "manager"
	}
	return "person"
}

// SeesPeople is true when the screen shows anybody beyond the person.
func (a Access) SeesPeople() bool { return a.Global || len(a.Team) > 0 || a.Assign }

// Covers reports whether this person may see and assign the other one.
func (a Access) Covers(self, other string) bool {
	return a.Global || other == self || a.Team[other]
}

// AccessOf works out what a person may do. It reads Hearth's own tables only.
func (s *Service) AccessOf(ctx context.Context, orgID, principalID string) (Access, error) {
	a := Access{Team: map[string]bool{}}
	var scope *string
	err := s.db.QueryRow(ctx, `SELECT scope FROM university_assigners WHERE org_id = $1 AND principal_id = $2`, orgID, principalID).Scan(&scope)
	if err != nil && !isNoRows(err) {
		return a, err
	}
	if scope != nil {
		a.Assign = true
		if *scope == ScopeAll {
			a.Global = true
		}
	}
	var exec bool
	if err := s.db.QueryRow(ctx, `
		SELECT EXISTS (
		  SELECT 1 FROM spaces ex
		  JOIN spaces area ON (area.id = ex.id OR area.parent_id = ex.id) AND area.deleted_at IS NULL
		  JOIN grants g ON g.entity_type = 'space' AND g.entity_id = area.id AND g.subject_key = 'principal:' || $2::text
		 WHERE ex.org_id = $1 AND lower(ex.name) = 'executive' AND ex.parent_id IS NULL AND ex.deleted_at IS NULL
		   AND (g.expires_at IS NULL OR g.expires_at > now()))`, orgID, principalID).Scan(&exec); err != nil {
		return a, fmt.Errorf("university: executive: %w", err)
	}
	if exec {
		a.Global, a.Assign = true, true
	}
	if !a.Global && len(s.keep) > 0 {
		var email string
		if err := s.db.QueryRow(ctx, `SELECT COALESCE(string_agg(email, ','), '') FROM `+signins+` x WHERE principal_id = $1`, principalID).Scan(&email); err != nil {
			return a, err
		}
		for _, e := range strings.Split(email, ",") {
			if s.keep[e] {
				a.Global, a.Assign = true, true
			}
		}
	}
	if a.Global {
		return a, nil
	}

	// The departments they run, and (when they assign for a department) the one they sit in, each with everything under it.
	rows, err := s.db.Query(ctx, `
		WITH RECURSIVE roots AS (
		    SELECT space_id AS id, true AS runs FROM space_managers WHERE org_id = $1 AND principal_id = $2
		    UNION
		    SELECT d.space_id, false FROM principal_departments d WHERE d.principal_id = $2 AND d.org_id = $1 AND $3::boolean
		), tree AS (
		    SELECT s.id, r.runs FROM roots r JOIN spaces s ON s.id = r.id AND s.deleted_at IS NULL
		    UNION
		    SELECT c.id, t.runs FROM spaces c JOIN tree t ON c.parent_id = t.id WHERE c.deleted_at IS NULL
		)
		SELECT p.id::text, bool_or(t.runs)
		  FROM tree t JOIN principal_departments d ON d.space_id = t.id
		  JOIN principals p ON p.id = d.principal_id AND p.org_id = $1 AND p.kind = 'user' AND p.status = 'active'
		 GROUP BY p.id`, orgID, principalID, a.Assign)
	if err != nil {
		return a, fmt.Errorf("university: team: %w", err)
	}
	defer rows.Close()
	for rows.Next() {
		var id string
		var runs bool
		if err := rows.Scan(&id, &runs); err != nil {
			return a, err
		}
		a.Team[id] = true
	}
	if err := rows.Err(); err != nil {
		return a, err
	}
	rows.Close()
	var runs bool
	if err := s.db.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM space_managers WHERE org_id = $1 AND principal_id = $2)`, orgID, principalID).Scan(&runs); err != nil {
		return a, err
	}
	a.Manager = runs
	delete(a.Team, principalID)
	return a, nil
}

// PeopleFor lists the people this access may be shown and may assign: everybody for Global, otherwise the team and the person themselves.
func (s *Service) PeopleFor(ctx context.Context, orgID, self string, a Access) ([]Person, error) {
	all, err := s.People(ctx, orgID)
	if err != nil || a.Global {
		return all, err
	}
	var out []Person
	for _, p := range all {
		if a.Covers(self, p.ID) {
			out = append(out, p)
		}
	}
	return out, nil
}

// ForPeople lists the assignments of these people, for a manager's view.
func (s *Service) ForPeople(ctx context.Context, orgID string, ids []string) ([]Assignment, error) {
	if len(ids) == 0 {
		return nil, nil
	}
	return s.list(ctx, `WHERE a.org_id = $1 AND a.principal_id = ANY($2::uuid[])`, orgID, ids)
}

// AddAssignerScoped names an assigner with a scope, "all" or "department". Only somebody who reaches everybody may.
func (s *Service) AddAssignerScoped(ctx context.Context, orgID, actorID, principalID, scope string) error {
	if scope != ScopeAll && scope != ScopeDepartment {
		return fmt.Errorf("%w: the scope is all or department", ErrInvalid)
	}
	acc, err := s.AccessOf(ctx, orgID, actorID)
	if err != nil {
		return err
	}
	if !acc.Assign {
		return ErrNotAssigner
	}
	if !acc.Global {
		return fmt.Errorf("%w: only somebody who assigns everyone can name an assigner", ErrNotAssigner)
	}
	_, err = s.db.Exec(ctx, `
		INSERT INTO university_assigners (org_id, principal_id, added_by, scope)
		SELECT $1, p.id, $2, $4 FROM principals p WHERE p.id = $3 AND p.org_id = $1 AND p.kind = 'user'
		ON CONFLICT (org_id, principal_id) DO UPDATE SET scope = EXCLUDED.scope`, orgID, actorID, principalID, scope)
	return err
}

func isNoRows(err error) bool { return errors.Is(err, pgx.ErrNoRows) }
