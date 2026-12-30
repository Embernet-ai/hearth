package pubsearch

import (
	"context"
	_ "embed"
	"encoding/json"
	"net/http"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/Embernet-ai/hearth/internal/usearch"
)

//go:embed widget.js
var widgetJS []byte

// API is the public, read only query surface: it serves the search box script and answers its questions. It holds no session and no
// write route except the refresh nudge, which is not reachable from outside the cluster.
type API struct {
	Store   *Store
	Sites   []Site
	Version string
	// Refresh is called by POST /v1/refresh; nil answers 404.
	Refresh func()
	// Origins are the public origins CORS allows, derived from Sites when empty.
	Origins []string
	// Wait bounds one query.
	Wait time.Duration
}

// Handler is the mux for search.embernet.ai.
func (a *API) Handler() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /v1/search", a.search)
	mux.HandleFunc("GET /widget.js", a.asset("text/javascript; charset=utf-8", widgetJS))
	mux.HandleFunc("GET /healthz", a.health)
	mux.HandleFunc("POST /v1/refresh", a.refresh)
	return a.wrap(mux)
}

func (a *API) origins() map[string]bool {
	m := map[string]bool{}
	for _, o := range a.Origins {
		m[o] = true
	}
	if len(a.Origins) == 0 {
		for _, s := range a.Sites {
			m["https://"+s.Host] = true
		}
	}
	return m
}

func (a *API) wrap(next http.Handler) http.Handler {
	ok := a.origins()
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		h := w.Header()
		// The host is for the sites' search box only, never an index of its own (memory internal-apps-never-indexed).
		h.Set("X-Robots-Tag", "noindex, nofollow")
		h.Set("X-Content-Type-Options", "nosniff")
		if o := r.Header.Get("Origin"); o != "" && ok[o] {
			h.Set("Access-Control-Allow-Origin", o)
			h.Set("Vary", "Origin")
		}
		next.ServeHTTP(w, r)
	})
}

func (a *API) asset(ct string, b []byte) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", ct)
		w.Header().Set("Access-Control-Allow-Origin", "*")
		w.Header().Set("Cache-Control", "public, max-age=300")
		_, _ = w.Write(b)
	}
}

// Group is one site's results in an answer.
type Group struct {
	Site  string `json:"site"`
	Name  string `json:"siteName"`
	Items []Item `json:"items"`
}

// Item is one result, in the shape of usearch.Item: title and snippet are escaped text with <mark>, and nothing else is HTML.
type Item struct {
	ID      string `json:"id"`
	Title   string `json:"title"`
	Snippet string `json:"snippet"`
	URL     string `json:"url"`
	Lang    string `json:"lang"`
	Site    string `json:"site"`
}

func (a *API) search(w http.ResponseWriter, r *http.Request) {
	q := strings.TrimSpace(r.URL.Query().Get("q"))
	if rs := []rune(q); len(rs) > 200 {
		q = string(rs[:200])
	}
	if utf8.RuneCountInString(q) < 2 {
		writeJSON(w, http.StatusOK, map[string]any{"q": q, "total": 0, "groups": []Group{}})
		return
	}
	limit, _ := strconv.Atoi(r.URL.Query().Get("limit"))
	offset, _ := strconv.Atoi(r.URL.Query().Get("offset"))
	quick := r.URL.Query().Get("quick") == "1"
	site := r.URL.Query().Get("site")
	wait := a.Wait
	if wait <= 0 {
		wait = 3 * time.Second
	}
	ctx, cancel := context.WithTimeout(r.Context(), wait)
	defer cancel()
	terms := usearch.Terms(q)
	var home []string
	for _, h := range strings.Split(r.URL.Query().Get("home"), ",") {
		if h = strings.TrimSpace(h); h != "" {
			home = append(home, h)
		}
	}
	o := SearchOpts{Site: site, Lang: r.URL.Query().Get("lang"), Home: home, Limit: limit, Skip: min(max(offset, 0), 1000), Terms: terms}
	if quick {
		// A dropdown shows a few from each site: take a wide page and trim per site.
		o.Limit, o.Skip = 30, 0
	}
	hits, total, err := a.Store.Search(ctx, a.Sites, q, o)
	if err != nil {
		http.Error(w, "search is not available right now", http.StatusServiceUnavailable)
		return
	}
	order := []string{}
	by := map[string]*Group{}
	for _, h := range hits {
		g, ok := by[h.Site]
		if !ok {
			g = &Group{Site: h.Site, Name: h.SiteName}
			by[h.Site] = g
			order = append(order, h.Site)
		}
		if quick && len(g.Items) >= 3 {
			continue
		}
		g.Items = append(g.Items, Item{ID: h.URL, Title: usearch.Highlight(h.Title, terms), Snippet: usearch.Highlight(h.Snippet, terms), URL: h.URL, Lang: h.Lang, Site: h.Site})
	}
	groups := make([]Group, 0, len(order))
	for _, k := range order {
		groups = append(groups, *by[k])
	}
	w.Header().Set("Cache-Control", "no-store")
	writeJSON(w, http.StatusOK, map[string]any{"q": q, "total": total, "groups": groups})
}

func (a *API) health(w http.ResponseWriter, r *http.Request) {
	ctx, cancel := context.WithTimeout(r.Context(), 3*time.Second)
	defer cancel()
	counts, last, err := a.Store.Counts(ctx)
	if err != nil {
		http.Error(w, "database not reachable", http.StatusServiceUnavailable)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"version": a.Version, "lastFetch": last, "pages": counts})
}

func (a *API) refresh(w http.ResponseWriter, r *http.Request) {
	// Only a caller inside the cluster: the public edge sets X-Forwarded-For, an in-cluster Service call does not.
	if a.Refresh == nil || r.Header.Get("X-Forwarded-For") != "" {
		http.NotFound(w, r)
		return
	}
	a.Refresh()
	w.WriteHeader(http.StatusAccepted)
}

func writeJSON(w http.ResponseWriter, code int, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(code)
	_ = json.NewEncoder(w).Encode(v)
}
