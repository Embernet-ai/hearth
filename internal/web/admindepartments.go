package web

// Admin > Departments: the one place departments and their folders are made, renamed, moved, archived and given people.
// A department is a top-level space and a folder is a space inside one, so this is the old Spaces page without the tree:
// a flat, dense list, one row each, with where it sits written out. The rail lists the departments and never a tree.
// The writes are the page's own plant and authz calls, so who may do what is exactly what it was.

import (
	"net/http"
	"net/url"
	"strings"

	"github.com/Embernet-ai/hearth/internal/auth"
	"github.com/Embernet-ai/hearth/internal/authz"
	"github.com/Embernet-ai/hearth/internal/plant"
)

const adminDepartmentsPath = "/admin/departments"

// departmentRows is the visible tree in tree order without the projects (a project is a list of work, reached under Projects, as the
// rail's list always left it out). The rows are flat: each carries its depth, its parent and the path it sits under.
func departmentRows(flat []*plant.Space) ([]*plant.Space, map[string]bool) {
	byID := make(map[string]*plant.Space, len(flat))
	for _, sp := range flat {
		byID[sp.ID] = sp
	}
	inProject := func(sp *plant.Space) bool {
		for depth := 0; sp != nil && depth < 64; depth++ {
			if sp.Kind == "project" {
				return true
			}
			if sp.ParentID == nil {
				return false
			}
			sp = byID[*sp.ParentID]
		}
		return false
	}
	kids := map[string]bool{}
	var out []*plant.Space
	for _, sp := range flat {
		if inProject(sp) {
			continue
		}
		out = append(out, sp)
		if sp.ParentID != nil {
			kids[*sp.ParentID] = true
		}
	}
	return out, kids
}

func (s *Server) adminDepartmentsPage(w http.ResponseWriter, r *http.Request, message string, status int) {
	id := auth.From(r.Context())
	tree, err := s.plant.SpaceTree(r.Context(), id.OrgID, id.Subjects)
	if err != nil {
		s.log.ErrorContext(r.Context(), "space tree", "error", err)
		s.fail(w, r, http.StatusInternalServerError, "could not load the departments")
		return
	}
	manageable, err := s.plant.ManageableSpaces(r.Context(), id.OrgID, id.Subjects, tree)
	if err != nil {
		s.log.ErrorContext(r.Context(), "manageable spaces", "error", err)
	}
	canAdmin, _ := s.plant.MayAdminSpaces(r.Context(), id.OrgID, id.Subjects)
	canAny, _ := s.plant.MayManageAnySpace(r.Context(), id.OrgID, id.Subjects)
	if !canAny {
		s.fail(w, r, http.StatusForbidden, "only an admin or a department manager works with departments here")
		return
	}
	if status != 0 {
		w.WriteHeader(status)
	}
	rows, kids := departmentRows(tree)
	s.render(w, r, "admindepartments", page{Title: "Departments", Spaces: rows, ManageableSpaces: manageable, SpaceHasChildren: kids,
		CanAdminSpaces: canAdmin, Message: message, SpaceParent: r.URL.Query().Get("under")})
}

// getDepartmentMembers is who belongs to one department, for the page's "Who belongs" panel. Only an admin sees it.
func (s *Server) getDepartmentMembers(w http.ResponseWriter, r *http.Request) {
	id := auth.From(r.Context())
	if ok, _ := s.plant.MayAdminSpaces(r.Context(), id.OrgID, id.Subjects); !ok || s.az == nil {
		s.writeJSON(w, http.StatusForbidden, map[string]string{"error": "only an admin sees who belongs to a department"})
		return
	}
	all, err := s.az.DepartmentMembers(r.Context(), id.OrgID)
	if err != nil {
		s.log.ErrorContext(r.Context(), "department members", "error", err)
		s.writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "could not load the people"})
		return
	}
	list := all[r.PathValue("id")]
	if list == nil {
		list = []authz.DeptMember{}
	}
	s.writeJSON(w, http.StatusOK, map[string]any{"members": list})
}

func (s *Server) getAdminDepartments(w http.ResponseWriter, r *http.Request) {
	s.adminDepartmentsPage(w, r, "", 0)
}

// getSpaces is the old Spaces page. A department is one page now, so an old link goes there: /spaces?parent=X to X, and
// the list itself to Admin > Departments.
func (s *Server) getSpaces(w http.ResponseWriter, r *http.Request) {
	if p := strings.TrimSpace(r.URL.Query().Get("parent")); p != "" {
		http.Redirect(w, r, "/documents?space="+url.QueryEscape(p), http.StatusSeeOther)
		return
	}
	if id := auth.From(r.Context()); id != nil && id.Contractor {
		http.Redirect(w, r, "/documents", http.StatusSeeOther)
		return
	}
	http.Redirect(w, r, adminDepartmentsPath, http.StatusSeeOther)
}

func (s *Server) postDepartmentMember(w http.ResponseWriter, r *http.Request) {
	id := auth.From(r.Context())
	if err := r.ParseForm(); err != nil {
		s.fail(w, r, http.StatusBadRequest, "malformed form")
		return
	}
	spaceID := r.PathValue("id")
	person, _, err := s.plant.PersonByEmail(r.Context(), id.OrgID, id.Subjects, strings.TrimSpace(r.FormValue("email")))
	if err != nil {
		s.adminDepartmentsPage(w, r, "Nobody signs in with that address. Add the account on the People page first.", http.StatusUnprocessableEntity)
		return
	}
	if s.az == nil {
		s.fail(w, r, http.StatusNotFound, "departments are not set up")
		return
	}
	if err := s.az.AddDepartmentMember(r.Context(), id.OrgID, id.PrincipalID, spaceID, person); err != nil {
		s.fail(w, r, http.StatusForbidden, "only an admin puts people in a department")
		return
	}
	http.Redirect(w, r, adminDepartmentsPath, http.StatusSeeOther)
}

func (s *Server) postDepartmentUnmember(w http.ResponseWriter, r *http.Request) {
	id := auth.From(r.Context())
	if s.az == nil {
		s.fail(w, r, http.StatusNotFound, "departments are not set up")
		return
	}
	if err := s.az.RemoveDepartmentMember(r.Context(), id.OrgID, id.PrincipalID, r.PathValue("id"), r.PathValue("person")); err != nil {
		s.fail(w, r, http.StatusForbidden, "only an admin takes people out of a department")
		return
	}
	http.Redirect(w, r, adminDepartmentsPath, http.StatusSeeOther)
}
