package pubsearch

import (
	"context"
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"
)

const (
	maxSitemap  = 50 << 20 // sitemaps.org allows 50 MB (lesson L1055)
	maxPageSize = 6 << 20
	fetchWait   = 15 * time.Second
	crawlers    = 4
)

// Crawler reads the sitemaps of the public sites and keeps their canonical, indexable pages in the Store.
type Crawler struct {
	Store  *Store
	Sites  []Site
	Client *http.Client
	Log    *slog.Logger
}

type entry struct {
	loc     string
	lastmod time.Time
	site    Site
}

type urlset struct {
	URLs []struct {
		Loc     string `xml:"loc"`
		Lastmod string `xml:"lastmod"`
	} `xml:"url"`
	Sitemaps []struct {
		Loc string `xml:"loc"`
	} `xml:"sitemap"`
}

func (c *Crawler) client() *http.Client {
	if c.Client != nil {
		return c.Client
	}
	return &http.Client{Timeout: fetchWait, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
}

func (c *Crawler) log() *slog.Logger {
	if c.Log != nil {
		return c.Log
	}
	return slog.Default()
}

// get reads one public URL, from the site's in-cluster address when it has one (the public host goes in the Host header). A redirect
// is returned as it came, never followed.
func (c *Crawler) get(ctx context.Context, s Site, raw string, limit int64) (*http.Response, []byte, error) {
	target := raw
	u, err := url.Parse(raw)
	if err != nil {
		return nil, nil, err
	}
	if s.Base != "" && !s.publicPath(u.Path) {
		b, err := url.Parse(s.Base)
		if err != nil {
			return nil, nil, err
		}
		u.Scheme, u.Host = b.Scheme, b.Host
		target = u.String()
	}
	ctx, cancel := context.WithTimeout(ctx, fetchWait)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, target, nil)
	if err != nil {
		return nil, nil, err
	}
	req.Host = s.Host
	req.Header.Set("User-Agent", "EmberNet-SiteSearch/1")
	resp, err := c.client().Do(req)
	if err != nil {
		return nil, nil, err
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(io.LimitReader(resp.Body, limit))
	return resp, body, err
}

func (c *Crawler) siteForURL(raw string, fallback Site) Site {
	if u, err := url.Parse(raw); err == nil {
		for _, s := range c.Sites {
			if s.Host == u.Host {
				return s
			}
		}
	}
	return fallback
}

func (c *Crawler) hostKnown(raw string) bool {
	u, err := url.Parse(raw)
	if err != nil || u.Scheme != "https" {
		return false
	}
	for _, s := range c.Sites {
		if s.Host == u.Host {
			return true
		}
	}
	return false
}

// sitemap lists the page entries of one sitemap, following sitemap indexes. Only entries on a host we index, over https, are kept: an
// internal host named in a sitemap is dropped here and never fetched.
func (c *Crawler) sitemap(ctx context.Context, s Site, loc string, depth int) ([]entry, error) {
	if depth > 3 {
		return nil, errors.New("sitemap index nested too deep")
	}
	resp, body, err := c.get(ctx, s, loc, maxSitemap)
	if err != nil {
		return nil, err
	}
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("%s answered %d", loc, resp.StatusCode)
	}
	var set urlset
	if err := xml.Unmarshal(body, &set); err != nil {
		return nil, fmt.Errorf("%s: %w", loc, err)
	}
	var out []entry
	for _, sm := range set.Sitemaps {
		sub := strings.TrimSpace(sm.Loc)
		if !c.hostKnown(sub) {
			continue
		}
		got, err := c.sitemap(ctx, c.siteForURL(sub, s), sub, depth+1)
		if err != nil {
			return nil, err
		}
		out = append(out, got...)
	}
	for _, u := range set.URLs {
		l := strings.TrimSpace(u.Loc)
		if !c.hostKnown(l) {
			continue
		}
		var lm time.Time
		for _, layout := range []string{time.RFC3339, "2006-01-02"} {
			if t, err := time.Parse(layout, strings.TrimSpace(u.Lastmod)); err == nil {
				lm = t
				break
			}
		}
		out = append(out, entry{loc: l, lastmod: lm, site: c.siteForURL(l, s)})
	}
	return out, nil
}

