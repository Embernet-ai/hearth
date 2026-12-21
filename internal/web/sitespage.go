package web

// Sites (internal/sites): a team's small website built from blocks. The builder is for signed-in people and writes JSON; the public pages at /s/<address> draw
// a published site with every word escaped and no script, under a policy that lets in only pictures from the same address and video from YouTube.

import (
	"bytes"
	"encoding/json"
	"errors"
	"html/template"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"strings"

	"github.com/Embernet-ai/hearth/internal/auth"
	"github.com/Embernet-ai/hearth/internal/sites"
)

func (s *Server) sitesErr(w http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, sites.ErrNotFound):
		s.writeJSON(w, http.StatusNotFound, map[string]string{"error": "no such site"})
	case errors.Is(err, sites.ErrTaken):
		s.writeJSON(w, http.StatusConflict, map[string]string{"error": "that address is taken, try another"})
	case errors.Is(err, sites.ErrBad):
		s.writeJSON(w, http.StatusBadRequest, map[string]string{"error": "that is not valid: an address is 3 to 40 letters, digits and dashes; links are web, mail or a page of the site"})
	default:
		s.log.Error("sites", "error", err)
		s.writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "the sites could not be reached"})
	}
}

// mayEditSite is the owner of a site, or an admin.
func (s *Server) mayEditSite(w http.ResponseWriter, r *http.Request, id *auth.Identity, sid string) (*sites.Site, bool) {
	site, err := s.sites.Get(r.Context(), id.OrgID, sid)
	if err != nil {
		s.sitesErr(w, err)
		return nil, false
	}
	if site.OwnerID != id.PrincipalID {
		if admin, _ := s.auth.IsAdmin(r.Context(), id.OrgID, id.PrincipalID); !admin {
			s.writeJSON(w, http.StatusForbidden, map[string]string{"error": "only the person who made this site, or an admin, changes it"})
			return nil, false
		}
	}
	return site, true
}

func (s *Server) getSitesPage(w http.ResponseWriter, r *http.Request) {
	s.render(w, r, "sites", page{Title: "Sites"})
}
func (s *Server) getSiteEditor(w http.ResponseWriter, r *http.Request) {
	s.render(w, r, "siteeditor", page{Title: "Site", SiteID: r.PathValue("id")})
}

func (s *Server) getSitesAPI(w http.ResponseWriter, r *http.Request) {
	id := auth.From(r.Context())
	list, err := s.sites.List(r.Context(), id.OrgID)
	if err != nil {
		s.sitesErr(w, err)
		return
	}
	s.writeJSON(w, http.StatusOK, map[string]any{"sites": list, "fonts": []string{"sans", "serif", "mono"}})
}

func (s *Server) postSitesAPI(w http.ResponseWriter, r *http.Request) {
	id := auth.From(r.Context())
	var in struct{ Title, Slug string }
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 4<<10)).Decode(&in); err != nil {
		s.writeJSON(w, http.StatusBadRequest, map[string]string{"error": "malformed request"})
		return
	}
	site, err := s.sites.Create(r.Context(), id.OrgID, id.PrincipalID, in.Title, in.Slug)
	if err != nil {
		s.sitesErr(w, err)
		return
	}
	s.writeJSON(w, http.StatusOK, site)
}

func (s *Server) getSiteAPI(w http.ResponseWriter, r *http.Request) {
	id := auth.From(r.Context())
	site, err := s.sites.Get(r.Context(), id.OrgID, r.PathValue("id"))
	if err != nil {
		s.sitesErr(w, err)
		return
	}
	s.writeJSON(w, http.StatusOK, site)
}

func (s *Server) postSiteAct(w http.ResponseWriter, r *http.Request) {
	id := auth.From(r.Context())
	if _, ok := s.mayEditSite(w, r, id, r.PathValue("id")); !ok {
		return
	}
	var in struct {
		Title     *string      `json:"title"`
		Theme     *sites.Theme `json:"theme"`
		Published *bool        `json:"published"`
		Archive   bool         `json:"archive"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 4<<10)).Decode(&in); err != nil {
		s.writeJSON(w, http.StatusBadRequest, map[string]string{"error": "malformed request"})
		return
	}
	if in.Archive {
		if err := s.sites.Archive(r.Context(), id.OrgID, r.PathValue("id")); err != nil {
			s.sitesErr(w, err)
			return
		}
		s.writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
		return
	}
	site, err := s.sites.Update(r.Context(), id.OrgID, r.PathValue("id"), in.Title, in.Theme, in.Published)
	if err != nil {
		s.sitesErr(w, err)
		return
	}
	s.writeJSON(w, http.StatusOK, site)
}

func (s *Server) postSitePage(w http.ResponseWriter, r *http.Request) {
	id := auth.From(r.Context())
	if _, ok := s.mayEditSite(w, r, id, r.PathValue("id")); !ok {
		return
	}
	var in struct {
		Title   string         `json:"title"`
		Blocks  []*sites.Block `json:"blocks"`
		Archive bool           `json:"archive"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 512<<10)).Decode(&in); err != nil {
		s.writeJSON(w, http.StatusBadRequest, map[string]string{"error": "malformed request"})
		return
	}
	if in.Archive {
		if err := s.sites.ArchivePage(r.Context(), id.OrgID, r.PathValue("id"), r.PathValue("slug")); err != nil {
			s.sitesErr(w, err)
			return
		}
		s.writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
		return
	}
	p, err := s.sites.SavePage(r.Context(), id.OrgID, r.PathValue("id"), r.PathValue("slug"), in.Title, in.Blocks)
	if err != nil {
		s.sitesErr(w, err)
		return
	}
	s.writeJSON(w, http.StatusOK, p)
}

