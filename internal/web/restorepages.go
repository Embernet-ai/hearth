package web

// Restore for what the delete buttons archive: a space, a team, a webhook, a rule, a saved view, a custom
// field, a canvas card or line, a downtime entry and a checklist line. Each is the matching delete route's
// pair, with the same rights, and each answers 404 for something that is not archived (or not yours).

import (
	"errors"
	"net/http"

	"github.com/Embernet-ai/hearth/internal/auth"
	"github.com/Embernet-ai/hearth/internal/crm/crmviews"
	"github.com/Embernet-ai/hearth/internal/rules"
	"github.com/Embernet-ai/hearth/internal/teams"
	"github.com/Embernet-ai/hearth/internal/views"
)

func (s *Server) restoreSpace(w http.ResponseWriter, r *http.Request) {
	id := auth.From(r.Context())
	if err := s.plant.RestoreSpace(r.Context(), id.OrgID, id.Subjects, r.PathValue("id")); err != nil {
		s.plantFail(w, r, err, "you cannot restore that space")
		return
	}
	http.Redirect(w, r, adminDepartmentsPath, http.StatusSeeOther)
}

func (s *Server) restoreDowntime(w http.ResponseWriter, r *http.Request) {
	id := auth.From(r.Context())
	assetID := r.PathValue("id")
	if err := s.plant.RestoreDowntime(r.Context(), id.OrgID, id.Subjects, r.PathValue("entry")); err != nil {
		s.plantFail(w, r, err, "you cannot restore that record")
		return
	}
	http.Redirect(w, r, "/documents/"+assetID, http.StatusSeeOther)
}

func (s *Server) restoreChecklistItem(w http.ResponseWriter, r *http.Request) {
	id := auth.From(r.Context())
	docID := r.PathValue("id")
	if err := s.docs.RestoreChecklistItem(r.Context(), id.OrgID, id.Subjects, r.PathValue("item")); err != nil {
		s.log.WarnContext(r.Context(), "restore checklist item refused", "error", err)
		s.fail(w, r, http.StatusForbidden, "you cannot change this checklist")
		return
	}
	s.notify(id.OrgID, "document")
	http.Redirect(w, r, "/documents/"+docID, http.StatusSeeOther)
}

func (s *Server) restoreCanvasNode(w http.ResponseWriter, r *http.Request) {
	id := auth.From(r.Context())
	canvasID := r.PathValue("id")
	if err := s.canvas.RestoreNode(r.Context(), id.OrgID, id.Subjects, canvasID, r.PathValue("node")); err != nil {
		s.canvasFail(w, r, err, "could not restore that card")
		return
	}
	http.Redirect(w, r, "/canvas/"+canvasID, http.StatusSeeOther)
}

func (s *Server) restoreCanvasEdge(w http.ResponseWriter, r *http.Request) {
	id := auth.From(r.Context())
	canvasID := r.PathValue("id")
	if err := s.canvas.RestoreEdge(r.Context(), id.OrgID, id.Subjects, canvasID, r.PathValue("edge")); err != nil {
		s.canvasFail(w, r, err, "could not restore that line")
		return
	}
	http.Redirect(w, r, "/canvas/"+canvasID, http.StatusSeeOther)
}

func (s *Server) restoreTeam(w http.ResponseWriter, r *http.Request) {
	if !s.requireAdmin(w, r) {
		return
	}
	id := auth.From(r.Context())
	switch err := s.teams.Restore(r.Context(), id.OrgID, id.PrincipalID, r.PathValue("id")); {
	case errors.Is(err, teams.ErrNotFound):
		s.fail(w, r, http.StatusNotFound, "no such archived team")
		return
	case errors.Is(err, teams.ErrInvalid):
		s.fail(w, r, http.StatusBadRequest, err.Error())
		return
	case err != nil:
		s.log.ErrorContext(r.Context(), "restore team", "error", err)
		s.fail(w, r, http.StatusInternalServerError, "could not restore the team")
		return
	}
	http.Redirect(w, r, "/teams", http.StatusSeeOther)
}

func (s *Server) restoreWebhook(w http.ResponseWriter, r *http.Request) {
	if !s.requireAdmin(w, r) {
		return
	}
	id := auth.From(r.Context())
	if err := s.api.UnarchiveWebhook(r.Context(), id.OrgID, id.PrincipalID, r.PathValue("id")); err != nil {
		s.fail(w, r, http.StatusNotFound, "no such archived webhook")
		return
	}
	http.Redirect(w, r, "/integrations", http.StatusSeeOther)
}

func (s *Server) restoreRule(w http.ResponseWriter, r *http.Request) {
	if !s.requireAdmin(w, r) {
		return
	}
	id := auth.From(r.Context())
	if err := s.rules.Restore(r.Context(), id.OrgID, id.PrincipalID, r.PathValue("id")); err != nil {
		if errors.Is(err, rules.ErrNotFound) {
			s.fail(w, r, http.StatusNotFound, "no such archived rule")
			return
		}
		s.log.ErrorContext(r.Context(), "restore rule", "error", err)
		s.fail(w, r, http.StatusInternalServerError, "could not restore the rule")
		return
	}
	http.Redirect(w, r, "/rules", http.StatusSeeOther)
}

func (s *Server) restoreView(w http.ResponseWriter, r *http.Request) {
	id := auth.From(r.Context())
	switch err := s.views.Restore(r.Context(), id.OrgID, id.PrincipalID, r.PathValue("id")); {
	case errors.Is(err, views.ErrNotFound):
		s.fail(w, r, http.StatusNotFound, "no such archived view")
		return
	case errors.Is(err, views.ErrDuplicate):
		s.fail(w, r, http.StatusBadRequest, err.Error())
		return
	case err != nil:
		s.log.ErrorContext(r.Context(), "restore view", "error", err)
		s.fail(w, r, http.StatusInternalServerError, "could not restore that view")
		return
	}
	http.Redirect(w, r, "/views", http.StatusSeeOther)
}

func (s *Server) restoreCRMView(w http.ResponseWriter, r *http.Request) {
	if s.crmViews == nil {
		s.fail(w, r, http.StatusNotFound, "views are not available on this deployment")
		return
	}
	id := auth.From(r.Context())
	back := "/companies"
	if list, _, err := crmviews.Clean(r.FormValue("from")); err == nil {
		back = "/" + list
	}
	switch err := s.crmViews.Restore(r.Context(), id.OrgID, id.PrincipalID, r.PathValue("id")); {
	case errors.Is(err, crmviews.ErrNotFound):
		s.fail(w, r, http.StatusNotFound, "no such archived view")
		return
	case errors.Is(err, crmviews.ErrName):
		s.fail(w, r, http.StatusBadRequest, err.Error())
		return
	case err != nil:
		s.log.ErrorContext(r.Context(), "restore crm view", "error", err)
		s.fail(w, r, http.StatusInternalServerError, "could not restore that view")
		return
	}
	http.Redirect(w, r, back, http.StatusSeeOther)
}

func (s *Server) restoreProperty(w http.ResponseWriter, r *http.Request) {
	p, ok := s.propsFor(w, r)
	if !ok {
		return
	}
	id := auth.From(r.Context())
	_ = r.ParseForm()
	kind := propKind(r.FormValue("type"))
	if err := p.RestoreProperty(r.Context(), id.OrgID, id.Subjects, kind, r.PathValue("id")); err != nil {
		s.crmFail(w, r, err, "only an admin restores custom fields")
		return
	}
	http.Redirect(w, r, "/crm/properties?type="+string(kind), http.StatusSeeOther)
}
