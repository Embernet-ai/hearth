package scripting

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"sort"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

// Errors the pages turn into messages.
var (
	ErrNotFound = errors.New("scripting: not found")
	ErrStale    = errors.New("scripting: the project changed since you opened it")
	ErrBad      = errors.New("scripting: bad request")
)

// Store keeps projects, grants, runs and triggers.
type Store struct{ db *pgxpool.Pool }

// NewStore is the store over a pool.
func NewStore(db *pgxpool.Pool) *Store { return &Store{db: db} }

// Project is the scripts of one document.
type Project struct {
	ID         string    `json:"id"`
	OrgID      string    `json:"-"`
	DocumentID string    `json:"documentId"`
	Version    int       `json:"version"`
	Files      []File    `json:"files"`
	UpdatedAt  time.Time `json:"updatedAt"`
	UpdatedBy  string    `json:"updatedBy"`
}

var fileName = regexp.MustCompile(`^[A-Za-z0-9_][A-Za-z0-9_. -]{0,78}\.(js|gs)$`)

// ValidFiles checks a project's files: names, count, size.
func ValidFiles(files []File) error {
	if len(files) == 0 || len(files) > 40 {
		return fmt.Errorf("%w: a project has 1 to 40 files", ErrBad)
	}
	seen := map[string]bool{}
	total := 0
	for _, f := range files {
		if !fileName.MatchString(f.Name) {
			return fmt.Errorf("%w: %q is not a file name (letters, digits, dot, ending .js)", ErrBad, f.Name)
		}
		if seen[strings.ToLower(f.Name)] {
			return fmt.Errorf("%w: two files are named %q", ErrBad, f.Name)
		}
		seen[strings.ToLower(f.Name)] = true
		total += len(f.Code)
	}
	if total > LimitsMenu.MaxSource {
		return fmt.Errorf("%w: the project is larger than 1 MB", ErrBad)
	}
	return nil
}

// Project reads the project of a document, or ErrNotFound when it has none.
func (s *Store) Project(ctx context.Context, orgID, docID string) (*Project, error) {
	p := &Project{OrgID: orgID, DocumentID: docID}
	err := s.db.QueryRow(ctx, `SELECT id, version, updated_at, updated_by FROM script_projects WHERE org_id=$1 AND document_id=$2`, orgID, docID).
		Scan(&p.ID, &p.Version, &p.UpdatedAt, &p.UpdatedBy)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	rows, err := s.db.Query(ctx, `SELECT name, code FROM script_files WHERE project_id=$1 ORDER BY position, name`, p.ID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var f File
		if err := rows.Scan(&f.Name, &f.Code); err != nil {
			return nil, err
		}
		p.Files = append(p.Files, f)
	}
	return p, rows.Err()
}

// Save writes a project's files. A project that does not exist yet is made (version must be 0); one that does is replaced only when version
// is the one the editor opened, so two people never silently overwrite each other.
func (s *Store) Save(ctx context.Context, orgID, docID, actor string, version int, files []File) (*Project, error) {
	if err := ValidFiles(files); err != nil {
		return nil, err
	}
	tx, err := s.db.Begin(ctx)
	if err != nil {
		return nil, err
	}
	defer func() { _ = tx.Rollback(ctx) }()
	var id string
	var cur int
	err = tx.QueryRow(ctx, `SELECT id, version FROM script_projects WHERE org_id=$1 AND document_id=$2 FOR UPDATE`, orgID, docID).Scan(&id, &cur)
	switch {
	case errors.Is(err, pgx.ErrNoRows):
		if version != 0 {
			return nil, ErrStale
		}
		if err := tx.QueryRow(ctx, `INSERT INTO script_projects (org_id, document_id, created_by, updated_by) VALUES ($1,$2,$3,$3) RETURNING id`, orgID, docID, actor).Scan(&id); err != nil {
			return nil, err
		}
	case err != nil:
		return nil, err
	default:
		if cur != version {
			return nil, ErrStale
		}
		if _, err := tx.Exec(ctx, `UPDATE script_projects SET version=version+1, updated_by=$2, updated_at=now() WHERE id=$1`, id, actor); err != nil {
			return nil, err
		}
		if _, err := tx.Exec(ctx, `DELETE FROM script_files WHERE project_id=$1`, id); err != nil {
			return nil, err
		}
	}
	for i, f := range files {
		if _, err := tx.Exec(ctx, `INSERT INTO script_files (project_id, name, code, position) VALUES ($1,$2,$3,$4)`, id, f.Name, f.Code, i); err != nil {
			return nil, err
		}
	}
	if err := tx.Commit(ctx); err != nil {
		return nil, err
	}
	return s.Project(ctx, orgID, docID)
}

