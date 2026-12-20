package api

// Device tokens: the credential the native phone app keeps. The app signs in through the browser (the same Vord sign-in as the web
// app), the browser hands it a one-time code, and the code plus the app's PKCE verifier become a device token. The token is an
// api_tokens row of kind 'device', so it is revoked the same way, belongs to one person, and stops when that person is suspended.

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
)

const (
	appCodeTTL = 2 * time.Minute

	deviceKind = "device"
)

// Device is one signed-in phone, as Settings lists it.
type Device struct {
	ID         string
	Name       string
	CreatedAt  time.Time
	LastUsedAt *time.Time
}

// IssueAppCode makes the one-time code the browser returns to the app. The challenge is the app's PKCE S256 challenge.
func (s *Service) IssueAppCode(ctx context.Context, orgID, principalID, challenge string) (string, error) {
	if len(challenge) < 43 || len(challenge) > 128 {
		return "", fmt.Errorf("%w: the sign-in challenge is not valid", ErrInvalid)
	}
	raw := make([]byte, 24)
	if _, err := rand.Read(raw); err != nil {
		return "", fmt.Errorf("api: app code: %w", err)
	}
	code := base64.RawURLEncoding.EncodeToString(raw)
	sum := sha256.Sum256([]byte(code))
	// Old codes go with every new one, so the table never grows past a few minutes of sign-ins.
	_, _ = s.db.Exec(ctx, `DELETE FROM app_sign_in_codes WHERE expires_at < now() - interval '1 hour'`)
	if _, err := s.db.Exec(ctx, `
		INSERT INTO app_sign_in_codes (code_hash, org_id, principal_id, challenge, expires_at)
		VALUES ($1,$2,$3,$4,$5)`, sum[:], orgID, principalID, challenge, time.Now().Add(appCodeTTL)); err != nil {
		return "", fmt.Errorf("api: app code: %w", err)
	}
	return code, nil
}

// ExchangeAppCode trades a code and the PKCE verifier for a device token. A code works once.
func (s *Service) ExchangeAppCode(ctx context.Context, code, verifier, device string) (*Token, error) {
	if code == "" || len(verifier) < 43 || len(verifier) > 128 {
		return nil, ErrNoToken
	}
	sum := sha256.Sum256([]byte(code))
	var orgID, principalID, challenge string
	err := s.db.QueryRow(ctx, `
		UPDATE app_sign_in_codes SET used_at = now()
		WHERE code_hash = $1 AND used_at IS NULL AND expires_at > now()
		RETURNING org_id::text, principal_id::text, challenge`, sum[:]).Scan(&orgID, &principalID, &challenge)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, ErrNoToken
	}
	if err != nil {
		return nil, fmt.Errorf("api: exchange: %w", err)
	}
	v := sha256.Sum256([]byte(verifier))
	if base64.RawURLEncoding.EncodeToString(v[:]) != challenge {
		return nil, ErrNoToken
	}
	device = strings.TrimSpace(device)
	if device == "" {
		device = "Phone"
	}
	if len(device) > 60 {
		device = device[:60]
	}
	return s.mint(ctx, orgID, principalID, "Phone: "+device, []string{ScopeWrite}, 0, deviceKind)
}

// Devices lists a person's signed-in phones.
func (s *Service) Devices(ctx context.Context, orgID, principalID string) ([]Device, error) {
	rows, err := s.db.Query(ctx, `
		SELECT id::text, name, created_at, last_used_at FROM api_tokens
		WHERE org_id=$1 AND principal_id=$2 AND kind='device' AND revoked_at IS NULL
		ORDER BY created_at DESC`, orgID, principalID)
	if err != nil {
		return nil, fmt.Errorf("api: devices: %w", err)
	}
	defer rows.Close()
	var out []Device
	for rows.Next() {
		var d Device
		if err := rows.Scan(&d.ID, &d.Name, &d.CreatedAt, &d.LastUsedAt); err != nil {
			return nil, fmt.Errorf("api: devices: %w", err)
		}
		out = append(out, d)
	}
	return out, rows.Err()
}

// RevokeDevice signs one of a person's phones out. A person can only revoke their own.
func (s *Service) RevokeDevice(ctx context.Context, orgID, principalID, id string) error {
	ct, err := s.db.Exec(ctx, `
		UPDATE api_tokens SET revoked_at = now()
		WHERE id=$1 AND org_id=$2 AND principal_id=$3 AND kind='device' AND revoked_at IS NULL`, id, orgID, principalID)
	if err != nil {
		return fmt.Errorf("api: revoke device: %w", err)
	}
	if ct.RowsAffected() == 0 {
		return ErrNotFound
	}
	return nil
}

// RevokeSelf signs out the phone whose token this is.
func (s *Service) RevokeSelf(ctx context.Context, tokenID string) error {
	_, err := s.db.Exec(ctx, `UPDATE api_tokens SET revoked_at = now() WHERE id=$1 AND kind='device' AND revoked_at IS NULL`, tokenID)
	return err
}
