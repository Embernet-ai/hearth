// Package quicknotes is a person's own notes and checklists, the way Google Keep has them: quick to write, colored, pinned, labeled, with a photo or a
// recording attached, a reminder that can repeat, searched, dragged into an order, shared with people by name, archived and trashed rather than deleted.
// Only the owner changes how a note looks and where it sits; a person it was shared with reads it, or edits its words and attachments.
package quicknotes

import (
	"context"
	"encoding/json"
	"errors"
	"regexp"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/Embernet-ai/hearth/internal/core"
)

var (
	ErrNotFound = errors.New("no such note")
	ErrBad      = errors.New("that note is not valid")
	// ErrOwnerOnly is a change only the person who wrote the note may make.
	ErrOwnerOnly = errors.New("only the owner of a note does that")
)

// Authorizer is the part of Hearth's grants this package uses to share a note.
type Authorizer interface {
	Grant(ctx context.Context, orgID string, ref core.Ref, subject core.Subject, level core.AccessLevel, grantedBy string) error
	Revoke(ctx context.Context, orgID string, ref core.Ref, subject core.Subject, actorID string) error
}

// Colors a note can have. Empty is the plain one.
var Colors = map[string]bool{"": true, "red": true, "orange": true, "yellow": true, "green": true, "teal": true, "blue": true, "purple": true, "pink": true, "gray": true}

const (
	MaxBody   = 20000
	MaxTitle  = 200
	MaxLabels = 10
	MaxFiles  = 12
)

// File is a photo or recording attached to a note, held in Hearth's file store.
type File struct {
	ID   string `json:"id"`
	Name string `json:"name"`
	Type string `json:"type"`
}

// Note is one note or checklist.
type Note struct {
	ID         string     `json:"id"`
	Kind       string     `json:"kind"`
	Title      string     `json:"title"`
	Body       string     `json:"body"`
	Color      string     `json:"color"`
	Pinned     bool       `json:"pinned"`
	Labels     []string   `json:"labels"`
	Files      []File     `json:"files"`
	ArchivedAt *time.Time `json:"archived_at"`
	DeletedAt  *time.Time `json:"deleted_at"`
	ReminderAt *time.Time `json:"reminder_at"`
	Repeat     string     `json:"repeat"`
	Position   *float64   `json:"position"`
	CreatedAt  time.Time  `json:"created_at"`
	UpdatedAt  time.Time  `json:"updated_at"`
	// Role is what the reader is to the note: owner, edit or view. OwnerName is who wrote it, for one shared with the reader. Sharing counts the people
	// the owner shared it with.
	Role      string `json:"role"`
	OwnerID   string `json:"owner_id"`
	OwnerName string `json:"owner_name"`
	Sharing   int    `json:"sharing"`
}

// Service reads and writes notes.
type Service struct {
	db *pgxpool.Pool
	az Authorizer
}

// New makes the service. az shares notes; it may be nil where no note is shared.
func New(db *pgxpool.Pool, az Authorizer) *Service { return &Service{db: db, az: az} }

// roleSQL is the reader's part in a note: owner, or the level of a live grant made to them by name. $3 is the reader.
const roleSQL = `CASE WHEN n.owner_id = $3::uuid THEN 'owner' ELSE COALESCE((SELECT g.level::text FROM grants g WHERE g.entity_type = 'quick_note' AND g.entity_id = n.id
	AND g.subject_key = 'principal:' || $3::text AND (g.expires_at IS NULL OR g.expires_at > now())), '') END`

const cols = `n.id::text, n.kind, n.title, n.body, n.color, n.pinned, n.labels, n.files, n.archived_at, n.deleted_at, n.reminder_at, n.repeat, n.position, n.created_at, n.updated_at,
	n.owner_id::text, COALESCE((SELECT COALESCE(NULLIF(p.display_name,''), p.handle::text) FROM principals p WHERE p.id = n.owner_id),''),
	(SELECT count(*) FROM grants g WHERE g.entity_type = 'quick_note' AND g.entity_id = n.id AND g.subject_key LIKE 'principal:%'), ` + roleSQL

