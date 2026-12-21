// Package comments holds comments tied to a place in a document, a slide or a cell. The same table and the same rules serve
// Documents, Slides and Sheets: the anchor says where, in the shape of its kind, and who may comment is decided by the document the
// comment sits on, never by the comment.
package comments

import (
	"context"
	"encoding/json"
	"errors"
	"sort"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/Embernet-ai/hearth/internal/core"
	"github.com/Embernet-ai/hearth/internal/realtime"
)

var (
	ErrNotFound  = errors.New("no such comment")
	ErrBad       = errors.New("that comment is not valid")
	ErrForbidden = errors.New("you may not do that to this comment")
)

// Kinds an anchor can be.
const (
	KindDoc   = "doc"
	KindSlide = "slide"
	KindSheet = "sheet"
)

// Authorizer is the slice of access control this package needs.
type Authorizer interface {
	Require(ctx context.Context, subjects core.Subjects, ref core.Ref, required core.AccessLevel) error
}

// Service reads and writes comments.
type Service struct {
	db  *pgxpool.Pool
	az  Authorizer
	hub *realtime.Hub
}

func New(db *pgxpool.Pool, az Authorizer, hub *realtime.Hub) *Service {
	return &Service{db: db, az: az, hub: hub}
}

// Comment is one comment, a thread root or a reply.
type Comment struct {
	ID           string          `json:"id"`
	DocumentID   string          `json:"document_id"`
	AnchorKind   string          `json:"anchor_kind"`
	Anchor       json.RawMessage `json:"anchor"`
	ParentID     *string         `json:"parent_id"`
	AuthorID     string          `json:"author_id"`
	AuthorName   string          `json:"author_name"`
	Body         string          `json:"body"`
	AssigneeID   *string         `json:"assignee_id"`
	AssigneeName string          `json:"assignee_name"`
	ResolvedAt   *time.Time      `json:"resolved_at"`
	ResolvedBy   *string         `json:"resolved_by"`
	CreatedAt    time.Time       `json:"created_at"`
	UpdatedAt    time.Time       `json:"updated_at"`
	Reactions    []Reaction      `json:"reactions"`
}

// Reaction is one emoji on a comment: how many people put it there, who, and whether the reader is one of them.
type Reaction struct {
	Emoji string   `json:"emoji"`
	Count int      `json:"count"`
	Mine  bool     `json:"mine"`
	Names []string `json:"names"`
}

func docRef(id string) core.Ref { return core.Ref{Type: core.EntityDocument, ID: id} }

func (s *Service) canView(ctx context.Context, a core.Subjects, doc string) error {
	if err := s.az.Require(ctx, a, docRef(doc), core.AccessView); err != nil {
		return ErrNotFound
	}
	return nil
}

func (s *Service) canComment(ctx context.Context, a core.Subjects, doc string) error {
	if err := s.az.Require(ctx, a, docRef(doc), core.AccessComment); err != nil {
		if s.az.Require(ctx, a, docRef(doc), core.AccessView) != nil {
			return ErrNotFound
		}
		return err
	}
	return nil
}

const cols = `c.id::text, c.document_id::text, c.anchor_kind, c.anchor, c.parent_id::text, c.author_id::text, coalesce(nullif(au.display_name,''), ''),
	c.body, c.assignee_id::text, coalesce(nullif(asg.display_name,''), ''), c.resolved_at, c.resolved_by::text, c.created_at, c.updated_at`

const from = ` FROM document_comments c JOIN principals au ON au.id = c.author_id LEFT JOIN principals asg ON asg.id = c.assignee_id`

func scan(r pgx.Row) (*Comment, error) {
	var c Comment
	var anchor []byte
	if err := r.Scan(&c.ID, &c.DocumentID, &c.AnchorKind, &anchor, &c.ParentID, &c.AuthorID, &c.AuthorName, &c.Body, &c.AssigneeID, &c.AssigneeName,
		&c.ResolvedAt, &c.ResolvedBy, &c.CreatedAt, &c.UpdatedAt); err != nil {
		return nil, err
	}
	c.Anchor = anchor
	return &c, nil
}

