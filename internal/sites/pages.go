package sites

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/Embernet-ai/hearth/internal/core"
)

const pageCols = `p.id::text, p.slug, p.title, p.blocks, p.position, p.kind, p.status, p.summary, p.thumb_file, p.promoted, COALESCE(p.author_id::text,''),
	COALESCE((SELECT COALESCE(NULLIF(a.display_name,''), a.handle::text) FROM principals a WHERE a.id = p.author_id),''), p.published_at, p.updated_at, p.view_count, p.draft`

func scanPage(r pgx.Row, withDraft bool) (*Page, error) {
	var p Page
	var b, d []byte
	if err := r.Scan(&p.ID, &p.Slug, &p.Title, &b, &p.Position, &p.Kind, &p.Status, &p.Summary, &p.Thumb, &p.Promoted, &p.AuthorID, &p.Author, &p.PublishedAt, &p.UpdatedAt, &p.Views, &d); err != nil {
		return nil, err
	}
	p.Blocks = []*Block{}
	_ = json.Unmarshal(b, &p.Blocks)
	FillHTML(p.Blocks)
	if withDraft && len(d) > 0 {
		var dr Draft
		if json.Unmarshal(d, &dr) == nil {
			FillHTML(dr.Blocks)
			p.Draft = &dr
		}
	}
	return &p, nil
}

// social fills in the likes and comments of a list of pages and whether the reader liked each.
func (s *Service) social(ctx context.Context, ps []*Page, me string) {
	if len(ps) == 0 {
		return
	}
	ids := make([]string, len(ps))
	by := map[string]*Page{}
	for i, p := range ps {
		ids[i] = p.ID
		by[p.ID] = p
	}
	if rows, err := s.db.Query(ctx, `SELECT page_id::text, count(*), COALESCE(bool_or(principal_id::text = $2), false) FROM site_page_likes WHERE page_id = ANY($1::uuid[]) GROUP BY page_id`, ids, me); err == nil {
		for rows.Next() {
			var id string
			var n int
			var mine bool
			if rows.Scan(&id, &n, &mine) == nil && by[id] != nil {
				by[id].Likes, by[id].Liked = n, mine
			}
		}
		rows.Close()
	}
	if rows, err := s.db.Query(ctx, `SELECT page_id::text, count(*) FROM site_page_comments WHERE page_id = ANY($1::uuid[]) AND deleted_at IS NULL GROUP BY page_id`, ids); err == nil {
		for rows.Next() {
			var id string
			var n int
			if rows.Scan(&id, &n) == nil && by[id] != nil {
				by[id].Comments = n
			}
		}
		rows.Close()
	}
}

// Page reads one page of a site with its social counts. A reader gets only a page that is live.
func (s *Service) Page(ctx context.Context, siteID, slug, me string, editor bool) (*Page, error) {
	where := `p.site_id=$1 AND p.slug=$2 AND p.archived_at IS NULL`
	if !editor {
		where += ` AND p.status='published'`
	}
	p, err := scanPage(s.db.QueryRow(ctx, `SELECT `+pageCols+` FROM site_pages p WHERE `+where, siteID, slug), editor)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	s.social(ctx, []*Page{p}, me)
	return p, nil
}

// CountView counts a reader opening a page.
func (s *Service) CountView(ctx context.Context, pageID string) {
	_, _ = s.db.Exec(ctx, `UPDATE site_pages SET view_count = view_count + 1 WHERE id=$1`, pageID)
}

// SaveOpts says how a page is saved.
type SaveOpts struct {
	Actor string
	// Owner is true when the actor owns the site, so their change may go live even where the site asks for approval.
	Owner bool
	// Kind is page or news, honoured when the page is new.
	Kind string
	// Status is draft for a page made but not yet shown to readers; empty means live, as pages always were.
	Status string
	// AsDraft keeps the change as an edit not yet live.
	AsDraft bool
	Summary *string
	Thumb   *string
	Promote *bool
	Note    string
}

