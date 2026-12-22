package web

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"time"

	"github.com/Embernet-ai/hearth/internal/auth"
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
	ctx, query, ok := s.hookActor(w, r)
	if !ok {
		return
	}
	inner := httptest.NewRequest(http.MethodGet, "/api/search?"+query, nil).WithContext(ctx)
	s.getSearchAPI(w, inner)
}

// hookActor checks a signed message from the University's host (EmberOps and its University are another site) and answers the context of the named
// person, acting with that person's own visibility. It has written the refusal when ok is false.
func (s *Server) hookActor(w http.ResponseWriter, r *http.Request) (ctx context.Context, query string, ok bool) {
	body, err := io.ReadAll(io.LimitReader(r.Body, 64<<10))
	if err != nil {
		http.Error(w, "unreadable", http.StatusBadRequest)
		return nil, "", false
	}
	email, query, status, msg := checkSearchHook(s.avatarSecret, body, r.Header.Get(university.SignatureHeader), time.Now())
	if status != 0 {
		http.Error(w, msg, status)
		return nil, "", false
	}
	orgID, principal, err := s.auth.PrincipalByEmail(r.Context(), email)
	if err != nil {
		http.Error(w, "no such person", http.StatusNotFound)
		return nil, "", false
	}
	ctx, err = s.auth.ActAs(r.Context(), orgID, principal)
	if err != nil {
		http.Error(w, "could not check that person, try again", http.StatusServiceUnavailable)
		return nil, "", false
	}
	return ctx, query, true
}

// postUniversityAskHook is the Notebook's cited answer for the named person: the same handler the search bar calls in Hearth, run as that person.
func (s *Server) postUniversityAskHook(w http.ResponseWriter, r *http.Request) {
	ctx, query, ok := s.hookActor(w, r)
	if !ok {
		return
	}
	form := url.Values{"q": {query}}
	inner := httptest.NewRequest(http.MethodPost, "/search/ask", strings.NewReader(form.Encode())).WithContext(ctx)
	inner.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	s.postSearchAsk(w, inner)
}

// postUniversityAskedHook is the named person's earlier Notebook questions.
func (s *Server) postUniversityAskedHook(w http.ResponseWriter, r *http.Request) {
	ctx, _, ok := s.hookActor(w, r)
	if !ok {
		return
	}
	s.getSearchAsked(w, httptest.NewRequest(http.MethodGet, "/search/asked", nil).WithContext(ctx))
}

// bellItem is one alert in the bell's list.
type bellItem struct {
	ID        string
	Title     string
	Excerpt   string
	Actor     string
	Href      string
	Unread    bool
	CreatedAt time.Time
}

// bellReply is the top bar's bell: the unread count and the newest alerts, the same ones Hearth's own bell shows.
type bellReply struct {
	Unread int
	Items  []bellItem
}

// postUniversityBellHook answers the bell for the named person. It writes nothing.
func (s *Server) postUniversityBellHook(w http.ResponseWriter, r *http.Request) {
	ctx, _, ok := s.hookActor(w, r)
	if !ok {
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	rep := bellReply{Items: []bellItem{}}
	if s.inbox != nil {
		id := auth.From(ctx)
		if n, err := s.inbox.UnreadFor(ctx, id.Subjects); err == nil {
			rep.Unread = n
		}
		if list, err := s.inbox.InboxFor(ctx, id.Subjects, false, 10); err == nil {
			for _, n := range list {
				rep.Items = append(rep.Items, bellItem{ID: n.ID, Title: n.Title, Excerpt: n.Excerpt, Actor: n.ActorName, Href: n.Href(), Unread: n.ReadAt == nil, CreatedAt: n.CreatedAt})
			}
		}
	}
	s.writeJSON(w, http.StatusOK, rep)
}

// postUniversityNotesHook is the Notes menu for the named person. With no query it lists their own notes (GET /notes/api); with a query it saves a
// new note titled with it (POST /notes/api, a plain text note), exactly what Hearth's own Notes button does. Only that person's own notes.
func (s *Server) postUniversityNotesHook(w http.ResponseWriter, r *http.Request) {
	ctx, query, ok := s.hookActor(w, r)
	if !ok {
		return
	}
	if strings.TrimSpace(query) == "" {
		s.getNotesAPI(w, httptest.NewRequest(http.MethodGet, "/notes/api", nil).WithContext(ctx))
		return
	}
	b, _ := json.Marshal(map[string]any{"kind": "text", "title": strings.TrimSpace(query), "body": "", "color": "", "labels": []string{}})
	inner := httptest.NewRequest(http.MethodPost, "/notes/api", strings.NewReader(string(b))).WithContext(ctx)
	inner.Header.Set("Content-Type", "application/json")
	s.postNotesAPI(w, inner)
}
