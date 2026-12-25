// Package sheetpub publishes a part of a sheet to the web, a timeline view first. A published item has one secret link; anyone with it reads a picture
// of the item, nobody edits, and stopping removes the link. Who may publish is decided by the web handlers from the sheet's own access.
package sheetpub

import (
	"context"
	"crypto/rand"
	"encoding/base64"
	"errors"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

var ErrNotFound = errors.New("no such published item")

// Service reads and writes the links.
type Service struct{ db *pgxpool.Pool }

func New(db *pgxpool.Pool) *Service { return &Service{db: db} }

// Published is an item read through its public link.
type Published struct {
	Title string
	Body  string
	Item  string
}

// Token is the item's link token, or "" when it is not published.
func (s *Service) Token(ctx context.Context, org, doc, item string) (string, error) {
	var t string
	err := s.db.QueryRow(ctx, `SELECT token FROM sheet_publish WHERE document_id = $1 AND org_id = $2 AND item = $3`, doc, org, item).Scan(&t)
	if errors.Is(err, pgx.ErrNoRows) {
		return "", nil
	}
	return t, err
}

// Publish makes the item's link, or returns the one it has.
func (s *Service) Publish(ctx context.Context, org, doc, item, principal string) (string, error) {
	b := make([]byte, 24)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	var by any
	if principal != "" {
		by = principal
	}
	if _, err := s.db.Exec(ctx, `INSERT INTO sheet_publish (document_id, item, org_id, token, created_by) VALUES ($1,$2,$3,$4,$5) ON CONFLICT (document_id, item) DO NOTHING`,
		doc, item, org, base64.RawURLEncoding.EncodeToString(b), by); err != nil {
		return "", err
	}
	return s.Token(ctx, org, doc, item)
}

// Unpublish removes the link.
func (s *Service) Unpublish(ctx context.Context, org, doc, item string) error {
	_, err := s.db.Exec(ctx, `DELETE FROM sheet_publish WHERE document_id = $1 AND org_id = $2 AND item = $3`, doc, org, item)
	return err
}

// Lookup reads a published item by its link. An archived sheet, or a link that was stopped, is not found.
func (s *Service) Lookup(ctx context.Context, token string) (*Published, error) {
	if len(token) < 32 || len(token) > 64 {
		return nil, ErrNotFound
	}
	var p Published
	err := s.db.QueryRow(ctx, `SELECT d.title, d.body, p.item FROM sheet_publish p JOIN documents d ON d.id = p.document_id
		WHERE p.token = $1 AND d.kind = 'sheet' AND d.deleted_at IS NULL`, token).Scan(&p.Title, &p.Body, &p.Item)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	return &p, nil
}
