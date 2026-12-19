// Package dav serves a person's calendar over CalDAV and their contacts over CardDAV, so a phone or a desktop calendar app can read
// and change them without going through the browser.
//
// A calendar app cannot do a Vord sign-in, so it signs in with an app password: a user name and a long random secret that a person
// makes for each device on their calendar page. Only a hash of the secret is kept. The app sees exactly what its owner sees, because
// every call runs as that person through the same calendar and CRM services the pages use.
package dav

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base32"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

// ErrBadLogin is a user name and secret that match no app password.
var ErrBadLogin = errors.New("dav: that app password does not exist")

// Passwords are the app passwords people make for their devices.
type Passwords struct{ db *pgxpool.Pool }

func NewPasswords(db *pgxpool.Pool) *Passwords { return &Passwords{db: db} }

// Password is one device's login, as shown on the page. The secret is never part of it.
type Password struct {
	ID       string
	Label    string
	Username string
	Created  time.Time
	LastUsed *time.Time
}

var b32 = base32.StdEncoding.WithPadding(base32.NoPadding)

func hash(secret string) []byte {
	sum := sha256.Sum256([]byte(secret))
	return sum[:]
}

// Issue makes an app password for a device and returns its user name and secret. The secret exists in the clear only in this return.
func (p *Passwords) Issue(ctx context.Context, orgID, principalID, label string) (username, secret string, err error) {
	label = strings.TrimSpace(label)
	if label == "" {
		label = "My phone"
	}
	if len(label) > 80 {
		label = label[:80]
	}
	raw := make([]byte, 20)
	if _, err = rand.Read(raw); err != nil {
		return "", "", fmt.Errorf("dav: random: %w", err)
	}
	secret = strings.ToLower(b32.EncodeToString(raw))
	idRaw := make([]byte, 5)
	if _, err = rand.Read(idRaw); err != nil {
		return "", "", fmt.Errorf("dav: random: %w", err)
	}
	username = "hearth-" + strings.ToLower(b32.EncodeToString(idRaw))
	_, err = p.db.Exec(ctx, `INSERT INTO dav_passwords (id, org_id, principal_id, username, label, secret_hash)
		VALUES ($1,$2,$3,$4,$5,$6)`, uuid.NewString(), orgID, principalID, username, label, hash(secret))
	if err != nil {
		return "", "", fmt.Errorf("dav: issue: %w", err)
	}
	return username, secret, nil
}

// List is a person's app passwords, newest first.
func (p *Passwords) List(ctx context.Context, principalID string) ([]Password, error) {
	rows, err := p.db.Query(ctx, `SELECT id::text, label, username, created_at, last_used_at FROM dav_passwords
		WHERE principal_id = $1 ORDER BY created_at DESC`, principalID)
	if err != nil {
		return nil, fmt.Errorf("dav: list: %w", err)
	}
	defer rows.Close()
	var out []Password
	for rows.Next() {
		var x Password
		if err := rows.Scan(&x.ID, &x.Label, &x.Username, &x.Created, &x.LastUsed); err != nil {
			return nil, err
		}
		out = append(out, x)
	}
	return out, rows.Err()
}

// Revoke ends one device's login at once. Another person's id removes nothing.
func (p *Passwords) Revoke(ctx context.Context, principalID, id string) error {
	if _, err := uuid.Parse(id); err != nil {
		return nil
	}
	_, err := p.db.Exec(ctx, `DELETE FROM dav_passwords WHERE id = $1 AND principal_id = $2`, id, principalID)
	return err
}

// Authenticate finds whose app password this is, for an active person only.
func (p *Passwords) Authenticate(ctx context.Context, username, secret string) (orgID, principalID string, err error) {
	err = p.db.QueryRow(ctx, `UPDATE dav_passwords d SET last_used_at = now()
		FROM principals pr
		WHERE d.username = $1 AND d.secret_hash = $2 AND pr.id = d.principal_id AND pr.status = 'active'
		RETURNING d.org_id::text, d.principal_id::text`, username, hash(secret)).Scan(&orgID, &principalID)
	if errors.Is(err, pgx.ErrNoRows) {
		return "", "", ErrBadLogin
	}
	if err != nil {
		return "", "", fmt.Errorf("dav: authenticate: %w", err)
	}
	return orgID, principalID, nil
}
