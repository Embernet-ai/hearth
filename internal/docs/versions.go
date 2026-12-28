package docs

// History, diffs, and restore.
//
// Every edit since the substrate landed has written a full snapshot into
// document_versions, and nothing has ever read one. This is the read path, and
// it is the whole of the work: the expensive half was done a long time ago by
// somebody who decided snapshots beat deltas at this scale.

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/Embernet-ai/hearth/internal/core"
)

// Version is one snapshot.
type Version struct {
	Version    int64
	Title      string
	Body       string
	AuthorID   string
	AuthorName string
	CreatedAt  time.Time
	// Name is what a person called this version ("Sent to the customer"); empty when nobody did.
	Name string
	// BodyFormat is how Body is written: markdown, plain or rich (a ProseMirror document as JSON).
	BodyFormat string
	// Current marks the version the document is on now.
	Current bool
	// AuthorColor is the color the history draws this person in, the same one every time, so a long list of edits reads as who did what.
	AuthorColor string
}

// authorPalette is eight colors that read on a white page and a dark one.
var authorPalette = []string{"#1a73e8", "#d93025", "#188038", "#e37400", "#9334e6", "#007b83", "#c5221f", "#5f6368"}

// colorFor gives a person the same color in every history.
func colorFor(id string) string {
	var h uint32 = 2166136261
	for i := 0; i < len(id); i++ {
		h = (h ^ uint32(id[i])) * 16777619
	}
	return authorPalette[h%uint32(len(authorPalette))]
}

// History returns a document's versions, newest first.
func (s *Service) History(ctx context.Context, orgID string, actor core.Subjects, docID string, limit int) ([]*Version, error) {
	if err := s.authz.Require(ctx, actor, core.Ref{Type: core.EntityDocument, ID: docID}, core.AccessView); err != nil {
		return nil, hideDenied(err)
	}
	if limit <= 0 || limit > 200 {
		limit = 50
	}
	rows, err := s.db.Query(ctx, `
		SELECT v.version, v.title, v.body, v.author_id::text,
		       COALESCE(NULLIF(p.display_name,''), v.author_id::text),
		       v.created_at, (v.version = d.version), v.name, v.body_format
		FROM document_versions v
		JOIN documents d ON d.id = v.document_id
		JOIN principals p ON p.id = v.author_id
		WHERE v.document_id = $1 AND d.org_id = $2 AND v.archived_at IS NULL
		ORDER BY v.version DESC LIMIT $3`, docID, orgID, limit)
	if err != nil {
		return nil, fmt.Errorf("docs: history: %w", err)
	}
	defer rows.Close()

	var out []*Version
	for rows.Next() {
		v := &Version{}
		if err := rows.Scan(&v.Version, &v.Title, &v.Body, &v.AuthorID,
			&v.AuthorName, &v.CreatedAt, &v.Current, &v.Name, &v.BodyFormat); err != nil {
			return nil, fmt.Errorf("docs: scan version: %w", err)
		}
		v.AuthorColor = colorFor(v.AuthorID)
		out = append(out, v)
	}
	return out, rows.Err()
}

// ArchivedHistory returns the versions that were archived out of the history, newest first, so they can be looked at and brought back.
func (s *Service) ArchivedHistory(ctx context.Context, orgID string, actor core.Subjects, docID string) ([]*Version, error) {
	if err := s.authz.Require(ctx, actor, core.Ref{Type: core.EntityDocument, ID: docID}, core.AccessView); err != nil {
		return nil, hideDenied(err)
	}
	rows, err := s.db.Query(ctx, `
		SELECT v.version, v.title, v.body, v.author_id::text,
		       COALESCE(NULLIF(p.display_name,''), v.author_id::text),
		       v.created_at, false, v.name, v.body_format
		FROM document_versions v
		JOIN documents d ON d.id = v.document_id
		JOIN principals p ON p.id = v.author_id
		WHERE v.document_id = $1 AND d.org_id = $2 AND v.archived_at IS NOT NULL
		ORDER BY v.version DESC LIMIT 200`, docID, orgID)
	if err != nil {
		return nil, fmt.Errorf("docs: archived history: %w", err)
	}
	defer rows.Close()
	var out []*Version
	for rows.Next() {
		v := &Version{}
		if err := rows.Scan(&v.Version, &v.Title, &v.Body, &v.AuthorID, &v.AuthorName, &v.CreatedAt, &v.Current, &v.Name, &v.BodyFormat); err != nil {
			return nil, fmt.Errorf("docs: scan archived version: %w", err)
		}
		v.AuthorColor = colorFor(v.AuthorID)
		out = append(out, v)
	}
	return out, rows.Err()
}

