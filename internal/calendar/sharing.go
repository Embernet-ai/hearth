package calendar

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/Embernet-ai/hearth/internal/audit"
)

// ErrShare is a share that cannot be made: the person is the owner, is not here, or already has one.
var ErrShare = errors.New("calendar: that share cannot be made")

// Share is one grant on a person's own calendar, to a colleague or to a team.
type Share struct {
	ID          string
	Kind        string // person or team
	GranteeID   string
	GranteeName string
	CanEdit     bool
}

// Shared is a calendar somebody has shared with the viewer.
type Shared struct {
	OwnerID   string
	OwnerName string
	CanEdit   bool
	// Implicit is a calendar the viewer reads because they are Executive (or a super admin), not because its owner shared it.
	// It cannot be unshared, and the page keeps it out of the list of calendars people choose to share.
	Implicit bool
	// Mate says the owner is on a team or in a department with the viewer, who may read their calendar for that reason alone. Group names
	// the teams and departments they have in common. A teammate's private events show as Busy (Mask), and the viewer cannot edit it.
	Mate  bool
	Group string
}

// Share gives a colleague or a team a view of the owner's own calendar, and optionally the right to add and remove events on it.
// Sharing again with the same person or team changes the right.
func (s *Service) Share(ctx context.Context, orgID, ownerID, kind, granteeID string, canEdit bool) error {
	col := "person_id"
	switch kind {
	case "person":
		if granteeID == ownerID {
			return ErrShare
		}
		var n int
		if err := s.db.QueryRow(ctx, `SELECT count(*) FROM principals WHERE id=$1 AND org_id=$2 AND kind='user' AND status='active' AND NOT automation`, granteeID, orgID).Scan(&n); err != nil || n == 0 {
			return ErrShare
		}
	case "team":
		col = "team_id"
		var n int
		if err := s.db.QueryRow(ctx, `SELECT count(*) FROM teams WHERE id=$1 AND org_id=$2 AND deleted_at IS NULL`, granteeID, orgID).Scan(&n); err != nil || n == 0 {
			return ErrShare
		}
	default:
		return ErrShare
	}
	tx, err := s.db.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx) //nolint:errcheck
	id := uuid.NewString()
	if _, err := tx.Exec(ctx, `INSERT INTO calendar_shares (id, org_id, owner_id, `+col+`, can_edit) VALUES ($1,$2,$3,$4,$5)
		ON CONFLICT (owner_id, `+col+`) WHERE `+col+` IS NOT NULL DO UPDATE SET can_edit = EXCLUDED.can_edit`, id, orgID, ownerID, granteeID, canEdit); err != nil {
		return fmt.Errorf("calendar: share: %w", err)
	}
	if err := audit.Record(ctx, tx, audit.Entry{OrgID: orgID, ActorID: ownerID, Action: "calendar.share", EntityType: "calendar_share", EntityID: id,
		After: map[string]any{"kind": kind, "grantee": granteeID, "edit": canEdit}}); err != nil {
		return err
	}
	return tx.Commit(ctx)
}

// Unshare takes a share back. Only the owner's own shares are theirs to remove.
func (s *Service) Unshare(ctx context.Context, orgID, ownerID, shareID string) error {
	if _, err := uuid.Parse(shareID); err != nil {
		return ErrNotFound
	}
	tag, err := s.db.Exec(ctx, `DELETE FROM calendar_shares WHERE id=$1 AND org_id=$2 AND owner_id=$3`, shareID, orgID, ownerID)
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		return ErrNotFound
	}
	return audit.Record(ctx, s.db, audit.Entry{OrgID: orgID, ActorID: ownerID, Action: "calendar.unshare", EntityType: "calendar_share", EntityID: shareID})
}

