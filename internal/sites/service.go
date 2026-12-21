package sites

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/Embernet-ai/hearth/internal/core"
)

// Kinds of site, as SharePoint has them: a team site is where a group works together, a communication site is where a group tells the company
// something.
const (
	KindTeam          = "team"
	KindCommunication = "communication"
)

// Authorizer is the part of Hearth's grants this package uses. Who may read or change a site is a grant on it, made the way every grant is.
type Authorizer interface {
	LevelFor(ctx context.Context, subjects core.Subjects, ref core.Ref) (core.AccessLevel, error)
	Grant(ctx context.Context, orgID string, ref core.Ref, subject core.Subject, level core.AccessLevel, grantedBy string) error
	Revoke(ctx context.Context, orgID string, ref core.Ref, subject core.Subject, actorID string) error
}

// Site is a site with its pages.
type Site struct {
	ID          string    `json:"id"`
	OwnerID     string    `json:"owner_id"`
	Title       string    `json:"title"`
	Slug        string    `json:"slug"`
	Theme       Theme     `json:"theme"`
	Published   bool      `json:"published"`
	UpdatedAt   time.Time `json:"updated_at"`
	Kind        string    `json:"kind"`
	Description string    `json:"description"`
	SpaceID     string    `json:"space_id,omitempty"`
	SpaceName   string    `json:"space_name,omitempty"`
	Hub         bool      `json:"hub"`
	HubID       string    `json:"hub_id,omitempty"`
	HubTitle    string    `json:"hub_title,omitempty"`
	Nav         []Link    `json:"nav"`
	Footer      string    `json:"footer"`
	Logo        string    `json:"logo"`
	// RequireApproval makes a page change by anybody but an owner wait for an owner to approve it.
	RequireApproval bool `json:"require_approval"`
	// Level is what the reader may do here: view, edit or admin.
	Level     string  `json:"level"`
	Following bool    `json:"following"`
	Visits    int     `json:"visits"`
	Pages     []*Page `json:"pages,omitempty"`
}

// Page is one page of a site, or one news post.
type Page struct {
	ID          string     `json:"id"`
	Slug        string     `json:"slug"`
	Title       string     `json:"title"`
	Blocks      []*Block   `json:"blocks"`
	Position    int        `json:"position"`
	Kind        string     `json:"kind"`
	Status      string     `json:"status"`
	Summary     string     `json:"summary"`
	Thumb       string     `json:"thumb"`
	Promoted    bool       `json:"promoted"`
	AuthorID    string     `json:"author_id,omitempty"`
	Author      string     `json:"author,omitempty"`
	PublishedAt *time.Time `json:"published_at,omitempty"`
	UpdatedAt   time.Time  `json:"updated_at"`
	Views       int        `json:"views"`
	Likes       int        `json:"likes"`
	Liked       bool       `json:"liked"`
	Comments    int        `json:"comments"`
	// Draft is an edit not yet live: seen by the people who edit the site, never by a reader.
	Draft *Draft `json:"draft,omitempty"`
}

// Draft is a page's edit waiting to be published, or approved when the site asks for that.
type Draft struct {
	Title     string   `json:"title"`
	Blocks    []*Block `json:"blocks"`
	Summary   string   `json:"summary"`
	Submitted bool     `json:"submitted"`
	Note      string   `json:"note,omitempty"`
}

// Service reads and writes sites.
type Service struct {
	db *pgxpool.Pool
	az Authorizer
}

// New makes the service. az may be nil only in tests of the block checks.
func New(db *pgxpool.Pool, az Authorizer) *Service { return &Service{db: db, az: az} }

// ---- access ----------------------------------------------------------------------------------------------------------------------

func spaceToSite(l core.AccessLevel) core.AccessLevel {
	switch l {
	case core.AccessAdmin:
		return core.AccessAdmin
	case core.AccessEdit:
		return core.AccessEdit
	case core.AccessNone:
		return core.AccessNone
	}
	return core.AccessView
}

// levelOf is what a person may do on a site: the highest of what a grant on the site gives them and what their place in its department gives them.
func (s *Service) levelOf(ctx context.Context, subjects core.Subjects, siteID, spaceID string) core.AccessLevel {
	if s.az == nil {
		return core.AccessNone
	}
	l, err := s.az.LevelFor(ctx, subjects, core.Ref{Type: core.EntitySite, ID: siteID})
	if err != nil {
		l = core.AccessNone
	}
	if spaceID != "" {
		if sl, err := s.az.LevelFor(ctx, subjects, core.Ref{Type: core.EntitySpace, ID: spaceID}); err == nil {
			l = core.Higher(l, spaceToSite(sl))
		}
	}
	return l
}

