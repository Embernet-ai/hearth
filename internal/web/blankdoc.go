package web

// Empty files. The editors tell the server when a person leaves one; if it is empty and nobody else has touched it, it is
// archived (internal/docs, blank.go) so New followed by Back leaves nothing behind.

import (
	"errors"
	"net/http"

	"github.com/Embernet-ai/hearth/internal/auth"
	"github.com/Embernet-ai/hearth/internal/authz"
	"github.com/Embernet-ai/hearth/internal/docs"
)

// postDiscardEmpty archives the document when it is empty and untouched by anyone else. It answers {"discarded": true|false}; a
// document that is not the caller's, or has anything in it, answers false rather than an error, so the editor can fire it on
// every exit without knowing which is which.
func (s *Server) postDiscardEmpty(w http.ResponseWriter, r *http.Request) {
	id := auth.From(r.Context())
	if id.Guest {
		s.writeJSON(w, http.StatusOK, map[string]any{"discarded": false})
		return
	}
	ok, err := s.docs.DiscardIfBlank(r.Context(), id.OrgID, id.Subjects, r.PathValue("id"))
	switch {
	case errors.Is(err, docs.ErrNotFound), errors.Is(err, authz.ErrDenied):
		ok = false
	case err != nil:
		s.log.WarnContext(r.Context(), "discard empty", "doc", r.PathValue("id"), "error", err)
		ok = false
	}
	if ok {
		s.notify(id.OrgID, "documents")
	}
	s.writeJSON(w, http.StatusOK, map[string]any{"discarded": ok})
}