func scan(r pgx.Row) (*Note, error) {
	var n Note
	var files []byte
	if err := r.Scan(&n.ID, &n.Kind, &n.Title, &n.Body, &n.Color, &n.Pinned, &n.Labels, &files, &n.ArchivedAt, &n.DeletedAt, &n.ReminderAt, &n.Repeat, &n.Position, &n.CreatedAt, &n.UpdatedAt,
		&n.OwnerID, &n.OwnerName, &n.Sharing, &n.Role); err != nil {
		return nil, err
	}
	if n.Labels == nil {
		n.Labels = []string{}
	}
	n.Files = []File{}
	_ = json.Unmarshal(files, &n.Files)
	return &n, nil
}

var space = regexp.MustCompile(`\s+`)

// CleanLabels trims, de-duplicates (ignoring case) and limits a list of labels.
func CleanLabels(in []string) []string {
	out := []string{}
	seen := map[string]bool{}
	for _, l := range in {
		l = strings.TrimSpace(space.ReplaceAllString(l, " "))
		if r := []rune(l); len(r) > 40 {
			l = string(r[:40])
		}
		k := strings.ToLower(l)
		if l == "" || seen[k] || len(out) >= MaxLabels {
			continue
		}
		seen[k] = true
		out = append(out, l)
	}
	return out
}

// Params is what a note is made or saved with.
type Params struct {
	Kind   string
	Title  string
	Body   string
	Color  string
	Labels []string
}

func (p *Params) check() error {
	if p.Kind == "" {
		p.Kind = "text"
	}
	if p.Kind != "text" && p.Kind != "list" {
		return ErrBad
	}
	if !Colors[p.Color] || len(p.Body) > MaxBody || len([]rune(p.Title)) > MaxTitle {
		return ErrBad
	}
	if strings.TrimSpace(p.Title) == "" && strings.TrimSpace(p.Body) == "" {
		return ErrBad
	}
	p.Labels = CleanLabels(p.Labels)
	return nil
}

// Create writes a new note for the owner.
func (s *Service) Create(ctx context.Context, orgID, owner string, p Params) (*Note, error) {
	if err := p.check(); err != nil {
		return nil, err
	}
	id := uuid.NewString()
	if _, err := s.db.Exec(ctx, `INSERT INTO quick_notes (id, org_id, owner_id, kind, title, body, color, labels) VALUES ($1,$2,$3,$4,$5,$6,$7,$8)`,
		id, orgID, owner, p.Kind, strings.TrimSpace(p.Title), p.Body, p.Color, p.Labels); err != nil {
		return nil, err
	}
	return s.Get(ctx, orgID, owner, id)
}

// Get reads a note the person wrote or was given.
func (s *Service) Get(ctx context.Context, orgID, me, id string) (*Note, error) {
	if _, err := uuid.Parse(id); err != nil {
		return nil, ErrNotFound
	}
	n, err := scan(s.db.QueryRow(ctx, `SELECT `+cols+` FROM quick_notes n WHERE n.id=$1 AND n.org_id=$2 AND (`+roleSQL+`) <> ''`, id, orgID, me))
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, ErrNotFound
	}
	return n, err
}

func (s *Service) mine(ctx context.Context, orgID, me, id string) (*Note, error) {
	n, err := s.Get(ctx, orgID, me, id)
	if err != nil {
		return nil, err
	}
	if n.Role != "owner" {
		return nil, ErrOwnerOnly
	}
	return n, nil
}