const siteCols = `s.id::text, s.owner_id::text, s.title, s.slug, s.theme, s.published, s.updated_at, s.kind, s.description, COALESCE(s.space_id::text,''),
	COALESCE((SELECT sp.name FROM spaces sp WHERE sp.id = s.space_id),''), s.hub, COALESCE(s.hub_id::text,''),
	COALESCE((SELECT h.title FROM sites h WHERE h.id = s.hub_id),''), s.nav, s.footer, s.logo_file, s.require_approval`

func scanSite(r pgx.Row) (*Site, error) {
	var s Site
	var th, nav []byte
	if err := r.Scan(&s.ID, &s.OwnerID, &s.Title, &s.Slug, &th, &s.Published, &s.UpdatedAt, &s.Kind, &s.Description, &s.SpaceID, &s.SpaceName,
		&s.Hub, &s.HubID, &s.HubTitle, &nav, &s.Footer, &s.Logo, &s.RequireApproval); err != nil {
		return nil, err
	}
	_ = json.Unmarshal(th, &s.Theme)
	s.Theme = CleanTheme(s.Theme)
	s.Nav = []Link{}
	_ = json.Unmarshal(nav, &s.Nav)
	return &s, nil
}

// Get reads a site the person may read, with its pages: a reader gets the pages that are live, an editor every page and its drafts.
func (s *Service) Get(ctx context.Context, orgID string, subjects core.Subjects, id string) (*Site, error) {
	x, err := s.site(ctx, orgID, id)
	if err != nil {
		return nil, err
	}
	lvl := s.levelOf(ctx, subjects, x.ID, x.SpaceID)
	if !lvl.AtLeast(core.AccessView) {
		return nil, ErrNotFound
	}
	x.Level = string(lvl)
	if p := subjects.Principal(); p != "" {
		_ = s.db.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM site_follows WHERE site_id=$1 AND principal_id=$2)`, x.ID, p).Scan(&x.Following)
	}
	x.Pages, err = s.pages(ctx, x.ID, subjects.Principal(), lvl.AtLeast(core.AccessEdit), false)
	return x, err
}

func (s *Service) site(ctx context.Context, orgID, id string) (*Site, error) {
	if _, err := uuid.Parse(id); err != nil {
		return nil, ErrNotFound
	}
	x, err := scanSite(s.db.QueryRow(ctx, `SELECT `+siteCols+` FROM sites s WHERE s.id=$1 AND s.org_id=$2 AND s.archived_at IS NULL`, id, orgID))
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, ErrNotFound
	}
	return x, err
}

// Level is the person's access to a site, for the handlers that gate on it.
func (s *Service) Level(ctx context.Context, orgID string, subjects core.Subjects, id string) (core.AccessLevel, *Site, error) {
	x, err := s.site(ctx, orgID, id)
	if err != nil {
		return core.AccessNone, nil, err
	}
	l := s.levelOf(ctx, subjects, x.ID, x.SpaceID)
	if !l.AtLeast(core.AccessView) {
		return core.AccessNone, nil, ErrNotFound
	}
	x.Level = string(l)
	return l, x, nil
}

// Published reads a published site by its address, for the public page. Only pages that are live are reachable this way, and nothing unpublished or
// archived is.
func (s *Service) Published(ctx context.Context, slug string) (*Site, error) {
	x, err := scanSite(s.db.QueryRow(ctx, `SELECT `+siteCols+` FROM sites s WHERE s.slug=$1 AND s.published AND s.archived_at IS NULL`, strings.ToLower(slug)))
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	x.Pages, err = s.pages(ctx, x.ID, "", false, true)
	return x, err
}

func (s *Service) pages(ctx context.Context, siteID, me string, editor, publicOnly bool) ([]*Page, error) {
	where := `p.site_id=$1 AND p.archived_at IS NULL`
	switch {
	case publicOnly:
		where += ` AND p.status='published' AND p.kind='page'`
	case !editor:
		where += ` AND p.status='published'`
	}
	rows, err := s.db.Query(ctx, `SELECT `+pageCols+` FROM site_pages p WHERE `+where+` ORDER BY p.kind, p.position, p.slug`, siteID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []*Page{}
	for rows.Next() {
		p, err := scanPage(rows, editor)
		if err != nil {
			return nil, err
		}
		out = append(out, p)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	s.social(ctx, out, me)
	return out, nil
}

// ---- the list ----------------------------------------------------------------------------------------------------------------------

// List is the sites the person may read: ones they were given by a grant, ones that belong to a department they are in, and all of them for a super
// admin. Following and visits are theirs.
func (s *Service) List(ctx context.Context, orgID string, subjects core.Subjects) ([]*Site, error) {
	me := subjects.Principal()
	args := []any{orgID, me}
	frag := visibleSites(subjects, &args)
	closed := "TRUE"
	if me != "" {
		closed = core.RestrictedOK(core.EntitySpace, "s.space_id", "'"+me+"'")
	}
	q := `WITH RECURSIVE ` + core.MemberSpaces("$2") + `
		SELECT ` + siteCols + `, EXISTS (SELECT 1 FROM site_follows f WHERE f.site_id=s.id AND f.principal_id=NULLIF($2::text,'')::uuid),
		       COALESCE((SELECT v.visits FROM site_visits v WHERE v.site_id=s.id AND v.principal_id=NULLIF($2::text,'')::uuid),0)
		FROM sites s WHERE s.org_id=$1 AND s.archived_at IS NULL
		  AND (s.space_id IS NULL OR ` + closed + `)
		  AND (` + frag + ` OR s.space_id IN (SELECT id FROM member_spaces))
		ORDER BY lower(s.title)`
	rows, err := s.db.Query(ctx, q, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []*Site{}
	ids := []string{}
	for rows.Next() {
		var th, nav []byte
		var x Site
		if err := rows.Scan(&x.ID, &x.OwnerID, &x.Title, &x.Slug, &th, &x.Published, &x.UpdatedAt, &x.Kind, &x.Description, &x.SpaceID, &x.SpaceName,
			&x.Hub, &x.HubID, &x.HubTitle, &nav, &x.Footer, &x.Logo, &x.RequireApproval, &x.Following, &x.Visits); err != nil {
			return nil, err
		}
		_ = json.Unmarshal(th, &x.Theme)
		x.Theme = CleanTheme(x.Theme)
		x.Nav = []Link{}
		_ = json.Unmarshal(nav, &x.Nav)
		x.Level = string(core.AccessView)
		out = append(out, &x)
		ids = append(ids, x.ID)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	// What a grant gives them beyond reading, in one read.
	if me != "" && len(ids) > 0 {
		gr, err := s.db.Query(ctx, `SELECT entity_id::text, max(level)::text FROM grants WHERE entity_type='site' AND entity_id = ANY($1::uuid[])
			AND subject_key = ANY($2) AND (expires_at IS NULL OR expires_at > now()) GROUP BY entity_id`, ids, subjects.Keys())
		if err == nil {
			lv := map[string]string{}
			for gr.Next() {
				var id, l string
				if gr.Scan(&id, &l) == nil {
					lv[id] = l
				}
			}
			gr.Close()
			for _, x := range out {
				if l := lv[x.ID]; l == "edit" || l == "admin" {
					x.Level = l
				}
			}
		}
	}
	if subjects.Super() {
		for _, x := range out {
			if x.Level == "view" {
				x.Level = "edit"
			}
		}
	}
	return out, nil
}

// Hubs are the hub sites the person may read, for choosing which one a site joins.
func (s *Service) Hubs(ctx context.Context, orgID string, subjects core.Subjects) ([]*Site, error) {
	all, err := s.List(ctx, orgID, subjects)
	if err != nil {
		return nil, err
	}
	out := []*Site{}
	for _, x := range all {
		if x.Hub {
			out = append(out, x)
		}
	}
	return out, nil
}

// ---- make, change, archive -----------------------------------------------------------------------------------------------------

// CreateParams is what a site is made from.
type CreateParams struct {
	Title       string
	Slug        string
	Kind        string
	Description string
	// SpaceID makes it the site of a department or project: who may read it is who may reach that space.
	SpaceID string
	// Template names the page the home page starts from: a built-in name or a saved template's id. Empty means the home of its kind.
	Template string
}

func slugify(t string) string {
	var b strings.Builder
	dash := false
	for _, r := range strings.ToLower(t) {
		switch {
		case r >= 'a' && r <= 'z', r >= '0' && r <= '9':
			b.WriteRune(r)
			dash = false
		default:
			if !dash && b.Len() > 0 {
				b.WriteByte('-')
				dash = true
			}
		}
	}
	out := strings.Trim(b.String(), "-")
	if len(out) > 38 {
		out = strings.Trim(out[:38], "-")
	}
	return out
}

// Create makes a site and its home page. Its maker owns it. A site with no department is open to the whole company to read, as the first ones were; one
// that belongs to a department is open to the department.
func (s *Service) Create(ctx context.Context, orgID string, actor core.Subjects, p CreateParams) (*Site, error) {
	owner := actor.Principal()
	p.Title = strings.TrimSpace(p.Title)
	p.Slug = strings.ToLower(strings.TrimSpace(p.Slug))
	if p.Kind == "" {
		p.Kind = KindCommunication
	}
	if (p.Kind != KindTeam && p.Kind != KindCommunication) || owner == "" || p.Title == "" || len([]rune(p.Title)) > 120 || !slugRe.MatchString(p.Slug) || len([]rune(p.Description)) > 500 {
		return nil, ErrBad
	}
	if p.SpaceID != "" {
		if _, err := uuid.Parse(p.SpaceID); err != nil {
			return nil, ErrBad
		}
	}
	blocks, err := s.startBlocks(ctx, orgID, p)
	if err != nil {
		return nil, err
	}
	id, err := s.insert(ctx, orgID, owner, p, blocks)
	if err != nil {
		return nil, err
	}
	return s.Get(ctx, orgID, actor, id)
}

func (s *Service) insert(ctx context.Context, orgID, owner string, p CreateParams, blocks []*Block) (string, error) {
	id := uuid.NewString()
	th, _ := json.Marshal(CleanTheme(Theme{}))
	tx, err := s.db.Begin(ctx)
	if err != nil {
		return "", err
	}
	defer tx.Rollback(ctx) //nolint:errcheck
	var space any
	if p.SpaceID != "" {
		space = p.SpaceID
	}
	if _, err := tx.Exec(ctx, `INSERT INTO sites (id, org_id, owner_id, title, slug, theme, kind, description, space_id) VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9)`,
		id, orgID, owner, p.Title, p.Slug, th, p.Kind, p.Description, space); err != nil {
		if strings.Contains(err.Error(), "sites_slug_key") {
			return "", ErrTaken
		}
		if strings.Contains(err.Error(), "sites_space_idx") {
			return "", ErrBad
		}
		return "", err
	}
	start, _ := json.Marshal(blocks)
	pid := uuid.NewString()
	if _, err := tx.Exec(ctx, `INSERT INTO site_pages (id, site_id, slug, title, blocks, position, author_id, published_at) VALUES ($1,$2,'home','Home',$3,0,$4,now())`, pid, id, start, owner); err != nil {
		return "", err
	}
	if _, err := tx.Exec(ctx, `INSERT INTO site_page_versions (id, page_id, version, title, blocks, author_id, note) VALUES ($1,$2,1,'Home',$3,$4,'first version')`, uuid.NewString(), pid, start, owner); err != nil {
		return "", err
	}
	// The owner holds admin on the site; a site with no department is also read by the whole company, as every site was before departments had one.
	if _, err := tx.Exec(ctx, `INSERT INTO grants (id, org_id, entity_type, entity_id, subject_key, level, granted_by) VALUES (gen_random_uuid(),$1,'site',$2,$3,'admin',$4)`,
		orgID, id, core.Subject{Kind: core.SubjectPrincipal, ID: owner}.Key(), owner); err != nil {
		return "", err
	}
	if p.SpaceID == "" {
		if _, err := tx.Exec(ctx, `INSERT INTO grants (id, org_id, entity_type, entity_id, subject_key, level, granted_by) VALUES (gen_random_uuid(),$1,'site',$2,$3,'view',$4)`,
			orgID, id, core.Subject{Kind: core.SubjectOrg, ID: orgID}.Key(), owner); err != nil {
			return "", err
		}
	}
	return id, tx.Commit(ctx)
}

// Settings is what a site owner changes about a site.
type Settings struct {
	Title           *string
	Description     *string
	Theme           *Theme
	Published       *bool
	Nav             *[]Link
	Footer          *string
	Logo            *string
	RequireApproval *bool
	Hub             *bool
	// HubID joins the site to a hub; the empty string leaves the hub it is in.
	HubID *string
}

// Update changes a site's settings. Joining a hub needs the right to edit the hub.
func (s *Service) Update(ctx context.Context, orgID string, actor core.Subjects, id string, in Settings) (*Site, error) {
	cur, err := s.site(ctx, orgID, id)
	if err != nil {
		return nil, err
	}
	t, d, f, logo := cur.Title, cur.Description, cur.Footer, cur.Logo
	if in.Title != nil {
		t = strings.TrimSpace(*in.Title)
		if t == "" || len([]rune(t)) > 120 {
			return nil, ErrBad
		}
	}
	if in.Description != nil {
		d = strings.TrimSpace(*in.Description)
		if len([]rune(d)) > 500 {
			return nil, ErrBad
		}
	}
	if in.Footer != nil {
		f = strings.TrimSpace(*in.Footer)
		if len([]rune(f)) > 400 {
			return nil, ErrBad
		}
	}
	if in.Logo != nil {
		logo = strings.TrimSpace(*in.Logo)
		if logo != "" && !fileRe.MatchString(logo) {
			return nil, ErrBad
		}
	}
	theme := cur.Theme
	if in.Theme != nil {
		theme = CleanTheme(*in.Theme)
	}
	pub, appr, hub := cur.Published, cur.RequireApproval, cur.Hub
	if in.Published != nil {
		pub = *in.Published
	}
	if in.RequireApproval != nil {
		appr = *in.RequireApproval
	}
	if in.Hub != nil {
		hub = *in.Hub
	}
	nav := cur.Nav
	if in.Nav != nil {
		if nav, err = CleanLinks(*in.Nav); err != nil {
			return nil, err
		}
	}
	var hubID any
	if cur.HubID != "" {
		hubID = cur.HubID
	}
	if in.HubID != nil {
		hubID = nil
		if *in.HubID != "" {
			if *in.HubID == id {
				return nil, ErrBad
			}
			l, h, err := s.Level(ctx, orgID, actor, *in.HubID)
			if err != nil || !h.Hub || !l.AtLeast(core.AccessEdit) {
				return nil, ErrBad
			}
			hubID = *in.HubID
		}
	}
	if !hub {
		// A site that stops being a hub lets its members go.
		_, _ = s.db.Exec(ctx, `UPDATE sites SET hub_id=NULL WHERE hub_id=$1`, id)
	}
	tb, _ := json.Marshal(theme)
	nb, _ := json.Marshal(nav)
	if _, err := s.db.Exec(ctx, `UPDATE sites SET title=$3, description=$4, theme=$5, published=$6, nav=$7, footer=$8, logo_file=$9, require_approval=$10, hub=$11, hub_id=$12, updated_at=now()
		WHERE id=$1 AND org_id=$2`, id, orgID, t, d, tb, pub, nb, f, logo, appr, hub, hubID); err != nil {
		return nil, err
	}
	return s.Get(ctx, orgID, actor, id)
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

// OrgOf is the org a published site belongs to, for reading its pictures.
func (s *Service) OrgOf(ctx context.Context, slug string) (string, bool) {
	var org string
	if err := s.db.QueryRow(ctx, `SELECT org_id::text FROM sites WHERE slug=$1 AND published AND archived_at IS NULL`, strings.ToLower(slug)).Scan(&org); err != nil {
		return "", false
	}
	return org, true
}

// UsesFile says whether a published site shows the file on a page that is live, so the public address of a picture serves only what a site really holds.
func (s *Service) UsesFile(ctx context.Context, slug, file string) bool {
	var ok bool
	_ = s.db.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM sites st JOIN site_pages p ON p.site_id = st.id
		WHERE st.slug=$1 AND st.published AND st.archived_at IS NULL AND p.archived_at IS NULL AND p.status='published' AND p.kind='page'
		  AND (p.blocks::text LIKE '%' || $2 || '%' OR st.logo_file = $2))`, strings.ToLower(slug), file).Scan(&ok)
	return ok
}

