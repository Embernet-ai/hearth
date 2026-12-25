package web

// What the assistant in a document can write from beyond the person's own documents: messages from their mailbox, web pages they name, and a web search the
// person asks for with Try again with search. Plus pictures from the web for Insert, Image, Search the web: free-licensed ones from Openverse. Every
// address is fetched by internal/safefetch, so nothing inside our network can be reached, and only the words the person typed go out.

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/url"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"

	"golang.org/x/net/html"

	"github.com/Embernet-ai/hearth/internal/auth"
	"github.com/Embernet-ai/hearth/internal/docassist"
	"github.com/Embernet-ai/hearth/internal/safefetch"
)

var webPages = safefetch.New(safefetch.Options{MaxBytes: 2 << 20, Timeout: 12 * time.Second, CacheFor: 10 * time.Minute, CacheMax: 64})
var webPictures = safefetch.New(safefetch.Options{Types: []string{"image/png", "image/jpeg", "image/gif", "image/webp"}, MaxBytes: 8 << 20, Timeout: 15 * time.Second, CacheFor: time.Hour, CacheMax: 128})

// pageText is the words of a web page: its title, and its text without scripts, styles, menus and footers, in plain lines.
func pageText(body []byte) (title, text string) {
	z := html.NewTokenizer(bytes.NewReader(body))
	skip := 0
	inTitle := false
	var b strings.Builder
	for {
		switch z.Next() {
		case html.ErrorToken:
			return strings.TrimSpace(title), squeeze(b.String())
		case html.StartTagToken:
			name, _ := z.TagName()
			switch string(name) {
			case "script", "style", "noscript", "nav", "footer", "header", "aside", "form", "svg", "template":
				skip++
			case "title":
				inTitle = true
			case "p", "br", "div", "li", "h1", "h2", "h3", "h4", "h5", "h6", "tr":
				b.WriteString("\n")
			}
		case html.EndTagToken:
			name, _ := z.TagName()
			switch string(name) {
			case "script", "style", "noscript", "nav", "footer", "header", "aside", "form", "svg", "template":
				if skip > 0 {
					skip--
				}
			case "title":
				inTitle = false
			}
		case html.TextToken:
			t := string(z.Text())
			if inTitle {
				title += t
			} else if skip == 0 {
				b.WriteString(t)
			}
		}
	}
}

var spaces = regexp.MustCompile(`[ \t\r\f\v]+`)
var blankLines = regexp.MustCompile(`\n\s*\n+`)

func squeeze(s string) string {
	s = spaces.ReplaceAllString(s, " ")
	s = blankLines.ReplaceAllString(s, "\n")
	lines := strings.Split(s, "\n")
	for i := range lines {
		lines[i] = strings.TrimSpace(lines[i])
	}
	return strings.TrimSpace(strings.Join(lines, "\n"))
}

// searchExtracts reads the answer of Wikipedia's search: the pages in the order the search ranked them, each with its title and the opening of its text.
func searchExtracts(body []byte) []docassist.Source {
	var r struct {
		Query struct {
			Pages map[string]struct {
				Title   string `json:"title"`
				Index   int    `json:"index"`
				Extract string `json:"extract"`
			} `json:"pages"`
		} `json:"query"`
	}
	if json.Unmarshal(body, &r) != nil {
		return nil
	}
	type hit struct {
		i int
		s docassist.Source
	}
	var hits []hit
	for _, p := range r.Query.Pages {
		if strings.TrimSpace(p.Extract) != "" {
			hits = append(hits, hit{p.Index, docassist.Source{Title: "Wikipedia: " + p.Title, Text: strings.TrimSpace(p.Extract)}})
		}
	}
	sort.Slice(hits, func(a, b int) bool { return hits[a].i < hits[b].i })
	out := make([]docassist.Source, 0, len(hits))
	for _, h := range hits {
		out = append(out, h.s)
	}
	return out
}

// webSearchSources is what a search for the person's words finds: the openings of the three best Wikipedia pages.
func webSearchSources(ctx context.Context, q string) []docassist.Source {
	q = strings.Join(strings.Fields(q), " ")
	if len(q) > 200 {
		q = q[:200]
	}
	if q == "" {
		return nil
	}
	u := "https://en.wikipedia.org/w/api.php?action=query&format=json&generator=search&gsrlimit=3&prop=extracts&exintro=1&explaintext=1&exlimit=3&gsrsearch=" + url.QueryEscape(q)
	res, err := webPages.Get(ctx, u)
	if err != nil {
		return nil
	}
	return searchExtracts(res.Body)
}

// extraSources is everything beyond the person's own documents that they asked the assistant to read.
func (s *Server) extraSources(r *http.Request, id *auth.Identity, mailUIDs []uint32, addrs []string, search bool, prompt string) []docassist.Source {
	var out []docassist.Source
	if s.mbx != nil {
		for i, uid := range mailUIDs {
			if i >= 3 {
				break
			}
			if m, err := s.mbx.Peek(r.Context(), id.OrgID, id.PrincipalID, "Inbox", uid); err == nil && strings.TrimSpace(m.Text) != "" {
				out = append(out, docassist.Source{Title: "Mail from " + m.From + ": " + m.Subject, Text: m.Text})
			}
		}
	}
	for i, a := range addrs {
		if i >= 3 {
			break
		}
		res, err := webPages.Get(r.Context(), a)
		if err != nil {
			continue
		}
		t, text := pageText(res.Body)
		if strings.TrimSpace(text) == "" {
			continue
		}
		if t == "" {
			t = a
		}
		out = append(out, docassist.Source{Title: t, Text: text})
	}
	if search {
		out = append(out, webSearchSources(r.Context(), prompt)...)
	}
	return out
}

