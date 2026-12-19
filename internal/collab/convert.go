package collab

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"

	"github.com/jackc/pgx/v5"

	"github.com/Embernet-ai/hearth/internal/core"
)

// ErrConverted means the document is no longer the one the browser converted from: somebody edited it or converted it first.
// The browser opens it again.
var ErrConverted = errors.New("this document changed while it was being opened, open it again")

// Convert turns a Markdown document into a rich one, the first time somebody opens it to edit. The browser converts (the same
// code that Markdown export runs backwards, held to a round trip by editor/test/convert.mjs) and sends the rich document with the
// version it converted. What the document said stays: its Markdown is written to history under the version it was, named, before
// the rich body replaces it. The log of text edits is cleared, because a text edit means nothing to a rich document.
func (e *Engine) Convert(ctx context.Context, orgID string, actor core.Subjects, docID string, rich json.RawMessage, version int64) (*State, error) {
	if err := e.az.Require(ctx, actor, ref(docID), core.AccessEdit); err != nil {
		if e.az.Require(ctx, actor, ref(docID), core.AccessView) != nil {
			return nil, ErrNotFound
		}
		return nil, err
	}
	body, err := (Rich{}).Apply("", mustRichOp(rich))
	if err != nil {
		return nil, err
	}
	principal := actor.Principal()
	tx, err := e.db.Begin(ctx)
	if err != nil {
		return nil, err
	}
	defer func() { _ = tx.Rollback(ctx) }()
	var kind, format, old, title string
	var cur, rev int64
	err = tx.QueryRow(ctx, `SELECT kind, body_format, body, version, collab_rev, title FROM documents WHERE id=$1 AND org_id=$2 AND deleted_at IS NULL FOR UPDATE`, docID, orgID).
		Scan(&kind, &format, &old, &cur, &rev, &title)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	if kind != "doc" {
		return nil, ErrKind
	}
	if format == "rich" || cur != version {
		return nil, ErrConverted
	}
	// What it said, under the version it was.
	if _, err := tx.Exec(ctx, `INSERT INTO document_versions (document_id, version, title, body, author_id) VALUES ($1,$2,$3,$4,$5)
		ON CONFLICT (document_id, version) DO NOTHING`, docID, cur, title, old, principal); err != nil {
		return nil, err
	}
	if _, err := tx.Exec(ctx, `UPDATE document_versions SET name='Before the new editor' WHERE document_id=$1 AND version=$2 AND name=''`, docID, cur); err != nil {
		return nil, err
	}
	if _, err := tx.Exec(ctx, `DELETE FROM collab_ops WHERE document_id=$1`, docID); err != nil {
		return nil, err
	}
	rev++
	cur++
	if _, err := tx.Exec(ctx, `UPDATE documents SET body=$1, body_format='rich', collab_rev=$2, version=$3, updated_by=$4, updated_at=now() WHERE id=$5`, body, rev, cur, principal, docID); err != nil {
		return nil, err
	}
	if _, err := tx.Exec(ctx, `INSERT INTO document_versions (document_id, version, title, body, author_id, name) VALUES ($1,$2,$3,$4,$5,'Opened in the new editor')`, docID, cur, title, body, principal); err != nil {
		return nil, err
	}
	if err := tx.Commit(ctx); err != nil {
		return nil, err
	}
	return &State{Kind: kind, Format: "rich", Body: body, Rev: rev, Title: title, Version: cur}, nil
}

// mustRichOp wraps a document as the one-step edit Rich.Apply checks, so the same validation covers a converted body.
func mustRichOp(doc json.RawMessage) json.RawMessage {
	var b bytes.Buffer
	fmt.Fprintf(&b, `{"steps":[{}],"doc":%s}`, doc)
	return b.Bytes()
}
