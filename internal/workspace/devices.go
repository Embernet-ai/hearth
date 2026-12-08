package workspace

import (
	"context"
	"encoding/hex"
	"fmt"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
)

// Device is a browser or phone signed in to Hearth: a session, or a phone or browser that receives push.
type Device struct {
	// ID is "s-<hex>" for a session and "p-<uuid>" for a push device; the revoke call takes it back.
	ID           string
	Kind         string
	PrincipalID  string
	Person       string
	Label        string
	IP           string
	CreatedAt    time.Time
	LastSeen     *time.Time
	Impersonated bool
}

// Devices lists signed-in devices. An admin sees everybody's, anybody else only their own.
func (s *Service) Devices(ctx context.Context, orgID, actor string) ([]Device, error) {
	all := s.admin(ctx, orgID, actor) == nil
	rows, err := s.db.Query(ctx, `
		SELECT 's-' || encode(x.id,'hex'), 'session', x.principal_id::text, p.display_name, coalesce(x.user_agent,''), coalesce(host(x.ip),''),
		       x.created_at, x.last_seen_at, x.impersonated_by IS NOT NULL
		  FROM sessions x JOIN principals p ON p.id = x.principal_id
		 WHERE x.org_id=$1 AND x.expires_at > now() AND ($3 OR x.principal_id=$2::uuid)
		UNION ALL
		SELECT 'p-' || ps.id::text, 'push', ps.principal_id::text, p.display_name, ps.label, '', ps.created_at, ps.last_ok_at, false
		  FROM push_subscriptions ps JOIN principals p ON p.id = ps.principal_id
		 WHERE ps.org_id=$1 AND ($3 OR ps.principal_id=$2::uuid)
		ORDER BY 8 DESC NULLS LAST`, orgID, actor, all)
	if err != nil {
		return nil, fmt.Errorf("workspace: devices: %w", err)
	}
	defer rows.Close()
	var out []Device
	for rows.Next() {
		var d Device
		if err := rows.Scan(&d.ID, &d.Kind, &d.PrincipalID, &d.Person, &d.Label, &d.IP, &d.CreatedAt, &d.LastSeen, &d.Impersonated); err != nil {
			return nil, err
		}
		out = append(out, d)
	}
	return out, rows.Err()
}

// RevokeDevice signs a device out: a session is ended, a push device stops ringing. An admin may do it to anybody's, anybody else to
// their own. A signed-in session is a login, not a record, so this removes it; the audit log keeps who did it.
func (s *Service) RevokeDevice(ctx context.Context, orgID, actor, id string) error {
	all := s.admin(ctx, orgID, actor) == nil
	return s.tx(ctx, func(tx pgx.Tx) error {
		var n int64
		switch {
		case strings.HasPrefix(id, "s-"):
			raw, err := hex.DecodeString(strings.TrimPrefix(id, "s-"))
			if err != nil || len(raw) != 32 {
				return ErrNotFound
			}
			tag, err := tx.Exec(ctx, `DELETE FROM sessions WHERE id=$1 AND org_id=$2 AND ($4 OR principal_id=$3::uuid)`, raw, orgID, actor, all)
			if err != nil {
				return err
			}
			n = tag.RowsAffected()
		case strings.HasPrefix(id, "p-"):
			tag, err := tx.Exec(ctx, `DELETE FROM push_subscriptions WHERE id=$1::uuid AND org_id=$2 AND ($4 OR principal_id=$3::uuid)`, strings.TrimPrefix(id, "p-"), orgID, actor, all)
			if err != nil {
				return invalidID(err)
			}
			n = tag.RowsAffected()
		default:
			return ErrNotFound
		}
		if n == 0 {
			return ErrNotFound
		}
		return record(ctx, tx, orgID, actor, "device.revoke", "device", "", map[string]any{"device": id})
	})
}

// invalidID turns a malformed id into not found.
func invalidID(err error) error {
	if strings.Contains(err.Error(), "invalid input syntax") {
		return ErrNotFound
	}
	return err
}
