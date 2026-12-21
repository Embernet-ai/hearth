package web

import (
	"net/http"

	"github.com/Embernet-ai/hearth/internal/auth"
)

// getAdmin draws the Admin page: reports, approvals, workload, templates, tags, custom fields, GitHub and the import, each behind the
// capability it always had. The list is the rail's own (ui/src/lib/rail.ts adminItems), so the page and the rail agree.
//
// Admin is for admins only (the owner or a super admin, the same check as every other admin page). A person who is not one gets the
// same "no such page" the data loss rules answer, and the rail does not offer the entry. What a non-admin uses from the list has its
// own home outside Admin: Daily reports in Work, Sales reports and Custom fields in CRM, timesheet approvals, the time report and
// workload in Schedule & Time, templates in Files, tags, GitHub and the import in Settings.
func (s *Server) getAdmin(w http.ResponseWriter, r *http.Request) {
	id := auth.From(r.Context())
	if ok, _ := s.auth.IsAdmin(r.Context(), id.OrgID, id.PrincipalID); !ok {
		s.fail(w, r, http.StatusNotFound, "no such page")
		return
	}
	s.render(w, r, "admin", page{Title: "Admin"})
}
