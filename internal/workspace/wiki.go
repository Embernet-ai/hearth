package workspace

import (
	"context"
	"fmt"
	"regexp"
	"strings"
	"time"
	"unicode"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
)

// WikiPage is a page of the team wiki.
type WikiPage struct {
	ID        string
	ParentID  string
	Slug      string
	Title     string
	Body      string
	Position  int
	Published bool
	Version   int
	UpdatedBy string
	UpdatedAt time.Time
	Archived  bool
}

// WikiRevision is one saved version of a page.
type WikiRevision struct {
	Version  int
	Title    string
	Body     string
	EditedBy string
	EditedAt time.Time
}

var wikiSlugRE = regexp.MustCompile(`^[a-z0-9][a-z0-9-]{0,80}$`)

// Slugify turns a title into a page address.
func Slugify(title string) string {
	var b strings.Builder
	dash := false
	for _, r := range strings.ToLower(title) {
		switch {
		case r < unicode.MaxASCII && (unicode.IsLetter(r) || unicode.IsDigit(r)):
			b.WriteRune(r)
			dash = false
		case !dash && b.Len() > 0:
			b.WriteByte('-')
			dash = true
		}
	}
	s := strings.Trim(b.String(), "-")
	if len(s) > 80 {
		s = strings.Trim(s[:80], "-")
	}
	return s
}

// WikiInput is what a person fills in to write a page.
type WikiInput struct {
	Title     string
	Slug      string
	Body      string
	ParentID  string
	Position  int
	Published bool
}

const selectWiki = `SELECT w.id::text, coalesce(w.parent_id::text,''), w.slug, w.title, w.body, w.position, w.published, w.version,
	coalesce(u.display_name,''), w.updated_at, w.archived_at IS NOT NULL FROM wiki_pages w LEFT JOIN principals u ON u.id=w.updated_by`

func scanWiki(rows pgx.Rows) ([]WikiPage, error) {
	defer rows.Close()
	var out []WikiPage
	for rows.Next() {
		var p WikiPage
		if err := rows.Scan(&p.ID, &p.ParentID, &p.Slug, &p.Title, &p.Body, &p.Position, &p.Published, &p.Version, &p.UpdatedBy, &p.UpdatedAt, &p.Archived); err != nil {
			return nil, err
		}
		out = append(out, p)
	}
	return out, rows.Err()
}

// WikiTree lists every page of the wiki, in tree order by position then title. Archived pages come only when asked for.
func (s *Service) WikiTree(ctx context.Context, orgID string, withArchived bool) ([]WikiPage, error) {
	q := selectWiki + ` WHERE w.org_id=$1`
	if !withArchived {
		q += ` AND w.archived_at IS NULL`
	}
	rows, err := s.db.Query(ctx, q+` ORDER BY w.position, lower(w.title)`, orgID)
	if err != nil {
		return nil, fmt.Errorf("workspace: wiki: %w", err)
	}
	return scanWiki(rows)
}

// WikiPageBySlug reads one page. Archived pages are read only when asked for.
func (s *Service) WikiPageBySlug(ctx context.Context, orgID, slug string, withArchived bool) (*WikiPage, error) {
	q := selectWiki + ` WHERE w.org_id=$1 AND w.slug=$2`
	if !withArchived {
		q += ` AND w.archived_at IS NULL`
	}
	rows, err := s.db.Query(ctx, q+` ORDER BY w.archived_at NULLS FIRST LIMIT 1`, orgID, strings.ToLower(slug))
	if err != nil {
		return nil, err
	}
	ps, err := scanWiki(rows)
	if err != nil {
		return nil, err
	}
	if len(ps) == 0 {
		return nil, ErrNotFound
	}
	return &ps[0], nil
}

