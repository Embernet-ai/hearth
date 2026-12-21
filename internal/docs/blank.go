package docs

// Empty files. A Document, Sheet or Slides deck is made the moment a person picks New, before anything is typed, so a person
// who changes their mind leaves an empty file behind. This file decides what "empty" means for each kind and archives the ones
// nobody used, when the person leaves the editor and, for the ones a closed browser never reported, in a sweep.
//
// Removing is the same archive every delete in Hearth is (deleted_at, an event, an audit row, Unarchive brings it back); a
// never-edited draft was not treated differently before and is not now, so nothing is ever purged.

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/Embernet-ai/hearth/internal/audit"
	"github.com/Embernet-ai/hearth/internal/core"
	"github.com/Embernet-ai/hearth/internal/docexport"
	"github.com/Embernet-ai/hearth/internal/jobs"
	"github.com/Embernet-ai/hearth/internal/sheets"
	"github.com/Embernet-ai/hearth/internal/slides"
)

// BlankGrace is how long an untouched empty file is left before the sweep archives it. The editor reports its person every few
// seconds while it is open (see TouchOpen), so a file somebody is looking at is never swept; the wait only covers a browser that
// went away without saying so.
const BlankGrace = 3 * time.Hour

// blankKinds are the kinds this applies to: the three the editors open full screen.
func blankKinds(kind string) bool { return kind == KindDoc || kind == KindSheet || kind == KindDeck }

// defaultTitle says whether a title is the one a new file starts with, or none. A file somebody named has had work done on it.
func defaultTitle(kind, title string) bool {
	t := strings.TrimSpace(title)
	if t == "" || strings.EqualFold(t, "untitled") {
		return true
	}
	switch kind {
	case KindDoc:
		return strings.EqualFold(t, "Untitled document")
	case KindSheet:
		return strings.EqualFold(t, "Untitled sheet") || strings.EqualFold(t, "Untitled spreadsheet")
	case KindDeck:
		return strings.EqualFold(t, "Untitled presentation")
	}
	return false
}

// blank is whitespace for this purpose: spaces, tabs, line ends and the non-breaking space an editor types for a space.
func blank(s string) bool {
	return strings.TrimSpace(strings.ReplaceAll(s, "\u00a0", " ")) == ""
}

// IsBlank says whether a document of this kind has nothing in it: its title is the starting one (or none) and its body holds no
// content. It is a plain function of the row so the rule can be tested on its own. Anything it cannot read counts as content,
// because wrongly keeping an empty file costs a click and wrongly removing a full one costs work.
//
//   - doc: a body of only spaces and empty paragraphs. A list, table, picture, rule or any other block is content, empty or not.
//   - sheet: no cell holds a value (a space is not a value), and there is no other tab, chart, note, pivot, named range, merge,
//     rule, filter, protection or frozen pane.
//   - deck: one slide whose items are only the starting text boxes (empty, the deck's title, or a "Click to add" prompt), with no
//     notes, background, animation, suggestion, layout or master of its own.
func IsBlank(kind, format, title, body string) bool {
	if !blankKinds(kind) || !defaultTitle(kind, title) {
		return false
	}
	switch kind {
	case KindDoc:
		return blankDoc(format, body)
	case KindSheet:
		return blankSheet(body)
	default:
		return blankDeck(title, body)
	}
}

func blankDoc(format, body string) bool {
	if blank(body) {
		return true
	}
	if format != "rich" {
		return false
	}
	n, err := docexport.Parse(body)
	if err != nil {
		return false
	}
	return blankNode(n)
}

// blankNode is true for a document of only empty paragraphs and headings.
func blankNode(n *docexport.Node) bool {
	switch n.Type {
	case "doc", "paragraph", "heading":
		if len(n.Marks) != 0 {
			return false
		}
		for _, c := range n.Content {
			if !blankNode(c) {
				return false
			}
		}
		return true
	case "text":
		return blank(n.Text)
	case "hardBreak", "hard_break":
		return true
	}
	return false
}