// ArchiveVersions takes the unnamed versions up to and including upTo (every unnamed one when upTo is 0) out of the history list. The current version
// and every named version stay. The snapshots are kept, so UnarchiveVersions puts them back. It returns how many were archived.
func (s *Service) ArchiveVersions(ctx context.Context, orgID string, actor core.Subjects, docID string, upTo int64) (int64, error) {
	if err := s.authz.Require(ctx, actor, core.Ref{Type: core.EntityDocument, ID: docID}, core.AccessAdmin); err != nil {
		return 0, ErrNotFound
	}
	tag, err := s.db.Exec(ctx, `
		UPDATE document_versions v SET archived_at = now()
		FROM documents d
		WHERE v.document_id = $1 AND d.id = v.document_id AND d.org_id = $2
		  AND v.archived_at IS NULL AND v.name = '' AND v.version <> d.version
		  AND ($3 = 0 OR v.version <= $3)`, docID, orgID, upTo)
	if err != nil {
		return 0, fmt.Errorf("docs: archive versions: %w", err)
	}
	return tag.RowsAffected(), nil
}

// UnarchiveVersions brings every archived version of the document back into the history list.
func (s *Service) UnarchiveVersions(ctx context.Context, orgID string, actor core.Subjects, docID string) (int64, error) {
	if err := s.authz.Require(ctx, actor, core.Ref{Type: core.EntityDocument, ID: docID}, core.AccessAdmin); err != nil {
		return 0, ErrNotFound
	}
	tag, err := s.db.Exec(ctx, `
		UPDATE document_versions v SET archived_at = NULL
		FROM documents d
		WHERE v.document_id = $1 AND d.id = v.document_id AND d.org_id = $2 AND v.archived_at IS NOT NULL`, docID, orgID)
	if err != nil {
		return 0, fmt.Errorf("docs: unarchive versions: %w", err)
	}
	return tag.RowsAffected(), nil
}

// VersionAt returns one snapshot.
func (s *Service) VersionAt(ctx context.Context, orgID string, actor core.Subjects, docID string, version int64) (*Version, error) {
	if err := s.authz.Require(ctx, actor, core.Ref{Type: core.EntityDocument, ID: docID}, core.AccessView); err != nil {
		return nil, hideDenied(err)
	}
	v := &Version{}
	err := s.db.QueryRow(ctx, `
		SELECT v.version, v.title, v.body, v.author_id::text,
		       COALESCE(NULLIF(p.display_name,''), v.author_id::text),
		       v.created_at, (v.version = d.version), v.name, v.body_format
		FROM document_versions v
		JOIN documents d ON d.id = v.document_id
		JOIN principals p ON p.id = v.author_id
		WHERE v.document_id = $1 AND d.org_id = $2 AND v.version = $3`,
		docID, orgID, version).
		Scan(&v.Version, &v.Title, &v.Body, &v.AuthorID, &v.AuthorName, &v.CreatedAt, &v.Current, &v.Name, &v.BodyFormat)
	switch {
	case errors.Is(err, pgx.ErrNoRows):
		return nil, ErrNotFound
	case err != nil:
		return nil, fmt.Errorf("docs: version %d: %w", version, err)
	}
	return v, nil
}

