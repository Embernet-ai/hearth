// Package mcpconn keeps track of the assistants people connect to Hearth's connector: who connected which one, when it was last
// used, and the two controls an admin has over them. Every bring-your-own assistant (Claude, ChatGPT, Grok and the rest) arrives as
// a person signed in through Vord, so this is where the org says whether that door is open and where one person's connection is
// turned away. Hearth's own Assistant does not come through here: it is part of the product.
package mcpconn

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/Embernet-ai/hearth/internal/audit"
)

// ErrOff is returned when an admin has switched bring-your-own assistants off.
var ErrOff = errors.New("bring-your-own assistants are switched off for this organization")

// ErrRevoked is returned for a token an admin revoked. Signing in again makes a new one.
var ErrRevoked = errors.New("this assistant connection was revoked: connect it again")

type Service struct{ db *pgxpool.Pool }

func New(db *pgxpool.Pool) *Service { return &Service{db: db} }

// Allowed reports whether bring-your-own assistants may connect. Nothing set means yes.
func (s *Service) Allowed(ctx context.Context, orgID string) (bool, error) {
	var on bool
	err := s.db.QueryRow(ctx, `SELECT byo_allowed FROM mcp_connector_policy WHERE org_id = $1`, orgID).Scan(&on)
	if errors.Is(err, pgx.ErrNoRows) {
		return true, nil
	}
	if err != nil {
		return false, fmt.Errorf("mcpconn: policy: %w", err)
	}
	return on, nil
}

// SetAllowed turns bring-your-own assistants on or off for the org, and writes it down.
func (s *Service) SetAllowed(ctx context.Context, orgID, actorID string, on bool) error {
	if _, err := s.db.Exec(ctx, `
		INSERT INTO mcp_connector_policy (org_id, byo_allowed, updated_by, updated_at) VALUES ($1, $2, $3, now())
		ON CONFLICT (org_id) DO UPDATE SET byo_allowed = EXCLUDED.byo_allowed, updated_by = EXCLUDED.updated_by, updated_at = now()`,
		orgID, on, actorID); err != nil {
		return fmt.Errorf("mcpconn: set policy: %w", err)
	}
	return audit.Record(ctx, s.db, audit.Entry{OrgID: orgID, ActorID: actorID, Action: audit.ActionMCPPolicy,
		EntityType: "org", EntityID: orgID, After: map[string]any{"byo_allowed": on}})
}

// Admit is asked for every request from a person's own assistant. issuedAt is when the token was made (unix seconds, 0 if
// unknown). It refuses when the org turned these assistants off, and a token made before the person's connection was revoked.
func (s *Service) Admit(ctx context.Context, orgID, principalID, clientID string, issuedAt int64) error {
	on, err := s.Allowed(ctx, orgID)
	if err != nil {
		return err
	}
	if !on {
		return ErrOff
	}
	var revoked *time.Time
	err = s.db.QueryRow(ctx, `SELECT revoked_at FROM mcp_connections WHERE org_id=$1 AND principal_id=$2 AND client_id=$3`,
		orgID, principalID, clientID).Scan(&revoked)
	if errors.Is(err, pgx.ErrNoRows) || (err == nil && revoked == nil) {
		return nil
	}
	if err != nil {
		return fmt.Errorf("mcpconn: admit: %w", err)
	}
	if issuedAt == 0 || time.Unix(issuedAt, 0).Before(*revoked) {
		return ErrRevoked
	}
	return nil
}

// Touch records one use of an assistant by a person.
func (s *Service) Touch(ctx context.Context, orgID, principalID, clientID string) {
	_, _ = s.db.Exec(ctx, `
		INSERT INTO mcp_connections (org_id, principal_id, client_id, calls) VALUES ($1, $2, $3, 1)
		ON CONFLICT (org_id, principal_id, client_id) DO UPDATE SET last_used_at = now(), calls = mcp_connections.calls + 1`,
		orgID, principalID, clientID)
}

// Connection is one person's use of one assistant.
type Connection struct {
	PrincipalID string
	Person      string
	Client      string
	FirstUsed   time.Time
	LastUsed    time.Time
	Calls       int64
	Revoked     bool
}

// List is every connection in the org, last used first.
func (s *Service) List(ctx context.Context, orgID string) ([]Connection, error) {
	rows, err := s.db.Query(ctx, `
		SELECT c.principal_id::text, COALESCE(NULLIF(p.display_name, ''), c.principal_id::text), c.client_id,
		       c.first_used_at, c.last_used_at, c.calls, c.revoked_at IS NOT NULL
		  FROM mcp_connections c JOIN principals p ON p.id = c.principal_id
		 WHERE c.org_id = $1 ORDER BY c.last_used_at DESC LIMIT 500`, orgID)
	if err != nil {
		return nil, fmt.Errorf("mcpconn: list: %w", err)
	}
	defer rows.Close()
	var out []Connection
	for rows.Next() {
		var c Connection
		if err := rows.Scan(&c.PrincipalID, &c.Person, &c.Client, &c.FirstUsed, &c.LastUsed, &c.Calls, &c.Revoked); err != nil {
			return nil, err
		}
		out = append(out, c)
	}
	return out, rows.Err()
}

// Revoke turns away every token this person's assistant holds. They sign in again to use it, unless an admin has turned the
// assistants off.
func (s *Service) Revoke(ctx context.Context, orgID, actorID, principalID, clientID string) error {
	tag, err := s.db.Exec(ctx, `UPDATE mcp_connections SET revoked_at = now() WHERE org_id=$1 AND principal_id=$2 AND client_id=$3`,
		orgID, principalID, clientID)
	if err != nil {
		return fmt.Errorf("mcpconn: revoke: %w", err)
	}
	if tag.RowsAffected() == 0 {
		return errors.New("no such connection")
	}
	return audit.Record(ctx, s.db, audit.Entry{OrgID: orgID, ActorID: actorID, Action: audit.ActionMCPRevoke,
		EntityType: "principal", EntityID: principalID, After: map[string]any{"client": clientID}})
}