func cleanStatusKind(o *SaveOpts) error {
	if o.Kind == "" {
		o.Kind = "page"
	}
	if o.Kind != "page" && o.Kind != "news" {
		return ErrBad
	}
	if o.Status != "" && o.Status != "draft" && o.Status != "published" {
		return ErrBad
	}
	return nil
}

// SavePage writes a page's title and blocks, after checking them; a page is made when its address is new to the site. A change goes live at once unless
// the site asks for approval (and the actor does not own it), or the actor asked to keep it as a draft; then it waits.
func (s *Service) SavePage(ctx context.Context, orgID, siteID, slug, title string, blocks []*Block, o SaveOpts) (*Page, error) {
	if !pageRe.MatchString(slug) || strings.TrimSpace(title) == "" || len([]rune(title)) > 120 {
		return nil, ErrBad
	}
	if err := cleanStatusKind(&o); err != nil {
		return nil, err
	}
	clean, err := CleanBlocks(blocks)
	if err != nil {
		return nil, err
	}
	sum, thumb := "", ""
	if o.Summary != nil {
		if sum = strings.TrimSpace(*o.Summary); len([]rune(sum)) > 400 {
			return nil, ErrBad
		}
	}
	if o.Thumb != nil {
		if thumb = strings.TrimSpace(*o.Thumb); thumb != "" && !fileRe.MatchString(thumb) {
			return nil, ErrBad
		}
	}
	site, err := s.site(ctx, orgID, siteID)
	if err != nil {
		return nil, err
	}
	title = strings.TrimSpace(title)
	tx, err := s.db.Begin(ctx)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback(ctx) //nolint:errcheck

	var pid, status, kind string
	var count int
	_ = tx.QueryRow(ctx, `SELECT count(*) FROM site_pages WHERE site_id=$1 AND archived_at IS NULL`, siteID).Scan(&count)
	err = tx.QueryRow(ctx, `SELECT id::text, status, kind FROM site_pages WHERE site_id=$1 AND slug=$2 FOR UPDATE`, siteID, slug).Scan(&pid, &status, &kind)
	fresh := errors.Is(err, pgx.ErrNoRows)
	if err != nil && !fresh {
		return nil, err
	}
	if fresh && count >= MaxPages {
		return nil, ErrBad
	}
	needsApproval := site.RequireApproval && !o.Owner
	goLive := !o.AsDraft && !needsApproval && o.Status != "draft"
	b, _ := json.Marshal(clean)
	author := nilIfEmpty(o.Actor)

	if fresh {
		pid = uuid.NewString()
		st := "published"
		var pubAt any = time.Now()
		if !goLive {
			st, pubAt = "draft", nil
			if needsApproval && !o.AsDraft {
				st = "pending"
			}
		}
		live := b
		var draft any
		if !goLive {
			live = []byte("[]")
			d, _ := json.Marshal(Draft{Title: title, Blocks: clean, Summary: sum, Submitted: st == "pending", Note: o.Note})
			draft = d
		}
		if _, err := tx.Exec(ctx, `INSERT INTO site_pages (id, site_id, slug, title, blocks, position, kind, status, draft, summary, thumb_file, promoted, author_id, published_at)
			VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13,$14)`, pid, siteID, slug, title, live, count, o.Kind, st, draft, sum, thumb, o.Promote != nil && *o.Promote, author, pubAt); err != nil {
			return nil, err
		}
		if goLive {
			if err := addVersion(ctx, tx, pid, title, b, author, o.Note); err != nil {
				return nil, err
			}
		}
	} else if goLive {
		set := `title=$2, blocks=$3, draft=NULL, status='published', archived_at=NULL, updated_at=now(), published_at=COALESCE(published_at, now())`
		args := []any{pid, title, b}
		if o.Summary != nil {
			args = append(args, sum)
			set += `, summary=$` + itoa(len(args))
		}
		if o.Thumb != nil {
			args = append(args, thumb)
			set += `, thumb_file=$` + itoa(len(args))
		}
		if o.Promote != nil {
			args = append(args, *o.Promote)
			set += `, promoted=$` + itoa(len(args))
		}
		if _, err := tx.Exec(ctx, `UPDATE site_pages SET `+set+` WHERE id=$1`, args...); err != nil {
			return nil, err
		}
		if err := addVersion(ctx, tx, pid, title, b, author, o.Note); err != nil {
			return nil, err
		}
	} else {
		submitted := needsApproval && !o.AsDraft
		d, _ := json.Marshal(Draft{Title: title, Blocks: clean, Summary: sum, Submitted: submitted, Note: o.Note})
		st := status
		if st != "published" {
			st = "draft"
			if submitted {
				st = "pending"
			}
		}
		set := `draft=$2, status=$3, archived_at=NULL, updated_at=now()`
		args := []any{pid, d, st}
		if o.Thumb != nil {
			args = append(args, thumb)
			set += `, thumb_file=$` + itoa(len(args))
		}
		if o.Promote != nil {
			args = append(args, *o.Promote)
			set += `, promoted=$` + itoa(len(args))
		}
		if _, err := tx.Exec(ctx, `UPDATE site_pages SET `+set+` WHERE id=$1`, args...); err != nil {
			return nil, err
		}
	}
	if _, err := tx.Exec(ctx, `UPDATE sites SET updated_at=now() WHERE id=$1`, siteID); err != nil {
		return nil, err
	}
	if err := tx.Commit(ctx); err != nil {
		return nil, err
	}
	return s.Page(ctx, siteID, slug, o.Actor, true)
}

