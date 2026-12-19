// Package deckpub publishes a presentation to the web. A published deck has one secret link; anyone with it reads the deck, nobody edits it, and
// stopping removes the link. Who may publish is decided by the web handlers from the deck's own access.
package deckpub

import (
	"context"
	"crypto/rand"
	"encoding/base64"
	"errors"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

var ErrNotFound = errors.New("no such published presentation")

// Service reads and writes the links.
type Service struct{ db *pgxpool.Pool }

func New(db *pgxpool.Pool) *Service { return &Service{db: db} }

// Published is a deck read through its public link.
type Published struct {
	Title string
	Body  string
}

// Token is the deck's link token, or "" when it is not published.
func (s *Service) Token(ctx context.Context, org, doc string) (string, error) {
	var t string
	err := s.db.QueryRow(ctx, `SELECT token FROM deck_publish WHERE document_id = $1 AND org_id = $2`, doc, org).Scan(&t)
	if errors.Is(err, pgx.ErrNoRows) {
		return "", nil
	}
	return t, err
}

// Publish makes the deck's link, or returns the one it has.
func (s *Service) Publish(ctx context.Context, org, doc, principal string) (string, error) {
	b := make([]byte, 24)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	var by any
	if principal != "" {
		by = principal
	}
	if _, err := s.db.Exec(ctx, `INSERT INTO deck_publish (document_id, org_id, token, created_by) VALUES ($1,$2,$3,$4) ON CONFLICT (document_id) DO NOTHING`,
		doc, org, base64.RawURLEncoding.EncodeToString(b), by); err != nil {
		return "", err
	}
	return s.Token(ctx, org, doc)
}

// Unpublish removes the link.
func (s *Service) Unpublish(ctx context.Context, org, doc string) error {
	_, err := s.db.Exec(ctx, `DELETE FROM deck_publish WHERE document_id = $1 AND org_id = $2`, doc, org)
	return err
}

// Lookup reads a published deck by its link. An archived deck, or a link that was stopped, is not found.
func (s *Service) Lookup(ctx context.Context, token string) (*Published, error) {
	if len(token) < 32 || len(token) > 64 {
		return nil, ErrNotFound
	}
	var p Published
	err := s.db.QueryRow(ctx, `SELECT d.title, d.body FROM deck_publish p JOIN documents d ON d.id = p.document_id
		WHERE p.token = $1 AND d.kind = 'deck' AND d.deleted_at IS NULL`, token).Scan(&p.Title, &p.Body)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	return &p, nil
}