var sitesFileID = regexp.MustCompile(`^[0-9a-f-]{36}$`)

var siteImageTypes = map[string]bool{"image/png": true, "image/jpeg": true, "image/gif": true, "image/webp": true}

// postSiteImage keeps a picture for a site's builder and answers with its file id.
func (s *Server) postSiteImage(w http.ResponseWriter, r *http.Request) {
	id := auth.From(r.Context())
	if _, ok := s.mayEditSite(w, r, id, r.PathValue("id")); !ok {
		return
	}
	r.Body = http.MaxBytesReader(w, r.Body, 12<<20)
	data, err := io.ReadAll(r.Body)
	if err != nil || len(data) == 0 {
		s.writeJSON(w, http.StatusBadRequest, map[string]string{"error": "no picture was sent, or it is over 10 MB"})
		return
	}
	ct := http.DetectContentType(data)
	if !siteImageTypes[ct] {
		s.writeJSON(w, http.StatusUnsupportedMediaType, map[string]string{"error": "send a PNG, JPEG, GIF or WebP picture"})
		return
	}
	stored, err := s.files.Upload(r.Context(), id.OrgID, id.PrincipalID, "site-picture", ct, int64(len(data)), bytes.NewReader(data))
	if err != nil {
		s.log.Error("site picture", "error", err)
		s.writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "the picture could not be kept"})
		return
	}
	s.writeJSON(w, http.StatusOK, map[string]string{"file": stored.ID})
}

// getSiteImagePreview shows the builder's own pictures to the person who uploaded them, before the site is published.
func (s *Server) getSiteImagePreview(w http.ResponseWriter, r *http.Request) {
	id := auth.From(r.Context())
	meta, rc, err := s.files.Open(r.Context(), id.OrgID, r.PathValue("fid"))
	if err != nil || !siteImageTypes[strings.ToLower(meta.ContentType)] {
		http.NotFound(w, r)
		return
	}
	defer rc.Close()
	if meta.UploadedBy != id.PrincipalID {
		if admin, _ := s.auth.IsAdmin(r.Context(), id.OrgID, id.PrincipalID); !admin {
			http.NotFound(w, r)
			return
		}
	}
	w.Header().Set("Content-Type", meta.ContentType)
	w.Header().Set("Cache-Control", "private, no-store")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	_, _ = io.Copy(w, rc)
}

// ---- the public site ---------------------------------------------------------------------------------------------------------------

type blocksCtx struct {
	Blocks []*sites.Block
	Slug   string
}
type blockCtx struct {
	B    *sites.Block
	Slug string
}

var siteFuncs = template.FuncMap{
	"dict2":  func(b []*sites.Block, slug string) blocksCtx { return blocksCtx{b, slug} },
	"dict2b": func(b *sites.Block, slug string) blockCtx { return blockCtx{b, slug} },
	"yt":     sites.YouTubeID,
	"href": func(slug, u string) string {
		if p, err := url.Parse(u); err == nil && p.Scheme == "" {
			return "/s/" + slug + "/" + strings.TrimSpace(u)
		}
		return u
	},
}