func nilIfEmpty(s string) any {
	if s == "" {
		return nil
	}
	return s
}

func addVersion(ctx context.Context, tx pgx.Tx, pageID, title string, blocks []byte, author any, note string) error {
	_, err := tx.Exec(ctx, `INSERT INTO site_page_versions (id, page_id, version, title, blocks, author_id, note)
		VALUES ($1,$2,COALESCE((SELECT max(version) FROM site_page_versions WHERE page_id=$2),0)+1,$3,$4,$5,$6)`, uuid.NewString(), pageID, title, blocks, author, note)
	return err
}

// Publish makes a page's draft the live page. An owner does it at once; anybody else, on a site that asks for approval, submits it instead.
func (s *Service) Publish(ctx context.Context, orgID, siteID, slug, actor string, owner bool) (*Page, error) {
	site, err := s.site(ctx, orgID, siteID)
	if err != nil {
		return nil, err
	}
	p, err := s.Page(ctx, siteID, slug, actor, true)
	if err != nil {
		return nil, err
	}
	if p.Draft == nil && p.Status == "published" {
		return p, nil
	}
	d := p.Draft
	if d == nil {
		d = &Draft{Title: p.Title, Blocks: p.Blocks, Summary: p.Summary}
	}
	if site.RequireApproval && !owner {
		d.Submitted = true
		b, _ := json.Marshal(d)
		st := p.Status
		if st != "published" {
			st = "pending"
		}
		if _, err := s.db.Exec(ctx, `UPDATE site_pages SET draft=$2, status=$3, updated_at=now() WHERE id=$1`, p.ID, b, st); err != nil {
			return nil, err
		}
		return s.Page(ctx, siteID, slug, actor, true)
	}
	return s.goLive(ctx, siteID, p, d, actor, "published")
}

func (s *Service) goLive(ctx context.Context, siteID string, p *Page, d *Draft, actor, note string) (*Page, error) {
	b, _ := json.Marshal(d.Blocks)
	tx, err := s.db.Begin(ctx)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback(ctx) //nolint:errcheck
	if _, err := tx.Exec(ctx, `UPDATE site_pages SET title=$2, blocks=$3, summary=$4, draft=NULL, status='published', updated_at=now(), published_at=COALESCE(published_at, now()) WHERE id=$1`,
		p.ID, d.Title, b, d.Summary); err != nil {
		return nil, err
	}
	if err := addVersion(ctx, tx, p.ID, d.Title, b, nilIfEmpty(actor), note); err != nil {
		return nil, err
	}
	if _, err := tx.Exec(ctx, `UPDATE sites SET updated_at=now() WHERE id=$1`, siteID); err != nil {
		return nil, err
	}
	if err := tx.Commit(ctx); err != nil {
		return nil, err
	}
	return s.Page(ctx, siteID, p.Slug, actor, true)
}