// List is every comment on a document, oldest first, replies after the thread they belong to. Resolved threads are included; the
// caller decides whether to show them.
func (s *Service) List(ctx context.Context, orgID string, actor core.Subjects, docID string) ([]*Comment, error) {
	if err := s.canView(ctx, actor, docID); err != nil {
		return nil, err
	}
	rows, err := s.db.Query(ctx, `SELECT `+cols+from+` WHERE c.document_id=$1 AND c.org_id=$2 AND c.deleted_at IS NULL ORDER BY c.created_at, c.id`, docID, orgID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []*Comment{}
	for rows.Next() {
		c, err := scan(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, c)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	rows.Close()
	if err := s.fillReactions(ctx, actor.Principal(), docID, out); err != nil {
		return nil, err
	}
	return out, nil
}

// fillReactions puts each comment's reactions on it, in the order they were first given.
func (s *Service) fillReactions(ctx context.Context, me, docID string, list []*Comment) error {
	by := map[string]*Comment{}
	for _, c := range list {
		c.Reactions = []Reaction{}
		by[c.ID] = c
	}
	rs, err := s.db.Query(ctx, `SELECT r.comment_id::text, r.emoji, r.principal_id::text, coalesce(nullif(p.display_name,''), 'Someone')
		FROM comment_reactions r JOIN document_comments c ON c.id = r.comment_id JOIN principals p ON p.id = r.principal_id
		WHERE c.document_id=$1 AND c.deleted_at IS NULL ORDER BY r.created_at`, docID)
	if err != nil {
		return err
	}
	defer rs.Close()
	for rs.Next() {
		var cid, emoji, who, name string
		if err := rs.Scan(&cid, &emoji, &who, &name); err != nil {
			return err
		}
		c := by[cid]
		if c == nil {
			continue
		}
		i := -1
		for k := range c.Reactions {
			if c.Reactions[k].Emoji == emoji {
				i = k
			}
		}
		if i < 0 {
			c.Reactions = append(c.Reactions, Reaction{Emoji: emoji})
			i = len(c.Reactions) - 1
		}
		c.Reactions[i].Count++
		c.Reactions[i].Names = append(c.Reactions[i].Names, name)
		if who == me {
			c.Reactions[i].Mine = true
		}
	}
	return rs.Err()
}

// React puts the actor's emoji on a comment, or takes it off when it is already there. Anyone who may comment may react.
func (s *Service) React(ctx context.Context, orgID string, actor core.Subjects, docID, id, emoji string) (*Comment, error) {
	if _, err := s.load(ctx, orgID, actor, docID, id); err != nil {
		return nil, err
	}
	emoji = strings.TrimSpace(emoji)
	if n := len([]rune(emoji)); n == 0 || n > 8 || len(emoji) > 32 {
		return nil, ErrBad
	}
	me := actor.Principal()
	ct, err := s.db.Exec(ctx, `DELETE FROM comment_reactions WHERE comment_id=$1 AND principal_id=$2 AND emoji=$3`, id, me, emoji)
	if err != nil {
		return nil, err
	}
	if ct.RowsAffected() == 0 {
		if _, err := s.db.Exec(ctx, `INSERT INTO comment_reactions (comment_id, principal_id, emoji) VALUES ($1,$2,$3)`, id, me, emoji); err != nil {
			return nil, err
		}
	}
	s.changed(docID)
	c, err := s.one(ctx, orgID, id)
	if err != nil {
		return nil, err
	}
	one := []*Comment{c}
	return c, s.fillReactions(ctx, me, docID, one)
}

// Mentioned finds the people a comment names with @ and their full display name, longest names first so "@Ann Lee" is not read as "@Ann".
// A name must end at a word edge. Only people of the organization can be found, and the writer is never in the answer.
func (s *Service) Mentioned(ctx context.Context, orgID, writer, body string) ([]Person, error) {
	if !strings.Contains(body, "@") {
		return nil, nil
	}
	rows, err := s.db.Query(ctx, `SELECT id::text, display_name FROM principals WHERE org_id=$1 AND kind='user' AND coalesce(display_name,'') <> '' AND id::text <> $2`, orgID, writer)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var all []Person
	for rows.Next() {
		var p Person
		if err := rows.Scan(&p.ID, &p.Name); err != nil {
			return nil, err
		}
		all = append(all, p)
	}
	sort.Slice(all, func(i, j int) bool { return len(all[i].Name) > len(all[j].Name) })
	low := strings.ToLower(body)
	var out []Person
	seen := map[string]bool{}
	for _, p := range all {
		needle := "@" + strings.ToLower(p.Name)
		for from := 0; ; {
			i := strings.Index(low[from:], needle)
			if i < 0 {
				break
			}
			end := from + i + len(needle)
			if end >= len(low) || !isNameRune(rune(low[end])) {
				if !seen[p.ID] {
					seen[p.ID] = true
					out = append(out, p)
				}
				break
			}
			from = end
		}
	}
	return out, rows.Err()
}

func isNameRune(r rune) bool {
	return r == '_' || r >= '0' && r <= '9' || r >= 'a' && r <= 'z' || r >= 0x80
}

// AuthorOf is who wrote a comment, or nobody when it is gone.
func (s *Service) AuthorOf(ctx context.Context, orgID, id string) string {
	var a string
	_ = s.db.QueryRow(ctx, `SELECT author_id::text FROM document_comments WHERE id=$1 AND org_id=$2 AND deleted_at IS NULL`, id, orgID).Scan(&a)
	return a
}

// DocTitle is the name of the document a comment sits on, for the line a notification shows.
func (s *Service) DocTitle(ctx context.Context, orgID, docID string) string {
	var t string
	_ = s.db.QueryRow(ctx, `SELECT title FROM documents WHERE id=$1 AND org_id=$2`, docID, orgID).Scan(&t)
	if strings.TrimSpace(t) == "" {
		return "a document"
	}
	return t
}

// NewParams is what a new comment needs. A reply names its thread's root in ParentID and takes the root's anchor.
type NewParams struct {
	AnchorKind string
	Anchor     json.RawMessage
	ParentID   string
	Body       string
	AssigneeID string
}

func (s *Service) changed(docID string) {
	if s.hub != nil {
		s.hub.Publish(realtime.DocTopic(docID), realtime.Event{Name: "collab", Data: `{"comments":1}`})
	}
}

// Create adds a thread or a reply.
func (s *Service) Create(ctx context.Context, orgID string, actor core.Subjects, docID string, p NewParams) (*Comment, error) {
	if err := s.canComment(ctx, actor, docID); err != nil {
		return nil, err
	}
	body := strings.TrimSpace(p.Body)
	if body == "" || len(body) > 20000 {
		return nil, ErrBad
	}
	me := actor.Principal()
	id := uuid.NewString()
	kind, anchor := p.AnchorKind, []byte(p.Anchor)
	var parent *string
	if p.ParentID != "" {
		var pk string
		var pa []byte
		var pp *string
		err := s.db.QueryRow(ctx, `SELECT anchor_kind, anchor, parent_id::text FROM document_comments WHERE id=$1 AND document_id=$2 AND org_id=$3 AND deleted_at IS NULL`, p.ParentID, docID, orgID).Scan(&pk, &pa, &pp)
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, ErrNotFound
		}
		if err != nil {
			return nil, err
		}
		root := p.ParentID
		if pp != nil {
			root = *pp // a reply to a reply goes on the thread
		}
		parent, kind, anchor = &root, pk, pa
	} else {
		if kind != KindDoc && kind != KindSlide && kind != KindSheet {
			return nil, ErrBad
		}
		if len(anchor) == 0 || !json.Valid(anchor) {
			anchor = []byte(`{}`)
		}
	}
	var assignee *string
	if p.AssigneeID != "" {
		assignee = &p.AssigneeID
	}
	if _, err := s.db.Exec(ctx, `INSERT INTO document_comments (id, org_id, document_id, anchor_kind, anchor, parent_id, author_id, body, assignee_id) VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9)`,
		id, orgID, docID, kind, anchor, parent, me, body, assignee); err != nil {
		return nil, err
	}
	s.changed(docID)
	return s.one(ctx, orgID, id)
}

func (s *Service) one(ctx context.Context, orgID, id string) (*Comment, error) {
	c, err := scan(s.db.QueryRow(ctx, `SELECT `+cols+from+` WHERE c.id=$1 AND c.org_id=$2 AND c.deleted_at IS NULL`, id, orgID))
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, ErrNotFound
	}
	if c != nil {
		c.Reactions = []Reaction{}
	}
	return c, err
}