var publicSiteTmpl = template.Must(template.New("pubsite").Funcs(siteFuncs).Parse(`<!doctype html><html lang="en"><head><meta charset="utf-8"><meta name="viewport" content="width=device-width,initial-scale=1">
<meta name="robots" content="noindex"><title>{{.Page.Title}} - {{.Site.Title}}</title>
<style>:root{--accent:{{.Accent}}}body{font:17px/1.6 {{.Font}};margin:0;color:#1a1a1a;background:#fff}header{border-bottom:3px solid var(--accent);padding:.8rem 1rem;display:flex;gap:1.2rem;flex-wrap:wrap;align-items:baseline}
header b{font-size:1.15rem}header a{color:inherit;text-decoration:none}header a.on{border-bottom:2px solid var(--accent)}main{max-width:52rem;margin:0 auto;padding:1.2rem 1rem 3rem}
h1,h2,h3{line-height:1.2}p{white-space:pre-wrap;margin:.6rem 0}img{max-width:100%;height:auto;border-radius:6px}.center{text-align:center}.btn{display:inline-block;padding:.6rem 1.1rem;background:var(--accent);color:#fff;border-radius:6px;text-decoration:none;margin:.5rem 0}
.cols{display:grid;gap:1.2rem;grid-template-columns:repeat(var(--n),minmax(0,1fr))}hr{border:0;border-top:1px solid #ccc;margin:1.5rem 0}.video{position:relative;padding-top:56.25%;margin:.8rem 0}.video iframe{position:absolute;inset:0;width:100%;height:100%;border:0}
@media(max-width:640px){.cols{grid-template-columns:1fr}}@media(prefers-color-scheme:dark){body{background:#151515;color:#eee}hr{border-color:#444}}</style></head><body>
<header><b><a href="/s/{{.Site.Slug}}">{{.Site.Title}}</a></b>{{range .Site.Pages}}<a href="/s/{{$.Site.Slug}}{{if ne .Slug "home"}}/{{.Slug}}{{end}}"{{if eq .Slug $.Page.Slug}} class="on"{{end}}>{{.Title}}</a>{{end}}</header>
<main>{{template "blocks" dict2 .Page.Blocks .Site.Slug}}</main></body></html>
{{define "blocks"}}{{$slug := .Slug}}{{range .Blocks}}{{template "block" dict2b . $slug}}{{end}}{{end}}
{{define "block"}}{{$slug := .Slug}}{{with .B}}{{if eq .Type "heading"}}{{if eq .Level 1}}<h1{{if eq .Align "center"}} class="center"{{end}}>{{.Text}}</h1>{{else if eq .Level 2}}<h2{{if eq .Align "center"}} class="center"{{end}}>{{.Text}}</h2>{{else}}<h3{{if eq .Align "center"}} class="center"{{end}}>{{.Text}}</h3>{{end}}
{{else if eq .Type "text"}}<p{{if eq .Align "center"}} class="center"{{end}}>{{.Text}}</p>
{{else if eq .Type "image"}}<p{{if eq .Align "center"}} class="center"{{end}}><img src="/s/{{$slug}}/img/{{.File}}" alt="{{.Alt}}" loading="lazy"></p>
{{else if eq .Type "button"}}<p{{if eq .Align "center"}} class="center"{{end}}><a class="btn" href="{{href $slug .URL}}">{{.Label}}</a></p>
{{else if eq .Type "video"}}<div class="video"><iframe src="https://www.youtube-nocookie.com/embed/{{yt .URL}}" title="Video" allowfullscreen loading="lazy" referrerpolicy="no-referrer"></iframe></div>
{{else if eq .Type "divider"}}<hr>
{{else if eq .Type "columns"}}<div class="cols" style="--n:{{len .Cols}}">{{range .Cols}}<div>{{template "blocks" dict2 . $slug}}</div>{{end}}</div>{{end}}{{end}}{{end}}`))

func siteHeaders(w http.ResponseWriter) {
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("Content-Security-Policy", "default-src 'none'; style-src 'unsafe-inline'; img-src 'self'; frame-src https://www.youtube-nocookie.com; base-uri 'none'; form-action 'none'; frame-ancestors 'none'")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("Referrer-Policy", "no-referrer")
}

func (s *Server) getPublicSite(w http.ResponseWriter, r *http.Request) {
	if s.sites == nil {
		http.NotFound(w, r)
		return
	}
	site, err := s.sites.Published(r.Context(), r.PathValue("slug"))
	if err != nil {
		http.NotFound(w, r)
		return
	}
	want := r.PathValue("page")
	if want == "" {
		want = "home"
	}
	var pg *sites.Page
	for _, p := range site.Pages {
		if p.Slug == want {
			pg = p
		}
	}
	if pg == nil {
		http.NotFound(w, r)
		return
	}
	siteHeaders(w)
	_ = publicSiteTmpl.Execute(w, map[string]any{"Site": site, "Page": pg, "Accent": template.CSS(site.Theme.Color), "Font": template.CSS(sites.Fonts[site.Theme.Font])})
}

// getPublicSiteImage serves a picture only to a site that shows it.
func (s *Server) getPublicSiteImage(w http.ResponseWriter, r *http.Request) {
	if s.sites == nil || !sitesFileID.MatchString(r.PathValue("fid")) || !s.sites.UsesFile(r.Context(), r.PathValue("slug"), r.PathValue("fid")) {
		http.NotFound(w, r)
		return
	}
	site, err := s.sites.Published(r.Context(), r.PathValue("slug"))
	if err != nil {
		http.NotFound(w, r)
		return
	}
	_ = site
	org, ok := s.sites.OrgOf(r.Context(), r.PathValue("slug"))
	if !ok {
		http.NotFound(w, r)
		return
	}
	meta, rc, err := s.files.Open(r.Context(), org, r.PathValue("fid"))
	if err != nil || !siteImageTypes[strings.ToLower(meta.ContentType)] {
		http.NotFound(w, r)
		return
	}
	defer rc.Close()
	w.Header().Set("Content-Type", meta.ContentType)
	w.Header().Set("Cache-Control", "public, max-age=300")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	_, _ = io.Copy(w, rc)
}