// Decide approves or sends back a page that was submitted. Only an owner does it.
func (s *Service) Decide(ctx context.Context, orgID, siteID, slug, actor string, approve bool, note string) (*Page, error) {
	if _, err := s.site(ctx, orgID, siteID); err != nil {
		return nil, err
	}
	p, err := s.Page(ctx, siteID, slug, actor, true)
	if err != nil {
		return nil, err
	}
	if p.Draft == nil || !p.Draft.Submitted {
		return nil, ErrBad
	}
	if approve {
		return s.goLive(ctx, siteID, p, p.Draft, p.AuthorID, "approved"+noteSuffix(note))
	}
	d := *p.Draft
	d.Submitted, d.Note = false, strings.TrimSpace(note)
	b, _ := json.Marshal(d)
	st := p.Status
	if st == "pending" {
		st = "draft"
	}
	if _, err := s.db.Exec(ctx, `UPDATE site_pages SET draft=$2, status=$3, updated_at=now() WHERE id=$1`, p.ID, b, st); err != nil {
		return nil, err
	}
	return s.Page(ctx, siteID, slug, actor, true)
}

func noteSuffix(n string) string {
	if n = strings.TrimSpace(n); n != "" {
		return ": " + n
	}
	return ""
}

// DiscardDraft drops an edit that was never published; a page that was never live goes away with it, archived.
func (s *Service) DiscardDraft(ctx context.Context, siteID, slug string) error {
	ct, err := s.db.Exec(ctx, `UPDATE site_pages SET draft=NULL, status = CASE WHEN status='published' THEN status ELSE 'draft' END,
		archived_at = CASE WHEN status='published' THEN NULL ELSE now() END, updated_at=now() WHERE site_id=$1 AND slug=$2 AND archived_at IS NULL`, siteID, slug)
	if err != nil {
		return err
	}
	if ct.RowsAffected() == 0 {
		return ErrNotFound
	}
	return nil
}

// ArchivePage takes a page out of the site; the home page cannot go.
func (s *Service) ArchivePage(ctx context.Context, siteID, slug string) error {
	if slug == "home" {
		return ErrBad
	}
	ct, err := s.db.Exec(ctx, `UPDATE site_pages SET archived_at=now() WHERE site_id=$1 AND slug=$2 AND archived_at IS NULL`, siteID, slug)
	if err != nil {
		return err
	}
	if ct.RowsAffected() == 0 {
		return ErrNotFound
	}
	return nil
}

// Promote marks a news post as promoted (shown first) or not.
func (s *Service) Promote(ctx context.Context, siteID, slug string, on bool) error {
	ct, err := s.db.Exec(ctx, `UPDATE site_pages SET promoted=$3 WHERE site_id=$1 AND slug=$2 AND archived_at IS NULL AND kind='news'`, siteID, slug, on)
	if err != nil {
		return err
	}
	if ct.RowsAffected() == 0 {
		return ErrNotFound
	}
	return nil
}

// ---- versions ----------------------------------------------------------------------------------------------------------------------

// Version is one earlier edit of a page.
type Version struct {
	Version   int       `json:"version"`
	Title     string    `json:"title"`
	Author    string    `json:"author"`
	Note      string    `json:"note"`
	CreatedAt time.Time `json:"created_at"`
	Blocks    []*Block  `json:"blocks,omitempty"`
}