// Save replaces a note's words. The owner also sets its color and labels; a person who may edit a shared note changes its words only.
func (s *Service) Save(ctx context.Context, orgID, me, id string, p Params) (*Note, error) {
	cur, err := s.Get(ctx, orgID, me, id)
	if err != nil {
		return nil, err
	}
	if cur.Role == "view" {
		return nil, ErrOwnerOnly
	}
	if cur.Role != "owner" {
		p.Color, p.Labels = cur.Color, cur.Labels
	}
	if err := p.check(); err != nil {
		return nil, err
	}
	if _, err := s.db.Exec(ctx, `UPDATE quick_notes SET kind=$3, title=$4, body=$5, color=$6, labels=$7, updated_at=now() WHERE id=$1 AND org_id=$2`,
		id, orgID, p.Kind, strings.TrimSpace(p.Title), p.Body, p.Color, p.Labels); err != nil {
		return nil, err
	}
	return s.Get(ctx, orgID, me, id)
}

// Pin, Archive and Trash flip a note's state. Archiving and trashing keep the note; restoring brings it back. They are the owner's.
func (s *Service) Pin(ctx context.Context, orgID, owner, id string, pinned bool) (*Note, error) {
	return s.flip(ctx, orgID, owner, id, `pinned=$4`, pinned)
}

func (s *Service) Archive(ctx context.Context, orgID, owner, id string, archived bool) (*Note, error) {
	return s.flip(ctx, orgID, owner, id, `archived_at=CASE WHEN $4 THEN now() END, deleted_at=NULL`, archived)
}

// Trash moves a note to the trash, or brings it back. The trash keeps it until its owner restores it.
func (s *Service) Trash(ctx context.Context, orgID, owner, id string, trashed bool) (*Note, error) {
	return s.flip(ctx, orgID, owner, id, `deleted_at=CASE WHEN $4 THEN now() END, pinned=CASE WHEN $4 THEN false ELSE pinned END`, trashed)
}

func (s *Service) flip(ctx context.Context, orgID, owner, id, set string, v bool) (*Note, error) {
	if _, err := s.mine(ctx, orgID, owner, id); err != nil {
		return nil, err
	}
	if _, err := s.db.Exec(ctx, `UPDATE quick_notes SET `+set+`, updated_at=now() WHERE id=$1 AND org_id=$2 AND owner_id=$3`, id, orgID, owner, v); err != nil {
		return nil, err
	}
	return s.Get(ctx, orgID, owner, id)
}

// Copy makes another note of the owner's from this one.
func (s *Service) Copy(ctx context.Context, orgID, me, id string) (*Note, error) {
	cur, err := s.Get(ctx, orgID, me, id)
	if err != nil {
		return nil, err
	}
	nid := uuid.NewString()
	fb, _ := json.Marshal(cur.Files)
	if _, err := s.db.Exec(ctx, `INSERT INTO quick_notes (id, org_id, owner_id, kind, title, body, color, labels, files) VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9)`,
		nid, orgID, me, cur.Kind, cur.Title, cur.Body, cur.Color, cur.Labels, fb); err != nil {
		return nil, err
	}
	return s.Get(ctx, orgID, me, nid)
}

// SetReminder sets or clears a note's reminder. repeat is empty, daily, weekly or monthly.
func (s *Service) SetReminder(ctx context.Context, orgID, owner, id string, at *time.Time, repeat string) (*Note, error) {
	if _, err := s.mine(ctx, orgID, owner, id); err != nil {
		return nil, err
	}
	if repeat != "" && repeat != "daily" && repeat != "weekly" && repeat != "monthly" {
		return nil, ErrBad
	}
	if at == nil {
		repeat = ""
	}
	if _, err := s.db.Exec(ctx, `UPDATE quick_notes SET reminder_at=$4, repeat=$5, reminder_notified_at=NULL, updated_at=now() WHERE id=$1 AND org_id=$2 AND owner_id=$3`, id, orgID, owner, at, repeat); err != nil {
		return nil, err
	}
	return s.Get(ctx, orgID, owner, id)
}