// PublishedWikiPage reads a published page by its id, for the public team site. Nothing else is reachable this way.
func (s *Service) PublishedWikiPage(ctx context.Context, id string) (*WikiPage, error) {
	rows, err := s.db.Query(ctx, selectWiki+` WHERE w.id::text=$1 AND w.published AND w.archived_at IS NULL`, id)
	if err != nil {
		return nil, err
	}
	ps, err := scanWiki(rows)
	if err != nil {
		return nil, err
	}
	if len(ps) == 0 {
		return nil, ErrNotFound
	}
	return &ps[0], nil
}

// PublishedChildren lists the published pages under a page, for the public site's navigation.
func (s *Service) PublishedChildren(ctx context.Context, id string) ([]WikiPage, error) {
	rows, err := s.db.Query(ctx, selectWiki+` WHERE w.parent_id::text=$1 AND w.published AND w.archived_at IS NULL ORDER BY w.position, lower(w.title)`, id)
	if err != nil {
		return nil, err
	}
	return scanWiki(rows)
}

func (s *Service) checkParent(ctx context.Context, tx pgx.Tx, orgID, id, parent string) error {
	if parent == "" {
		return nil
	}
	if parent == id {
		return invalid("a page cannot be under itself")
	}
	// Walk up from the parent: the page being moved must not be one of its ancestors.
	var cyc bool
	err := tx.QueryRow(ctx, `WITH RECURSIVE up(id, parent_id) AS (
		SELECT id, parent_id FROM wiki_pages WHERE id=$1::uuid AND org_id=$2
		UNION ALL SELECT w.id, w.parent_id FROM wiki_pages w JOIN up ON w.id = up.parent_id)
		SELECT count(*) = 0 OR coalesce(bool_or(id::text = $3), false) FROM up`, parent, orgID, id).Scan(&cyc)
	if err != nil {
		return invalid("that parent page does not exist")
	}
	if cyc {
		return invalid("that parent page does not exist, or is under this page")
	}
	return nil
}

// CreateWikiPage writes a new page. Any signed-in person may.
func (s *Service) CreateWikiPage(ctx context.Context, orgID, actor string, in WikiInput) (*WikiPage, error) {
	in.Title = clean(in.Title)
	if in.Title == "" {
		return nil, invalid("a page needs a title")
	}
	if in.Slug == "" {
		in.Slug = Slugify(in.Title)
	}
	in.Slug = strings.ToLower(clean(in.Slug))
	if !wikiSlugRE.MatchString(in.Slug) {
		return nil, invalid("the address is letters, numbers and dashes")
	}
	id := uuid.NewString()
	err := s.tx(ctx, func(tx pgx.Tx) error {
		if err := s.checkParent(ctx, tx, orgID, id, in.ParentID); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `INSERT INTO wiki_pages (id, org_id, parent_id, slug, title, body, position, published, created_by, updated_by)
			VALUES ($1,$2,nullif($3,'')::uuid,$4,$5,$6,$7,$8,$9,$9)`, id, orgID, in.ParentID, in.Slug, in.Title, in.Body, in.Position, in.Published, actor); err != nil {
			return conflictOr(err, "a page with that address exists")
		}
		if _, err := tx.Exec(ctx, `INSERT INTO wiki_revisions (page_id, version, title, body, edited_by) VALUES ($1,1,$2,$3,$4)`, id, in.Title, in.Body, actor); err != nil {
			return err
		}
		return record(ctx, tx, orgID, actor, "wiki.create", "wiki_page", id, map[string]any{"slug": in.Slug})
	})
	if err != nil {
		return nil, err
	}
	return s.wikiByID(ctx, orgID, id)
}

func (s *Service) wikiByID(ctx context.Context, orgID, id string) (*WikiPage, error) {
	rows, err := s.db.Query(ctx, selectWiki+` WHERE w.org_id=$1 AND w.id::text=$2`, orgID, id)
	if err != nil {
		return nil, err
	}
	ps, err := scanWiki(rows)
	if err != nil || len(ps) == 0 {
		if err == nil {
			err = ErrNotFound
		}
		return nil, err
	}
	return &ps[0], nil
}

