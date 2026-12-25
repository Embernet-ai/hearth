package web

// Write: the Documents editor. A document of kind doc opens here as a page of its own, drawn by richdoc.js and edited together
// through internal/collab. The document's details page (people, comments, attachments, history) is one link away.

import (
	"net/http"
	"strings"

	"github.com/Embernet-ai/hearth/internal/auth"
	"github.com/Embernet-ai/hearth/internal/core"
	"github.com/Embernet-ai/hearth/internal/docs"
)

// WritePage is the data of the Write page.
type WritePage struct {
	Doc     *docs.Document
	CanEdit bool
	// CanComment is true for someone who may comment but not edit, so the editor offers them the comments and nothing that changes the text.
	CanComment bool
}

func (s *Server) openWrite(w http.ResponseWriter, r *http.Request) (*docs.Document, bool, bool) {
	id := auth.From(r.Context())
	d, err := s.docs.Get(r.Context(), id.OrgID, id.Subjects, r.PathValue("id"))
	if err != nil || d.Kind != docs.KindDoc {
		if r.Method == http.MethodGet && !id.Guest && s.askForAccess(w, r, id) {
			return nil, false, false
		}
		s.fail(w, r, http.StatusNotFound, "no such document")
		return nil, false, false
	}
	if d.BodyFormat == docs.BodySealed && r.Method == http.MethodGet {
		http.Redirect(w, r, "/sealed/"+d.ID, http.StatusSeeOther) // an encrypted document opens in its own page
		return nil, false, false
	}
	if d.BodyFormat == docs.BodySealed {
		s.fail(w, r, http.StatusConflict, "this document is encrypted: its name is inside it, so it is renamed in the editor")
		return nil, false, false
	}
	can := s.az.Require(r.Context(), id.Subjects, core.Ref{Type: core.EntityDocument, ID: d.ID}, core.AccessEdit) == nil
	return d, can, true
}

func (s *Server) getWrite(w http.ResponseWriter, r *http.Request) {
	d, can, ok := s.openWrite(w, r)
	if !ok {
		return
	}
	d.Body = "" // the editing layer fetches the body and keeps it in step
	id := auth.From(r.Context())
	canComment := can
	if !can {
		canComment = s.az.Require(r.Context(), id.Subjects, core.Ref{Type: core.EntityDocument, ID: d.ID}, core.AccessComment) == nil
	}
	if !id.Guest {
		if err := s.docs.MarkOpened(r.Context(), id.PrincipalID, d.ID); err != nil {
			s.log.ErrorContext(r.Context(), "mark opened", "error", err)
		}
	}
	s.render(w, r, "write", page{Title: d.Title, SpaceID: spaceOf(d), Write: &WritePage{Doc: d, CanEdit: can, CanComment: canComment && !can}})
}

func (s *Server) postWriteTitle(w http.ResponseWriter, r *http.Request) {
	d, can, ok := s.openWrite(w, r)
	if !ok {
		return
	}
	if !can {
		s.fail(w, r, http.StatusForbidden, "you can read this document but not change it")
		return
	}
	id := auth.From(r.Context())
	title := strings.TrimSpace(r.FormValue("title"))
	if title == "" {
		s.fail(w, r, http.StatusBadRequest, "a document needs a name")
		return
	}
	if _, err := s.docs.Update(r.Context(), id.OrgID, id.Subjects, d.ID, docs.UpdateParams{Title: &title}); err != nil {
		s.log.ErrorContext(r.Context(), "rename document", "error", err)
		s.fail(w, r, http.StatusInternalServerError, "could not rename it")
		return
	}
	http.Redirect(w, r, "/write/"+d.ID, http.StatusSeeOther)
}
