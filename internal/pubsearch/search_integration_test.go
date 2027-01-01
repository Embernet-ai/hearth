package pubsearch

import (
	"context"
	"crypto/tls"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/Embernet-ai/hearth/internal/platform/pg"
	"github.com/Embernet-ai/hearth/internal/platform/pg/pgtest"
	"log/slog"
	"os"
)

func page(lang, title, canonical, robots, body string) string {
	r := ""
	if robots != "" {
		r = `<meta name="robots" content="` + robots + `">`
	}
	c := ""
	if canonical != "" {
		c = `<link rel="canonical" href="` + canonical + `">`
	}
	return fmt.Sprintf(`<html lang="%s"><head><title>%s</title>%s%s</head><body><main><h1>%s</h1><p>%s</p></main></body></html>`, lang, title, r, c, title, body)
}

// A fake of the public estate: one TLS server answers for embernet.ai and hotloop.io by Host header, the way a site's in-cluster Service does.
type estate struct {
	mu    sync.Mutex
	pages map[string]string // host+path -> html
	map_  map[string][]string
	hits  map[string]int
}

func (e *estate) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	e.mu.Lock()
	defer e.mu.Unlock()
	key := r.Host + r.URL.Path
	e.hits[key]++
	if r.URL.Path == "/sitemap.xml" {
		var b strings.Builder
		b.WriteString(`<urlset>`)
		for _, u := range e.map_[r.Host] {
			b.WriteString("<url><loc>" + u + "</loc><lastmod>2026-12-01</lastmod></url>")
		}
		b.WriteString(`</urlset>`)
		w.Header().Set("Content-Type", "application/xml")
		fmt.Fprint(w, b.String())
		return
	}
	if strings.HasSuffix(r.URL.Path, "/moved") {
		http.Redirect(w, r, "/elsewhere", http.StatusMovedPermanently)
		return
	}
	if strings.HasSuffix(r.URL.Path, "/header-noindex") {
		w.Header().Set("X-Robots-Tag", "noindex")
	}
	if p, ok := e.pages[key]; ok {
		w.Header().Set("Content-Type", "text/html")
		fmt.Fprint(w, p)
		return
	}
	http.NotFound(w, r)
}

