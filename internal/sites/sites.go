// Package sites is a small website a team builds from blocks, the way Google Sites is built: pages of headings, text, pictures, buttons, columns and
// video, with a color and a font, shown to the public at /s/<address> once it is published. The blocks are JSON the server checks and the public page draws
// with every word escaped, so a block can never carry script or markup of its own.
package sites

import (
	"context"
	"encoding/json"
	"errors"
	"net/url"
	"regexp"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

var (
	ErrNotFound = errors.New("no such site")
	ErrBad      = errors.New("that is not valid")
	ErrTaken    = errors.New("that address is taken")
)

const (
	MaxBlocks   = 80
	MaxText     = 8000
	MaxPages    = 30
	MaxColumns  = 3
	maxSiteDeep = 1
)

var (
	slugRe  = regexp.MustCompile(`^[a-z0-9][a-z0-9-]{1,38}[a-z0-9]$`)
	pageRe  = regexp.MustCompile(`^[a-z0-9][a-z0-9-]{0,38}$`)
	colorRe = regexp.MustCompile(`^#[0-9a-fA-F]{6}$`)
	ytRe    = regexp.MustCompile(`^(?:https?://)?(?:www\.|m\.)?(?:youtube\.com/(?:watch\?(?:.*&)?v=|embed/|shorts/)|youtu\.be/)([\w-]{11})`)
	fileRe  = regexp.MustCompile(`^[0-9a-f-]{36}$`)
)

// Fonts a site can use: families every device has, never a font fetched from somebody else's server.
var Fonts = map[string]string{"sans": "system-ui, -apple-system, 'Segoe UI', Roboto, sans-serif", "serif": "Georgia, 'Times New Roman', serif", "mono": "ui-monospace, Menlo, Consolas, monospace"}

// Theme is how a site looks.
type Theme struct {
	Color string `json:"color"` // the accent, #rrggbb
	Font  string `json:"font"`  // a key of Fonts
}

// Block is one piece of a page. Only the fields its Type uses are read.
type Block struct {
	Type  string     `json:"type"` // heading, text, image, button, columns, video, divider
	Text  string     `json:"text,omitempty"`
	Level int        `json:"level,omitempty"` // heading, 1 to 3
	File  string     `json:"file,omitempty"`  // image: a file stored in Hearth
	Alt   string     `json:"alt,omitempty"`
	Label string     `json:"label,omitempty"` // button
	URL   string     `json:"url,omitempty"`   // button, video
	Cols  [][]*Block `json:"cols,omitempty"`  // columns: each column holds heading, text, image, button, video or divider blocks
	Align string     `json:"align,omitempty"` // left, center
}

// CleanBlocks checks a page's blocks and returns them in the shape the server keeps, or ErrBad. Every address must be http, https or mailto, or a page of
// the same site written as a bare page name; nothing else (no javascript: or data: address) gets through.
func CleanBlocks(in []*Block) ([]*Block, error) {
	if len(in) > MaxBlocks {
		return nil, ErrBad
	}
	out := make([]*Block, 0, len(in))
	for _, b := range in {
		c, err := cleanBlock(b, 0)
		if err != nil {
			return nil, err
		}
		out = append(out, c)
	}
	return out, nil
}

// SafeURL says whether an address may be linked: web and mail addresses, or the name of another page of the site.
func SafeURL(u string) bool {
	u = strings.TrimSpace(u)
	if u == "" || len(u) > 1000 {
		return false
	}
	if pageRe.MatchString(u) {
		return true
	}
	p, err := url.Parse(u)
	if err != nil {
		return false
	}
	switch strings.ToLower(p.Scheme) {
	case "http", "https":
		return p.Host != ""
	case "mailto":
		return p.Opaque != ""
	}
	return false
}

func cleanBlock(b *Block, depth int) (*Block, error) {
	if b == nil {
		return nil, ErrBad
	}
	text := func(s string, max int) (string, bool) {
		s = strings.ReplaceAll(s, "\r", "")
		return s, len([]rune(s)) <= max
	}
	c := &Block{Type: b.Type}
	switch b.Type {
	case "heading":
		t, ok := text(strings.TrimSpace(b.Text), 200)
		if !ok || b.Level < 1 || b.Level > 3 {
			return nil, ErrBad
		}
		c.Text, c.Level = t, b.Level
	case "text":
		t, ok := text(b.Text, MaxText)
		if !ok {
			return nil, ErrBad
		}
		c.Text = t
	case "image":
		if !fileRe.MatchString(b.File) {
			return nil, ErrBad
		}
		a, ok := text(strings.TrimSpace(b.Alt), 300)
		if !ok {
			return nil, ErrBad
		}
		c.File, c.Alt = b.File, a
	case "button":
		l, ok := text(strings.TrimSpace(b.Label), 80)
		if !ok || l == "" || !SafeURL(b.URL) {
			return nil, ErrBad
		}
		c.Label, c.URL = l, strings.TrimSpace(b.URL)
	case "video":
		if !ytRe.MatchString(strings.TrimSpace(b.URL)) {
			return nil, ErrBad
		}
		c.URL = strings.TrimSpace(b.URL)
	case "divider":
	case "columns":
		if depth >= maxSiteDeep || len(b.Cols) < 2 || len(b.Cols) > MaxColumns {
			return nil, ErrBad
		}
		for _, col := range b.Cols {
			if len(col) > 20 {
				return nil, ErrBad
			}
			var cc []*Block
			for _, x := range col {
				k, err := cleanBlock(x, depth+1)
				if err != nil {
					return nil, err
				}
				cc = append(cc, k)
			}
			if cc == nil {
				cc = []*Block{}
			}
			c.Cols = append(c.Cols, cc)
		}
	default:
		return nil, ErrBad
	}
	if b.Align == "center" {
		c.Align = "center"
	}
	return c, nil
}

// YouTubeID is the video id in a YouTube address.
func YouTubeID(u string) string {
	if m := ytRe.FindStringSubmatch(strings.TrimSpace(u)); m != nil {
		return m[1]
	}
	return ""
}

// CleanTheme keeps a theme to a color and a font the server knows.
func CleanTheme(t Theme) Theme {
	if !colorRe.MatchString(t.Color) {
		t.Color = "#1a73e8"
	}
	if _, ok := Fonts[t.Font]; !ok {
		t.Font = "sans"
	}
	return t
}

// Site is a site with its pages.
type Site struct {
	ID        string    `json:"id"`
	OwnerID   string    `json:"owner_id"`
	Title     string    `json:"title"`
	Slug      string    `json:"slug"`
	Theme     Theme     `json:"theme"`
	Published bool      `json:"published"`
	UpdatedAt time.Time `json:"updated_at"`
	Pages     []*Page   `json:"pages,omitempty"`
}

// Page is one page of a site.
type Page struct {
	ID       string   `json:"id"`
	Slug     string   `json:"slug"`
	Title    string   `json:"title"`
	Blocks   []*Block `json:"blocks"`
	Position int      `json:"position"`
}

// Service reads and writes sites.
type Service struct{ db *pgxpool.Pool }

func New(db *pgxpool.Pool) *Service { return &Service{db: db} }

const siteCols = `id::text, owner_id::text, title, slug, theme, published, updated_at`

func scanSite(r pgx.Row) (*Site, error) {
	var s Site
	var th []byte
	if err := r.Scan(&s.ID, &s.OwnerID, &s.Title, &s.Slug, &th, &s.Published, &s.UpdatedAt); err != nil {
		return nil, err
	}
	_ = json.Unmarshal(th, &s.Theme)
	s.Theme = CleanTheme(s.Theme)
	return &s, nil
}

// Create makes a site with one page, Home, holding a heading to start from.
func (s *Service) Create(ctx context.Context, orgID, owner, title, slug string) (*Site, error) {
	title = strings.TrimSpace(title)
	slug = strings.ToLower(strings.TrimSpace(slug))
	if title == "" || len([]rune(title)) > 120 || !slugRe.MatchString(slug) {
		return nil, ErrBad
	}
	id := uuid.NewString()
	th, _ := json.Marshal(CleanTheme(Theme{}))
	tx, err := s.db.Begin(ctx)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback(ctx) //nolint:errcheck
	if _, err := tx.Exec(ctx, `INSERT INTO sites (id, org_id, owner_id, title, slug, theme) VALUES ($1,$2,$3,$4,$5,$6)`, id, orgID, owner, title, slug, th); err != nil {
		if strings.Contains(err.Error(), "sites_slug_key") {
			return nil, ErrTaken
		}
		return nil, err
	}
	start, _ := json.Marshal([]*Block{{Type: "heading", Text: title, Level: 1}, {Type: "text", Text: "Write something here."}})
	if _, err := tx.Exec(ctx, `INSERT INTO site_pages (id, site_id, slug, title, blocks, position) VALUES ($1,$2,'home','Home',$3,0)`, uuid.NewString(), id, start); err != nil {
		return nil, err
	}
	if err := tx.Commit(ctx); err != nil {
		return nil, err
	}
	return s.Get(ctx, orgID, id)
}

// List is the org's sites, newest change first.
func (s *Service) List(ctx context.Context, orgID string) ([]*Site, error) {
	rows, err := s.db.Query(ctx, `SELECT `+siteCols+` FROM sites WHERE org_id=$1 AND archived_at IS NULL ORDER BY updated_at DESC`, orgID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []*Site{}
	for rows.Next() {
		x, err := scanSite(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, x)
	}
	return out, rows.Err()
}

func (s *Service) pages(ctx context.Context, siteID string) ([]*Page, error) {
	rows, err := s.db.Query(ctx, `SELECT id::text, slug, title, blocks, position FROM site_pages WHERE site_id=$1 AND archived_at IS NULL ORDER BY position, slug`, siteID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []*Page{}
	for rows.Next() {
		var p Page
		var b []byte
		if err := rows.Scan(&p.ID, &p.Slug, &p.Title, &b, &p.Position); err != nil {
			return nil, err
		}
		p.Blocks = []*Block{}
		_ = json.Unmarshal(b, &p.Blocks)
		out = append(out, &p)
	}
	return out, rows.Err()
}

// Get reads a site of the org with its pages.
func (s *Service) Get(ctx context.Context, orgID, id string) (*Site, error) {
	if _, err := uuid.Parse(id); err != nil {
		return nil, ErrNotFound
	}
	x, err := scanSite(s.db.QueryRow(ctx, `SELECT `+siteCols+` FROM sites WHERE id=$1 AND org_id=$2 AND archived_at IS NULL`, id, orgID))
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	x.Pages, err = s.pages(ctx, x.ID)
	return x, err
}

// Published reads a published site by its address, for the public page. Nothing unpublished or archived is reachable this way.
func (s *Service) Published(ctx context.Context, slug string) (*Site, error) {
	x, err := scanSite(s.db.QueryRow(ctx, `SELECT `+siteCols+` FROM sites WHERE slug=$1 AND published AND archived_at IS NULL`, strings.ToLower(slug)))
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	x.Pages, err = s.pages(ctx, x.ID)
	return x, err
}

// UsesFile says whether a published site shows the file, so the public address of a picture serves only what a site really holds.
func (s *Service) UsesFile(ctx context.Context, slug, file string) bool {
	var ok bool
	_ = s.db.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM sites st JOIN site_pages p ON p.site_id = st.id
		WHERE st.slug=$1 AND st.published AND st.archived_at IS NULL AND p.archived_at IS NULL AND p.blocks::text LIKE '%' || $2 || '%')`, strings.ToLower(slug), file).Scan(&ok)
	return ok
}

// Update changes a site's title, theme and whether it is published.
func (s *Service) Update(ctx context.Context, orgID, id string, title *string, th *Theme, published *bool) (*Site, error) {
	cur, err := s.Get(ctx, orgID, id)
	if err != nil {
		return nil, err
	}
	t := cur.Title
	if title != nil {
		t = strings.TrimSpace(*title)
		if t == "" || len([]rune(t)) > 120 {
			return nil, ErrBad
		}
	}
	theme := cur.Theme
	if th != nil {
		theme = CleanTheme(*th)
	}
	pub := cur.Published
	if published != nil {
		pub = *published
	}
	tb, _ := json.Marshal(theme)
	if _, err := s.db.Exec(ctx, `UPDATE sites SET title=$3, theme=$4, published=$5, updated_at=now() WHERE id=$1 AND org_id=$2`, id, orgID, t, tb, pub); err != nil {
		return nil, err
	}
	return s.Get(ctx, orgID, id)
}

// Archive takes a site off the web and out of the list. The row stays.
func (s *Service) Archive(ctx context.Context, orgID, id string) error {
	ct, err := s.db.Exec(ctx, `UPDATE sites SET archived_at=now(), published=false WHERE id=$1 AND org_id=$2 AND archived_at IS NULL`, id, orgID)
	if err != nil {
		return err
	}
	if ct.RowsAffected() == 0 {
		return ErrNotFound
	}
	return nil
}

// SavePage writes a page's title and blocks, after checking them; a page is made when its address is new to the site.
func (s *Service) SavePage(ctx context.Context, orgID, siteID, slug, title string, blocks []*Block) (*Page, error) {
	if !pageRe.MatchString(slug) || strings.TrimSpace(title) == "" || len([]rune(title)) > 120 {
		return nil, ErrBad
	}
	clean, err := CleanBlocks(blocks)
	if err != nil {
		return nil, err
	}
	site, err := s.Get(ctx, orgID, siteID)
	if err != nil {
		return nil, err
	}
	exists := false
	for _, p := range site.Pages {
		exists = exists || p.Slug == slug
	}
	if !exists && len(site.Pages) >= MaxPages {
		return nil, ErrBad
	}
	b, _ := json.Marshal(clean)
	var id string
	err = s.db.QueryRow(ctx, `INSERT INTO site_pages (id, site_id, slug, title, blocks, position) VALUES ($1,$2,$3,$4,$5,$6)
		ON CONFLICT (site_id, slug) DO UPDATE SET title=EXCLUDED.title, blocks=EXCLUDED.blocks, archived_at=NULL, updated_at=now() RETURNING id::text`,
		uuid.NewString(), siteID, slug, strings.TrimSpace(title), b, len(site.Pages)).Scan(&id)
	if err != nil {
		return nil, err
	}
	_, _ = s.db.Exec(ctx, `UPDATE sites SET updated_at=now() WHERE id=$1`, siteID)
	return &Page{ID: id, Slug: slug, Title: strings.TrimSpace(title), Blocks: clean}, nil
}

// ArchivePage takes a page out of the site; the home page cannot go.
func (s *Service) ArchivePage(ctx context.Context, orgID, siteID, slug string) error {
	if slug == "home" {
		return ErrBad
	}
	if _, err := s.Get(ctx, orgID, siteID); err != nil {
		return err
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

// OrgOf is the org a published site belongs to, for reading its pictures.
func (s *Service) OrgOf(ctx context.Context, slug string) (string, bool) {
	var org string
	if err := s.db.QueryRow(ctx, `SELECT org_id::text FROM sites WHERE slug=$1 AND published AND archived_at IS NULL`, strings.ToLower(slug)).Scan(&org); err != nil {
		return "", false
	}
	return org, true
}