// UpdateWikiPage saves a page and keeps the old version. version is the one the editor started from: if somebody saved since, it
// is refused with ErrConflict so nobody's words are lost.
func (s *Service) UpdateWikiPage(ctx context.Context, orgID, actor, id string, version int, in WikiInput) (*WikiPage, error) {
	in.Title = clean(in.Title)
	if in.Title == "" {
		return nil, invalid("a page needs a title")
	}
	err := s.tx(ctx, func(tx pgx.Tx) error {
		if err := s.checkParent(ctx, tx, orgID, id, in.ParentID); err != nil {
			return err
		}
		var next int
		err := tx.QueryRow(ctx, `UPDATE wiki_pages SET title=$4, body=$5, parent_id=nullif($6,'')::uuid, position=$7, published=$8, version=version+1,
			updated_by=$9, updated_at=now() WHERE id=$1::uuid AND org_id=$2 AND version=$3 AND archived_at IS NULL RETURNING version`,
			id, orgID, version, in.Title, in.Body, in.ParentID, in.Position, in.Published, actor).Scan(&next)
		if err == pgx.ErrNoRows {
			var n int
			if e := tx.QueryRow(ctx, `SELECT count(*) FROM wiki_pages WHERE id=$1::uuid AND org_id=$2 AND archived_at IS NULL`, id, orgID).Scan(&n); e == nil && n == 1 {
				return fmt.Errorf("%w: somebody saved this page since you opened it", ErrConflict)
			}
			return ErrNotFound
		}
		if err != nil {
			return invalidID(err)
		}
		if _, err := tx.Exec(ctx, `INSERT INTO wiki_revisions (page_id, version, title, body, edited_by) VALUES ($1::uuid,$2,$3,$4,$5)`, id, next, in.Title, in.Body, actor); err != nil {
			return err
		}
		return record(ctx, tx, orgID, actor, "wiki.update", "wiki_page", id, map[string]any{"version": next})
	})
	if err != nil {
		return nil, err
	}
	return s.wikiByID(ctx, orgID, id)
}

// SetWikiArchived archives a page (it leaves the tree and its public address stops answering) or restores it. Children stay where
// they are and show at the top of the tree until their parent comes back.
func (s *Service) SetWikiArchived(ctx context.Context, orgID, actor, id string, archived bool) error {
	return s.tx(ctx, func(tx pgx.Tx) error {
		q, action := `UPDATE wiki_pages SET archived_at=NULL, archived_by=NULL WHERE id=$1::uuid AND org_id=$2 AND archived_at IS NOT NULL`, "wiki.restore"
		if archived {
			q, action = `UPDATE wiki_pages SET archived_at=now(), archived_by=$3::uuid WHERE id=$1::uuid AND org_id=$2 AND archived_at IS NULL`, "wiki.archive"
		}
		args := []any{id, orgID}
		if archived {
			args = append(args, actor)
		}
		tag, err := tx.Exec(ctx, q, args...)
		if err != nil {
			return conflictOr(invalidID(err), "a page with that address exists")
		}
		if tag.RowsAffected() == 0 {
			return ErrNotFound
		}
		return record(ctx, tx, orgID, actor, action, "wiki_page", id, nil)
	})
}

// WikiHistory lists a page's saved versions, newest first.
func (s *Service) WikiHistory(ctx context.Context, orgID, id string) ([]WikiRevision, error) {
	rows, err := s.db.Query(ctx, `SELECT r.version, r.title, r.body, coalesce(u.display_name,''), r.edited_at FROM wiki_revisions r
		JOIN wiki_pages w ON w.id=r.page_id LEFT JOIN principals u ON u.id=r.edited_by WHERE w.org_id=$1 AND w.id::text=$2 ORDER BY r.version DESC`, orgID, id)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []WikiRevision
	for rows.Next() {
		var r WikiRevision
		if err := rows.Scan(&r.Version, &r.Title, &r.Body, &r.EditedBy, &r.EditedAt); err != nil {
			return nil, err
		}
		out = append(out, r)
	}
	return out, rows.Err()
}
