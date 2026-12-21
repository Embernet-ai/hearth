package sites

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
)

// Template is a page to start from: a built-in layout, or one a person saved.
type Template struct {
	ID      string   `json:"id"`
	Name    string   `json:"name"`
	About   string   `json:"about"`
	Kind    string   `json:"kind"` // page or news
	Builtin bool     `json:"builtin"`
	Blocks  []*Block `json:"blocks,omitempty"`
}

var builtinInfo = []Template{
	{ID: "blank", Name: "Blank", About: "A heading and a line of text.", Kind: "page", Builtin: true},
	{ID: "team-home", Name: "Team home", About: "A banner, the team's news, quick links, its documents, its tasks, its events and its people.", Kind: "page", Builtin: true},
	{ID: "communication-home", Name: "Communication home", About: "A banner, an introduction, the news and quick links.", Kind: "page", Builtin: true},
	{ID: "article", Name: "Article", About: "A heading, a picture and long text.", Kind: "page", Builtin: true},
	{ID: "policy", Name: "Policy", About: "A purpose, who it covers, the rule and who to ask.", Kind: "page", Builtin: true},
	{ID: "event", Name: "Event", About: "What, when and where, with a countdown.", Kind: "page", Builtin: true},
	{ID: "news-post", Name: "News post", About: "A headline and the story.", Kind: "news", Builtin: true},
	{ID: "announcement", Name: "Announcement", About: "A short call-out and the details.", Kind: "news", Builtin: true},
}

// BuiltinBlocks is the page a built-in template starts from. space is the folder or department the site belongs to, so a team home shows its own
// documents and tasks; it may be empty.
func BuiltinBlocks(id, title, space string) []*Block {
	title = strings.TrimSpace(title)
	if title == "" {
		title = "Welcome"
	}
	links := []Link{{Label: "Chat", URL: "/chat"}, {Label: "Calendar", URL: "/calendar"}, {Label: "Tasks", URL: "/tasks"}}
	if space != "" {
		links = append([]Link{{Label: "Files", URL: "/files?space=" + space}}, links...)
	} else {
		links = append([]Link{{Label: "Files", URL: "/files"}}, links...)
	}
	switch id {
	case "team-home":
		return []*Block{
			{Type: "hero", Title: title, Text: "Everything this team shares, in one place."},
			{Type: "columns", Cols: [][]*Block{
				{{Type: "news", Title: "News", Scope: "site", Limit: 5}, {Type: "events", Title: "Coming up", Limit: 5}},
				{{Type: "quicklinks", Title: "Quick links", Links: links}, {Type: "people", Title: "People", Limit: 12}},
			}},
			{Type: "library", Title: "Documents", Ref: space, Limit: 8},
			{Type: "list", Title: "Open tasks", Ref: space, Kind: "task", Limit: 8},
		}
	case "communication-home":
		return []*Block{
			{Type: "hero", Title: title, Text: "News and what to know."},
			{Type: "richtext", Text: "Write a few lines here about what this site is for and who it is for."},
			{Type: "news", Title: "News", Scope: "site", Limit: 6},
			{Type: "quicklinks", Title: "Quick links", Links: links},
		}
	case "article":
		return []*Block{{Type: "heading", Text: title, Level: 1}, {Type: "richtext", Text: "Write the article here."}}
	case "policy":
		return []*Block{{Type: "heading", Text: title, Level: 1},
			{Type: "callout", Title: "Who this covers", Text: "Everybody on the team."},
			{Type: "heading", Text: "Purpose", Level: 2}, {Type: "richtext", Text: "Why this policy exists."},
			{Type: "heading", Text: "The rule", Level: 2}, {Type: "richtext", Text: "What people do, step by step."},
			{Type: "heading", Text: "Who to ask", Level: 2}, {Type: "richtext", Text: "Name the person to ask."}}
	case "event":
		return []*Block{{Type: "hero", Title: title, Text: "When and where."},
			{Type: "countdown", Title: "Starts in", Until: time.Now().AddDate(0, 0, 14).Format("2006-01-02") + "T09:00"},
			{Type: "richtext", Text: "What is happening, who it is for, and what to bring."}}
	case "news-post":
		return []*Block{{Type: "heading", Text: title, Level: 1}, {Type: "richtext", Text: "Write the story here."}}
	case "announcement":
		return []*Block{{Type: "callout", Title: title, Text: "The one thing everybody needs to know."}, {Type: "richtext", Text: "The details."}}
	}
	return []*Block{{Type: "heading", Text: title, Level: 1}, {Type: "text", Text: "Write something here."}}
}

// Templates lists the built-in templates and the ones the organization saved.
func (s *Service) Templates(ctx context.Context, orgID string) ([]Template, error) {
	out := append([]Template{}, builtinInfo...)
	rows, err := s.db.Query(ctx, `SELECT id::text, name, kind FROM site_templates WHERE org_id=$1 AND archived_at IS NULL ORDER BY lower(name)`, orgID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var t Template
		if err := rows.Scan(&t.ID, &t.Name, &t.Kind); err != nil {
			return nil, err
		}
		t.About = "Saved by your team."
		out = append(out, t)
	}
	return out, rows.Err()
}

