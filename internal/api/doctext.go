package api

// The document text routes of the public API, for scripts: read a document as text, add paragraphs to the end, replace words. They work on rich
// documents through the editing layer, so a person with the document open sees the change come in, and they ask the same access of the token's owner
// as the editor does.

import (
	"errors"
	"net/http"

	"github.com/Embernet-ai/hearth/internal/collab"
)

func (s *Service) richFail(w http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, collab.ErrNotFound):
		writeErr(w, http.StatusNotFound, "no such document")
	case errors.Is(err, collab.ErrUnsupported):
		writeErr(w, http.StatusConflict, err.Error())
	case errors.Is(err, collab.ErrBehind):
		writeErr(w, http.StatusConflict, "the document is being edited right now, try again")
	case errors.Is(err, collab.ErrBadOp):
		writeErr(w, http.StatusBadRequest, err.Error())
	default:
		writeErr(w, http.StatusForbidden, "you cannot change this")
	}
}

func (s *Service) docText(w http.ResponseWriter, r *http.Request) {
	if s.rich == nil {
		http.NotFound(w, r)
		return
	}
	c := from(r)
	t, err := s.rich.APIText(r.Context(), c.OrgID, c.Subjects, r.PathValue("id"))
	if err != nil {
		s.richFail(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"id": r.PathValue("id"), "text": t})
}

func (s *Service) docAppend(w http.ResponseWriter, r *http.Request) {
	if s.rich == nil {
		http.NotFound(w, r)
		return
	}
	c := from(r)
	var b struct {
		Text string `json:"text"`
	}
	if err := decode(r, &b); err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	rev, err := s.rich.APIAppend(r.Context(), c.OrgID, c.Subjects, r.PathValue("id"), b.Text)
	if err != nil {
		s.richFail(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"id": r.PathValue("id"), "revision": rev})
}

func (s *Service) docReplace(w http.ResponseWriter, r *http.Request) {
	if s.rich == nil {
		http.NotFound(w, r)
		return
	}
	c := from(r)
	var b struct {
		Find string `json:"find"`
		With string `json:"with"`
		All  bool   `json:"all"`
	}
	if err := decode(r, &b); err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	rev, n, err := s.rich.APIReplace(r.Context(), c.OrgID, c.Subjects, r.PathValue("id"), b.Find, b.With, b.All)
	if err != nil {
		s.richFail(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"id": r.PathValue("id"), "revision": rev, "replaced": n})
}
