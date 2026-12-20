package auth

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/jackc/pgx/v5"

	"github.com/Embernet-ai/hearth/internal/audit"
)

// AvatarFileBySubject is the picture of the person a Vord subject names, for the public picture address. found is false for a subject nobody
// holds and for a person who is not active, and the caller must answer both exactly as it answers a person with no picture: that address has
// no sign-in, so it must not tell a stranger which subjects are real.
func (s *Service) AvatarFileBySubject(ctx context.Context, subject string) (orgID, fileID string, found bool, err error) {
	err = s.db.QueryRow(ctx, `
		SELECT p.org_id::text, coalesce(p.avatar_key, '')
		FROM user_identities ui JOIN principals p ON p.id = ui.principal_id
		WHERE ui.subject = $1 AND p.status = 'active' AND p.kind = 'user'
		ORDER BY ui.updated_at DESC LIMIT 1`, subject).Scan(&orgID, &fileID)
	if errors.Is(err, pgx.ErrNoRows) {
		return "", "", false, nil
	}
	if err != nil {
		return "", "", false, fmt.Errorf("auth: avatar by subject: %w", err)
	}
	return orgID, fileID, true, nil
}

// VordIdentity is the Vord subject and sign-in email of a person, for writing their picture address to Vord. ok is false for a person with
// no Vord identity (a local password account), whose picture stays in Hearth only.
func (s *Service) VordIdentity(ctx context.Context, issuer, orgID, principalID string) (subject, email string, ok bool, err error) {
	err = s.db.QueryRow(ctx, `
		SELECT ui.subject, coalesce(ui.email::text, '')
		FROM user_identities ui JOIN principals p ON p.id = ui.principal_id
		WHERE ui.issuer = $1 AND p.id = $2 AND p.org_id = $3`, strings.TrimSuffix(issuer, "/"), principalID, orgID).Scan(&subject, &email)
	if errors.Is(err, pgx.ErrNoRows) {
		return "", "", false, nil
	}
	if err != nil {
		return "", "", false, fmt.Errorf("auth: vord identity: %w", err)
	}
	return subject, email, email != "", nil
}

// VordPerson is one signed-in person for the pass that keeps Vord's picture address right.
type VordPerson struct {
	OrgID, PrincipalID, Subject, Email string
	// HasPicture is whether they have put one on their profile; only those carry the picture attribute in Vord, so an app shows its own
	// initials for everybody else.
	HasPicture bool
}

// VordPeople lists every active person who has a Vord identity with an email.
func (s *Service) VordPeople(ctx context.Context, issuer string) ([]VordPerson, error) {
	rows, err := s.db.Query(ctx, `
		SELECT p.org_id::text, p.id::text, ui.subject, ui.email::text, p.avatar_key IS NOT NULL
		FROM user_identities ui JOIN principals p ON p.id = ui.principal_id
		JOIN orgs o ON o.id = p.org_id AND o.playground_of IS NULL
		WHERE ui.issuer = $1 AND ui.email IS NOT NULL AND p.status = 'active' AND p.kind = 'user' AND NOT p.guest
		ORDER BY ui.email`, strings.TrimSuffix(issuer, "/"))
	if err != nil {
		return nil, fmt.Errorf("auth: vord people: %w", err)
	}
	defer rows.Close()
	var out []VordPerson
	for rows.Next() {
		var v VordPerson
		if err := rows.Scan(&v.OrgID, &v.PrincipalID, &v.Subject, &v.Email, &v.HasPicture); err != nil {
			return nil, err
		}
		out = append(out, v)
	}
	return out, rows.Err()
}

// SetAvatarBy is SetAvatar with the record of it: one audit row saying who changed whose picture, written in the same transaction as the
// change. actorID is the person who did it, which is principalID for somebody changing their own.
func (s *Service) SetAvatarBy(ctx context.Context, orgID, actorID, principalID, fileID string) error {
	tx, err := s.db.Begin(ctx)
	if err != nil {
		return fmt.Errorf("auth: set avatar: %w", err)
	}
	defer tx.Rollback(ctx) //nolint:errcheck
	var before string
	err = tx.QueryRow(ctx, `SELECT coalesce(avatar_key, '') FROM principals WHERE id = $1 AND org_id = $2 FOR UPDATE`, principalID, orgID).Scan(&before)
	if errors.Is(err, pgx.ErrNoRows) {
		return ErrNoPerson
	}
	if err != nil {
		return fmt.Errorf("auth: set avatar: %w", err)
	}
	if _, err := tx.Exec(ctx, `UPDATE principals SET avatar_key = NULLIF($3, ''), updated_at = now() WHERE id = $1 AND org_id = $2`,
		principalID, orgID, fileID); err != nil {
		return fmt.Errorf("auth: set avatar: %w", err)
	}
	if err := audit.Record(ctx, tx, audit.Entry{
		OrgID: orgID, ActorID: actorID, Action: audit.ActionPersonAvatar, EntityType: "principal", EntityID: principalID,
		Before: map[string]any{"picture": before != ""}, After: map[string]any{"picture": fileID != ""},
	}); err != nil {
		return err
	}
	return tx.Commit(ctx)
}

// PrincipalByEmail finds the active person in any org whose sign-in email this is, for the signed message from EmberOps.
func (s *Service) PrincipalByEmail(ctx context.Context, email string) (orgID, principalID string, err error) {
	err = s.db.QueryRow(ctx, `
		SELECT p.org_id::text, p.id::text FROM principals p
		JOIN orgs o ON o.id = p.org_id AND o.playground_of IS NULL
		WHERE p.status = 'active' AND p.kind = 'user' AND NOT p.guest AND (
		  EXISTS (SELECT 1 FROM user_identities i WHERE i.principal_id = p.id AND lower(i.email::text) = lower($1))
		  OR EXISTS (SELECT 1 FROM local_credentials c WHERE c.principal_id = p.id AND lower(c.email::text) = lower($1)))
		LIMIT 1`, strings.TrimSpace(email)).Scan(&orgID, &principalID)
	if errors.Is(err, pgx.ErrNoRows) {
		return "", "", ErrNoPerson
	}
	if err != nil {
		return "", "", fmt.Errorf("auth: person by email: %w", err)
	}
	return orgID, principalID, nil
}