// ---- who may do what: the share list ---------------------------------------------------------------------------------------------

// Member is one line of a site's share list: a person, a team or the whole company, with the level they were given.
type Member struct {
	Subject string `json:"subject"` // principal:<id>, team:<id> or org:<id>
	Name    string `json:"name"`
	Level   string `json:"level"`
	Group   string `json:"group"` // owners, members, visitors: the three SharePoint groups
}

func groupOf(level string) string {
	switch level {
	case "admin":
		return "owners"
	case "edit":
		return "members"
	}
	return "visitors"
}

// Members lists who was given the site by name, each in the group their level puts them in: Owners hold admin, Members edit, Visitors read.
func (s *Service) Members(ctx context.Context, siteID string) ([]Member, error) {
	rows, err := s.db.Query(ctx, `SELECT g.subject_key, g.level::text,
		COALESCE((SELECT COALESCE(NULLIF(p.display_name,''), p.handle::text) FROM principals p WHERE g.subject_key = 'principal:' || p.id::text),
		         (SELECT t.name FROM teams t WHERE g.subject_key = 'team:' || t.id::text),
		         CASE WHEN g.subject_key LIKE 'org:%' THEN 'Everyone in the company' END, g.subject_key)
		FROM grants g WHERE g.entity_type='site' AND g.entity_id=$1 AND (g.expires_at IS NULL OR g.expires_at > now())
		ORDER BY g.level DESC, 3`, siteID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Member{}
	for rows.Next() {
		var m Member
		if err := rows.Scan(&m.Subject, &m.Level, &m.Name); err != nil {
			return nil, err
		}
		m.Group = groupOf(m.Level)
		out = append(out, m)
	}
	return out, rows.Err()
}

// SetMember gives a person, team or the company a level on the site, or takes it away (level empty). The last owner cannot be removed.
func (s *Service) SetMember(ctx context.Context, orgID, actorID, siteID, subjectKey, level string) error {
	sub, err := core.ParseSubject(subjectKey)
	if err != nil {
		return ErrBad
	}
	ref := core.Ref{Type: core.EntitySite, ID: siteID}
	if level == "" {
		if sub.Kind == core.SubjectPrincipal {
			var owners int
			_ = s.db.QueryRow(ctx, `SELECT count(*) FROM grants WHERE entity_type='site' AND entity_id=$1 AND level='admin' AND subject_key <> $2`, siteID, subjectKey).Scan(&owners)
			var wasAdmin bool
			_ = s.db.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM grants WHERE entity_type='site' AND entity_id=$1 AND level='admin' AND subject_key=$2)`, siteID, subjectKey).Scan(&wasAdmin)
			if wasAdmin && owners == 0 {
				return fmt.Errorf("%w: a site keeps at least one owner", ErrBad)
			}
		}
		return s.az.Revoke(ctx, orgID, ref, sub, actorID)
	}
	l := core.AccessLevel(level)
	if l != core.AccessView && l != core.AccessEdit && l != core.AccessAdmin {
		return ErrBad
	}
	return s.az.Grant(ctx, orgID, ref, sub, l, actorID)
}

// ---- following and visits ---------------------------------------------------------------------------------------------------------

// Follow adds or takes a site off the person's Following list.
func (s *Service) Follow(ctx context.Context, siteID, principal string, on bool) error {
	if on {
		_, err := s.db.Exec(ctx, `INSERT INTO site_follows (site_id, principal_id) VALUES ($1,$2) ON CONFLICT DO NOTHING`, siteID, principal)
		return err
	}
	_, err := s.db.Exec(ctx, `DELETE FROM site_follows WHERE site_id=$1 AND principal_id=$2`, siteID, principal)
	return err
}

// Visit counts a person opening a site, so the ones they use most come first.
func (s *Service) Visit(ctx context.Context, siteID, principal string) {
	if principal == "" {
		return
	}
	_, _ = s.db.Exec(ctx, `INSERT INTO site_visits (site_id, principal_id, visits) VALUES ($1,$2,1)
		ON CONFLICT (site_id, principal_id) DO UPDATE SET visits = site_visits.visits + 1, last_at = now()`, siteID, principal)
}

// HoldsFile says whether a page of the site, or its logo, shows the file, so the intranet serves a picture only to a site that holds it.
func (s *Service) HoldsFile(ctx context.Context, siteID, file string) bool {
	var ok bool
	_ = s.db.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM sites st LEFT JOIN site_pages p ON p.site_id = st.id AND p.archived_at IS NULL
		WHERE st.id=$1 AND (st.logo_file=$2 OR p.blocks::text LIKE '%' || $2 || '%' OR p.draft::text LIKE '%' || $2 || '%' OR p.thumb_file=$2))`, siteID, file).Scan(&ok)
	return ok
}

// visibleSites is the filter for the sites a person holds a grant on: all of them for a super admin, which registers no parameter, and otherwise the grants made
// to them, their teams, their channels or their company. It appends the keys to args and numbers them from there.
func visibleSites(subjects core.Subjects, args *[]any) string {
	if subjects.Super() {
		return "TRUE"
	}
	*args = append(*args, subjects.Keys())
	return `EXISTS (SELECT 1 FROM grants g WHERE g.entity_type = 'site' AND g.entity_id = s.id AND g.subject_key = ANY($` + itoa(len(*args)) + `)
		  AND (g.expires_at IS NULL OR g.expires_at > now()))`
}