func blankSheet(body string) bool {
	if blank(body) {
		return true
	}
	g, err := sheets.Parse(body)
	if err != nil {
		return false
	}
	if len(g.Tabs) != 0 || len(g.Merges) != 0 || len(g.Cond) != 0 || len(g.Valid) != 0 || len(g.Charts) != 0 || len(g.Hide) != 0 ||
		len(g.Groups) != 0 || g.Filter != nil || len(g.Views) != 0 || len(g.Pivots) != 0 || len(g.Prot) != 0 || len(g.Notes) != 0 ||
		len(g.Names) != 0 || g.Print != nil || g.Fr != 0 || g.Fc != 0 || g.Name != "" {
		return false
	}
	for _, c := range g.Cells {
		if c != nil && !blank(c.V) {
			return false
		}
	}
	return true
}

// deckPrompts are the words a new slide starts with and the page offers to be written over.
var deckPrompts = map[string]bool{
	"": true, "untitled presentation": true, "click to add a subtitle": true, "click to add a caption": true,
	"click to add text": true, "click to add title": true,
}

func blankDeck(title, body string) bool {
	if blank(body) {
		return true
	}
	var raw struct {
		Slides  []json.RawMessage `json:"slides"`
		Master  json.RawMessage   `json:"master"`
		Layouts []json.RawMessage `json:"layouts"`
	}
	if json.Unmarshal([]byte(body), &raw) != nil || len(raw.Slides) != 1 || len(raw.Layouts) != 0 ||
		(len(raw.Master) != 0 && string(raw.Master) != "null") {
		return false
	}
	d, err := slides.Parse(body)
	if err != nil || len(d.Slides) != 1 {
		return false
	}
	s := d.Slides[0]
	if s.Bg != "" || s.Notes != "" || len(s.An) != 0 || s.Tr != "" || s.Skip || s.BgImg != "" || s.Bg2 != "" || s.BgK != "" || s.BgA != 0 || len(s.Sg) != 0 {
		return false
	}
	own := strings.ToLower(strings.TrimSpace(title))
	for _, e := range s.Els {
		t := strings.ToLower(strings.TrimSpace(e.Text))
		if e.T != "text" || len(e.Runs) != 0 || e.Link != "" || e.Src != "" || e.Tbl != "" || e.URL != "" || !(deckPrompts[t] || t == own) {
			return false
		}
	}
	return true
}

// untouched is the SQL that says nobody but the owner has had anything to do with a document: no one else holds access to it,
// has opened it, commented on it, linked to or from it, assigned it, asked for a signature on it or published it. d is the row.
const untouched = `
	d.owner_id IS NOT NULL
	AND NOT EXISTS (SELECT 1 FROM grants g WHERE g.entity_type = 'document' AND g.entity_id = d.id
	                AND g.via_space_id IS NULL AND g.subject_key <> 'principal:' || d.owner_id::text AND (g.expires_at IS NULL OR g.expires_at > now()))
	AND NOT EXISTS (SELECT 1 FROM document_comments c WHERE c.document_id = d.id)
	AND NOT EXISTS (SELECT 1 FROM doc_opens o WHERE o.document_id = d.id AND o.person_id <> d.owner_id)
	AND NOT EXISTS (SELECT 1 FROM entity_links l WHERE (l.from_type = 'document' AND l.from_id = d.id) OR (l.to_type = 'document' AND l.to_id = d.id))
	AND NOT EXISTS (SELECT 1 FROM document_assignees a WHERE a.document_id = d.id)
	AND NOT EXISTS (SELECT 1 FROM esign_requests e WHERE e.document_id = d.id)
	AND NOT EXISTS (SELECT 1 FROM doc_web w WHERE w.document_id = d.id AND w.token IS NOT NULL)`

// TouchOpen says the owner still has the editor open: it keeps the document's last opened time current, at most once a minute,
// so the sweep never takes a file somebody is looking at.
func (s *Service) TouchOpen(ctx context.Context, personID, docID string) error {
	_, err := s.db.Exec(ctx, `UPDATE doc_opens SET opened_at = now() WHERE document_id = $1 AND person_id = $2 AND opened_at < now() - interval '1 minute'`, docID, personID)
	return err
}

