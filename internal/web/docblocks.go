package web

import (
	"encoding/json"
	"net/http"
	"strconv"

	"github.com/Embernet-ai/hearth/internal/auth"
	"github.com/Embernet-ai/hearth/internal/sheets"
	"github.com/Embernet-ai/hearth/internal/slides"
)

// getDocBlocks lists the organization's building blocks for the Documents editor.
func (s *Server) getDocBlocks(w http.ResponseWriter, r *http.Request) {
	id := auth.From(r.Context())
	list, err := s.docs.Blocks(r.Context(), id.OrgID)
	if err != nil {
		s.log.ErrorContext(r.Context(), "doc blocks", "error", err)
		s.fail(w, r, http.StatusInternalServerError, "could not load the building blocks")
		return
	}
	s.writeJSON(w, http.StatusOK, map[string]any{"blocks": list})
}

// postDocBlock saves a building block for everyone in the organization.
func (s *Server) postDocBlock(w http.ResponseWriter, r *http.Request) {
	id := auth.From(r.Context())
	var b struct {
		Name    string          `json:"name"`
		Content json.RawMessage `json:"content"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 512<<10)).Decode(&b); err != nil {
		s.fail(w, r, http.StatusBadRequest, "malformed block")
		return
	}
	bid, err := s.docs.SaveBlock(r.Context(), id.OrgID, id.PrincipalID, b.Name, b.Content)
	if err != nil {
		s.fail(w, r, http.StatusBadRequest, err.Error())
		return
	}
	s.writeJSON(w, http.StatusOK, map[string]string{"id": bid})
}

// postDocBlockRemove archives a building block.
func (s *Server) postDocBlockRemove(w http.ResponseWriter, r *http.Request) {
	id := auth.From(r.Context())
	if err := s.docs.ArchiveBlock(r.Context(), id.OrgID, r.PathValue("id")); err != nil {
		s.fail(w, r, http.StatusInternalServerError, "could not remove the block")
		return
	}
	s.writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

// getSheetRange gives the cells of a range as they show, for a document that links to part of a sheet. Only people who can open the sheet ask.
func (s *Server) getSheetRange(w http.ResponseWriter, r *http.Request) {
	d, _, ok := s.openSheet(w, r)
	if !ok {
		return
	}
	g, err := sheets.Parse(d.Body)
	if err != nil {
		s.fail(w, r, http.StatusInternalServerError, "that sheet could not be read")
		return
	}
	if sheets.UsesFeeds(g) {
		sheets.ResolveFeeds(r.Context(), g, s.sheetResolver(r))
	}
	rows, err := g.RangeValues(r.URL.Query().Get("tab"), r.URL.Query().Get("range"))
	if err != nil {
		s.fail(w, r, http.StatusBadRequest, err.Error())
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	s.writeJSON(w, http.StatusOK, map[string]any{"title": d.Title, "rows": rows})
}

// getDeckSlide draws one slide of a deck as a picture, for a document that links to it.
func (s *Server) getDeckSlide(w http.ResponseWriter, r *http.Request) {
	d, _, ok := s.openDeck(w, r)
	if !ok {
		return
	}
	deck, err := slides.Parse(d.Body)
	if err != nil {
		s.fail(w, r, http.StatusInternalServerError, "that deck could not be read")
		return
	}
	n, _ := strconv.Atoi(r.URL.Query().Get("n"))
	svg, err := deck.SlideSVG(n)
	if err != nil {
		s.fail(w, r, http.StatusBadRequest, err.Error())
		return
	}
	h := w.Header()
	h.Set("Content-Type", "image/svg+xml")
	h.Set("X-Content-Type-Options", "nosniff")
	h.Set("Content-Security-Policy", "sandbox; default-src 'none'; img-src data:; style-src 'unsafe-inline'")
	h.Set("Cache-Control", "private, no-cache")
	_, _ = w.Write([]byte(svg))
}
