// Package quicknotes is a person's own notes and checklists, the way Google Keep has them: quick to write, colored, pinned, labeled, with a photo or a
// recording attached, searched, and archived rather than deleted. Only the owner reads or changes a note.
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
)

var (
	ErrNotFound = errors.New("no such note")
	ErrBad      = errors.New("that note is not valid")
)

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
	CreatedAt  time.Time  `json:"created_at"`
	UpdatedAt  time.Time  `json:"updated_at"`
}

// Service reads and writes notes.
type Service struct{ db *pgxpool.Pool }

func New(db *pgxpool.Pool) *Service { return &Service{db: db} }

const cols = `id::text, kind, title, body, color, pinned, labels, files, archived_at, created_at, updated_at`

func scan(r pgx.Row) (*Note, error) {
	var n Note
	var files []byte
	if err := r.Scan(&n.ID, &n.Kind, &n.Title, &n.Body, &n.Color, &n.Pinned, &n.Labels, &files, &n.ArchivedAt, &n.CreatedAt, &n.UpdatedAt); err != nil {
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

// Get reads one of the owner's notes.
func (s *Service) Get(ctx context.Context, orgID, owner, id string) (*Note, error) {
	if _, err := uuid.Parse(id); err != nil {
		return nil, ErrNotFound
	}
	n, err := scan(s.db.QueryRow(ctx, `SELECT `+cols+` FROM quick_notes WHERE id=$1 AND org_id=$2 AND owner_id=$3`, id, orgID, owner))
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, ErrNotFound
	}
	return n, err
}

// Save replaces a note's words, color and labels.
func (s *Service) Save(ctx context.Context, orgID, owner, id string, p Params) (*Note, error) {
	if err := p.check(); err != nil {
		return nil, err
	}
	ct, err := s.db.Exec(ctx, `UPDATE quick_notes SET kind=$4, title=$5, body=$6, color=$7, labels=$8, updated_at=now() WHERE id=$1 AND org_id=$2 AND owner_id=$3`,
		id, orgID, owner, p.Kind, strings.TrimSpace(p.Title), p.Body, p.Color, p.Labels)
	if err != nil {
		return nil, err
	}
	if ct.RowsAffected() == 0 {
		return nil, ErrNotFound
	}
	return s.Get(ctx, orgID, owner, id)
}

// Pin and Archive flip a note's pin and archive state. Archiving keeps the note; restoring brings it back.
func (s *Service) Pin(ctx context.Context, orgID, owner, id string, pinned bool) (*Note, error) {
	return s.flip(ctx, orgID, owner, id, `pinned=$4`, pinned)
}

func (s *Service) Archive(ctx context.Context, orgID, owner, id string, archived bool) (*Note, error) {
	if archived {
		return s.flip(ctx, orgID, owner, id, `archived_at=CASE WHEN $4 THEN now() END`, true)
	}
	return s.flip(ctx, orgID, owner, id, `archived_at=CASE WHEN $4 THEN now() END`, false)
}

func (s *Service) flip(ctx context.Context, orgID, owner, id, set string, v bool) (*Note, error) {
	ct, err := s.db.Exec(ctx, `UPDATE quick_notes SET `+set+`, updated_at=now() WHERE id=$1 AND org_id=$2 AND owner_id=$3`, id, orgID, owner, v)
	if err != nil {
		return nil, err
	}
	if ct.RowsAffected() == 0 {
		return nil, ErrNotFound
	}
	return s.Get(ctx, orgID, owner, id)
}

// AddFile attaches a stored photo or recording to a note.
func (s *Service) AddFile(ctx context.Context, orgID, owner, id string, f File) (*Note, error) {
	n, err := s.Get(ctx, orgID, owner, id)
	if err != nil {
		return nil, err
	}
	if len(n.Files) >= MaxFiles {
		return nil, ErrBad
	}
	n.Files = append(n.Files, f)
	b, _ := json.Marshal(n.Files)
	if _, err := s.db.Exec(ctx, `UPDATE quick_notes SET files=$4, updated_at=now() WHERE id=$1 AND org_id=$2 AND owner_id=$3`, id, orgID, owner, b); err != nil {
		return nil, err
	}
	return s.Get(ctx, orgID, owner, id)
}

// RemoveFile takes a photo or recording off a note. The stored file stays, as everything in Hearth does.
func (s *Service) RemoveFile(ctx context.Context, orgID, owner, id, fileID string) (*Note, error) {
	n, err := s.Get(ctx, orgID, owner, id)
	if err != nil {
		return nil, err
	}
	keep := []File{}
	for _, f := range n.Files {
		if f.ID != fileID {
			keep = append(keep, f)
		}
	}
	b, _ := json.Marshal(keep)
	if _, err := s.db.Exec(ctx, `UPDATE quick_notes SET files=$4, updated_at=now() WHERE id=$1 AND org_id=$2 AND owner_id=$3`, id, orgID, owner, b); err != nil {
		return nil, err
	}
	return s.Get(ctx, orgID, owner, id)
}

// HasFile says whether the note holds the file, for serving it to its owner.
func (s *Service) HasFile(ctx context.Context, orgID, owner, id, fileID string) bool {
	n, err := s.Get(ctx, orgID, owner, id)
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

// List is the owner's notes: pinned first, newest first. archived picks the archive instead of the live notes; q matches words in the title, body or a label;
// label keeps notes carrying that label.
func (s *Service) List(ctx context.Context, orgID, owner string, archived bool, q, label string) ([]*Note, []string, error) {
	where := `org_id=$1 AND owner_id=$2 AND (archived_at IS NOT NULL) = $3`
	args := []any{orgID, owner, archived}
	if q = strings.TrimSpace(q); q != "" {
		args = append(args, "%"+strings.NewReplacer(`\`, `\\`, `%`, `\%`, `_`, `\_`).Replace(q)+"%")
		where += ` AND (title ILIKE $4 OR body ILIKE $4 OR EXISTS (SELECT 1 FROM unnest(labels) l WHERE l ILIKE $4))`
	}
	if label = strings.TrimSpace(label); label != "" {
		args = append(args, label)
		where += ` AND EXISTS (SELECT 1 FROM unnest(labels) l WHERE lower(l)=lower($` + itoa(len(args)) + `))`
	}
	rows, err := s.db.Query(ctx, `SELECT `+cols+` FROM quick_notes WHERE `+where+` ORDER BY pinned DESC, updated_at DESC LIMIT 500`, args...)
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
	lr, err := s.db.Query(ctx, `SELECT DISTINCT l FROM quick_notes, unnest(labels) l WHERE org_id=$1 AND owner_id=$2 AND archived_at IS NULL ORDER BY l`, orgID, owner)
	if err != nil {
		return nil, nil, err
	}
	defer lr.Close()
	labels := []string{}
	for lr.Next() {
		var l string
		if err := lr.Scan(&l); err != nil {
			return nil, nil, err
		}
		labels = append(labels, l)
	}
	return out, labels, lr.Err()
}

func itoa(n int) string {
	if n < 10 {
		return string(rune('0' + n))
	}
	return itoa(n/10) + string(rune('0'+n%10))
}
