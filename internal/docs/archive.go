package docs

// Archive and restore. Deleting a document has always been a soft delete (the row
// stays with deleted_at set); this is the way back, and the list of what is in the
// archive, so nothing a person or an assistant removes is ever lost.

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/Embernet-ai/hearth/internal/audit"
	"github.com/Embernet-ai/hearth/internal/core"
	"github.com/Embernet-ai/hearth/internal/jobs"
)

// Archived is one document in the archive.
type Archived struct {
	ID         string
	Kind       string
	Title      string
	ArchivedAt time.Time
}

// Unarchive brings an archived document back. It needs the same authority as
// archiving it (admin on the document), and records who did it in the audit log
// and the event stream. A document that is not archived answers ErrNotFound.
func (s *Service) Unarchive(ctx context.Context, orgID string, actor core.Subjects, id string) (string, error) {
	ref := core.Ref{Type: core.EntityDocument, ID: id}
	if err := s.authz.Require(ctx, actor, ref, core.AccessAdmin); err != nil {
		return "", err
	}
	tx, err := s.db.Begin(ctx)
	if err != nil {
		return "", fmt.Errorf("docs: begin: %w", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()

	var kind, title string
	err = tx.QueryRow(ctx, `
		UPDATE documents SET deleted_at = NULL
		WHERE id=$1 AND org_id=$2 AND deleted_at IS NOT NULL
		RETURNING kind, title`, id, orgID).Scan(&kind, &title)
	switch {
	case errors.Is(err, pgx.ErrNoRows):
		return "", ErrNotFound
	case err != nil:
		return "", fmt.Errorf("docs: unarchive: %w", err)
	}
	if err := jobs.Publish(ctx, tx, jobs.EventSpec{
		OrgID: orgID, EntityType: string(core.EntityDocument), EntityID: id,
		Event: jobs.EventUpdated, ActorID: actor.Principal(),
		Payload: map[string]any{"kind": kind, "restored": true},
	}); err != nil {
		return "", err
	}
	if err := audit.Record(ctx, tx, audit.Entry{
		OrgID: orgID, ActorID: actor.Principal(),
		Action:     audit.ActionDocumentRestore,
		EntityType: string(core.EntityDocument), EntityID: id,
		After: map[string]any{"kind": kind, "title": title},
	}); err != nil {
		return "", err
	}
	return kind, tx.Commit(ctx)
}

// ArchivedList lists what the caller could restore: archived documents they hold
// admin on, newest first. kind narrows it; limit is capped at 100.
func (s *Service) ArchivedList(ctx context.Context, orgID string, actor core.Subjects, kind string, limit int) ([]Archived, error) {
	if limit <= 0 || limit > 100 {
		limit = 50
	}
	rows, err := s.db.Query(ctx, `
		SELECT id::text, kind, title, deleted_at FROM documents
		WHERE org_id=$1 AND deleted_at IS NOT NULL AND ($2 = '' OR kind = $2)
		ORDER BY deleted_at DESC LIMIT 500`, orgID, kind)
	if err != nil {
		return nil, fmt.Errorf("docs: list archived: %w", err)
	}
	defer rows.Close()
	var out []Archived
	for rows.Next() {
		var a Archived
		if err := rows.Scan(&a.ID, &a.Kind, &a.Title, &a.ArchivedAt); err != nil {
			return nil, fmt.Errorf("docs: list archived: %w", err)
		}
		if s.authz.Require(ctx, actor, core.Ref{Type: core.EntityDocument, ID: a.ID}, core.AccessAdmin) != nil {
			continue
		}
		out = append(out, a)
		if len(out) == limit {
			break
		}
	}
	return out, rows.Err()
}