// Move puts a note where its owner dragged it: pos is the place it sorts to, between its neighbours, higher first.
func (s *Service) Move(ctx context.Context, orgID, owner, id string, pos float64) (*Note, error) {
	if _, err := s.mine(ctx, orgID, owner, id); err != nil {
		return nil, err
	}
	if _, err := s.db.Exec(ctx, `UPDATE quick_notes SET position=$4 WHERE id=$1 AND org_id=$2 AND owner_id=$3`, id, orgID, owner, pos); err != nil {
		return nil, err
	}
	return s.Get(ctx, orgID, owner, id)
}

// AddFile attaches a stored photo or recording to a note, for its owner or somebody who may edit it.
func (s *Service) AddFile(ctx context.Context, orgID, me, id string, f File) (*Note, error) {
	n, err := s.Get(ctx, orgID, me, id)
	if err != nil {
		return nil, err
	}
	if n.Role == "view" {
		return nil, ErrOwnerOnly
	}
	if len(n.Files) >= MaxFiles {
		return nil, ErrBad
	}
	n.Files = append(n.Files, f)
	b, _ := json.Marshal(n.Files)
	if _, err := s.db.Exec(ctx, `UPDATE quick_notes SET files=$3, updated_at=now() WHERE id=$1 AND org_id=$2`, id, orgID, b); err != nil {
		return nil, err
	}
	return s.Get(ctx, orgID, me, id)
}

// RemoveFile takes a photo or recording off a note. The stored file stays, as everything in Hearth does.
func (s *Service) RemoveFile(ctx context.Context, orgID, me, id, fileID string) (*Note, error) {
	n, err := s.Get(ctx, orgID, me, id)
	if err != nil {
		return nil, err
	}
	if n.Role == "view" {
		return nil, ErrOwnerOnly
	}
	keep := []File{}
	for _, f := range n.Files {
		if f.ID != fileID {
			keep = append(keep, f)
		}
	}
	b, _ := json.Marshal(keep)
	if _, err := s.db.Exec(ctx, `UPDATE quick_notes SET files=$3, updated_at=now() WHERE id=$1 AND org_id=$2`, id, orgID, b); err != nil {
		return nil, err
	}
	return s.Get(ctx, orgID, me, id)
}

// HasFile says whether the note holds the file and the person may read the note, for serving it.
func (s *Service) HasFile(ctx context.Context, orgID, me, id, fileID string) bool {
	n, err := s.Get(ctx, orgID, me, id)
	if err != nil {
		return false
	}
	for _, f := range n.Files {
		if f.ID == fileID {
			return true
		}
	}
	return false
}

// Views of the list.
const (
	ViewNotes     = "notes"
	ViewReminders = "reminders"
	ViewArchive   = "archive"
	ViewTrash     = "trash"
)

// Label is a label with how many of the owner's live notes carry it.
type Label struct {
	Name  string `json:"name"`
	Count int    `json:"count"`
}

const orderSQL = `ORDER BY n.pinned DESC, COALESCE(n.position, extract(epoch FROM n.updated_at)) DESC, n.updated_at DESC`

