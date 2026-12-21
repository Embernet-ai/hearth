package calendar

import (
	"context"
	"errors"
	"fmt"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

// The Executive Calendar and the company view.
//
// Super admins only (Patrick 2026-12-20). Being in the Executive area, or holding a grant on it, opens nothing here: the Executive Calendar,
// the company view and the employee picker are for a super admin, and the server answers 403 to everybody else. Making or removing a super
// admin changes what a person sees on the next page load; there is no share to make by hand and none that can be taken back by accident.
//
// What that opens:
//   - the Executive Calendar, which is the Executive area's own calendar: its events are read and written by everybody who counts;
//   - every employee's calendar, one at a time or all together, as a calendar shared with them that cannot be unshared (SharedWithMe).

// Person is somebody whose calendar can be opened.
type Person struct{ ID, Name string }

// Access is what a person may do with the Executive side of the calendar.
type Access struct {
	// All: they may open the company view and any employee's calendar, and use the Executive Calendar.
	All bool
	// Super: they are a super admin, who also sees private events in full.
	Super bool
	// SpaceID and SpaceName are the Executive area, set when All is true and the area exists.
	SpaceID, SpaceName string
}

// Executive is what the calendar page asks to draw the Executive Calendar, the company view and the employee picker.
type Executive interface {
	ExecutiveAccess(ctx context.Context, orgID, principalID string) (Access, error)
	// Employees are the active people in the organisation, for the picker.
	Employees(ctx context.Context, orgID string) ([]Person, error)
	// ExecutiveSpace is the Executive area's id, or "" when the organisation has none.
	ExecutiveSpace(ctx context.Context, orgID string) (string, error)
	// PrivateEvents says whether this store keeps the private flag on events. The Postgres store does.
	PrivateEvents() bool
}

// ErrForbidden is returned when somebody asks for what only Executive may see.
var ErrForbidden = errors.New("calendar: that is for super admins")

// execAccess reads the Access for one person.
func execAccess(ctx context.Context, db *pgxpool.Pool, orgID, principalID string) (Access, error) {
	var a Access
	var space, name *string
	err := db.QueryRow(ctx, `
		SELECT COALESCE(sup.is_super, false) AS super, ex.id::text, ex.name
		  FROM principals me
		  LEFT JOIN LATERAL (SELECT true AS is_super FROM capability_grants c WHERE c.org_id = me.org_id AND c.principal_id = me.id AND c.capability = 'super_admin' LIMIT 1) sup ON true
		  LEFT JOIN spaces ex ON ex.org_id = me.org_id AND lower(ex.name) = 'executive' AND ex.parent_id IS NULL AND ex.deleted_at IS NULL
		 WHERE me.id = $2::uuid AND me.org_id = $1::uuid AND me.status = 'active' AND me.kind = 'user'
		   AND sup.is_super`,
		orgID, principalID).Scan(&a.Super, &space, &name)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return Access{}, nil
		}
		return Access{}, fmt.Errorf("calendar: executive access: %w", err)
	}
	a.All = true
	if space != nil {
		a.SpaceID = *space
	}
	if name != nil {
		a.SpaceName = *name
	}
	return a, nil
}

// ExecutiveAccess says what the person may do with the Executive Calendar and the company view.
func (s *Service) ExecutiveAccess(ctx context.Context, orgID, principalID string) (Access, error) {
	return execAccess(ctx, s.db, orgID, principalID)
}

// ExecutiveSpace is the Executive area: the top-level area named Executive.
func (s *Service) ExecutiveSpace(ctx context.Context, orgID string) (string, error) {
	var id string
	err := s.db.QueryRow(ctx, `SELECT id::text FROM spaces WHERE org_id = $1 AND lower(name) = 'executive' AND parent_id IS NULL AND deleted_at IS NULL LIMIT 1`, orgID).Scan(&id)
	if errors.Is(err, pgx.ErrNoRows) {
		return "", nil
	}
	return id, err
}

// PrivateEvents is true: the Postgres store keeps the flag.
func (s *Service) PrivateEvents() bool { return true }

// Employees are the active people, by name.
func (s *Service) Employees(ctx context.Context, orgID string) ([]Person, error) {
	rows, err := s.db.Query(ctx, `SELECT id::text, COALESCE(NULLIF(display_name,''), 'Unnamed') FROM principals
		WHERE org_id = $1 AND kind = 'user' AND status = 'active' AND NOT automation ORDER BY 2`, orgID)
	if err != nil {
		return nil, fmt.Errorf("calendar: employees: %w", err)
	}
	defer rows.Close()
	var out []Person
	for rows.Next() {
		var p Person
		if err := rows.Scan(&p.ID, &p.Name); err != nil {
			return nil, err
		}
		out = append(out, p)
	}
	return out, rows.Err()
}

// execSpace is the Executive area the person may use, or "" when they may not.
func (s *Service) execSpace(ctx context.Context, orgID, principalID string) string {
	a, err := s.ExecutiveAccess(ctx, orgID, principalID)
	if err != nil {
		return ""
	}
	return a.SpaceID
}

// Mask turns an event the viewer may not read into a busy block. The owner and a super admin read it in full.
func Mask(e Entry, viewerID string, super bool) Entry {
	if !e.Private || super || (e.OwnerID != "" && e.OwnerID == viewerID) {
		return e
	}
	e.Title, e.Notes, e.Place, e.Link, e.DocumentID, e.Repeats, e.Masked = "Busy", "", "", "", "", "", true
	return e
}

// ExecutiveTeam is who the Executive Calendar gathers: the people in the Executive area (Patrick, Eric and Yessid), not every super
// admin. Their own events show on it beside the ones filed to the area, so the calendar the three of them share is never empty while
// any of them has a day planned.
type ExecutiveTeam interface {
	ExecutiveTeam(ctx context.Context, orgID string) ([]Person, error)
}

// ExecutiveTeam are the active people in the Executive area, by name.
func (s *Service) ExecutiveTeam(ctx context.Context, orgID string) ([]Person, error) {
	rows, err := s.db.Query(ctx, `SELECT p.id::text, COALESCE(NULLIF(p.display_name,''), 'Unnamed') FROM principals p
		JOIN principal_departments d ON d.principal_id = p.id AND d.org_id = p.org_id
		JOIN spaces ex ON ex.id = d.space_id AND ex.org_id = p.org_id AND lower(ex.name) = 'executive' AND ex.parent_id IS NULL AND ex.deleted_at IS NULL
		WHERE p.org_id = $1 AND p.kind = 'user' AND p.status = 'active' AND NOT p.automation
		ORDER BY 2`, orgID)
	if err != nil {
		return nil, fmt.Errorf("calendar: executive team: %w", err)
	}
	defer rows.Close()
	var out []Person
	for rows.Next() {
		var p Person
		if err := rows.Scan(&p.ID, &p.Name); err != nil {
			return nil, err
		}
		out = append(out, p)
	}
	return out, rows.Err()
}
