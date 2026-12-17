package web

// A space that was folded into another (the duplicate Engineering, Operations and Sales folders) is archived, and space_moves says which
// space it became. An old address that names it, ?space=<id> on a list page, opens the space it became.

import (
	"net/http"
)

func (s *Server) spaceMoved(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodGet && s.searchDB != nil {
			if old := r.URL.Query().Get("space"); old != "" && len(old) == 36 {
				var to string
				if err := s.searchDB.QueryRow(r.Context(), `SELECT new_id::text FROM space_moves WHERE old_id::text = $1`, old).Scan(&to); err == nil && to != "" {
					q := r.URL.Query()
					q.Set("space", to)
					u := *r.URL
					u.RawQuery = q.Encode()
					http.Redirect(w, r, u.String(), http.StatusFound)
					return
				}
			}
		}
		next.ServeHTTP(w, r)
	})
}
