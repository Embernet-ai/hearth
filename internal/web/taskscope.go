package web

// The toggle in a task list's header: Mine, or the wider view a person may have.
//
//	Mine             everybody, and where everybody starts
//	Everyone         the executive team and super admins
//	My departments   managers, and the people others report to
//	My department    anybody filed in a department: their peers, plus what a manager opened to the department with the eyeball
//
// It is on the Tasks list and on a department's page, which are the same list. What each person may see is decided in the query
// (core.TaskScopeFor and core.TeamScopeOK), never by hiding rows in the page: a scope in the address that the person's level does
// not allow is a 403 and saves nothing. The choice is kept per person (principals.task_scope).

import (
	"errors"
	"net/http"

	"github.com/Embernet-ai/hearth/internal/auth"
	"github.com/Embernet-ai/hearth/internal/core"
	"github.com/Embernet-ai/hearth/internal/docs"
)

// ScopeOption is one side of the toggle.
type ScopeOption struct {
	Label string
	Href  string
	On    bool
}

// ScopeToggle is the two-way switch, and what the list is showing under it.
type ScopeToggle struct {
	Options []ScopeOption
	// Wide is "all" or "team" while the wider view is on, "" for Mine; WideLabel names it.
	Wide      string
	WideLabel string
	// Eye is set when this person may flip a task's eyeball, so the list asks which of its rows they may.
	Eye bool
}

func wideLabel(level docs.TeamLevel) string {
	switch level {
	case docs.TeamAll:
		return "Everyone"
	case docs.TeamManager:
		return "My departments"
	}
	return "My department"
}

// resolveScope settles the toggle for one list request. It saves an explicit choice (scope= in the address), reads the saved one
// otherwise, narrows the query to the wider view, and returns the identity to run the list as (its subjects follow the new choice)
// and the toggle to draw. A non-zero status is a refusal to send.
func (s *Server) resolveScope(r *http.Request, id *auth.Identity, req *listRequest) (*auth.Identity, *ScopeToggle, int, string) {
	if id == nil || (req.query.Kind != docs.KindTask && req.query.Kind != "") {
		return id, nil, 0, ""
	}
	ctx := r.Context()
	level, err := s.docs.TeamAccess(ctx, id.OrgID, id.Subjects)
	if err != nil {
		s.log.ErrorContext(ctx, "team access", "error", err)
		return id, nil, http.StatusInternalServerError, "could not load that list"
	}

	explicit := req.query.Scope
	req.query.Scope = ""
	if explicit != "" {
		want := ""
		switch explicit {
		case "mine":
		case core.ScopeAll, core.ScopeTeam:
			want = explicit
		default:
			return id, nil, http.StatusForbidden, "That is not a view of the tasks you can switch to."
		}
		if err := s.docs.SetScope(ctx, id.OrgID, id.Subjects, want); err != nil {
			if errors.Is(err, docs.ErrNoTeam) {
				return id, nil, http.StatusForbidden, "That view of the tasks is not one you have. Your own tasks are on the Tasks page."
			}
			s.log.ErrorContext(ctx, "save task scope", "error", err)
			return id, nil, http.StatusInternalServerError, "could not save that choice"
		}
		// The saved choice rides in the subjects, so a task opened from this list, and a search, follow it from here on.
		if s.az == nil {
			return id, nil, http.StatusInternalServerError, "could not save that choice"
		} else if subj, err := s.az.SubjectsFor(ctx, id.OrgID, id.PrincipalID); err == nil {
			c := *id
			c.Subjects = subj
			id = &c
		}
	}
	if level == docs.TeamNone {
		return id, nil, 0, ""
	}
	scope, err := s.docs.ScopeOf(ctx, id.OrgID, id.Subjects)
	if err != nil {
		s.log.ErrorContext(ctx, "task scope", "error", err)
		return id, nil, http.StatusInternalServerError, "could not load that list"
	}

	// On a department's page the wider view applies where the person has a stake: a department they manage or belong to, or beneath one.
	if req.query.SpaceID != nil {
		if ok, err := s.docs.ReachesSpace(ctx, id.OrgID, id.Subjects, *req.query.SpaceID); err != nil || !ok {
			return id, nil, 0, ""
		}
	}

	t := &ScopeToggle{Wide: scope, WideLabel: wideLabel(level), Eye: level == docs.TeamAll || level == docs.TeamManager}
	href := func(sc string) string {
		q := req.query
		q.Offset = 0
		q.Scope = sc
		return listURL(req.base, q, req.viewKind)
	}
	wide := core.ScopeTeam
	if level == docs.TeamAll {
		wide = core.ScopeAll
	}
	t.Options = []ScopeOption{
		{Label: "Mine", Href: href("mine"), On: scope == ""},
		{Label: wideLabel(level), Href: href(wide), On: scope != ""},
	}

	if scope != "" {
		if scope == core.ScopeTeam {
			req.query.TeamFor = id.PrincipalID
		}
		if !hasAssignee(req.query) && req.query.TaskAssignee == "" {
			req.query.Everyone = true
		}
	}
	return id, t, 0, ""
}

// postEyeball: POST /documents/{id}/eyeball, on=1 or on=0. It turns a task's eyeball on or off, for the people who may.
func (s *Server) postEyeball(w http.ResponseWriter, r *http.Request) {
	id := auth.From(r.Context())
	if err := r.ParseForm(); err != nil {
		s.fail(w, r, http.StatusBadRequest, "malformed form")
		return
	}
	err := s.docs.SetTeamVisible(r.Context(), id.OrgID, id.Subjects, r.PathValue("id"), r.FormValue("on") == "1")
	switch {
	case errors.Is(err, docs.ErrNotYours):
		s.fail(w, r, http.StatusForbidden, "Only a manager of this task's department, the executive team or an admin can open it to the department.")
		return
	case err != nil:
		s.log.ErrorContext(r.Context(), "eyeball", "error", err)
		s.fail(w, r, http.StatusInternalServerError, "could not change that")
		return
	}
	s.notify(id.OrgID, "documents")
	w.WriteHeader(http.StatusNoContent)
}