// Restore puts an old version back.
//
// It writes a NEW version rather than rewinding the counter. Rewinding would
// make version 4 mean two different things on two different days, break every
// optimistic concurrency check that had already seen the old 4, and lose the
// record that somebody restored anything. Undoing an edit is itself an edit.
func (s *Service) Restore(ctx context.Context, orgID string, actor core.Subjects, docID string, version int64) (*Document, error) {
	old, err := s.VersionAt(ctx, orgID, actor, docID, version)
	if err != nil {
		return nil, err
	}
	return s.Update(ctx, orgID, actor, docID, UpdateParams{
		Title: &old.Title, Body: &old.Body,
		// No expected version. The person restoring is looking at history
		// rather than at an editor, so there is no version they were holding,
		// and refusing because somebody else saved in the meantime would mean
		// restore only worked on a quiet system.
	})
}

// -----------------------------------------------------------------------------
// Diff
// -----------------------------------------------------------------------------

// DiffOp is one line of a comparison.
type DiffOp struct {
	// Kind is " " for unchanged, "-" for removed, "+" for added.
	Kind string
	Text string
	// Words is the same line broken into words when a removed line and an added line stand in for one another, so a
	// changed sentence shows which words changed instead of two whole paragraphs.
	Words []DiffWord
	// Line numbers in the old and new texts, zero where the line is absent.
	Old int
	New int
}

// DiffWord is one run of a changed line: " " kept, "-" removed (only on the old line), "+" added (only on the new line).
type DiffWord struct {
	Kind string
	Text string
}

// Diff compares two versions line by line.
//
// Lines rather than words. A maintenance runbook is a list of steps, and "step
// four changed" is what somebody needs to see; a word-level diff of a procedure
// is a wall of colour that takes longer to read than the whole document.
func Diff(before, after string) []DiffOp {
	a := splitLines(before)
	b := splitLines(after)
	return pairWords(diffLines(a, b))
}

// DiffVersions compares two snapshots. A rich document is JSON, so it is read as the paragraphs it holds before the lines
// are compared; a Markdown or plain one is compared as written.
func DiffVersions(before, after *Version) []DiffOp {
	a, b := VersionText(before), VersionText(after)
	// A rich document has one line to a block and no blank lines between them, where Markdown has a blank line between
	// blocks; against a rich version the blanks are dropped so the same words are not reported as moved.
	if (before != nil && before.BodyFormat == BodyRich) || (after != nil && after.BodyFormat == BodyRich) {
		a, b = dropBlankLines(a), dropBlankLines(b)
	}
	return Diff(a, b)
}

func dropBlankLines(s string) string {
	var keep []string
	for _, l := range splitLines(s) {
		if strings.TrimSpace(l) != "" {
			keep = append(keep, l)
		}
	}
	return strings.Join(keep, "\n")
}

// VersionText is the text a person reads in a snapshot, one block per line.
func VersionText(v *Version) string {
	if v == nil {
		return ""
	}
	if v.BodyFormat == BodyRich {
		return RichText(v.Body)
	}
	return v.Body
}

// pairWords walks the diff and, where a run of removed lines is followed by an equal run of added lines, lays each pair
// out word by word.
func pairWords(ops []DiffOp) []DiffOp {
	for i := 0; i < len(ops); {
		if ops[i].Kind != "-" {
			i++
			continue
		}
		r := i
		for r < len(ops) && ops[r].Kind == "-" {
			r++
		}
		a := r
		for a < len(ops) && ops[a].Kind == "+" {
			a++
		}
		if n := r - i; a-r == n {
			for k := 0; k < n; k++ {
				ow, nw := wordDiff(ops[i+k].Text, ops[r+k].Text)
				ops[i+k].Words, ops[r+k].Words = ow, nw
			}
		}
		i = a
	}
	return ops
}

