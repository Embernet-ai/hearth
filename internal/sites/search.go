package sites

import (
	"context"
	"encoding/json"
	"strings"
	"time"

	"github.com/Embernet-ai/hearth/internal/core"
)

// PlainText is the words a page's blocks hold, for a snippet and for the index.
func PlainText(bl []*Block) string {
	var b strings.Builder
	var walk func([]*Block)
	walk = func(in []*Block) {
		for _, x := range in {
			for _, s := range []string{x.Title, x.Text, x.Label} {
				if s = strings.TrimSpace(s); s != "" {
					b.WriteString(s)
					b.WriteByte(' ')
				}
			}
			for _, l := range x.Links {
				b.WriteString(l.Label + " ")
			}
			for _, c := range x.Cols {
				walk(c)
			}
		}
	}
	walk(bl)
	return strings.TrimSpace(b.String())
}

// Hit is one page found by a search.
type Hit struct {
	SiteID    string
	SiteTitle string
	Slug      string
	Title     string
	Kind      string
	Snippet   string
	Updated   time.Time
	Author    string
}

// Search finds live pages and news posts, on sites the person may read, whose title, summary or words match. siteID narrows it to one site.
func (s *Service) Search(ctx context.Context, orgID string, subjects core.Subjects, q, siteID string, limit int) ([]Hit, error) {
	q = strings.TrimSpace(q)
	if q == "" {
		return []Hit{}, nil
	}
	if limit < 1 || limit > 100 {
		limit = 20
	}
	me := subjects.Principal()
	closed := "TRUE"
	if me != "" {
		closed = core.RestrictedOK(core.EntitySpace, "s.space_id", "'"+me+"'")
	}
	args := []any{orgID, me, "%" + strings.NewReplacer(`\`, `\\`, `%`, `\%`, `_`, `\_`).Replace(q) + "%"}
	frag := visibleSites(subjects, &args)
	extra := ""
	if siteID != "" {
		args = append(args, siteID)
		extra = ` AND s.id = $` + itoa(len(args)) + `::uuid`
	}
	args = append(args, limit)
	rows, err := s.db.Query(ctx, `WITH RECURSIVE `+core.MemberSpaces("$2")+`
		SELECT s.id::text, s.title, p.slug, p.title, p.kind, p.blocks::text, p.summary, p.updated_at,
		       COALESCE((SELECT COALESCE(NULLIF(a.display_name,''), a.handle::text) FROM principals a WHERE a.id = p.author_id),'')
		FROM site_pages p JOIN sites s ON s.id = p.site_id
		WHERE s.org_id=$1 AND s.archived_at IS NULL AND p.archived_at IS NULL AND p.status='published'
		  AND (p.title ILIKE $3 ESCAPE '\' OR p.summary ILIKE $3 ESCAPE '\' OR p.blocks::text ILIKE $3 ESCAPE '\')
		  AND (s.space_id IS NULL OR `+closed+`)
		  AND (`+frag+` OR s.space_id IN (SELECT id FROM member_spaces))`+extra+`
		ORDER BY p.updated_at DESC LIMIT $`+itoa(len(args)), args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Hit{}
	low := strings.ToLower(q)
	for rows.Next() {
		var h Hit
		var raw string
		if err := rows.Scan(&h.SiteID, &h.SiteTitle, &h.Slug, &h.Title, &h.Kind, &raw, &h.Snippet, &h.Updated, &h.Author); err != nil {
			return nil, err
		}
		if h.Snippet == "" {
			h.Snippet = snippetOf(raw, low)
		}
		out = append(out, h)
	}
	return out, rows.Err()
}

// snippetOf pulls the words around the match out of a page's block JSON by reading the JSON back into blocks.
func snippetOf(raw, low string) string {
	var bl []*Block
	if err := jsonUnmarshal(raw, &bl); err != nil {
		return ""
	}
	t := PlainText(bl)
	i := strings.Index(strings.ToLower(t), low)
	if i < 0 {
		return truncate(t, 160)
	}
	start := i - 60
	if start < 0 {
		start = 0
	}
	return truncate(t[start:], 160)
}

func truncate(s string, n int) string {
	r := []rune(s)
	if len(r) <= n {
		return s
	}
	return string(r[:n]) + "..."
}

// Person is one name in a People web part.
type Person struct {
	ID   string `json:"id"`
	Name string `json:"name"`
	Role string `json:"role"`
}

// People lists who works in a site: the members of its department, and the people given the site by name. Owners come first.
func (s *Service) People(ctx context.Context, siteID, spaceID string, limit int) ([]Person, error) {
	if limit < 1 || limit > 50 {
		limit = 12
	}
	rows, err := s.db.Query(ctx, `SELECT id::text, name, role FROM (
		SELECT p.id, COALESCE(NULLIF(p.display_name,''), p.handle::text) AS name, 'Owner' AS role, 0 AS o FROM principals p
		  JOIN grants g ON g.subject_key = 'principal:' || p.id::text AND g.entity_type='site' AND g.entity_id=$1 AND g.level='admin'
		 WHERE p.kind='user' AND p.status='active'
		UNION
		SELECT p.id, COALESCE(NULLIF(p.display_name,''), p.handle::text), 'Member', 1 FROM principals p
		  JOIN grants g ON g.subject_key = 'principal:' || p.id::text AND g.entity_type='site' AND g.entity_id=$1 AND g.level='edit'
		 WHERE p.kind='user' AND p.status='active'
		UNION
		SELECT p.id, COALESCE(NULLIF(p.display_name,''), p.handle::text), 'Member', 2 FROM principals p
		  JOIN principal_departments d ON d.principal_id = p.id AND NULLIF($2::text,'') IS NOT NULL AND d.space_id = NULLIF($2::text,'')::uuid
		 WHERE p.kind='user' AND p.status='active') x
		GROUP BY id, name, role, o ORDER BY min(o), lower(name) LIMIT $3`, siteID, spaceID, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Person{}
	seen := map[string]bool{}
	for rows.Next() {
		var p Person
		if err := rows.Scan(&p.ID, &p.Name, &p.Role); err != nil {
			return nil, err
		}
		if !seen[p.ID] {
			seen[p.ID] = true
			out = append(out, p)
		}
	}
	return out, rows.Err()
}

func jsonUnmarshal(s string, v any) error { return json.Unmarshal([]byte(s), v) }
