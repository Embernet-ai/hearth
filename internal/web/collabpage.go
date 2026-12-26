package web

// The endpoints editing together runs on (internal/collab): open a document, send an edit, fetch the edits somebody else
// made, and say where your cursor is. Every one asks the same access check a document read or edit asks.

import (
	"encoding/json"
	"errors"
	"net/http"
	"strconv"

	"github.com/Embernet-ai/hearth/internal/auth"
	"github.com/Embernet-ai/hearth/internal/collab"
	"github.com/Embernet-ai/hearth/internal/sheets"
)

func (s *Server) collabErr(w http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, collab.ErrNotFound):
		s.writeJSON(w, http.StatusNotFound, map[string]string{"error": "no such document"})
	case errors.Is(err, collab.ErrBehind):
		s.writeJSON(w, http.StatusConflict, map[string]string{"error": err.Error(), "behind": "1"})
	case errors.Is(err, collab.ErrConverted):
		s.writeJSON(w, http.StatusConflict, map[string]string{"error": err.Error(), "reload": "1"})
	case errors.Is(err, collab.ErrLocked):
		s.writeJSON(w, http.StatusLocked, map[string]string{"error": err.Error(), "locked": "1"})
	case errors.Is(err, collab.ErrTooOld):
		s.writeJSON(w, http.StatusConflict, map[string]string{"error": err.Error(), "reload": "1"})
	case errors.Is(err, sheets.ErrProtected):
		s.writeJSON(w, http.StatusForbidden, map[string]string{"error": err.Error()})
	case errors.Is(err, collab.ErrAhead), errors.Is(err, collab.ErrBadOp), errors.Is(err, collab.ErrKind):
		s.writeJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
	default:
		s.log.Error("collab", "error", err)
		s.writeJSON(w, http.StatusForbidden, map[string]string{"error": "you may not edit this"})
	}
}

func (s *Server) collabOn(w http.ResponseWriter) bool {
	if s.collab == nil {
		s.writeJSON(w, http.StatusNotFound, map[string]string{"error": "editing together is not switched on"})
		return false
	}
	return true
}

func (s *Server) collabOpen(w http.ResponseWriter, r *http.Request) {
	if !s.collabOn(w) {
		return
	}
	id := auth.From(r.Context())
	st, err := s.collab.Open(r.Context(), id.OrgID, id.Subjects, r.PathValue("id"))
	if err != nil {
		s.collabErr(w, err)
		return
	}
	s.writeJSON(w, http.StatusOK, st)
}

func (s *Server) collabOps(w http.ResponseWriter, r *http.Request) {
	if !s.collabOn(w) {
		return
	}
	id := auth.From(r.Context())
	since, _ := strconv.ParseInt(r.URL.Query().Get("since"), 10, 64)
	ops, err := s.collab.Since(r.Context(), id.OrgID, id.Subjects, r.PathValue("id"), since)
	if err != nil {
		s.collabErr(w, err)
		return
	}
	if ops == nil {
		ops = []collab.Logged{}
	}
	s.writeJSON(w, http.StatusOK, map[string]any{"ops": ops, "me": id.PrincipalID})
}

func (s *Server) collabSubmit(w http.ResponseWriter, r *http.Request) {
	if !s.collabOn(w) {
		return
	}
	id := auth.From(r.Context())
	var in struct {
		Base int64           `json:"base"`
		Op   json.RawMessage `json:"op"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 4<<20)).Decode(&in); err != nil || len(in.Op) == 0 {
		s.writeJSON(w, http.StatusBadRequest, map[string]string{"error": "malformed edit"})
		return
	}
	res, err := s.collab.Submit(r.Context(), id.OrgID, id.Subjects, r.PathValue("id"), in.Base, in.Op)
	if err != nil {
		s.collabErr(w, err)
		return
	}
	s.noteEdited(id.OrgID, id.Subjects, r.PathValue("id"))
	s.officeEdited(r.Context(), id, r.PathValue("id"))
	s.writeJSON(w, http.StatusOK, res)
}

func (s *Server) collabConvert(w http.ResponseWriter, r *http.Request) {
	if !s.collabOn(w) {
		return
	}
	id := auth.From(r.Context())
	var in struct {
		Body    json.RawMessage `json:"body"`
		Version int64           `json:"version"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 16<<20)).Decode(&in); err != nil || len(in.Body) == 0 {
		s.writeJSON(w, http.StatusBadRequest, map[string]string{"error": "malformed document"})
		return
	}
	st, err := s.collab.Convert(r.Context(), id.OrgID, id.Subjects, r.PathValue("id"), in.Body, in.Version)
	if err != nil {
		s.collabErr(w, err)
		return
	}
	s.noteEdited(id.OrgID, id.Subjects, r.PathValue("id"))
	s.officeEdited(r.Context(), id, r.PathValue("id"))
	s.writeJSON(w, http.StatusOK, st)
}

func (s *Server) collabPresence(w http.ResponseWriter, r *http.Request) {
	if !s.collabOn(w) {
		return
	}
	id := auth.From(r.Context())
	var in struct {
		Sel  []int  `json:"sel"`
		Cell string `json:"cell"`
	}
	_ = json.NewDecoder(http.MaxBytesReader(w, r.Body, 4<<10)).Decode(&in)
	peers, err := s.collab.Touch(r.Context(), id.OrgID, id.Subjects, r.PathValue("id"), in.Sel, in.Cell)
	if err != nil {
		s.collabErr(w, err)
		return
	}
	rev, _ := s.collab.Rev(r.Context(), id.OrgID, id.Subjects, r.PathValue("id"))
	if !id.Guest {
		_ = s.docs.TouchOpen(r.Context(), id.PrincipalID, r.PathValue("id")) // an open editor is a file in use, so the empty-file sweep leaves it
	}
	s.writeJSON(w, http.StatusOK, map[string]any{"peers": peers, "me": id.PrincipalID, "rev": rev})
}
