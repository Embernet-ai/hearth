package web

// JSON for the phone app on top of the same services the pages use. Every route here sits behind the session wall, so a device token or
// a browser session reaches it the same way, and every check is the service's own: hours are approved only by someone the approver clause
// names, never by the person who worked them.

import (
	"encoding/json"
	"errors"
	"net/http"
	"time"

	"github.com/Embernet-ai/hearth/internal/auth"
	"github.com/Embernet-ai/hearth/internal/timelog"
)

type appTimeEntry struct {
	ID       string     `json:"id"`
	Doc      string     `json:"document_id,omitempty"`
	DocTitle string     `json:"document,omitempty"`
	Person   string     `json:"person,omitempty"`
	Started  time.Time  `json:"started"`
	Ended    *time.Time `json:"ended,omitempty"`
	Minutes  *int       `json:"minutes,omitempty"`
	Note     string     `json:"note,omitempty"`
	// Status is "pending" until somebody decides, then "approved" or "sent_back".
	Status      string `json:"status"`
	DecidedNote string `json:"decided_note,omitempty"`
}

func appEntry(e timelog.Entry) appTimeEntry {
	st := "pending"
	if e.DecidedAt != nil && e.Approved != nil {
		st = "sent_back"
		if *e.Approved {
			st = "approved"
		}
	}
	return appTimeEntry{ID: e.ID, Doc: e.DocumentID, DocTitle: e.DocTitle, Person: e.PersonName, Started: e.StartedAt, Ended: e.EndedAt,
		Minutes: e.Minutes, Note: e.Note, Status: st, DecidedNote: e.DecidedNote}
}

// getAppTime: GET /app/time?from=YYYY-MM-DD&to=YYYY-MM-DD, the person's own hours in a window (the current week when none is given), with the
// minutes recorded and how many still wait on a decision.
func (s *Server) getAppTime(w http.ResponseWriter, r *http.Request) {
	id := auth.From(r.Context())
	from, to := weekOf(r)
	if v, err := time.ParseInLocation("2006-01-02", r.URL.Query().Get("from"), time.Local); err == nil {
		from = v
		to = v.AddDate(0, 0, 7)
	}
	if v, err := time.ParseInLocation("2006-01-02", r.URL.Query().Get("to"), time.Local); err == nil {
		to = v.AddDate(0, 0, 1)
	}
	es, err := s.time.Mine(r.Context(), id.OrgID, id.PrincipalID, from, to, false)
	if err != nil {
		s.log.ErrorContext(r.Context(), "app time", "error", err)
		s.writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "could not read your hours"})
		return
	}
	total, pending, _ := s.time.MineTotal(r.Context(), id.OrgID, id.PrincipalID, from, to)
	out := make([]appTimeEntry, 0, len(es))
	for _, e := range es {
		out = append(out, appEntry(e))
	}
	s.writeJSON(w, http.StatusOK, map[string]any{"entries": out, "minutes": total, "pending_minutes": pending, "from": from, "to": to})
}

// postAppTime: POST /app/time {minutes, on?, note?, document_id?}: finished work for the person asking, the way the page's form records it.
func (s *Server) postAppTime(w http.ResponseWriter, r *http.Request) {
	id := auth.From(r.Context())
	var in struct {
		Minutes int       `json:"minutes"`
		On      time.Time `json:"on"`
		Note    string    `json:"note"`
		Doc     string    `json:"document_id"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 8192)).Decode(&in); err != nil {
		s.writeJSON(w, http.StatusBadRequest, map[string]string{"error": "malformed"})
		return
	}
	e, err := s.time.LogOwn(r.Context(), id.OrgID, id.Subjects, in.Doc, in.Minutes, in.On, in.Note)
	if err != nil {
		s.writeJSON(w, http.StatusBadRequest, map[string]string{"error": trimPrefixErr(err)})
		return
	}
	s.writeJSON(w, http.StatusCreated, appEntry(*e))
}

// getAppApprovals: GET /app/approvals, the hours that wait on the person's decision (the same list as /time/approvals).
func (s *Server) getAppApprovals(w http.ResponseWriter, r *http.Request) {
	id := auth.From(r.Context())
	es, err := s.time.Pending(r.Context(), id.OrgID, id.PrincipalID)
	if err != nil {
		s.log.ErrorContext(r.Context(), "app approvals", "error", err)
		s.writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "could not read the approvals"})
		return
	}
	out := make([]appTimeEntry, 0, len(es))
	for _, e := range es {
		out = append(out, appEntry(e))
	}
	s.writeJSON(w, http.StatusOK, map[string]any{"time": out})
}

// postAppApproval: POST /app/approvals/{entry} {decision: approve|back|reopen, note}.
func (s *Server) postAppApproval(w http.ResponseWriter, r *http.Request) {
	id := auth.From(r.Context())
	var in struct {
		Decision string `json:"decision"`
		Note     string `json:"note"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 8192)).Decode(&in); err != nil {
		s.writeJSON(w, http.StatusBadRequest, map[string]string{"error": "malformed"})
		return
	}
	entry := r.PathValue("entry")
	var err error
	switch in.Decision {
	case "approve":
		err = s.time.Decide(r.Context(), id.OrgID, id.PrincipalID, entry, true, in.Note)
	case "back":
		err = s.time.Decide(r.Context(), id.OrgID, id.PrincipalID, entry, false, in.Note)
	case "reopen":
		err = s.time.Reopen(r.Context(), id.OrgID, id.PrincipalID, entry)
	default:
		s.writeJSON(w, http.StatusBadRequest, map[string]string{"error": "that is not a decision"})
		return
	}
	switch {
	case errors.Is(err, timelog.ErrNotYours):
		s.writeJSON(w, http.StatusForbidden, map[string]string{"error": "that time is not yours to decide"})
	case err != nil:
		s.log.ErrorContext(r.Context(), "app decide time", "error", err)
		s.writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "could not record that decision"})
	default:
		s.writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
	}
}

func trimPrefixErr(err error) string {
	m := err.Error()
	for i := 0; i < len(m) && i < 12; i++ {
		if m[i] == ':' && i+2 <= len(m) {
			return m[i+2:]
		}
	}
	return m
}