// Grants are the scopes one person gave a project.
func (s *Store) Grants(ctx context.Context, projectID, principal string) (map[string]bool, error) {
	rows, err := s.db.Query(ctx, `SELECT scope FROM script_grants WHERE project_id=$1 AND principal_id=$2`, projectID, principal)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	g := map[string]bool{}
	for rows.Next() {
		var sc string
		if err := rows.Scan(&sc); err != nil {
			return nil, err
		}
		g[sc] = true
	}
	return g, rows.Err()
}

// SetGrants makes the person's grants for a project exactly scopes: new ones are added, the rest removed.
func (s *Store) SetGrants(ctx context.Context, projectID, principal string, scopes []string) error {
	if scopes == nil {
		scopes = []string{} // a nil slice is NULL to the database, and NOT (x = ANY(NULL)) removes nothing
	}
	for _, sc := range scopes {
		if !ValidScope(sc) {
			return fmt.Errorf("%w: %q is not a scope", ErrBad, sc)
		}
	}
	tx, err := s.db.Begin(ctx)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback(ctx) }()
	if _, err := tx.Exec(ctx, `DELETE FROM script_grants WHERE project_id=$1 AND principal_id=$2 AND NOT (scope = ANY($3))`, projectID, principal, scopes); err != nil {
		return err
	}
	for _, sc := range scopes {
		if _, err := tx.Exec(ctx, `INSERT INTO script_grants (project_id, principal_id, scope) VALUES ($1,$2,$3) ON CONFLICT DO NOTHING`, projectID, principal, sc); err != nil {
			return err
		}
	}
	return tx.Commit(ctx)
}

// RunRow is one kept run.
type RunRow struct {
	ID         int64     `json:"id"`
	Function   string    `json:"function"`
	Source     string    `json:"source"`
	OK         bool      `json:"ok"`
	ErrorKind  string    `json:"errorKind,omitempty"`
	ErrorText  string    `json:"errorText,omitempty"`
	DurationMS int       `json:"durationMs"`
	Calls      int       `json:"calls"`
	Logs       []Log     `json:"logs"`
	By         string    `json:"by"`
	At         time.Time `json:"at"`
}

// RecordRun keeps a run.
func (s *Store) RecordRun(ctx context.Context, orgID, projectID, addonID, docID, principal, function, source string, r Result) error {
	logs := r.Logs
	if logs == nil {
		logs = []Log{}
	}
	lj, _ := json.Marshal(logs)
	var ek, et string
	if r.Err != nil {
		ek, et = r.Err.Kind, r.Err.Message
	}
	_, err := s.db.Exec(ctx, `INSERT INTO script_runs (org_id, project_id, addon_id, document_id, principal_id, function, source, ok, error_kind, error_text, duration_ms, calls, logs)
		VALUES ($1, NULLIF($2,'')::uuid, NULLIF($3,'')::uuid, NULLIF($4,'')::uuid, NULLIF($5,'')::uuid, $6, $7, $8, $9, $10, $11, $12, $13)`,
		orgID, projectID, addonID, docID, principal, function, source, r.Err == nil, ek, et, int(r.Duration/time.Millisecond), r.Calls, lj)
	return err
}