// wordDiff returns the old line with its removed words marked and the new line with its added words marked.
func wordDiff(before, after string) (old, new []DiffWord) {
	a, b := splitWords(before), splitWords(after)
	if len(a) > 600 || len(b) > 600 {
		return []DiffWord{{Kind: "-", Text: before}}, []DiffWord{{Kind: "+", Text: after}}
	}
	lcs := make([][]int, len(a)+1)
	for i := range lcs {
		lcs[i] = make([]int, len(b)+1)
	}
	for i := len(a) - 1; i >= 0; i-- {
		for j := len(b) - 1; j >= 0; j-- {
			switch {
			case a[i] == b[j]:
				lcs[i][j] = lcs[i+1][j+1] + 1
			case lcs[i+1][j] >= lcs[i][j+1]:
				lcs[i][j] = lcs[i+1][j]
			default:
				lcs[i][j] = lcs[i][j+1]
			}
		}
	}
	push := func(w *[]DiffWord, kind, text string) {
		if n := len(*w); n > 0 && (*w)[n-1].Kind == kind {
			(*w)[n-1].Text += text
			return
		}
		*w = append(*w, DiffWord{Kind: kind, Text: text})
	}
	i, j := 0, 0
	for i < len(a) && j < len(b) {
		switch {
		case a[i] == b[j]:
			push(&old, " ", a[i])
			push(&new, " ", b[j])
			i++
			j++
		case lcs[i+1][j] >= lcs[i][j+1]:
			push(&old, "-", a[i])
			i++
		default:
			push(&new, "+", b[j])
			j++
		}
	}
	for ; i < len(a); i++ {
		push(&old, "-", a[i])
	}
	for ; j < len(b); j++ {
		push(&new, "+", b[j])
	}
	return old, new
}

// splitWords cuts a line into words and the spaces between them, so joining the pieces gives the line back.
func splitWords(s string) []string {
	var out []string
	start := 0
	space := func(r byte) bool { return r == ' ' || r == '\t' }
	for i := 1; i <= len(s); i++ {
		if i == len(s) || space(s[i]) != space(s[i-1]) {
			out = append(out, s[start:i])
			start = i
		}
	}
	return out
}