// getDocAssistMail lists the newest messages in the person's inbox, to choose from as sources.
func (s *Server) getDocAssistMail(w http.ResponseWriter, r *http.Request) {
	id := auth.From(r.Context())
	if _, _, ok := s.canEditDoc(r, id, r.PathValue("id")); !ok {
		s.writeJSON(w, http.StatusNotFound, map[string]string{"error": "no such document"})
		return
	}
	if s.mbx == nil {
		s.writeJSON(w, http.StatusOK, map[string]any{"messages": []any{}})
		return
	}
	list, _, err := s.mbx.List(r.Context(), id.OrgID, id.PrincipalID, "Inbox", 0, 30)
	if err != nil {
		s.writeJSON(w, http.StatusOK, map[string]any{"messages": []any{}})
		return
	}
	type item struct {
		UID     uint32 `json:"uid"`
		From    string `json:"from"`
		Subject string `json:"subject"`
	}
	out := []item{}
	for _, m := range list {
		out = append(out, item{m.UID, m.From, m.Subject})
	}
	s.writeJSON(w, http.StatusOK, map[string]any{"messages": out})
}

// openversePictures reads Openverse's answer to a search for pictures: each one's title, the picture itself (Openverse's own copy, one address on one host), who made
// it and under which license, so the credit travels with it.
func openversePictures(body []byte) []map[string]string {
	var r struct {
		Results []struct {
			Title       string `json:"title"`
			Creator     string `json:"creator"`
			License     string `json:"license"`
			Version     string `json:"license_version"`
			Thumbnail   string `json:"thumbnail"`
			Attribution string `json:"attribution"`
		} `json:"results"`
	}
	if json.Unmarshal(body, &r) != nil {
		return nil
	}
	out := make([]map[string]string, 0, len(r.Results))
	for _, p := range r.Results {
		if !strings.HasPrefix(p.Thumbnail, openverseImages) {
			continue
		}
		lic := ""
		if p.License != "" {
			lic = strings.TrimSpace("CC " + strings.ToUpper(p.License) + " " + p.Version)
			if strings.EqualFold(p.License, "cc0") || strings.EqualFold(p.License, "pdm") {
				lic = strings.ToUpper(p.License)
			}
		}
		out = append(out, map[string]string{"title": strings.TrimSpace(p.Title), "preview": p.Thumbnail, "url": p.Thumbnail, "by": strings.TrimSpace(p.Creator), "license": lic, "credit": strings.TrimSpace(p.Attribution)})
	}
	return out
}

// openverseImages is the only place a picture may be fetched from: Openverse serves its own copy of every picture it lists.
const openverseImages = "https://api.openverse.org/v1/images/"

func stripTags(s string) string {
	t, text := pageText([]byte("<p>" + s + "</p>"))
	_ = t
	return text
}

// getDocPictureSearch finds free-licensed pictures on Openverse for the words the person typed.
func (s *Server) getDocPictureSearch(w http.ResponseWriter, r *http.Request) {
	id := auth.From(r.Context())
	if _, can, ok := s.canEditDoc(r, id, r.PathValue("id")); !ok || !can {
		s.writeJSON(w, http.StatusNotFound, map[string]string{"error": "no such document"})
		return
	}
	q := strings.Join(strings.Fields(r.URL.Query().Get("q")), " ")
	if q == "" || len(q) > 120 {
		s.writeJSON(w, http.StatusBadRequest, map[string]string{"error": "say what to look for"})
		return
	}
	u := openverseImages + "?page_size=12&mature=false&license_type=commercial&q=" + url.QueryEscape(q)
	res, err := webPages.Get(r.Context(), u)
	if err != nil {
		s.writeJSON(w, http.StatusBadGateway, map[string]string{"error": "the picture search could not be reached"})
		return
	}
	s.writeJSON(w, http.StatusOK, map[string]any{"pictures": openversePictures(res.Body)})
}

// getDocPictureFetch hands the browser one of those pictures, fetched here so the page never talks to the other site.
func (s *Server) getDocPictureFetch(w http.ResponseWriter, r *http.Request) {
	id := auth.From(r.Context())
	if _, can, ok := s.canEditDoc(r, id, r.PathValue("id")); !ok || !can {
		s.writeJSON(w, http.StatusNotFound, map[string]string{"error": "no such document"})
		return
	}
	u := r.URL.Query().Get("u")
	if !strings.HasPrefix(u, openverseImages) {
		s.writeJSON(w, http.StatusBadRequest, map[string]string{"error": "only pictures from the picture search can be fetched"})
		return
	}
	res, err := webPictures.Get(r.Context(), u)
	if err != nil {
		s.writeJSON(w, http.StatusBadGateway, map[string]string{"error": "that picture could not be fetched"})
		return
	}
	h := w.Header()
	h.Set("Content-Type", res.Type)
	h.Set("Content-Length", strconv.Itoa(len(res.Body)))
	h.Set("X-Content-Type-Options", "nosniff")
	h.Set("Content-Security-Policy", "sandbox; default-src 'none'")
	h.Set("Cache-Control", "private, max-age=3600")
	_, _ = w.Write(res.Body)
}