// DiscardIfBlank archives the document when it is empty and nobody but its owner has touched it, and reports whether it did.
// Only the owner may ask. A document with anything in it, anyone else on it or any other kind is left alone and answers false.
func (s *Service) DiscardIfBlank(ctx context.Context, orgID string, actor core.Subjects, id string) (bool, error) {
	ref := core.Ref{Type: core.EntityDocument, ID: id}
	if err := s.authz.Require(ctx, actor, ref, core.AccessAdmin); err != nil {
		return false, err
	}
	return s.discardBlank(ctx, orgID, id, actor.Principal(), "left empty")
}

// discardBlank is the shared archive. owner, when set, must be the document's owner; the sweep passes "" and archives as the owner.
func (s *Service) discardBlank(ctx context.Context, orgID, id, asOwner, why string) (bool, error) {
	tx, err := s.db.Begin(ctx)
	if err != nil {
		return false, fmt.Errorf("docs: begin: %w", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()

	var kind, format, title, body, owner string
	err = tx.QueryRow(ctx, `
		SELECT d.kind, d.body_format, d.title, d.body, d.owner_id::text FROM documents d
		WHERE d.id = $1 AND d.org_id = $2 AND d.deleted_at IS NULL AND d.kind IN ('doc','sheet','deck') AND `+untouched+`
		FOR UPDATE OF d`, id, orgID).Scan(&kind, &format, &title, &body, &owner)
	if errors.Is(err, pgx.ErrNoRows) {
		return false, nil
	}
	if err != nil {
		return false, fmt.Errorf("docs: discard blank: %w", err)
	}
	if asOwner != "" && asOwner != owner {
		return false, nil
	}
	if !IsBlank(kind, format, title, body) {
		return false, nil
	}
	if _, err := tx.Exec(ctx, `UPDATE documents SET deleted_at = now() WHERE id = $1 AND org_id = $2`, id, orgID); err != nil {
		return false, fmt.Errorf("docs: discard blank: %w", err)
	}
	if err := jobs.Publish(ctx, tx, jobs.EventSpec{
		OrgID: orgID, EntityType: string(core.EntityDocument), EntityID: id,
		Event: jobs.EventDeleted, ActorID: owner,
		Payload: map[string]any{"kind": kind, "empty": true},
	}); err != nil {
		return false, err
	}
	if err := audit.Record(ctx, tx, audit.Entry{
		OrgID: orgID, ActorID: owner,
		Action:     audit.ActionDocumentDelete,
		EntityType: string(core.EntityDocument), EntityID: id,
		Before: map[string]any{"kind": kind, "title": title, "reason": why},
	}); err != nil {
		return false, err
	}
	return true, tx.Commit(ctx)
}

// SweepBlank archives every empty, untouched Document, Sheet and deck that nobody has had open for the grace period, in every
// organisation. It is what catches a browser that closed before it could say it was leaving. It returns how many it archived.
func (s *Service) SweepBlank(ctx context.Context, grace time.Duration) (int, error) {
	rows, err := s.db.Query(ctx, `
		SELECT d.org_id::text, d.id::text FROM documents d
		WHERE d.deleted_at IS NULL AND d.kind IN ('doc','sheet','deck')
		  AND GREATEST(d.created_at, d.updated_at, COALESCE((SELECT max(o.opened_at) FROM doc_opens o WHERE o.document_id = d.id), d.created_at)) < now() - make_interval(secs => $1)
		  AND `+untouched+`
		ORDER BY d.created_at LIMIT 500`, grace.Seconds())
	if err != nil {
		return 0, fmt.Errorf("docs: sweep blank: %w", err)
	}
	type ref struct{ org, id string }
	var cand []ref
	for rows.Next() {
		var r ref
		if err := rows.Scan(&r.org, &r.id); err != nil {
			rows.Close()
			return 0, err
		}
		cand = append(cand, r)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return 0, err
	}
	n := 0
	for _, r := range cand {
		ok, err := s.discardBlank(ctx, r.org, r.id, "", "left empty, swept")
		if err != nil {
			return n, err
		}
		if ok {
			n++
		}
	}
	return n, nil
}