// List is the person's notes in a view: their notes and the ones shared with them (notes), the ones with a reminder (reminders), the archive or the trash.
// q matches words in the title, body or a label; label keeps notes carrying that label. Pinned first, then in the order the owner dragged, then newest.
func (s *Service) List(ctx context.Context, orgID, me, view, q, label string) ([]*Note, []Label, error) {
	var where string
	switch view {
	case ViewArchive:
		where = `n.owner_id=$3::uuid AND n.archived_at IS NOT NULL AND n.deleted_at IS NULL`
	case ViewTrash:
		where = `n.owner_id=$3::uuid AND n.deleted_at IS NOT NULL`
	case ViewReminders:
		where = `n.owner_id=$3::uuid AND n.reminder_at IS NOT NULL AND n.archived_at IS NULL AND n.deleted_at IS NULL`
	default:
		where = `(` + roleSQL + `) <> '' AND n.archived_at IS NULL AND n.deleted_at IS NULL`
	}
	where = `n.org_id=$1 AND $2::text = $2::text AND ` + where
	args := []any{orgID, "", me}
	if q = strings.TrimSpace(q); q != "" {
		args = append(args, "%"+strings.NewReplacer(`\`, `\\`, `%`, `\%`, `_`, `\_`).Replace(q)+"%")
		where += ` AND (n.title ILIKE $4 OR n.body ILIKE $4 OR EXISTS (SELECT 1 FROM unnest(n.labels) l WHERE l ILIKE $4))`
	}
	if label = strings.TrimSpace(label); label != "" {
		args = append(args, label)
		where += ` AND EXISTS (SELECT 1 FROM unnest(n.labels) l WHERE lower(l)=lower($` + itoa(len(args)) + `))`
	}
	order := orderSQL
	if view == ViewReminders {
		order = `ORDER BY n.reminder_at`
	}
	rows, err := s.db.Query(ctx, `SELECT `+cols+` FROM quick_notes n WHERE `+where+` `+order+` LIMIT 500`, args...)
	if err != nil {
		return nil, nil, err
	}
	defer rows.Close()
	out := []*Note{}
	for rows.Next() {
		n, err := scan(rows)
		if err != nil {
			return nil, nil, err
		}
		out = append(out, n)
	}
	if err := rows.Err(); err != nil {
		return nil, nil, err
	}
	lr, err := s.db.Query(ctx, `SELECT l, count(*) FROM quick_notes, unnest(labels) l WHERE org_id=$1 AND owner_id=$2 AND archived_at IS NULL AND deleted_at IS NULL GROUP BY l ORDER BY lower(l)`, orgID, me)
	if err != nil {
		return nil, nil, err
	}
	defer lr.Close()
	labels := []Label{}
	for lr.Next() {
		var l Label
		if err := lr.Scan(&l.Name, &l.Count); err != nil {
			return nil, nil, err
		}
		labels = append(labels, l)
	}
	return out, labels, lr.Err()
}

// RenameLabel renames a label on all of the owner's notes; a new name that is empty, or already a label, merges or removes it.
func (s *Service) RenameLabel(ctx context.Context, orgID, owner, from, to string) error {
	from = strings.TrimSpace(from)
	to = strings.TrimSpace(space.ReplaceAllString(to, " "))
	if r := []rune(to); len(r) > 40 {
		to = string(r[:40])
	}
	if from == "" {
		return ErrBad
	}
	rows, err := s.db.Query(ctx, `SELECT id::text, labels FROM quick_notes WHERE org_id=$1 AND owner_id=$2 AND EXISTS (SELECT 1 FROM unnest(labels) l WHERE lower(l)=lower($3))`, orgID, owner, from)
	if err != nil {
		return err
	}
	type row struct {
		id     string
		labels []string
	}
	var todo []row
	for rows.Next() {
		var r row
		if err := rows.Scan(&r.id, &r.labels); err != nil {
			rows.Close()
			return err
		}
		todo = append(todo, r)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return err
	}
	for _, r := range todo {
		next := make([]string, 0, len(r.labels))
		for _, l := range r.labels {
			if strings.EqualFold(l, from) {
				l = to
			}
			next = append(next, l)
		}
		if _, err := s.db.Exec(ctx, `UPDATE quick_notes SET labels=$2, updated_at=now() WHERE id=$1`, r.id, CleanLabels(next)); err != nil {
			return err
		}
	}
	return nil
}

// DeleteLabel takes a label off all of the owner's notes. The notes stay.
func (s *Service) DeleteLabel(ctx context.Context, orgID, owner, label string) error {
	return s.RenameLabel(ctx, orgID, owner, label, "")
}

// ---- sharing ---------------------------------------------------------------------------------------------------------------------------------

// Collaborator is somebody a note was shared with.
type Collaborator struct {
	ID    string `json:"id"`
	Name  string `json:"name"`
	Level string `json:"level"` // view or edit
}

// Collaborators lists who the note was shared with, for its owner.
func (s *Service) Collaborators(ctx context.Context, orgID, owner, id string) ([]Collaborator, error) {
	if _, err := s.mine(ctx, orgID, owner, id); err != nil {
		return nil, err
	}
	rows, err := s.db.Query(ctx, `SELECT p.id::text, COALESCE(NULLIF(p.display_name,''), p.handle::text), g.level::text FROM grants g JOIN principals p ON g.subject_key = 'principal:' || p.id::text
		WHERE g.entity_type='quick_note' AND g.entity_id=$1 AND (g.expires_at IS NULL OR g.expires_at > now()) ORDER BY 2`, id)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Collaborator{}
	for rows.Next() {
		var c Collaborator
		if err := rows.Scan(&c.ID, &c.Name, &c.Level); err != nil {
			return nil, err
		}
		out = append(out, c)
	}
	return out, rows.Err()
}

// Share gives a person of the company the note, to read (view) or edit; an empty level takes it back.
func (s *Service) Share(ctx context.Context, orgID, owner, id, person, level string) error {
	if _, err := s.mine(ctx, orgID, owner, id); err != nil {
		return err
	}
	if s.az == nil || person == owner {
		return ErrBad
	}
	var ok bool
	if err := s.db.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM principals WHERE id=$1 AND org_id=$2 AND kind='user' AND status='active')`, person, orgID).Scan(&ok); err != nil || !ok {
		return ErrBad
	}
	ref := core.Ref{Type: core.EntityQuickNote, ID: id}
	sub := core.Subject{Kind: core.SubjectPrincipal, ID: person}
	if level == "" {
		return s.az.Revoke(ctx, orgID, ref, sub, owner)
	}
	if level != "view" && level != "edit" {
		return ErrBad
	}
	return s.az.Grant(ctx, orgID, ref, sub, core.AccessLevel(level), owner)
}

// ---- search --------------------------------------------------------------------------------------------------------------------------------

// Hit is one note found by the unified search.
type Hit struct {
	ID, Title, Body, Owner string
	Updated                time.Time
}

// Find lists the person's live notes, and the ones shared with them, whose words match.
func (s *Service) Find(ctx context.Context, orgID, me, q string, limit int) ([]Hit, error) {
	q = strings.TrimSpace(q)
	if q == "" {
		return nil, nil
	}
	if limit < 1 || limit > 50 {
		limit = 10
	}
	like := "%" + strings.NewReplacer(`\`, `\\`, `%`, `\%`, `_`, `\_`).Replace(q) + "%"
	rows, err := s.db.Query(ctx, `SELECT n.id::text, n.title, n.body, COALESCE((SELECT COALESCE(NULLIF(p.display_name,''), p.handle::text) FROM principals p WHERE p.id=n.owner_id),''), n.updated_at
		FROM quick_notes n WHERE n.org_id=$1 AND (`+roleSQL+`) <> '' AND n.deleted_at IS NULL AND n.archived_at IS NULL
		AND (n.title ILIKE $2 OR n.body ILIKE $2 OR EXISTS (SELECT 1 FROM unnest(n.labels) l WHERE l ILIKE $2)) ORDER BY n.updated_at DESC LIMIT $4`, orgID, like, me, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Hit
	for rows.Next() {
		var h Hit
		if err := rows.Scan(&h.ID, &h.Title, &h.Body, &h.Owner, &h.Updated); err != nil {
			return nil, err
		}
		out = append(out, h)
	}
	return out, rows.Err()
}

func itoa(n int) string {
	if n < 10 {
		return string(rune('0' + n))
	}
	return itoa(n/10) + string(rune('0'+n%10))
}