// Versions lists a page's edits, newest first.
func (s *Service) Versions(ctx context.Context, siteID, slug string) ([]Version, error) {
	rows, err := s.db.Query(ctx, `SELECT v.version, v.title, COALESCE((SELECT COALESCE(NULLIF(a.display_name,''), a.handle::text) FROM principals a WHERE a.id=v.author_id),''), v.note, v.created_at
		FROM site_page_versions v JOIN site_pages p ON p.id=v.page_id WHERE p.site_id=$1 AND p.slug=$2 ORDER BY v.version DESC LIMIT 100`, siteID, slug)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Version{}
	for rows.Next() {
		var v Version
		if err := rows.Scan(&v.Version, &v.Title, &v.Author, &v.Note, &v.CreatedAt); err != nil {
			return nil, err
		}
		out = append(out, v)
	}
	return out, rows.Err()
}

// VersionOf reads one earlier edit with its blocks.
func (s *Service) VersionOf(ctx context.Context, siteID, slug string, n int) (*Version, error) {
	var v Version
	var b []byte
	err := s.db.QueryRow(ctx, `SELECT v.version, v.title, COALESCE((SELECT COALESCE(NULLIF(a.display_name,''), a.handle::text) FROM principals a WHERE a.id=v.author_id),''), v.note, v.created_at, v.blocks
		FROM site_page_versions v JOIN site_pages p ON p.id=v.page_id WHERE p.site_id=$1 AND p.slug=$2 AND v.version=$3`, siteID, slug, n).Scan(&v.Version, &v.Title, &v.Author, &v.Note, &v.CreatedAt, &b)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	v.Blocks = []*Block{}
	_ = json.Unmarshal(b, &v.Blocks)
	FillHTML(v.Blocks)
	return &v, nil
}

// Restore brings an earlier edit back as the newest one. Nothing is lost: the version it replaces stays in the list.
func (s *Service) Restore(ctx context.Context, orgID, siteID, slug string, n int, o SaveOpts) (*Page, error) {
	v, err := s.VersionOf(ctx, siteID, slug, n)
	if err != nil {
		return nil, err
	}
	cur, err := s.Page(ctx, siteID, slug, o.Actor, true)
	if err != nil {
		return nil, err
	}
	o.Kind = cur.Kind
	o.Note = "restored version " + itoa(n)
	return s.SavePage(ctx, orgID, siteID, slug, v.Title, v.Blocks, o)
}

// ---- news -------------------------------------------------------------------------------------------------------------------------------

// NewsItem is one news post with the site it is on.
type NewsItem struct {
	SiteID    string `json:"site_id"`
	SiteTitle string `json:"site_title"`
	SiteSlug  string `json:"site_slug"`
	*Page
}