// SaveNamedVersion names the document as it is now. A burst of live edits writes a snapshot at most once a minute, so the
// current version may have none yet; this writes it, so "Sent to the customer" is exactly what was on the page.
func (s *Service) SaveNamedVersion(ctx context.Context, orgID string, actor core.Subjects, docID, name string) (int64, error) {
	if err := s.authz.Require(ctx, actor, core.Ref{Type: core.EntityDocument, ID: docID}, core.AccessEdit); err != nil {
		return 0, ErrNotFound
	}
	name = strings.TrimSpace(name)
	if name == "" || len([]rune(name)) > 120 {
		return 0, fmt.Errorf("%w: a version name is 1 to 120 characters", ErrField)
	}
	tx, err := s.db.Begin(ctx)
	if err != nil {
		return 0, fmt.Errorf("docs: begin: %w", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()
	var version int64
	var title, body string
	err = tx.QueryRow(ctx, `SELECT version, title, body FROM documents WHERE id=$1 AND org_id=$2 AND deleted_at IS NULL FOR UPDATE`, docID, orgID).Scan(&version, &title, &body)
	switch {
	case errors.Is(err, pgx.ErrNoRows):
		return 0, ErrNotFound
	case err != nil:
		return 0, fmt.Errorf("docs: lock: %w", err)
	}
	if _, err := tx.Exec(ctx, `INSERT INTO document_versions (document_id, version, title, body, author_id) VALUES ($1,$2,$3,$4,$5) ON CONFLICT (document_id, version) DO NOTHING`,
		docID, version, title, body, actor.Principal()); err != nil {
		return 0, fmt.Errorf("docs: snapshot: %w", err)
	}
	if _, err := tx.Exec(ctx, `UPDATE document_versions SET name=$3 WHERE document_id=$1 AND version=$2`, docID, version, name); err != nil {
		return 0, fmt.Errorf("docs: name: %w", err)
	}
	return version, tx.Commit(ctx)
}

// NameVersion gives a saved version a name, or clears it with an empty one. Naming needs edit access: it changes what the
// next person scanning the history sees.
func (s *Service) NameVersion(ctx context.Context, orgID string, actor core.Subjects, docID string, version int64, name string) error {
	if err := s.authz.Require(ctx, actor, core.Ref{Type: core.EntityDocument, ID: docID}, core.AccessEdit); err != nil {
		return hideDenied(err)
	}
	name = strings.TrimSpace(name)
	if len([]rune(name)) > 120 {
		return fmt.Errorf("%w: a version name is 120 characters or fewer", ErrField)
	}
	tag, err := s.db.Exec(ctx, `
		UPDATE document_versions v SET name = $4
		FROM documents d
		WHERE v.document_id = $1 AND d.id = v.document_id AND d.org_id = $2 AND v.version = $3`,
		docID, orgID, version, name)
	if err != nil {
		return fmt.Errorf("docs: name version: %w", err)
	}
	if tag.RowsAffected() == 0 {
		return ErrNotFound
	}
	return nil
}

func splitLines(s string) []string {
	if s == "" {
		return nil
	}
	out := []string{}
	start := 0
	for i := 0; i < len(s); i++ {
		if s[i] == '\n' {
			line := s[start:i]
			out = append(out, trimCR(line))
			start = i + 1
		}
	}
	out = append(out, trimCR(s[start:]))
	return out
}

func trimCR(s string) string {
	if len(s) > 0 && s[len(s)-1] == '\r' {
		return s[:len(s)-1]
	}
	return s
}

// diffLines is a longest common subsequence, computed with the classic table.
//
// Quadratic, and bounded rather than clever. A document that reaches the bound
// falls back to reporting the whole thing as replaced, which is honest: the
// interesting case is a procedure of a few dozen lines, and spending a second
// of CPU to render a diff of a hundred thousand is a way to make one page take
// the server down.
const maxDiffLines = 4000

func diffLines(a, b []string) []DiffOp {
	if len(a) > maxDiffLines || len(b) > maxDiffLines {
		out := make([]DiffOp, 0, len(a)+len(b))
		for i, line := range a {
			out = append(out, DiffOp{Kind: "-", Text: line, Old: i + 1})
		}
		for i, line := range b {
			out = append(out, DiffOp{Kind: "+", Text: line, New: i + 1})
		}
		return out
	}

	// lcs[i][j] is the length of the longest common subsequence of a[i:] and
	// b[j:], built backwards so the walk forwards produces the ops in order.
	lcs := make([][]int, len(a)+1)
	for i := range lcs {
		lcs[i] = make([]int, len(b)+1)
	}
	for i := len(a) - 1; i >= 0; i-- {
		for j := len(b) - 1; j >= 0; j-- {
			if a[i] == b[j] {
				lcs[i][j] = lcs[i+1][j+1] + 1
			} else if lcs[i+1][j] >= lcs[i][j+1] {
				lcs[i][j] = lcs[i+1][j]
			} else {
				lcs[i][j] = lcs[i][j+1]
			}
		}
	}

	var out []DiffOp
	i, j := 0, 0
	for i < len(a) && j < len(b) {
		switch {
		case a[i] == b[j]:
			out = append(out, DiffOp{Kind: " ", Text: a[i], Old: i + 1, New: j + 1})
			i++
			j++
		case lcs[i+1][j] >= lcs[i][j+1]:
			out = append(out, DiffOp{Kind: "-", Text: a[i], Old: i + 1})
			i++
		default:
			out = append(out, DiffOp{Kind: "+", Text: b[j], New: j + 1})
			j++
		}
	}
	for ; i < len(a); i++ {
		out = append(out, DiffOp{Kind: "-", Text: a[i], Old: i + 1})
	}
	for ; j < len(b); j++ {
		out = append(out, DiffOp{Kind: "+", Text: b[j], New: j + 1})
	}
	return out
}

// Changed reports whether a diff contains anything, so a history page can say
// "title only" rather than showing an empty comparison.
func Changed(ops []DiffOp) bool {
	for _, op := range ops {
		if op.Kind != " " {
			return true
		}
	}
	return false
}

// CopyVersion makes a new document out of one saved version, the way Docs' "Make a copy" does from a version in the history. The
// copy belongs to whoever asks, starts its own history, and is rich when the version was rich, so it opens in the editor the same way.
// Reading the version needs view access; the copy needs nothing more, because anyone who can read a document can copy its words.
func (s *Service) CopyVersion(ctx context.Context, orgID string, actor core.Subjects, docID string, version int64) (*Document, error) {
	v, err := s.VersionAt(ctx, orgID, actor, docID, version)
	if err != nil {
		return nil, err
	}
	var kind string
	if err := s.db.QueryRow(ctx, `SELECT kind FROM documents WHERE id=$1 AND org_id=$2 AND deleted_at IS NULL`, docID, orgID).Scan(&kind); err != nil {
		return nil, ErrNotFound
	}
	if kind != KindDoc {
		return nil, fmt.Errorf("%w: only a document has a version to copy", ErrField)
	}
	title := "Copy of " + strings.TrimSpace(v.Title)
	if strings.TrimSpace(v.Title) == "" {
		title = "Copy of Untitled"
	}
	if v.Name != "" {
		title += " (" + v.Name + ")"
	}
	body := v.Body
	if v.BodyFormat == BodyRich {
		// the new document is made as an empty Markdown one and then takes the rich body, so every rule Create keeps (the grant, the first version) holds
		body = ""
	}
	d, err := s.Create(ctx, orgID, actor, CreateParams{Kind: KindDoc, Title: title, Body: body})
	if err != nil {
		return nil, err
	}
	if v.BodyFormat != BodyRich {
		return d, nil
	}
	tx, err := s.db.Begin(ctx)
	if err != nil {
		return nil, fmt.Errorf("docs: begin: %w", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()
	if _, err := tx.Exec(ctx, `UPDATE documents SET body=$1, body_format='rich' WHERE id=$2`, v.Body, d.ID); err != nil {
		return nil, fmt.Errorf("docs: copy body: %w", err)
	}
	if _, err := tx.Exec(ctx, `UPDATE document_versions SET body=$1, body_format='rich' WHERE document_id=$2 AND version=$3`, v.Body, d.ID, d.Version); err != nil {
		return nil, fmt.Errorf("docs: copy version: %w", err)
	}
	if err := tx.Commit(ctx); err != nil {
		return nil, fmt.Errorf("docs: commit copy: %w", err)
	}
	d.Body, d.BodyFormat = v.Body, BodyRich
	return d, nil
}

// CreateRich makes a new document whose body is a rich one, from a file somebody imported. The body may name pictures that are attached
// afterwards: Create makes the document empty first so there is an id to attach them to, and SetRichBody puts the finished body in.
func (s *Service) CreateRich(ctx context.Context, orgID string, actor core.Subjects, title string) (*Document, error) {
	return s.Create(ctx, orgID, actor, CreateParams{Kind: KindDoc, Title: title})
}

// SetRichBody gives a document that has never been edited its rich body, as its first version. It refuses a document that has moved on,
// so an import can never overwrite somebody's work.
func (s *Service) SetRichBody(ctx context.Context, orgID string, actor core.Subjects, docID, body string) error {
	if err := s.authz.Require(ctx, actor, core.Ref{Type: core.EntityDocument, ID: docID}, core.AccessEdit); err != nil {
		return hideDenied(err)
	}
	tx, err := s.db.Begin(ctx)
	if err != nil {
		return fmt.Errorf("docs: begin: %w", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()
	var version int64
	var cur string
	if err := tx.QueryRow(ctx, `SELECT version, body FROM documents WHERE id=$1 AND org_id=$2 AND deleted_at IS NULL FOR UPDATE`, docID, orgID).Scan(&version, &cur); err != nil {
		return ErrNotFound
	}
	if version != 1 || cur != "" {
		return fmt.Errorf("%w: the document has already been edited", ErrField)
	}
	if _, err := tx.Exec(ctx, `UPDATE documents SET body=$1, body_format='rich' WHERE id=$2`, body, docID); err != nil {
		return fmt.Errorf("docs: set body: %w", err)
	}
	if _, err := tx.Exec(ctx, `UPDATE document_versions SET body=$1, body_format='rich' WHERE document_id=$2 AND version=1`, body, docID); err != nil {
		return fmt.Errorf("docs: set version: %w", err)
	}
	return tx.Commit(ctx)
}