// TemplateBlocks is the blocks a template starts a page from, named built-in or by a saved template's id.
func (s *Service) TemplateBlocks(ctx context.Context, orgID, id, title, space string) ([]*Block, error) {
	for _, b := range builtinInfo {
		if b.ID == id {
			return BuiltinBlocks(id, title, space), nil
		}
	}
	if _, err := uuid.Parse(id); err != nil {
		return nil, ErrBad
	}
	var raw []byte
	err := s.db.QueryRow(ctx, `SELECT blocks FROM site_templates WHERE id=$1 AND org_id=$2 AND archived_at IS NULL`, id, orgID).Scan(&raw)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	var bl []*Block
	_ = json.Unmarshal(raw, &bl)
	return bl, nil
}

// SaveTemplate keeps a page's blocks as a template the next page can start from.
func (s *Service) SaveTemplate(ctx context.Context, orgID, owner, name, kind string, blocks []*Block) (*Template, error) {
	name = strings.TrimSpace(name)
	if name == "" || len([]rune(name)) > 80 || (kind != "page" && kind != "news") {
		return nil, ErrBad
	}
	clean, err := CleanBlocks(blocks)
	if err != nil {
		return nil, err
	}
	b, _ := json.Marshal(clean)
	id := uuid.NewString()
	if _, err := s.db.Exec(ctx, `INSERT INTO site_templates (id, org_id, owner_id, name, kind, blocks) VALUES ($1,$2,$3,$4,$5,$6)`, id, orgID, owner, name, kind, b); err != nil {
		return nil, err
	}
	return &Template{ID: id, Name: name, Kind: kind, About: "Saved by your team."}, nil
}

// startBlocks is the home page a new site starts from.
func (s *Service) startBlocks(ctx context.Context, orgID string, p CreateParams) ([]*Block, error) {
	t := p.Template
	if t == "" {
		t = "communication-home"
		if p.Kind == KindTeam {
			t = "team-home"
		}
	}
	return s.TemplateBlocks(ctx, orgID, t, p.Title, p.SpaceID)
}

// EnsureForSpaces gives every department and every project a site of its own, with a home page, news, a library, a task list, quick links, events
// and people, so a team has an intranet from the day it exists. A department that already has a site, live or archived, is left alone. A site whose
// department was archived is archived with it.
func (s *Service) EnsureForSpaces(ctx context.Context, orgID string) error {
	_, err := s.db.Exec(ctx, `UPDATE sites SET archived_at=now(), published=false WHERE org_id=$1 AND archived_at IS NULL AND space_id IN (SELECT id FROM spaces WHERE org_id=$1 AND deleted_at IS NOT NULL)`, orgID)
	if err != nil {
		return err
	}
	rows, err := s.db.Query(ctx, `SELECT sp.id::text, sp.name, sp.kind, sp.parent_id IS NULL, sp.created_by::text FROM spaces sp
		WHERE sp.org_id=$1 AND sp.deleted_at IS NULL AND (sp.parent_id IS NULL OR sp.kind='project')
		  AND NOT EXISTS (SELECT 1 FROM sites st WHERE st.space_id = sp.id) ORDER BY sp.created_at`, orgID)
	if err != nil {
		return err
	}
	type sp struct {
		id, name, kind, owner string
		top                   bool
	}
	var todo []sp
	for rows.Next() {
		var x sp
		if err := rows.Scan(&x.id, &x.name, &x.kind, &x.top, &x.owner); err != nil {
			rows.Close()
			return err
		}
		todo = append(todo, x)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return err
	}
	for _, x := range todo {
		title := strings.TrimSpace(x.name)
		if title == "" {
			continue
		}
		about := "The " + title + " department's site."
		if !x.top {
			about = "The " + title + " project's site."
		}
		base := slugify(title)
		if len(base) < 3 {
			base = "site-" + x.id[:6]
		}
		p := CreateParams{Title: title, Kind: KindTeam, Description: about, SpaceID: x.id}
		var lastErr error
		for _, slug := range []string{base, base + "-" + x.id[:4], "site-" + x.id[:12]} {
			p.Slug = slug
			if len(p.Slug) > 40 {
				p.Slug = strings.Trim(p.Slug[:40], "-")
			}
			blocks := BuiltinBlocks("team-home", title, x.id)
			if _, lastErr = s.insert(ctx, orgID, x.owner, p, blocks); lastErr == nil || !errors.Is(lastErr, ErrTaken) {
				break
			}
		}
		// ErrBad here is another replica having made this department's site a moment before: the next department is next.
		if lastErr != nil && !errors.Is(lastErr, ErrTaken) && !errors.Is(lastErr, ErrBad) {
			return lastErr
		}
	}
	return nil
}

// EnsureAll makes the sites every organization's departments and projects are due.
func (s *Service) EnsureAll(ctx context.Context) error {
	rows, err := s.db.Query(ctx, `SELECT id::text FROM orgs`)
	if err != nil {
		return err
	}
	var orgs []string
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			rows.Close()
			return err
		}
		orgs = append(orgs, id)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return err
	}
	var first error
	for _, o := range orgs {
		if err := s.EnsureForSpaces(ctx, o); err != nil && first == nil {
			first = err
		}
	}
	return first
}

// Keep gives every department and project its site at startup and then every few minutes, so a team has its intranet without anybody opening Sites first,
// whoever made the department (the page, an import, an agent). It stops when ctx ends.
func (s *Service) Keep(ctx context.Context, every time.Duration, log *slog.Logger) {
	run := func() {
		if err := s.EnsureAll(ctx); err != nil && ctx.Err() == nil {
			log.Warn("sites for departments", "error", err)
		}
	}
	run()
	t := time.NewTicker(every)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
			run()
		}
	}
}