// MyShares are the grants the owner has made.
func (s *Service) MyShares(ctx context.Context, orgID, ownerID string) ([]Share, error) {
	rows, err := s.db.Query(ctx, `SELECT c.id, CASE WHEN c.team_id IS NULL THEN 'person' ELSE 'team' END, COALESCE(c.person_id, c.team_id)::text,
		COALESCE(p.display_name, t.name, ''), c.can_edit
		FROM calendar_shares c LEFT JOIN principals p ON p.id = c.person_id LEFT JOIN teams t ON t.id = c.team_id
		WHERE c.org_id=$1 AND c.owner_id=$2 ORDER BY 4`, orgID, ownerID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Share
	for rows.Next() {
		var sh Share
		if err := rows.Scan(&sh.ID, &sh.Kind, &sh.GranteeID, &sh.GranteeName, &sh.CanEdit); err != nil {
			return nil, err
		}
		out = append(out, sh)
	}
	return out, rows.Err()
}

// SharedWithMe are the calendars colleagues have shared with the viewer, directly or through a team they are on. Where both a
// person grant and a team grant reach, the one that lets them edit wins.
func (s *Service) SharedWithMe(ctx context.Context, orgID, viewerID string) ([]Shared, error) {
	// Super admins read every employee's calendar without anybody sharing it (exec.go). The union adds them
	// as people who may look and not edit; where somebody did share with edit rights, that wins.
	acc, err := s.ExecutiveAccess(ctx, orgID, viewerID)
	if err != nil {
		return nil, err
	}
	// People on the same team (teams, team_members: migrations/00022_governance.sql) or in the same department (principal_departments, a
	// membership of a space: migrations/00040_department_requests.sql) read each other's calendars, so Red Team sees Red Team.
	rows, err := s.db.Query(ctx, `SELECT owner_id, name, bool_or(can_edit), bool_and(implicit), bool_or(mate),
			COALESCE(string_agg(DISTINCT grp, ', ') FILTER (WHERE grp <> ''), '') FROM (
			SELECT c.owner_id::text AS owner_id, p.display_name AS name, c.can_edit AS can_edit, false AS implicit, false AS mate, '' AS grp
			  FROM calendar_shares c JOIN principals p ON p.id = c.owner_id AND p.status='active' AND NOT p.automation
			 WHERE c.org_id=$1 AND c.owner_id <> $2 AND (
				c.person_id = $2
				OR c.team_id IN (SELECT m.team_id FROM team_members m JOIN teams t ON t.id = m.team_id AND t.deleted_at IS NULL WHERE m.principal_id = $2))
			UNION ALL
			SELECT p.id::text, p.display_name, false, true, false, '' FROM principals p
			 WHERE $3::boolean AND p.org_id = $1 AND p.kind = 'user' AND p.status = 'active' AND NOT p.automation AND p.id <> $2
			UNION ALL
			SELECT p.id::text, p.display_name, false, true, true, t.name
			  FROM team_members mine
			  JOIN teams t ON t.id = mine.team_id AND t.deleted_at IS NULL AND t.org_id = $1
			  JOIN team_members m ON m.team_id = mine.team_id AND m.principal_id <> $2
			  JOIN principals p ON p.id = m.principal_id AND p.org_id = $1 AND p.kind = 'user' AND p.status = 'active' AND NOT p.automation
			 WHERE mine.principal_id = $2
			UNION ALL
			SELECT p.id::text, p.display_name, false, true, true, sp.name
			  FROM principal_departments mine
			  JOIN spaces sp ON sp.id = mine.space_id AND sp.deleted_at IS NULL AND sp.org_id = $1
			  JOIN principal_departments pd ON pd.space_id = mine.space_id AND pd.principal_id <> $2
			  JOIN principals p ON p.id = pd.principal_id AND p.org_id = $1 AND p.kind = 'user' AND p.status = 'active' AND NOT p.automation
			 WHERE mine.principal_id = $2
		) x GROUP BY owner_id, name ORDER BY name`, orgID, viewerID, acc.All)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Shared
	for rows.Next() {
		var sh Shared
		if err := rows.Scan(&sh.OwnerID, &sh.OwnerName, &sh.CanEdit, &sh.Implicit, &sh.Mate, &sh.Group); err != nil {
			return nil, err
		}
		out = append(out, sh)
	}
	return out, rows.Err()
}

func (s *Service) canSee(ctx context.Context, orgID, viewerID, ownerID string) (seen, edit bool, err error) {
	all, err := s.SharedWithMe(ctx, orgID, viewerID)
	if err != nil {
		return false, false, err
	}
	for _, sh := range all {
		if sh.OwnerID == ownerID {
			return true, sh.CanEdit, nil
		}
	}
	return false, false, nil
}

// SharedBetween is the events on the calendars of the owners named, for the ones shared with the viewer; an owner who has not shared
// with them is skipped, not an error. Each entry carries whose it is and whether the viewer may change it.
func (s *Service) SharedBetween(ctx context.Context, orgID, viewerID string, owners []string, from, to time.Time) ([]Entry, error) {
	if to.Before(from) {
		from, to = to, from
	}
	acc, err := s.ExecutiveAccess(ctx, orgID, viewerID)
	if err != nil {
		return nil, err
	}
	super := acc.Super
	var out []Entry
	for _, owner := range owners {
		seen, edit, err := s.canSee(ctx, orgID, viewerID, owner)
		if err != nil {
			return nil, err
		}
		if !seen {
			continue
		}
		rows, err := s.db.Query(ctx, `SELECT e.id::text, e.title, e.notes, e.location, e.starts_at, e.ends_at, e.all_day, p.display_name, e.private
			FROM calendar_events e JOIN principals p ON p.id = e.principal_id
			WHERE e.org_id=$1 AND e.principal_id=$2 AND e.deleted_at IS NULL AND e.starts_at < $4 AND e.ends_at >= $3 ORDER BY e.starts_at`, orgID, owner, from, to)
		if err != nil {
			return nil, err
		}
		for rows.Next() {
			e := Entry{Kind: KindEvent, Editable: edit}
			if err := rows.Scan(&e.ID, &e.Title, &e.Notes, &e.Place, &e.StartsAt, &e.EndsAt, &e.AllDay, &e.OwnerName, &e.Private); err != nil {
				rows.Close()
				return nil, err
			}
			e.Shared, e.OwnerID = true, owner
			out = append(out, Mask(e, viewerID, super))
		}
		rows.Close()
		if err := rows.Err(); err != nil {
			return nil, err
		}
	}
	return out, nil
}

// CreateOn adds an event to somebody else's calendar, for a person they have given edit rights.
func (s *Service) CreateOn(ctx context.Context, orgID, actorID, ownerID string, p Params) (*Entry, error) {
	_, edit, err := s.canSee(ctx, orgID, actorID, ownerID)
	if err != nil {
		return nil, err
	}
	if !edit {
		return nil, ErrNotFound
	}
	p.SpaceID = ""
	e, err := s.Create(ctx, orgID, ownerID, p)
	if err != nil {
		return nil, err
	}
	_ = audit.Record(ctx, s.db, audit.Entry{OrgID: orgID, ActorID: actorID, Action: "calendar.event.create_shared", EntityType: "calendar_event", EntityID: e.ID})
	return e, nil
}

// DeleteShared archives an event on a calendar whose owner gave the actor edit rights.
func (s *Service) DeleteShared(ctx context.Context, orgID, actorID, id string) error {
	var owner string
	err := s.db.QueryRow(ctx, `SELECT principal_id::text FROM calendar_events WHERE id=$1 AND org_id=$2 AND deleted_at IS NULL AND principal_id IS NOT NULL`, id, orgID).Scan(&owner)
	if errors.Is(err, pgx.ErrNoRows) {
		return ErrNotFound
	}
	if err != nil {
		return err
	}
	_, edit, err := s.canSee(ctx, orgID, actorID, owner)
	if err != nil {
		return err
	}
	if !edit {
		return ErrNotFound
	}
	if _, err := s.db.Exec(ctx, `UPDATE calendar_events SET deleted_at=now(), updated_at=now() WHERE id=$1 AND org_id=$2`, id, orgID); err != nil {
		return err
	}
	return s.RecordArchive(ctx, orgID, actorID, id, true)
}
