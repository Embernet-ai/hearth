package web

// Comments on a place in a document, a slide or a cell (internal/comments). JSON for the editors; the access check is the document's.

import (
	"encoding/json"
	"errors"
	"net/http"

	"github.com/Embernet-ai/hearth/internal/auth"
	"github.com/Embernet-ai/hearth/internal/comments"
)

func (s *Server) commentsErr(w http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, comments.ErrNotFound):
		s.writeJSON(w, http.StatusNotFound, map[string]string{"error": "no such comment"})
	case errors.Is(err, comments.ErrBad):
		s.writeJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
	default:
		if errors.Is(err, comments.ErrForbidden) {
			s.writeJSON(w, http.StatusForbidden, map[string]string{"error": err.Error()})
			return
		}
		s.log.Error("comments", "error", err)
		s.writeJSON(w, http.StatusForbidden, map[string]string{"error": "you may not comment on this"})
	}
}

func (s *Server) commentsList(w http.ResponseWriter, r *http.Request) {
	id := auth.From(r.Context())
	list, err := s.comments.List(r.Context(), id.OrgID, id.Subjects, r.PathValue("id"))
	if err != nil {
		s.commentsErr(w, err)
		return
	}
	people, _ := s.comments.People(r.Context(), id.OrgID, id.Subjects, r.PathValue("id"))
	s.writeJSON(w, http.StatusOK, map[string]any{"comments": list, "me": id.PrincipalID, "people": people})
}

func (s *Server) commentsCreate(w http.ResponseWriter, r *http.Request) {
	id := auth.From(r.Context())
	var in struct {
		Kind     string          `json:"anchor_kind"`
		Anchor   json.RawMessage `json:"anchor"`
		ParentID string          `json:"parent_id"`
		Body     string          `json:"body"`
		Assignee string          `json:"assignee_id"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 64<<10)).Decode(&in); err != nil {
		s.writeJSON(w, http.StatusBadRequest, map[string]string{"error": "malformed comment"})
		return
	}
	c, err := s.comments.Create(r.Context(), id.OrgID, id.Subjects, r.PathValue("id"), comments.NewParams{AnchorKind: in.Kind, Anchor: in.Anchor, ParentID: in.ParentID, Body: in.Body, AssigneeID: in.Assignee})
	if err != nil {
		s.commentsErr(w, err)
		return
	}
	s.writeJSON(w, http.StatusOK, c)
}

// commentsAct is one endpoint for what is done to a comment: resolve, reopen, assign, edit, delete.
func (s *Server) commentsAct(w http.ResponseWriter, r *http.Request) {
	id := auth.From(r.Context())
	var in struct {
		Do       string `json:"do"`
		Body     string `json:"body"`
		Assignee string `json:"assignee_id"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 64<<10)).Decode(&in); err != nil {
		s.writeJSON(w, http.StatusBadRequest, map[string]string{"error": "malformed request"})
		return
	}
	doc, cid := r.PathValue("id"), r.PathValue("cid")
	var c *comments.Comment
	var err error
	switch in.Do {
	case "resolve":
		c, err = s.comments.Resolve(r.Context(), id.OrgID, id.Subjects, doc, cid, true)
	case "reopen":
		c, err = s.comments.Resolve(r.Context(), id.OrgID, id.Subjects, doc, cid, false)
	case "assign":
		c, err = s.comments.Assign(r.Context(), id.OrgID, id.Subjects, doc, cid, in.Assignee)
	case "edit":
		c, err = s.comments.Edit(r.Context(), id.OrgID, id.Subjects, doc, cid, in.Body)
	case "delete":
		if err = s.comments.Delete(r.Context(), id.OrgID, id.Subjects, doc, cid); err == nil {
			s.writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
			return
		}
	default:
		s.writeJSON(w, http.StatusBadRequest, map[string]string{"error": "unknown action"})
		return
	}
	if err != nil {
		s.commentsErr(w, err)
		return
	}
	s.writeJSON(w, http.StatusOK, c)
}
