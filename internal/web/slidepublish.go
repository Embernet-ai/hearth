package web

// Publish a presentation to the web (internal/deckpub). The people who can edit a deck turn its public link on and off; anyone with the link reads
// the deck in a viewer with no sign-in, and a site can frame it. The link is the only credential, so it is long and secret, and stopping removes it.

import (
	"html/template"
	"net/http"

	"github.com/Embernet-ai/hearth/internal/auth"
	"github.com/Embernet-ai/hearth/internal/deckpub"
)

func (s *Server) deckPubState(w http.ResponseWriter, r *http.Request, act string) {
	d, can, ok := s.openDeck(w, r)
	if !ok {
		return
	}
	if s.deckpub == nil {
		s.writeJSON(w, http.StatusNotFound, map[string]string{"error": "publishing is not switched on"})
		return
	}
	id := auth.From(r.Context())
	if act != "" && !can {
		s.writeJSON(w, http.StatusForbidden, map[string]string{"error": "only someone who can edit the presentation publishes it"})
		return
	}
	var err error
	var tok string
	switch act {
	case "publish":
		tok, err = s.deckpub.Publish(r.Context(), id.OrgID, d.ID, id.PrincipalID)
	case "unpublish":
		err = s.deckpub.Unpublish(r.Context(), id.OrgID, d.ID)
	default:
		tok, err = s.deckpub.Token(r.Context(), id.OrgID, d.ID)
	}
	if err != nil {
		s.log.Error("publish deck", "error", err)
		s.writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "that could not be done"})
		return
	}
	out := map[string]any{"published": tok != "", "canManage": can}
	if tok != "" {
		out["path"] = "/p/slides/" + tok
	}
	s.writeJSON(w, http.StatusOK, out)
}

func (s *Server) getDeckPublish(w http.ResponseWriter, r *http.Request) { s.deckPubState(w, r, "") }
func (s *Server) postDeckPublish(w http.ResponseWriter, r *http.Request) {
	s.deckPubState(w, r, "publish")
}
func (s *Server) postDeckUnpublish(w http.ResponseWriter, r *http.Request) {
	s.deckPubState(w, r, "unpublish")
}

// publicDeckHeaders: the viewer runs this site's own scripts and nothing else, and any site may frame it.
func publicDeckHeaders(w http.ResponseWriter) {
	h := w.Header()
	h.Del("X-Frame-Options")
	h.Set("Cache-Control", "no-store")
	h.Set("Referrer-Policy", "no-referrer")
	h.Set("Content-Security-Policy", "default-src 'none'; script-src 'self'; style-src 'self' 'unsafe-inline'; img-src 'self' data: https:; font-src 'self'; connect-src 'self'; "+
		"media-src 'self' https:; frame-src https://www.youtube-nocookie.com; base-uri 'none'; form-action 'none'; frame-ancestors *")
}

var deckViewTmpl = template.Must(template.New("deckview").Parse(`<!doctype html><html lang="en"><head><meta charset="utf-8"><meta name="viewport" content="width=device-width,initial-scale=1">
<meta name="robots" content="noindex,nofollow"><title>{{.Title}}</title>
<link rel="stylesheet" href="/static/{{.V}}/hearth.css"><link rel="stylesheet" href="/static/{{.V}}/katex/katex.css">
<style>html,body{margin:0;height:100%;background:#111;color:#fff}body{font-family:system-ui,sans-serif}</style></head>
<body><div data-deckview data-src="/p/slides/{{.Token}}/deck.json" data-title="{{.Title}}"></div>
<script src="/static/{{.V}}/chrome.js"></script><script src="/static/{{.V}}/deck.js"></script><script src="/static/{{.V}}/slidesui.js"></script></body></html>`))

func (s *Server) getPublicDeck(w http.ResponseWriter, r *http.Request) {
	if s.deckpub == nil {
		http.NotFound(w, r)
		return
	}
	p, err := s.deckpub.Lookup(r.Context(), r.PathValue("token"))
	if err != nil {
		http.NotFound(w, r)
		return
	}
	publicDeckHeaders(w)
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	_ = deckViewTmpl.Execute(w, map[string]string{"Title": p.Title, "Token": r.PathValue("token"), "V": assetVersion()})
}

func (s *Server) getPublicDeckJSON(w http.ResponseWriter, r *http.Request) {
	if s.deckpub == nil {
		http.NotFound(w, r)
		return
	}
	p, err := s.deckpub.Lookup(r.Context(), r.PathValue("token"))
	if err != nil {
		if err != deckpub.ErrNotFound {
			s.log.Error("public deck", "error", err)
		}
		http.NotFound(w, r)
		return
	}
	publicDeckHeaders(w)
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	_, _ = w.Write([]byte(p.Body))
}