// load finds a comment and checks the actor may comment on its document.
func (s *Service) load(ctx context.Context, orgID string, actor core.Subjects, docID, id string) (*Comment, error) {
	if err := s.canComment(ctx, actor, docID); err != nil {
		return nil, err
	}
	c, err := s.one(ctx, orgID, id)
	if err != nil || c.DocumentID != docID {
		return nil, ErrNotFound
	}
	return c, nil
}

// Resolve closes a thread and Reopen opens it again. Anyone who may comment may do either, as in Google Docs.
func (s *Service) Resolve(ctx context.Context, orgID string, actor core.Subjects, docID, id string, resolved bool) (*Comment, error) {
	c, err := s.load(ctx, orgID, actor, docID, id)
	if err != nil {
		return nil, err
	}
	root := id
	if c.ParentID != nil {
		root = *c.ParentID
	}
	if resolved {
		_, err = s.db.Exec(ctx, `UPDATE document_comments SET resolved_at=now(), resolved_by=$2, updated_at=now() WHERE id=$1`, root, actor.Principal())
	} else {
		_, err = s.db.Exec(ctx, `UPDATE document_comments SET resolved_at=NULL, resolved_by=NULL, updated_at=now() WHERE id=$1`, root)
	}
	if err != nil {
		return nil, err
	}
	s.changed(docID)
	return s.one(ctx, orgID, root)
}