// Runs lists the most recent runs of a project, newest first.
func (s *Store) Runs(ctx context.Context, projectID string, limit int) ([]RunRow, error) {
	if limit <= 0 || limit > 200 {
		limit = 50
	}
	rows, err := s.db.Query(ctx, `SELECT r.id, r.function, r.source, r.ok, r.error_kind, r.error_text, r.duration_ms, r.calls, r.logs, COALESCE(p.display_name,''), r.created_at
		FROM script_runs r LEFT JOIN principals p ON p.id = r.principal_id WHERE r.project_id=$1 ORDER BY r.id DESC LIMIT $2`, projectID, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []RunRow
	for rows.Next() {
		var r RunRow
		var lj []byte
		if err := rows.Scan(&r.ID, &r.Function, &r.Source, &r.OK, &r.ErrorKind, &r.ErrorText, &r.DurationMS, &r.Calls, &lj, &r.By, &r.At); err != nil {
			return nil, err
		}
		_ = json.Unmarshal(lj, &r.Logs)
		out = append(out, r)
	}
	return out, rows.Err()
}

// StoreGet, StoreSet, StoreDelete and StoreKeys are the script's own small store, kept per owner (the project).
func (s *Store) StoreGet(ctx context.Context, owner, key string) (any, error) {
	var b []byte
	err := s.db.QueryRow(ctx, `SELECT value FROM script_store WHERE owner_id=$1 AND key=$2`, owner, key).Scan(&b)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var v any
	_ = json.Unmarshal(b, &v)
	return v, nil
}

const maxStoreValue = 8 << 10
const maxStoreKeys = 200

func (s *Store) StoreSet(ctx context.Context, owner, key string, v any) error {
	b, err := json.Marshal(v)
	if err != nil || len(b) > maxStoreValue {
		return fmt.Errorf("%w: a stored value is at most 8 KB", ErrBad)
	}
	if key == "" || len(key) > 100 {
		return fmt.Errorf("%w: a key is 1 to 100 characters", ErrBad)
	}
	var n int
	if err := s.db.QueryRow(ctx, `SELECT count(*) FROM script_store WHERE owner_id=$1 AND key<>$2`, owner, key).Scan(&n); err != nil {
		return err
	}
	if n >= maxStoreKeys {
		return fmt.Errorf("%w: a script keeps at most %d keys", ErrBad, maxStoreKeys)
	}
	_, err = s.db.Exec(ctx, `INSERT INTO script_store (owner_id, key, value) VALUES ($1,$2,$3) ON CONFLICT (owner_id, key) DO UPDATE SET value=EXCLUDED.value`, owner, key, b)
	return err
}

func (s *Store) StoreDelete(ctx context.Context, owner, key string) error {
	_, err := s.db.Exec(ctx, `DELETE FROM script_store WHERE owner_id=$1 AND key=$2`, owner, key)
	return err
}

func (s *Store) StoreKeys(ctx context.Context, owner string) ([]string, error) {
	rows, err := s.db.Query(ctx, `SELECT key FROM script_store WHERE owner_id=$1`, owner)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var ks []string
	for rows.Next() {
		var k string
		if err := rows.Scan(&k); err != nil {
			return nil, err
		}
		ks = append(ks, k)
	}
	sort.Strings(ks)
	return ks, rows.Err()
}

// SaveFrame keeps the page a script showed, for the person it was shown to, and returns the id the panel loads it by. Old ones are dropped as new ones come.
func (s *Store) SaveFrame(ctx context.Context, orgID, principal, html string) (string, error) {
	if len(html) > 256<<10 {
		return "", fmt.Errorf("%w: a panel is at most 256 KB", ErrBad)
	}
	_, _ = s.db.Exec(ctx, `DELETE FROM script_frames WHERE expires_at < now()`)
	var id string
	err := s.db.QueryRow(ctx, `INSERT INTO script_frames (org_id, principal_id, html) VALUES ($1,$2,$3) RETURNING id`, orgID, principal, html).Scan(&id)
	return id, err
}

// Frame reads a kept page; only the person it was shown to gets it.
func (s *Store) Frame(ctx context.Context, orgID, principal, id string) (string, error) {
	var html string
	err := s.db.QueryRow(ctx, `SELECT html FROM script_frames WHERE id=$1 AND org_id=$2 AND principal_id=$3 AND expires_at > now()`, id, orgID, principal).Scan(&html)
	if errors.Is(err, pgx.ErrNoRows) {
		return "", ErrNotFound
	}
	return html, err
}

// DB is the pool, for the tests that need to move a clock the product never moves.
func (s *Store) DB() *pgxpool.Pool { return s.db }

// cleanHosts keeps plain host names: lower case, no scheme, no path, at most 20.
func cleanHosts(in []string) []string {
	out := []string{}
	for _, h := range in {
		h = strings.ToLower(strings.TrimSpace(h))
		h = strings.TrimPrefix(strings.TrimPrefix(h, "https://"), "http://")
		if i := strings.IndexAny(h, "/:"); i >= 0 {
			h = h[:i]
		}
		if h != "" && len(h) <= 253 && len(out) < 20 {
			out = append(out, h)
		}
	}
	return out
}

// Hosts are the web hosts a person allowed the project's script to call.
func (s *Store) Hosts(ctx context.Context, projectID, principal string) ([]string, error) {
	var h []string
	err := s.db.QueryRow(ctx, `SELECT hosts FROM script_grants WHERE project_id=$1 AND principal_id=$2 AND scope='fetch'`, projectID, principal).Scan(&h)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, nil
	}
	return h, err
}

// SetHosts records the hosts for the fetch grant, when the person has one.
func (s *Store) SetHosts(ctx context.Context, projectID, principal string, hosts []string) error {
	_, err := s.db.Exec(ctx, `UPDATE script_grants SET hosts=$3 WHERE project_id=$1 AND principal_id=$2 AND scope='fetch'`, projectID, principal, cleanHosts(hosts))
	return err
}
