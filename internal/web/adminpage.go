package web

import "net/http"

// getAdmin draws the Admin page: reports, approvals, workload, templates, tags, custom fields, GitHub and the import, each behind the
// capability it always had. The list is the rail's own (ui/src/lib/rail.ts adminItems), so the page and the rail agree.
func (s *Server) getAdmin(w http.ResponseWriter, r *http.Request) {
	s.render(w, r, "admin", page{Title: "Admin"})
}
