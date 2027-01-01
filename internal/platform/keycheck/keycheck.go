// Package keycheck stops Hearth from starting with an encryption key that cannot open what the installation has already sealed.
//
// HEARTH_ENCRYPTION_KEY seals third-party tokens, mailbox passwords, chat webhooks and signing keys. A lost key that is quietly replaced by a new one
// lets Hearth start and then fail one feature at a time, with nothing saying why (bead 223cb0). So the first start that has a key seals a canary beside
// the data, and every later start opens it. An installation that already held sealed data before the canary existed gets one on its first start with
// the current key only if something it already sealed opens with that key, so a healthy upgrade is never locked out and a wrong key over data is.
package keycheck

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/Embernet-ai/hearth/internal/platform/secret"
)

const (
	canaryContext = "hearth-key-canary:v1"
	canaryText    = "hearth encryption key canary"
	// perWitness is how many rows of one kind are tried: one that opens is proof enough, a few more cover a row sealed under an older key.
	perWitness = 5
)

// ErrKeyMismatch is the key that cannot open what is already sealed.
var ErrKeyMismatch = errors.New("keycheck: the encryption key cannot open what this installation has sealed")

// witness is a table whose sealed values have a context Hearth can rebuild from the row alone.
type witness struct {
	what  string
	query string // returns (id text, sealed bytea)
	ctx   func(id string) string
}

var witnesses = []witness{
	{"the push notification key", `SELECT '' , key_pem FROM push_vapid WHERE id = 1 AND sealed`, func(string) string { return "push_vapid" }},
	{"the e-signing seal keys", `SELECT org_id::text, seed FROM esign_seal_keys`, func(id string) string { return "esign-seal:" + id }},
	{"Google connections", `SELECT principal_id::text, refresh_token FROM google_connections WHERE refresh_token IS NOT NULL AND length(refresh_token) > 0`, func(id string) string { return "google:" + id }},
	{"Microsoft 365 connections", `SELECT principal_id::text, refresh_token FROM microsoft_connections WHERE refresh_token IS NOT NULL AND length(refresh_token) > 0`, func(id string) string { return "m365:" + id }},
	{"GitHub connections", `SELECT principal_id::text, token FROM github_connections WHERE token IS NOT NULL AND length(token) > 0`, func(id string) string { return "github:" + id }},
	{"chat webhooks", `SELECT principal_id::text, webhook FROM connector_chat_hooks WHERE webhook IS NOT NULL AND length(webhook) > 0`, func(id string) string { return "chat:" + id }},
	{"mailbox passwords", `SELECT org_id::text || ':' || principal_id::text, secret FROM mail_accounts WHERE secret IS NOT NULL AND length(secret) > 0`, func(id string) string { return "mail:" + id }},
}

// Check proves the key, or makes the canary the first time. A nil box (no key configured) is left alone: what depends on a key stays off, as it always has.
func Check(ctx context.Context, db *pgxpool.Pool, box *secret.Box) error {
	if box == nil {
		return nil
	}
	var sealed []byte
	var made time.Time
	err := db.QueryRow(ctx, `SELECT sealed, created_at FROM encryption_canary WHERE id = 1`).Scan(&sealed, &made)
	switch {
	case err == nil:
		if plain, oerr := box.Open(sealed, canaryContext); oerr != nil || string(plain) != canaryText {
			return fmt.Errorf("%w: the canary sealed on %s does not open with the HEARTH_ENCRYPTION_KEY this start was given. Restore the key this installation was first started with (the Secret or environment value HEARTH_ENCRYPTION_KEY, or the podman secret hearth-encryption-key) and start again; Hearth will not run, and will not seal anything new, under a different key",
				ErrKeyMismatch, made.UTC().Format("2006-01-02"))
		}
		return nil
	case !errors.Is(err, pgx.ErrNoRows):
		return fmt.Errorf("keycheck: read the canary: %w", err)
	}

	// No canary yet: a first start, or the first start after the canary shipped. Look for something already sealed.
	var sawAny bool
	var unopened []string
	for _, w := range witnesses {
		found, opened, err := try(ctx, db, box, w)
		if err != nil {
			return err
		}
		if found {
			sawAny = true
		}
		if found && !opened {
			unopened = append(unopened, w.what)
		}
		if opened {
			return seal(ctx, db, box)
		}
	}
	if sawAny {
		return fmt.Errorf("%w: %v are already sealed in this database and none of them opens with the HEARTH_ENCRYPTION_KEY this start was given. Restore the key this installation sealed them with (the Secret or environment value HEARTH_ENCRYPTION_KEY, or the podman secret hearth-encryption-key) and start again; Hearth will not run, and will not seal anything new, under a different key",
			ErrKeyMismatch, unopened)
	}
	return seal(ctx, db, box) // nothing sealed yet: a true first start
}

// try reads a few rows of one kind and says whether there were any and whether one opened.
func try(ctx context.Context, db *pgxpool.Pool, box *secret.Box, w witness) (found, opened bool, err error) {
	rows, err := db.Query(ctx, w.query+fmt.Sprintf(" LIMIT %d", perWitness))
	if err != nil {
		return false, false, fmt.Errorf("keycheck: read %s: %w", w.what, err)
	}
	defer rows.Close()
	for rows.Next() {
		var id string
		var blob []byte
		if err := rows.Scan(&id, &blob); err != nil {
			return false, false, fmt.Errorf("keycheck: read %s: %w", w.what, err)
		}
		if len(blob) == 0 {
			continue
		}
		found = true
		if _, oerr := box.Open(blob, w.ctx(id)); oerr == nil {
			opened = true
		}
	}
	return found, opened, rows.Err()
}

// seal writes the canary. Two starts together both try; the primary key lets one win and the other reads the winner's and must open it too.
func seal(ctx context.Context, db *pgxpool.Pool, box *secret.Box) error {
	sealed, err := box.SealString(canaryText, canaryContext)
	if err != nil {
		return fmt.Errorf("keycheck: seal the canary: %w", err)
	}
	if _, err := db.Exec(ctx, `INSERT INTO encryption_canary (id, sealed) VALUES (1, $1) ON CONFLICT (id) DO NOTHING`, sealed); err != nil {
		return fmt.Errorf("keycheck: store the canary: %w", err)
	}
	return Check(ctx, db, box)
}
