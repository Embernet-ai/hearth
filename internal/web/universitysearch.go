package web

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"time"

	"github.com/Embernet-ai/hearth/internal/university"
)

// searchHookWindow is how old a signed search message may be. A message older than this is refused, so a captured one cannot be replayed later.
const searchHookWindow = 60 * time.Second

type searchHookMessage struct {
	Email string `json:"email"`
	Query string `json:"query"`
	Sent  int64  `json:"sent"`
}

// checkSearchHook reads a signed search message. It answers the person's email and the query string, or the status to refuse with. The signature
// covers the whole body, so the person, the query and the time cannot be changed after signing.
func checkSearchHook(secret string, body []byte, sig string, now time.Time) (email, query string, status int, msg string) {
	if !university.Verify(secret, body, sig) {
		return "", "", http.StatusUnauthorized, "not signed"
	}
	var m searchHookMessage
	if json.Unmarshal(body, &m) != nil || strings.TrimSpace(m.Email) == "" {
		return "", "", http.StatusBadRequest, "need email"
	}
	if d := now.Sub(time.Unix(m.Sent, 0)); d > searchHookWindow || d < -searchHookWindow {
		return "", "", http.StatusBadRequest, "stale"
	}
	return strings.TrimSpace(m.Email), strings.TrimPrefix(m.Query, "?"), 0, ""
}

// postUniversitySearchHook is a search for one person, asked by the University's host, which is a different site from Hearth and so cannot use
// the person's Hearth session. It is signed with the shared secret like the picture message. It only runs GET /api/search as the named person, with
// that person's own visibility (the same identity a session would give), and a person who is not active here is refused. It writes nothing.
func (s *Server) postUniversitySearchHook(w http.ResponseWriter, r *http.Request) {
	body, err := io.ReadAll(io.LimitReader(r.Body, 64<<10))
	if err != nil {
		http.Error(w, "unreadable", http.StatusBadRequest)
		return
	}
	email, query, status, msg := checkSearchHook(s.avatarSecret, body, r.Header.Get(university.SignatureHeader), time.Now())
	if status != 0 {
		http.Error(w, msg, status)
		return
	}
	orgID, principal, err := s.auth.PrincipalByEmail(r.Context(), email)
	if err != nil {
		http.Error(w, "no such person", http.StatusNotFound)
		return
	}
	ctx, err := s.auth.ActAs(r.Context(), orgID, principal)
	if err != nil {
		http.Error(w, "could not check that person, try again", http.StatusServiceUnavailable)
		return
	}
	inner := httptest.NewRequest(http.MethodGet, "/api/search?"+query, nil).WithContext(ctx)
	s.getSearchAPI(w, inner)
}
