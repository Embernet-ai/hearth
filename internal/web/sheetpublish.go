package web

// A timeline view of a sheet: download it as a picture or a PDF, print it, and publish it to the web (internal/sheetpub). The people who can edit the
// sheet turn its public link on and off; anyone with the link reads a picture of the timeline with no sign in, and a site can frame it.

import (
	"html/template"
	"net/http"
	"strings"

	"github.com/Embernet-ai/hearth/internal/auth"
	"github.com/Embernet-ai/hearth/internal/sheetpub"
	"github.com/Embernet-ai/hearth/internal/sheets"
)

func (s *Server) timelineOf(w http.ResponseWriter, r *http.Request) (*sheets.Grid, string, bool) {
	d, _, ok := s.openSheet(w, r)
	if !ok {
		return nil, "", false
	}
	g, err := sheets.Parse(d.Body)
	if err != nil {
		s.fail(w, r, http.StatusInternalServerError, "that sheet could not be read")
		return nil, "", false
	}
	return g, d.Title, true
}

// getSheetTimelineExport sends one timeline as a picture (svg), a PDF, or a page that prints itself (html).
func (s *Server) getSheetTimelineExport(w http.ResponseWriter, r *http.Request) {
	g, title, ok := s.timelineOf(w, r)
	if !ok {
		return
	}
	tid, ext := r.PathValue("tid"), r.PathValue("ext")
	var data []byte
	var err error
	h := w.Header()
	switch ext {
	case "svg":
		data, err = g.TimelineSVGFor(tid)
		h.Set("Content-Type", "image/svg+xml")
		h.Set("Content-Security-Policy", "sandbox; default-src 'none'; style-src 'unsafe-inline'")
	case "pdf":
		data, err = g.TimelinePDF(tid)
		h.Set("Content-Type", "application/pdf")
	case "html":
		var svg []byte
		if svg, err = g.TimelineSVGFor(tid); err == nil {
			data = timelinePage(title, string(svg), true)
		}
		h.Set("Content-Type", "text/html; charset=utf-8")
		h.Set("Content-Security-Policy", "default-src 'none'; style-src 'unsafe-inline'; script-src 'unsafe-inline'")
	default:
		s.fail(w, r, http.StatusNotFound, "no such format")
		return
	}
	if err != nil {
		s.fail(w, r, http.StatusNotFound, "no such timeline")
		return
	}
	if ext != "html" {
		name := strings.NewReplacer(`"`, "", "/", "-", "\\", "-", "\r", "", "\n", "").Replace(strings.TrimSpace(title))
		if name == "" {
			name = "timeline"
		}
		h.Set("Content-Disposition", `attachment; filename="`+name+`-timeline.`+ext+`"`)
	}
	h.Set("Cache-Control", "no-store")
	_, _ = w.Write(data)
}

var timelinePageTmpl = template.Must(template.New("tlpage").Parse(`<!doctype html><html lang="en"><head><meta charset="utf-8"><meta name="viewport" content="width=device-width,initial-scale=1">
<meta name="robots" content="noindex,nofollow"><title>{{.Title}}</title>
<style>body{margin:0;font-family:system-ui,sans-serif;background:#fff;color:#111}main{padding:12px;overflow:auto}h1{font-size:18px;margin:0 0 8px}@page{size:landscape;margin:12mm}@media print{main{overflow:visible}}</style></head>
<body><main><h1>{{.Title}}</h1>{{.SVG}}</main>{{if .Print}}<script>window.addEventListener("load",function(){window.print()})</script>{{end}}</body></html>`))

func timelinePage(title, svg string, print bool) []byte {
	var b strings.Builder
	_ = timelinePageTmpl.Execute(&b, map[string]any{"Title": title, "SVG": template.HTML(svg), "Print": print}) //nolint:gosec // the SVG is written by sheets.TimelineSVG, which escapes every cell text
	return []byte(b.String())
}

func (s *Server) timelinePubState(w http.ResponseWriter, r *http.Request, act string) {
	d, can, ok := s.openSheet(w, r)
	if !ok {
		return
	}
	if s.sheetpub == nil {
		s.writeJSON(w, http.StatusNotFound, map[string]string{"error": "publishing is not switched on"})
		return
	}
	g, err := sheets.Parse(d.Body)
	if err != nil {
		s.writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "that sheet could not be read"})
		return
	}
	tid := r.PathValue("tid")
	if _, err := g.TimelineSVGFor(tid); err != nil {
		s.writeJSON(w, http.StatusNotFound, map[string]string{"error": "no such timeline"})
		return
	}
	item := "tl:" + tid
	id := auth.From(r.Context())
	if act != "" && !can {
		s.writeJSON(w, http.StatusForbidden, map[string]string{"error": "only someone who can edit the sheet publishes it"})
		return
	}
	var tok string
	switch act {
	case "publish":
		if s.dlpCheck(w, r, id, d, "publish") {
			return
		}
		tok, err = s.sheetpub.Publish(r.Context(), id.OrgID, d.ID, item, id.PrincipalID)
	case "unpublish":
		err = s.sheetpub.Unpublish(r.Context(), id.OrgID, d.ID, item)
	default:
		tok, err = s.sheetpub.Token(r.Context(), id.OrgID, d.ID, item)
	}
	if err != nil {
		s.log.Error("publish timeline", "error", err)
		s.writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "that could not be done"})
		return
	}
	out := map[string]any{"published": tok != "", "canManage": can}
	if tok != "" {
		out["path"] = "/p/sheets/" + tok
	}
	s.writeJSON(w, http.StatusOK, out)
}

func (s *Server) getTimelinePublish(w http.ResponseWriter, r *http.Request) {
	s.timelinePubState(w, r, "")
}
func (s *Server) postTimelinePublish(w http.ResponseWriter, r *http.Request) {
	s.timelinePubState(w, r, "publish")
}
func (s *Server) postTimelineUnpublish(w http.ResponseWriter, r *http.Request) {
	s.timelinePubState(w, r, "unpublish")
}

// getPublicSheetItem shows a published timeline with no sign in. The picture is worked out now, so it follows the sheet.
func (s *Server) getPublicSheetItem(w http.ResponseWriter, r *http.Request) {
	if s.sheetpub == nil {
		http.NotFound(w, r)
		return
	}
	p, err := s.sheetpub.Lookup(r.Context(), r.PathValue("token"))
	if err != nil || !strings.HasPrefix(p.Item, "tl:") {
		if err != nil && err != sheetpub.ErrNotFound {
			s.log.Error("public sheet item", "error", err)
		}
		http.NotFound(w, r)
		return
	}
	g, err := sheets.Parse(p.Body)
	if err != nil {
		http.NotFound(w, r)
		return
	}
	svg, err := g.TimelineSVGFor(strings.TrimPrefix(p.Item, "tl:"))
	if err != nil {
		http.NotFound(w, r)
		return
	}
	h := w.Header()
	h.Del("X-Frame-Options")
	h.Set("Cache-Control", "no-store")
	h.Set("Referrer-Policy", "no-referrer")
	h.Set("Content-Security-Policy", "default-src 'none'; style-src 'unsafe-inline'; script-src 'unsafe-inline'; frame-ancestors *")
	h.Set("Content-Type", "text/html; charset=utf-8")
	_, _ = w.Write(timelinePage(p.Title, string(svg), false))
}
