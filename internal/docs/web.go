package docs

import (
	"context"
	"crypto/rand"
	"encoding/base64"
	"errors"

	"github.com/jackc/pgx/v5"
)

// WebSettings is a document's public link and the limits for people who only view it.
type WebSettings struct {
	Token      string `json:"-"`
	NoDownload bool   `json:"noDownload"`
	NoCopy     bool   `json:"noCopy"`
}

// WebPatch changes some of the settings; a nil field is left as it is.
type WebPatch struct {
	Published  *bool
	NoDownload *bool
	NoCopy     *bool
}

// Web reads a document's settings. A document with none has the zero value.
func (s *Service) Web(ctx context.Context, orgID, docID string) (WebSettings, error) {
	var w WebSettings
	err := s.db.QueryRow(ctx, `SELECT COALESCE(token, ''), no_download, no_copy FROM doc_web WHERE document_id = $1 AND org_id = $2`, docID, orgID).Scan(&w.Token, &w.NoDownload, &w.NoCopy)
	if errors.Is(err, pgx.ErrNoRows) {
		return WebSettings{}, nil
	}
	return w, err
}

// SetWeb applies a patch. Publishing makes a new secret link when there is none; stopping clears it.
func (s *Service) SetWeb(ctx context.Context, orgID, docID, principalID string, p WebPatch) (WebSettings, error) {
	cur, err := s.Web(ctx, orgID, docID)
	if err != nil {
		return cur, err
	}
	if p.NoDownload != nil {
		cur.NoDownload = *p.NoDownload
	}
	if p.NoCopy != nil {
		cur.NoCopy = *p.NoCopy
	}
	if p.Published != nil {
		if !*p.Published {
			cur.Token = ""
		} else if cur.Token == "" {
			b := make([]byte, 24)
			if _, err := rand.Read(b); err != nil {
				return cur, err
			}
			cur.Token = base64.RawURLEncoding.EncodeToString(b)
		}
	}
	_, err = s.db.Exec(ctx, `
		INSERT INTO doc_web (document_id, org_id, token, no_download, no_copy, updated_by) VALUES ($1, $2, NULLIF($3, ''), $4, $5, NULLIF($6, '')::uuid)
		ON CONFLICT (document_id) DO UPDATE SET token = EXCLUDED.token, no_download = EXCLUDED.no_download, no_copy = EXCLUDED.no_copy, updated_by = EXCLUDED.updated_by, updated_at = now()`,
		docID, orgID, cur.Token, cur.NoDownload, cur.NoCopy, principalID)
	return cur, err
}

// PublishedDoc is a document read through its public link.
type PublishedDoc struct {
	ID, OrgID, Title, Body, BodyFormat string
	NoCopy                             bool
}

// ByWebToken reads a published document by its link. An archived document, or a link that was stopped, is not found.
func (s *Service) ByWebToken(ctx context.Context, token string) (*PublishedDoc, error) {
	if len(token) < 32 || len(token) > 64 {
		return nil, ErrNotFound
	}
	var p PublishedDoc
	err := s.db.QueryRow(ctx, `SELECT d.id::text, d.org_id::text, d.title, d.body, d.body_format, w.no_copy FROM doc_web w JOIN documents d ON d.id = w.document_id
		WHERE w.token = $1 AND d.kind = 'doc' AND d.deleted_at IS NULL`, token).Scan(&p.ID, &p.OrgID, &p.Title, &p.Body, &p.BodyFormat, &p.NoCopy)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	return &p, nil
}

// AttachedToDoc says whether a file is attached to a document, with no check of who is asking: the public page uses it for the pictures of a published document only.
func (s *Service) AttachedToDoc(ctx context.Context, orgID, docID, fileID string) bool {
	var n int
	err := s.db.QueryRow(ctx, `SELECT count(*) FROM entity_links WHERE from_type='document' AND from_id=$1 AND to_type='file' AND to_id=$2 AND kind='attachment' AND org_id=$3`, docID, fileID, orgID).Scan(&n)
	return err == nil && n > 0
}
