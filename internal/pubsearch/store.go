package pubsearch

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

// Store is the public_pages table.
type Store struct{ Pool *pgxpool.Pool }

// Hit is one result.
type Hit struct {
	URL         string    `json:"url"`
	Site        string    `json:"site"`
	SiteName    string    `json:"siteName"`
	Lang        string    `json:"lang"`
	Title       string    `json:"title"`
	Description string    `json:"description"`
	Snippet     string    `json:"snippet"`
	Lastmod     time.Time `json:"lastmod,omitempty"`
	rank        float64
	body        string
}

// Known is what the table already holds of a page, so a refresh fetches only what moved.
type Known struct {
	Lastmod time.Time
	Hash    string
}

// Hash is the content hash kept with a page.
func Hash(p *Page) string {
	h := sha256.Sum256([]byte(p.Title + "\x00" + p.Description + "\x00" + p.Headings + "\x00" + p.Body))
	return hex.EncodeToString(h[:])
}

// Upsert stores one page.
func (s *Store) Upsert(ctx context.Context, siteKey string, p *Page, lastmod time.Time) error {
	var lm any
	if !lastmod.IsZero() {
		lm = lastmod
	}
	_, err := s.Pool.Exec(ctx, `
INSERT INTO public_pages (url, site, lang, title, description, body, title_tok, head_tok, body_tok, lastmod, content_hash, fetched_at)
VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11, now())
ON CONFLICT (url) DO UPDATE SET site=$2, lang=$3, title=$4, description=$5, body=$6, title_tok=$7, head_tok=$8, body_tok=$9,
  lastmod=$10, content_hash=$11, fetched_at=now()`,
		p.URL, siteKey, p.Lang, p.Title, p.Description, p.Body, Join(p.Title), Join(p.Headings+" "+p.Description), Join(p.Body), lm, Hash(p))
	return err
}

// Touch records that a page was read again and has not changed.
func (s *Store) Touch(ctx context.Context, url string, lastmod time.Time) error {
	var lm any
	if !lastmod.IsZero() {
		lm = lastmod
	}
	_, err := s.Pool.Exec(ctx, `UPDATE public_pages SET fetched_at = now(), lastmod = $2 WHERE url = $1`, url, lm)
	return err
}

// Known lists every stored page's lastmod and hash.
func (s *Store) Known(ctx context.Context) (map[string]Known, error) {
	rows, err := s.Pool.Query(ctx, `SELECT url, coalesce(lastmod, 'epoch'), content_hash FROM public_pages`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[string]Known{}
	for rows.Next() {
		var u string
		var k Known
		if err := rows.Scan(&u, &k.Lastmod, &k.Hash); err != nil {
			return nil, err
		}
		out[u] = k
	}
	return out, rows.Err()
}

// Delete removes pages that left their sitemap.
func (s *Store) Delete(ctx context.Context, urls []string) error {
	if len(urls) == 0 {
		return nil
	}
	_, err := s.Pool.Exec(ctx, `DELETE FROM public_pages WHERE url = ANY($1)`, urls)
	return err
}

// Counts is how many pages each site holds, for /healthz.
func (s *Store) Counts(ctx context.Context) (map[string]int, time.Time, error) {
	rows, err := s.Pool.Query(ctx, `SELECT site, count(*), max(fetched_at) FROM public_pages GROUP BY site`)
	if err != nil {
		return nil, time.Time{}, err
	}
	defer rows.Close()
	out := map[string]int{}
	var last time.Time
	for rows.Next() {
		var site string
		var n int
		var at time.Time
		if err := rows.Scan(&site, &n, &at); err != nil {
			return nil, time.Time{}, err
		}
		out[site] = n
		if at.After(last) {
			last = at
		}
	}
	return out, last, rows.Err()
}

// SearchOpts narrows a search.
type SearchOpts struct {
	Site  string   // one site key, or empty for all
	Lang  string   // the language of the box asking: its pages rank first
	Home  []string // the site keys of the box asking: its own site ranks next
	Limit int
	Skip  int
	Terms []string // words to mark in snippets
}

// Search finds pages for what a person typed. Pages in the asker's language rank first, then the asker's own site, then the score.
func (s *Store) Search(ctx context.Context, sites []Site, q string, o SearchOpts) ([]Hit, int, error) {
	tq := Query(q)
	if tq == "" {
		return nil, 0, nil
	}
	if o.Limit <= 0 || o.Limit > 50 {
		o.Limit = 10
	}
	args := []any{tq, o.Limit, o.Skip, strings.ToLower(o.Lang)}
	where := `tsv @@ to_tsquery('simple', $1)`
	if o.Site != "" {
		args = append(args, o.Site)
		where += fmt.Sprintf(` AND site = $%d`, len(args))
	}
	home := o.Home
	if home == nil {
		home = []string{}
	}
	args = append(args, home)
	homeArg := len(args)
	rows, err := s.Pool.Query(ctx, fmt.Sprintf(`
SELECT url, site, lang, title, description, body, coalesce(lastmod, 'epoch'), ts_rank_cd(tsv, to_tsquery('simple', $1)) AS score,
       count(*) OVER () AS total
  FROM public_pages WHERE %s
 ORDER BY (lower(lang) = $4) DESC, (site = ANY($%d)) DESC, score DESC, url
 LIMIT $2 OFFSET $3`, where, homeArg), args...)
	if err != nil {
		return nil, 0, err
	}
	defer rows.Close()
	return scan(rows, sites, o)
}

func scan(rows pgx.Rows, sites []Site, o SearchOpts) ([]Hit, int, error) {
	var out []Hit
	total := 0
	for rows.Next() {
		var h Hit
		var site string
		if err := rows.Scan(&h.URL, &site, &h.Lang, &h.Title, &h.Description, &h.body, &h.Lastmod, &h.rank, &total); err != nil {
			return nil, 0, err
		}
		h.Site = site
		_, h.SiteName, _ = SiteFor(sites, h.URL)
		h.Snippet = Snippet(h.body, h.Description, o.Terms)
		h.body = ""
		out = append(out, h)
	}
	return out, total, rows.Err()
}

// Snippet is a window of the page around the first word found, or its description when none is in the body.
func Snippet(body, description string, terms []string) string {
	low := strings.ToLower(body)
	at := -1
	for _, t := range terms {
		if i := strings.Index(low, strings.ToLower(t)); i >= 0 && (at < 0 || i < at) {
			at = i
		}
	}
	if at < 0 {
		if description != "" {
			return description
		}
		at = 0
	}
	r := []rune(body)
	start := utf8.RuneCountInString(body[:min(at, len(body))]) - 40
	if start < 0 {
		start = 0
	}
	end := min(start+200, len(r))
	return strings.TrimSpace(string(r[start:end]))
}