func TestCrawlAndSearch(t *testing.T) {
	ctx := context.Background()
	dsn := pgtest.Database(t, "hearth_test_pubsearch")
	pools, err := pg.Open(ctx, pg.DefaultOptions(dsn))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(pools.Close)
	if err := pg.Migrate(ctx, pools, slog.New(slog.NewTextHandler(os.Stderr, &slog.HandlerOptions{Level: slog.LevelError}))); err != nil {
		t.Fatal(err)
	}
	if _, err := pools.Web.Exec(ctx, `DELETE FROM public_pages`); err != nil {
		t.Fatal(err)
	}

	est := &estate{hits: map[string]int{}, pages: map[string]string{
		"embernet.ai/zero-inbound-ports.html": page("en", "Zero inbound ports", "https://embernet.ai/zero-inbound-ports.html", "", "No port opens at the plant, so nothing can be scanned from outside."),
		"embernet.ai/noindex.html":            page("en", "Zero secret", "https://embernet.ai/noindex.html", "noindex", "zero secret"),
		"embernet.ai/header-noindex":          page("en", "Zero header", "", "", "zero header"),
		"embernet.ai/wrong-canonical.html":    page("en", "Zero canonical", "https://embernet.ai/other.html", "", "zero canonical"),
		"hotloop.io/ja/data.html":             page("ja", "産業データ", "https://hotloop.io/ja/data.html", "", "工場のデータをすべて一つの画面で見る"),
		"hotloop.io/docs/install":             page("en", "Install HotLoop", "https://hotloop.io/docs/install", "", "Zero inbound ports on the install."),
	}, map_: map[string][]string{
		"embernet.ai": {"https://embernet.ai/zero-inbound-ports.html", "https://embernet.ai/noindex.html", "https://embernet.ai/header-noindex", "https://embernet.ai/wrong-canonical.html", "https://embernet.ai/moved",
			"https://hearth.fireballz.ai/secret", "http://embernet.ai/plain.html"},
		"hotloop.io": {"https://hotloop.io/ja/data.html", "https://hotloop.io/docs/install"},
	}}
	srv := httptest.NewTLSServer(est)
	t.Cleanup(srv.Close)

	sites := []Site{
		{Key: "embernet", Name: "EmberNET", Host: "embernet.ai", Sitemap: "https://embernet.ai/sitemap.xml", Base: srv.URL},
		{Key: "hotloop", Name: "HotLoop", Host: "hotloop.io", Sitemap: "https://hotloop.io/sitemap.xml", Base: srv.URL},
	}
	store := &Store{Pool: pools.Web}
	c := &Crawler{Store: store, Sites: sites, Client: &http.Client{Timeout: 5 * time.Second,
		Transport:     &http.Transport{TLSClientConfig: &tls.Config{InsecureSkipVerify: true}},
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}}

	res, err := c.Refresh(ctx, false)
	if err != nil {
		t.Fatal(err)
	}
	if res.SitemapErrors != 0 {
		t.Fatalf("sitemap errors: %+v", res)
	}
	var n int
	if err := pools.Web.QueryRow(ctx, `SELECT count(*) FROM public_pages`).Scan(&n); err != nil || n != 3 {
		t.Fatalf("want 3 indexed pages (one embernet, two hotloop), got %d err %v result %+v", n, err, res)
	}
	var internal int
	_ = pools.Web.QueryRow(ctx, `SELECT count(*) FROM public_pages WHERE url LIKE '%hearth.fireballz.ai%' OR url LIKE 'http://%'`).Scan(&internal)
	if internal != 0 {
		t.Fatalf("an internal or plain http URL reached the index")
	}
	for k := range est.hits {
		if strings.HasPrefix(k, "hearth.fireballz.ai") {
			t.Fatalf("the crawler asked an internal host: %s", k)
		}
	}

	// a query in English finds the English pages across sites, in Japanese by bigrams
	hits, total, err := store.Search(ctx, sites, "zero inbound", SearchOpts{Limit: 10, Terms: []string{"zero", "inbound"}})
	if err != nil || total != 2 || len(hits) != 2 {
		t.Fatalf("english: total %d hits %d err %v", total, len(hits), err)
	}
	if hits[0].Snippet == "" {
		t.Errorf("snippet empty")
	}
	hits, _, err = store.Search(ctx, sites, "データ", SearchOpts{Limit: 10})
	if err != nil || len(hits) != 1 || hits[0].Title != "産業データ" {
		t.Fatalf("japanese: %v %v", hits, err)
	}
	hits, _, _ = store.Search(ctx, sites, "工場のデ", SearchOpts{Limit: 10})
	if len(hits) != 1 {
		t.Fatalf("japanese prefix: %v", hits)
	}
	// language first: the Japanese page leads for a Japanese box even with a weaker score
	counts, _, err := store.Counts(ctx)
	if err != nil || counts["embernet"] != 1 || counts["hotloop"] != 1 || counts["hotloop-docs"] != 1 {
		t.Fatalf("counts per site chip: %v %v", counts, err)
	}
	hits, _, _ = store.Search(ctx, sites, "zero", SearchOpts{Limit: 10, Site: "hotloop-docs"})
	if len(hits) != 1 || !strings.Contains(hits[0].URL, "hotloop.io") {
		t.Fatalf("site filter: %v", hits)
	}

	// the asker's own site ranks first, whatever the score
	hits, _, _ = store.Search(ctx, sites, "zero", SearchOpts{Limit: 10, Home: []string{"hotloop-docs"}})
	if len(hits) != 2 || !strings.Contains(hits[0].URL, "hotloop.io/docs") {
		t.Fatalf("home site first: %v", hits)
	}
	hits, _, _ = store.Search(ctx, sites, "zero", SearchOpts{Limit: 10, Home: []string{"embernet"}})
	if len(hits) != 2 || !strings.Contains(hits[0].URL, "embernet.ai") {
		t.Fatalf("home site first (embernet): %v", hits)
	}

	// a path another app owns is read at the public address, not the site pod
	if !(Site{Base: "http://x", PublicPaths: []string{"/blog"}}).publicPath("/blog/posts/a") || (Site{PublicPaths: []string{"/blog"}}).publicPath("/blogger") {
		t.Fatalf("publicPath")
	}

	// a page that leaves its sitemap leaves the index; a sitemap that cannot be read removes nothing
	est.mu.Lock()
	est.map_["hotloop.io"] = est.map_["hotloop.io"][:1]
	est.mu.Unlock()
	if _, err := c.Refresh(ctx, false); err != nil {
		t.Fatal(err)
	}
	_ = pools.Web.QueryRow(ctx, `SELECT count(*) FROM public_pages`).Scan(&n)
	if n != 2 {
		t.Fatalf("after the docs page left its sitemap want 2, got %d", n)
	}
	broken := &Crawler{Store: store, Sites: []Site{{Key: "embernet", Name: "EmberNET", Host: "embernet.ai", Sitemap: "https://embernet.ai/missing.xml", Base: srv.URL}}, Client: c.Client}
	r2, _ := broken.Refresh(ctx, false)
	_ = pools.Web.QueryRow(ctx, `SELECT count(*) FROM public_pages`).Scan(&n)
	if r2.SitemapErrors != 1 || n != 2 {
		// missing.xml answers the 404 page, which is not XML: counted as an error, nothing removed
		t.Fatalf("a bad sitemap must remove nothing: %+v n=%d", r2, n)
	}

	// the API
	api := &API{Store: store, Sites: sites, Version: "test"}
	h := api.Handler()
	req := httptest.NewRequest("GET", "/v1/search?q=zero%20inbound&quick=1", nil)
	req.Header.Set("Origin", "https://embernet.ai")
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != 200 || rec.Header().Get("X-Robots-Tag") == "" || rec.Header().Get("Access-Control-Allow-Origin") != "https://embernet.ai" {
		t.Fatalf("api: %d %v", rec.Code, rec.Header())
	}
	var body struct {
		Total  int     `json:"total"`
		Groups []Group `json:"groups"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil || len(body.Groups) == 0 {
		t.Fatalf("api body: %s %v", rec.Body.String(), err)
	}
	if !strings.Contains(body.Groups[0].Items[0].Title, "<mark>") {
		t.Errorf("results carry no highlight: %s", rec.Body.String())
	}
	req = httptest.NewRequest("GET", "/v1/search?q=zero", nil)
	req.Header.Set("Origin", "https://evil.example")
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Header().Get("Access-Control-Allow-Origin") != "" {
		t.Errorf("CORS let a foreign origin in")
	}
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest("GET", "/widget.js", nil))
	if rec.Code != 200 || !strings.Contains(rec.Body.String(), "ember-site-search") {
		t.Errorf("widget.js not served")
	}
	rec = httptest.NewRecorder()
	rq := httptest.NewRequest("POST", "/v1/refresh", nil)
	rq.Header.Set("X-Forwarded-For", "203.0.113.9")
	h.ServeHTTP(rec, rq)
	if rec.Code != 404 {
		t.Errorf("refresh reachable from the edge: %d", rec.Code)
	}
}
