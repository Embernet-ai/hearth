package auth

// The native phone app has no cookie. It carries a device token (an api_tokens row of kind 'device', made when the person signed in
// through the browser) and that token stands in for the session on every route the web app serves: the same handlers, the same
// subjects, the same permission checks. Only 'device' tokens do this; an API token made for an integration keeps to /api.

import (
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"net/http"
	"strings"

	"github.com/jackc/pgx/v5"
)

func (s *Service) resolveDevice(ctx context.Context, r *http.Request) (*Identity, error) {
	h := r.Header.Get("Authorization")
	if !strings.HasPrefix(h, "Bearer hearth_api_") {
		return nil, ErrNoSession
	}
	sum := sha256.Sum256([]byte(strings.TrimSpace(strings.TrimPrefix(h, "Bearer "))))
	var tokenID, principalID, orgID, displayName, status string
	var contractor, guest, reviewer bool
	err := s.db.QueryRow(ctx, `
		SELECT t.id::text, t.principal_id::text, t.org_id::text, COALESCE(NULLIF(p.display_name,''),''), p.status, p.contractor, p.guest, p.reviewer
		FROM api_tokens t JOIN principals p ON p.id = t.principal_id
		WHERE t.hash = $1 AND t.kind = 'device' AND t.revoked_at IS NULL AND NOT p.guest
		  AND (t.expires_at IS NULL OR t.expires_at > now())`, sum[:]).
		Scan(&tokenID, &principalID, &orgID, &displayName, &status, &contractor, &guest, &reviewer)
	switch {
	case errors.Is(err, pgx.ErrNoRows):
		return nil, ErrNoSession
	case err != nil:
		return nil, fmt.Errorf("auth: read device token: %w", err)
	}
	if status != "active" {
		return nil, ErrNoSession
	}
	subjects, err := s.subjects.SubjectsFor(ctx, orgID, principalID)
	if err != nil {
		return nil, fmt.Errorf("auth: resolve subjects: %w", err)
	}
	_, _ = s.db.Exec(ctx, `UPDATE api_tokens SET last_used_at = now() WHERE id = $1 AND (last_used_at IS NULL OR last_used_at < now() - interval '1 minute')`, tokenID)
	return &Identity{
		PrincipalID: principalID,
		OrgID:       orgID,
		DisplayName: displayName,
		Subjects:    subjects,
		Contractor:  contractor && !subjects.Super(),
		Reviewer:    reviewer && !subjects.Super(),
		DeviceToken: tokenID,
	}, nil
}