// Assign gives a thread to a person, or takes the assignment off when assignee is empty.
func (s *Service) Assign(ctx context.Context, orgID string, actor core.Subjects, docID, id, assignee string) (*Comment, error) {
	c, err := s.load(ctx, orgID, actor, docID, id)
	if err != nil {
		return nil, err
	}
	root := id
	if c.ParentID != nil {
		root = *c.ParentID
	}
	var a *string
	if assignee != "" {
		a = &assignee
	}
	if _, err := s.db.Exec(ctx, `UPDATE document_comments SET assignee_id=$2, updated_at=now() WHERE id=$1`, root, a); err != nil {
		return nil, err
	}
	s.changed(docID)
	return s.one(ctx, orgID, root)
}

// Edit changes a comment's words; only its author may.
func (s *Service) Edit(ctx context.Context, orgID string, actor core.Subjects, docID, id, body string) (*Comment, error) {
	c, err := s.load(ctx, orgID, actor, docID, id)
	if err != nil {
		return nil, err
	}
	if c.AuthorID != actor.Principal() {
		return nil, ErrForbidden
	}
	body = strings.TrimSpace(body)
	if body == "" || len(body) > 20000 {
		return nil, ErrBad
	}
	if _, err := s.db.Exec(ctx, `UPDATE document_comments SET body=$2, updated_at=now() WHERE id=$1`, id, body); err != nil {
		return nil, err
	}
	s.changed(docID)
	return s.one(ctx, orgID, id)
}

// Delete removes a comment (a root takes its replies with it). Its author may, and so may anyone who can edit the document. It is
// archived, not erased, like everything in Hearth: deleted_at is set and the row stays.
func (s *Service) Delete(ctx context.Context, orgID string, actor core.Subjects, docID, id string) error {
	c, err := s.load(ctx, orgID, actor, docID, id)
	if err != nil {
		return err
	}
	if c.AuthorID != actor.Principal() {
		if err := s.az.Require(ctx, actor, docRef(docID), core.AccessEdit); err != nil {
			return ErrForbidden
		}
	}
	if _, err := s.db.Exec(ctx, `UPDATE document_comments SET deleted_at=now() WHERE id=$1 OR parent_id=$1`, id); err != nil {
		return err
	}
	s.changed(docID)
	return nil
}

// Person is somebody a thread can be given to.
type Person struct {
	ID   string `json:"id"`
	Name string `json:"name"`
}

// People are the people of the organization who can be named as an assignee.
func (s *Service) People(ctx context.Context, orgID string, actor core.Subjects, docID string) ([]Person, error) {
	if err := s.canView(ctx, actor, docID); err != nil {
		return nil, err
	}
	rows, err := s.db.Query(ctx, `SELECT id::text, display_name FROM principals WHERE org_id=$1 AND kind='user' AND coalesce(display_name,'') <> '' ORDER BY display_name LIMIT 500`, orgID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Person{}
	for rows.Next() {
		var p Person
		if err := rows.Scan(&p.ID, &p.Name); err != nil {
			return nil, err
		}
		out = append(out, p)
	}
	return out, rows.Err()
}

// Follow moves the comments pinned to cells of one tab along with the rows or columns an edit inserts or deletes, inside
// that edit's transaction. A comment whose cell is deleted keeps its thread and loses its cell (cell is empty and gone
// holds where it was), so the conversation is never lost with the row.
func (s *Service) Follow(ctx context.Context, tx pgx.Tx, docID, tab string, row, del bool, at, n int, shift func(addr string, row, del bool, at, n int) (string, bool)) error {
	rows, err := tx.Query(ctx, `SELECT id::text, anchor FROM document_comments WHERE document_id=$1 AND anchor_kind=$2 AND deleted_at IS NULL`, docID, KindSheet)
	if err != nil {
		return err
	}
	type upd struct {
		id     string
		anchor []byte
	}
	var todo []upd
	for rows.Next() {
		var id string
		var raw []byte
		if err := rows.Scan(&id, &raw); err != nil {
			rows.Close()
			return err
		}
		var a map[string]any
		if json.Unmarshal(raw, &a) != nil {
			continue
		}
		at0, _ := a["tab"].(string)
		cell, _ := a["cell"].(string)
		if at0 != tab || cell == "" {
			continue
		}
		next, ok := shift(cell, row, del, at, n)
		if ok && next == cell {
			continue
		}
		if ok {
			a["cell"] = next
		} else {
			a["cell"] = ""
			a["gone"] = cell
		}
		b, _ := json.Marshal(a)
		todo = append(todo, upd{id, b})
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return err
	}
	for _, u := range todo {
		if _, err := tx.Exec(ctx, `UPDATE document_comments SET anchor=$2 WHERE id=$1`, u.id, u.anchor); err != nil {
			return err
		}
	}
	if len(todo) > 0 {
		s.changed(docID)
	}
	return nil
}
