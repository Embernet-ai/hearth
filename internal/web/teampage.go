package web

// The Team view, /tasks/team: every task a manager may see, grouped and filtered by person and by department, with open, overdue and
// due-this-week counts and a Reassign on each row. It is a page a manager opens from the task list, never where anybody lands.
//
// Who may open it is docs.TeamAccess, and the data is docs.Team, which applies core.TeamScopeOK in the query. Everybody else gets a 403
// here and never sees the link on the task list.

import (
	"errors"
	"net/http"
	"net/url"

	"github.com/Embernet-ai/hearth/internal/auth"
	"github.com/Embernet-ai/hearth/internal/docs"
)

// TeamPeopleOption is a person a task can be handed to.
type TeamPeopleOption struct{ ID, Name string }

// TeamPage is the data of /tasks/team.
type TeamPage struct {
	View *docs.TeamView
	// Group is how the list is grouped: person or department.
	Group  string
	Person string
	Dept   string
	Due    string
	Closed bool
	// PersonName and DeptName say what the filters are, for the heading.
	PersonName, DeptName string
	Assignable           []TeamPeopleOption
	// Scope says in a line whose tasks these are.
	Scope  string
	Notice string
	// Self is the viewer, so the page can offer "Me".
	Self string
}

func (s *Server) getTeamTasks(w http.ResponseWriter, r *http.Request) {
	id := auth.From(r.Context())
	q := r.URL.Query()
	f := docs.TeamFilter{Person: q.Get("person"), Dept: q.Get("dept"), Due: q.Get("due"), Closed: q.Get("closed") == "1"}
	v, err := s.docs.Team(r.Context(), id.OrgID, id.Subjects, f)
	switch {
	case errors.Is(err, docs.ErrNoTeam):
		s.fail(w, r, http.StatusForbidden, "The Team view is for managers: the executive team, department managers and the people their reports answer to. Your own tasks are on the Tasks page.")
		return
	case err != nil:
		s.log.ErrorContext(r.Context(), "team view", "error", err)
		s.fail(w, r, http.StatusInternalServerError, "could not load the team's tasks")
		return
	}
	pg := TeamPage{View: v, Group: q.Get("group"), Person: f.Person, Dept: f.Dept, Due: f.Due, Closed: f.Closed, Notice: q.Get("notice"), Self: id.PrincipalID}
	if pg.Group != "department" {
		pg.Group = "person"
	}
	switch v.Level {
	case docs.TeamAll:
		pg.Scope = "Every task, across every department."
	default:
		pg.Scope = "The tasks in the departments you manage and the tasks of the people who report to you."
	}
	for _, c := range v.People {
		if c.ID == f.Person {
			pg.PersonName = c.Name
		}
	}
	for _, c := range v.Depts {
		if c.ID == f.Dept {
			pg.DeptName = c.Name
		}
	}
	people, err := s.docs.Assignable(r.Context(), id.OrgID)
	if err != nil {
		s.log.ErrorContext(r.Context(), "load assignable", "error", err)
	}
	for _, p := range s.onlyReachable(r, people) {
		if p.Automation {
			continue
		}
		pg.Assignable = append(pg.Assignable, TeamPeopleOption{ID: p.ID, Name: p.Name})
	}
	s.render(w, r, "teamview", page{Title: "Team tasks", TeamPage: &pg})
}

// postTeamTaskAssign: POST /tasks/team/{id}/assign, the Reassign on a row.
func (s *Server) postTeamTaskAssign(w http.ResponseWriter, r *http.Request) {
	id := auth.From(r.Context())
	if err := r.ParseForm(); err != nil {
		s.fail(w, r, http.StatusBadRequest, "malformed form")
		return
	}
	err := s.docs.TeamReassign(r.Context(), id.OrgID, id.Subjects, r.PathValue("id"), r.FormValue("assignee"))
	switch {
	case errors.Is(err, docs.ErrNoTeam):
		s.fail(w, r, http.StatusForbidden, "The Team view is for managers.")
		return
	case errors.Is(err, docs.ErrNotFound):
		s.fail(w, r, http.StatusNotFound, "no such task in your team, or that person is not here")
		return
	case errors.Is(err, docs.ErrNotAllowed):
		s.fail(w, r, http.StatusForbidden, "only the task's creator, a manager of its department, the manager of whoever it is assigned to, or an admin can reassign it")
		return
	case err != nil:
		s.log.ErrorContext(r.Context(), "team reassign", "error", err)
		s.fail(w, r, http.StatusInternalServerError, "could not reassign that")
		return
	}
	s.notify(id.OrgID, "documents")
	back := "/tasks/team"
	if b := r.FormValue("back"); len(b) > 0 && b[0] == '/' && !(len(b) > 1 && (b[1] == '/' || b[1] == '\\')) && len(b) >= len("/tasks/team") && b[:len("/tasks/team")] == "/tasks/team" {
		back = b
	}
	u, _ := url.Parse(back)
	qs := u.Query()
	qs.Set("notice", "Reassigned.")
	u.RawQuery = qs.Encode()
	http.Redirect(w, r, u.String(), http.StatusSeeOther)
}