// Eligible says whether a fetched page belongs in the index: it answered 200 itself, says nothing against indexing, and names itself as
// canonical when it names one. The same rules the SEO gate holds the sitemaps to.
func Eligible(pageURL string, resp *http.Response, p *Page) (bool, string) {
	if resp.StatusCode != http.StatusOK {
		return false, fmt.Sprintf("answered %d", resp.StatusCode)
	}
	if strings.Contains(strings.ToLower(resp.Header.Get("X-Robots-Tag")), "noindex") || p.NoIndex {
		return false, "noindex"
	}
	if ct := resp.Header.Get("Content-Type"); ct != "" && !strings.Contains(strings.ToLower(ct), "html") {
		return false, "not html"
	}
	if p.Canonical != "" && strings.TrimRight(p.Canonical, "/") != strings.TrimRight(pageURL, "/") {
		return false, "canonical is " + p.Canonical
	}
	return true, ""
}

// Result counts one refresh.
type Result struct {
	Listed, Fetched, Kept, Skipped, Removed int
	SitemapErrors                           int
}

// Refresh reads every sitemap and fetches the pages that are new or whose lastmod moved (all of them when full), then drops the pages
// that left their sitemap. Nothing is dropped when a sitemap could not be read, so a bad hour never empties the index.
func (c *Crawler) Refresh(ctx context.Context, full bool) (Result, error) {
	var res Result
	seen := map[string]entry{}
	for _, s := range c.Sites {
		got, err := c.sitemap(ctx, s, s.Sitemap, 0)
		if err != nil {
			res.SitemapErrors++
			c.log().Warn("public search: sitemap not read", "sitemap", s.Sitemap, "error", err)
			continue
		}
		for _, e := range got {
			seen[e.loc] = e
		}
	}
	res.Listed = len(seen)
	known, err := c.Store.Known(ctx)
	if err != nil {
		return res, err
	}
	var todo []entry
	for loc, e := range seen {
		k, have := known[loc]
		if full || !have || !e.lastmod.IsZero() && !e.lastmod.Equal(k.Lastmod) {
			todo = append(todo, e)
		}
	}
	var mu sync.Mutex
	var wg sync.WaitGroup
	sem := make(chan struct{}, crawlers)
	for _, e := range todo {
		wg.Add(1)
		sem <- struct{}{}
		go func(e entry) {
			defer wg.Done()
			defer func() { <-sem }()
			kept, skipped, err := c.page(ctx, e, known[e.loc])
			mu.Lock()
			defer mu.Unlock()
			res.Fetched++
			switch {
			case err != nil:
				c.log().Warn("public search: page not read", "url", e.loc, "error", err)
			case kept:
				res.Kept++
			case skipped:
				res.Skipped++
			}
		}(e)
	}
	wg.Wait()
	if res.SitemapErrors == 0 {
		var gone []string
		for u := range known {
			if _, ok := seen[u]; !ok {
				gone = append(gone, u)
			}
		}
		if err := c.Store.Delete(ctx, gone); err != nil {
			return res, err
		}
		res.Removed = len(gone)
	}
	return res, nil
}

// page reads one page and stores it, or removes it when it is no longer eligible.
func (c *Crawler) page(ctx context.Context, e entry, k Known) (kept, skipped bool, err error) {
	resp, body, err := c.get(ctx, e.site, e.loc, maxPageSize)
	if err != nil {
		return false, false, err
	}
	// A busy or failing site is not a page that left: keep what is stored and read it again next refresh.
	if resp.StatusCode >= 500 || resp.StatusCode == http.StatusTooManyRequests {
		return false, false, fmt.Errorf("%s answered %d", e.loc, resp.StatusCode)
	}
	p, err := Extract(e.loc, body)
	if err != nil {
		return false, false, err
	}
	if ok, _ := Eligible(e.loc, resp, p); !ok {
		return false, true, c.Store.Delete(ctx, []string{e.loc})
	}
	key, _, _ := SiteFor(c.Sites, e.loc)
	if k.Hash != "" && k.Hash == Hash(p) {
		return true, false, c.Store.Touch(ctx, e.loc, e.lastmod)
	}
	return true, false, c.Store.Upsert(ctx, key, p, e.lastmod)
}

func (s Site) publicPath(p string) bool {
	for _, x := range s.PublicPaths {
		if hasPrefix(p, x) {
			return true
		}
	}
	return false
}