// News lists published news posts, newest first, promoted ones leading within a site. scope is site (this site), hub (the hub this site joined, and every
// site that joined it) or org (every site the person may read). Only sites the person may read are asked.
func (s *Service) News(ctx context.Context, orgID string, subjects core.Subjects, siteID, scope string, limit int) ([]*NewsItem, error) {
	if limit < 1 || limit > 50 {
		limit = 10
	}
	var scopeIDs []string
	switch scope {
	case "org":
		all, err := s.List(ctx, orgID, subjects)
		if err != nil {
			return nil, err
		}
		for _, x := range all {
			scopeIDs = append(scopeIDs, x.ID)
		}
	case "hub":
		cur, err := s.site(ctx, orgID, siteID)
		if err != nil {
			return nil, err
		}
		hub := cur.HubID
		if cur.Hub {
			hub = cur.ID
		}
		if hub == "" {
			scopeIDs = []string{siteID}
			break
		}
		all, err := s.List(ctx, orgID, subjects)
		if err != nil {
			return nil, err
		}
		for _, x := range all {
			if x.ID == hub || x.HubID == hub {
				scopeIDs = append(scopeIDs, x.ID)
			}
		}
	default:
		scopeIDs = []string{siteID}
	}
	if len(scopeIDs) == 0 {
		return []*NewsItem{}, nil
	}
	rows, err := s.db.Query(ctx, `SELECT s.id::text, s.title, s.slug, `+pageCols+` FROM site_pages p JOIN sites s ON s.id=p.site_id
		WHERE p.site_id = ANY($1::uuid[]) AND s.org_id=$2 AND s.archived_at IS NULL AND p.kind='news' AND p.status='published' AND p.archived_at IS NULL
		ORDER BY p.promoted DESC, p.published_at DESC LIMIT $3`, scopeIDs, orgID, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []*NewsItem{}
	var pages []*Page
	for rows.Next() {
		var n NewsItem
		var p Page
		var b []byte
		var d []byte
		if err := rows.Scan(&n.SiteID, &n.SiteTitle, &n.SiteSlug, &p.ID, &p.Slug, &p.Title, &b, &p.Position, &p.Kind, &p.Status, &p.Summary, &p.Thumb, &p.Promoted, &p.AuthorID, &p.Author,
			&p.PublishedAt, &p.UpdatedAt, &p.Views, &d); err != nil {
			return nil, err
		}
		p.Blocks = []*Block{}
		n.Page = &p
		out = append(out, &n)
		pages = append(pages, &p)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	s.social(ctx, pages, subjects.Principal())
	return out, nil
}

// ---- likes and comments -------------------------------------------------------------------------------------------------------------

// Comment is one comment on a page or news post.
type Comment struct {
	ID        string    `json:"id"`
	AuthorID  string    `json:"author_id"`
	Author    string    `json:"author"`
	Body      string    `json:"body"`
	CreatedAt time.Time `json:"created_at"`
}

// Like adds or takes back the person's like on a page.
func (s *Service) Like(ctx context.Context, pageID, principal string, on bool) error {
	if on {
		_, err := s.db.Exec(ctx, `INSERT INTO site_page_likes (page_id, principal_id) VALUES ($1,$2) ON CONFLICT DO NOTHING`, pageID, principal)
		return err
	}
	_, err := s.db.Exec(ctx, `DELETE FROM site_page_likes WHERE page_id=$1 AND principal_id=$2`, pageID, principal)
	return err
}

// Comments lists a page's comments, oldest first.
func (s *Service) Comments(ctx context.Context, pageID string) ([]Comment, error) {
	rows, err := s.db.Query(ctx, `SELECT c.id::text, c.author_id::text, COALESCE((SELECT COALESCE(NULLIF(a.display_name,''), a.handle::text) FROM principals a WHERE a.id=c.author_id),''), c.body, c.created_at
		FROM site_page_comments c WHERE c.page_id=$1 AND c.deleted_at IS NULL ORDER BY c.created_at LIMIT 500`, pageID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Comment{}
	for rows.Next() {
		var c Comment
		if err := rows.Scan(&c.ID, &c.AuthorID, &c.Author, &c.Body, &c.CreatedAt); err != nil {
			return nil, err
		}
		out = append(out, c)
	}
	return out, rows.Err()
}

// AddComment writes a comment.
func (s *Service) AddComment(ctx context.Context, pageID, author, body string) error {
	body = strings.TrimSpace(body)
	if body == "" || len(body) > 4000 {
		return ErrBad
	}
	_, err := s.db.Exec(ctx, `INSERT INTO site_page_comments (id, page_id, author_id, body) VALUES ($1,$2,$3,$4)`, uuid.NewString(), pageID, author, body)
	return err
}

// DeleteComment takes a comment off the page (kept, hidden) when it is the person's own or they own the site.
func (s *Service) DeleteComment(ctx context.Context, pageID, id, who string, owner bool) error {
	q := `UPDATE site_page_comments SET deleted_at=now() WHERE id=$1 AND page_id=$2 AND deleted_at IS NULL`
	args := []any{id, pageID}
	if !owner {
		q += ` AND author_id=$3`
		args = append(args, who)
	}
	if _, err := uuid.Parse(id); err != nil {
		return ErrNotFound
	}
	ct, err := s.db.Exec(ctx, q, args...)
	if err != nil {
		return err
	}
	if ct.RowsAffected() == 0 {
		return ErrNotFound
	}
	return nil
}

func itoa(n int) string {
	if n < 10 {
		return string(rune('0' + n))
	}
	return itoa(n/10) + string(rune('0'+n%10))
}
