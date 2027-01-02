package web

// JSON for the phone app on top of the same services the pages use. Every route here sits behind the session wall, so a device token or
// a browser session reaches it the same way, and every check is the service's own: hours are approved only by someone the approver clause
// names, never by the person who worked them.

import (
	"encoding/json"
	"errors"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/Embernet-ai/hearth/internal/auth"
	"github.com/Embernet-ai/hearth/internal/channels"
	"github.com/Embernet-ai/hearth/internal/meetings"
	"github.com/Embernet-ai/hearth/internal/timelog"
	"github.com/Embernet-ai/hearth/internal/timeoff"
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
	// Whose hours: the person's own, or one of the people the server says they may open (the same rule as My time on the web: the people
	// whose time is queued for them, everybody for the Executive team and anybody granted everybody's hours, nobody for anyone else).
	pickable, all := s.timeViewable(r, id.OrgID, id.PrincipalID)
	whose := id.PrincipalID
	if v := r.URL.Query().Get("person"); v != "" && v != id.PrincipalID {
		ok := all
		for _, p := range pickable {
			if p.ID == v {
				ok = true
			}
		}
		if !ok {
			s.writeJSON(w, http.StatusForbidden, map[string]string{"error": "you can only see your own time"})
			return
		}
		whose = v
	}
	es, err := s.time.Mine(r.Context(), id.OrgID, whose, from, to, false)
	if err != nil {
		s.log.ErrorContext(r.Context(), "app time", "error", err)
		s.writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "could not read your hours"})
		return
	}
	total, pending, _ := s.time.MineTotal(r.Context(), id.OrgID, whose, from, to)
	out := make([]appTimeEntry, 0, len(es))
	for _, e := range es {
		out = append(out, appEntry(e))
	}
	people := []map[string]string{}
	for _, p := range timePicker(pickable, id.PrincipalID, id.DisplayName) {
		people = append(people, map[string]string{"id": p.ID, "name": p.Name})
	}
	s.writeJSON(w, http.StatusOK, map[string]any{"entries": out, "minutes": total, "pending_minutes": pending, "from": from, "to": to, "person": whose, "people": people})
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

// getAppChecklist: GET /app/documents/{id}/checklist, the steps of a job (an inspection is a checklist on a work order), so the phone can show
// them and tick them off with no signal through the replayable POST /documents/{id}/checklist/{item}.
func (s *Server) getAppChecklist(w http.ResponseWriter, r *http.Request) {
	id := auth.From(r.Context())
	items, err := s.docs.Checklist(r.Context(), id.OrgID, id.Subjects, r.PathValue("id"))
	if err != nil {
		s.writeJSON(w, http.StatusNotFound, map[string]string{"error": "no such job"})
		return
	}
	out := make([]map[string]any, 0, len(items))
	for _, it := range items {
		out = append(out, map[string]any{"id": it.ID, "text": it.Text, "description": it.Description, "done": it.Done(), "done_by": it.DoneName})
	}
	s.writeJSON(w, http.StatusOK, map[string]any{"steps": out})
}

// getAppMeetings: GET /app/meetings, the meetings running now and the recent ones, for the phone's Meetings list.
func (s *Server) getAppMeetings(w http.ResponseWriter, r *http.Request) {
	if !s.meetOn() {
		s.writeJSON(w, http.StatusOK, map[string]any{"on": false, "open": []any{}, "recent": []any{}})
		return
	}
	id := auth.From(r.Context())
	row := func(m *meetings.Meeting) map[string]any {
		return map[string]any{"id": m.ID, "title": m.Title, "started_by": m.StartedByName, "started": m.StartedAt, "ended": m.EndedAt, "recording": m.Recording}
	}
	open, _ := s.meet.Open(r.Context(), id.OrgID, id.PrincipalID)
	recent, _ := s.meet.Recent(r.Context(), id.OrgID, id.PrincipalID)
	o, rc := make([]map[string]any, 0, len(open)), make([]map[string]any, 0, len(recent))
	for _, m := range open {
		o = append(o, row(m))
	}
	for _, m := range recent {
		rc = append(rc, row(m))
	}
	s.writeJSON(w, http.StatusOK, map[string]any{"on": true, "open": o, "recent": rc})
}

// postAppMeetingJoin: POST /app/meetings/{id}/join gives the phone what the LiveKit mobile SDK needs to enter the room: the server address and a
// join token for this person, from the same call the browser's meeting page makes.
func (s *Server) postAppMeetingJoin(w http.ResponseWriter, r *http.Request) {
	if !s.meetOn() {
		s.writeJSON(w, http.StatusNotFound, map[string]string{"error": "meetings are not on"})
		return
	}
	id := auth.From(r.Context())
	j, err := s.meet.Join(r.Context(), id.OrgID, id.PrincipalID, id.DisplayName, r.PathValue("id"))
	if err != nil {
		s.writeJSON(w, http.StatusNotFound, map[string]string{"error": "that meeting is not open to you"})
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	s.writeJSON(w, http.StatusOK, map[string]any{"id": j.ID, "title": j.Title, "url": j.URL, "token": j.Token, "room": j.Room, "host": j.Host, "dial_in": j.DialIn, "pin": j.Pin})
}

// postAppMeetingStart: POST /app/meetings {title} starts a meeting (or joins the one already running for that title) and returns its id.
func (s *Server) postAppMeetingStart(w http.ResponseWriter, r *http.Request) {
	if !s.meetOn() {
		s.writeJSON(w, http.StatusNotFound, map[string]string{"error": "meetings are not on"})
		return
	}
	var in struct {
		Title   string `json:"title"`
		Event   string `json:"event"`
		Channel string `json:"channel"`
		// Huddle starts a voice call in the conversation and leaves the join line the others are pushed for; Call is the same in a
		// one-on-one conversation and words the line as a ring. Both are what the web buttons send.
		Huddle bool `json:"huddle"`
		Call   bool `json:"call"`
	}
	_ = json.NewDecoder(http.MaxBytesReader(w, r.Body, 4096)).Decode(&in)
	id := auth.From(r.Context())
	huddle := (in.Huddle || in.Call) && in.Channel != ""
	fresh := false
	if huddle {
		if in.Title == "" {
			in.Title = "Huddle"
			if in.Call {
				in.Title = "Call"
			}
		}
		fresh = s.meet.ForChannel(r.Context(), id.OrgID, in.Channel) == nil
	}
	m, err := s.meet.Start(r.Context(), id.OrgID, id.PrincipalID, meetings.StartParams{Title: in.Title, EventID: in.Event, ChannelID: in.Channel})
	if err != nil {
		s.writeJSON(w, http.StatusBadRequest, map[string]string{"error": "could not start a meeting"})
		return
	}
	out := map[string]any{"id": m.ID, "title": m.Title}
	if huddle {
		out["audio"] = true
		if fresh && s.channels != nil {
			to := "/meetings/" + url.PathEscape(m.ID) + "?audio=1"
			if _, err := s.channels.Post(r.Context(), id.OrgID, id.Subjects, channels.PostParams{ChannelID: m.ChannelID, Body: huddleLine(in.Call) + s.publicBase(r) + to}); err != nil {
				s.log.WarnContext(r.Context(), "huddle notice", "error", err)
			}
		}
	}
	s.writeJSON(w, http.StatusCreated, out)
}

// getAppPeople: GET /app/people?q=, the company directory for the phone: active staff with their mail address and phone number, so a name can be tapped to write
// to or to message. Not the account list the People page manages (that needs the People capability): a directory every staff member may read, as
// the chat's people picker already is. Contractors and guests do not get it, and neither are listed.
func (s *Server) getAppPeople(w http.ResponseWriter, r *http.Request) {
	id := auth.From(r.Context())
	if id.Contractor || id.Guest || id.Reviewer {
		s.writeJSON(w, http.StatusForbidden, map[string]string{"error": "the directory is for staff"})
		return
	}
	list, err := s.auth.People(r.Context(), id.OrgID)
	if err != nil {
		s.writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "could not read the directory"})
		return
	}
	q := strings.ToLower(strings.TrimSpace(r.URL.Query().Get("q")))
	out := make([]map[string]any, 0, len(list))
	for _, p := range list {
		if p.Status != "active" || p.Guest || p.Contractor {
			continue
		}
		if q != "" && !strings.Contains(strings.ToLower(p.DisplayName), q) && !strings.Contains(strings.ToLower(p.Email), q) {
			continue
		}
		out = append(out, map[string]any{"id": p.PrincipalID, "name": p.DisplayName, "email": p.Email, "phone": p.Phone})
	}
	s.writeJSON(w, http.StatusOK, map[string]any{"people": out})
}

func appTimeOff(x *timeoff.Request) map[string]any {
	return map[string]any{"id": x.ID, "person": x.RequesterName, "starts_on": x.StartsOn.Format("2006-01-02"), "ends_on": x.EndsOn.Format("2006-01-02"),
		"days": x.Days, "half_day": x.HalfDay, "kind": x.Kind, "kind_label": timeoff.KindLabel(x.Kind), "reason": x.Reason, "status": x.Status}
}

// getAppTimeOff: GET /app/time-off, the person's own requests, the ones waiting on their decision, and the kinds they can ask for.
func (s *Server) getAppTimeOff(w http.ResponseWriter, r *http.Request) {
	id := auth.From(r.Context())
	mine, err := s.timeoff.Mine(r.Context(), id.OrgID, id.PrincipalID)
	if err != nil {
		s.writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "could not load your time off"})
		return
	}
	decide, err := s.timeoff.ToDecide(r.Context(), id.OrgID, id.PrincipalID)
	if err != nil {
		s.writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "could not load the requests to decide"})
		return
	}
	m, d, k := make([]map[string]any, 0, len(mine)), make([]map[string]any, 0, len(decide)), make([]map[string]string, 0, len(timeoff.Kinds))
	for i := range mine {
		m = append(m, appTimeOff(mine[i]))
	}
	for i := range decide {
		d = append(d, appTimeOff(decide[i]))
	}
	for _, x := range timeoff.Kinds {
		k = append(k, map[string]string{"key": x.Key, "label": x.Label})
	}
	s.writeJSON(w, http.StatusOK, map[string]any{"mine": m, "to_decide": d, "kinds": k})
}

// postAppTimeOff: POST /app/time-off {starts_on, ends_on, kind, reason, half_day}, the page's own request.
func (s *Server) postAppTimeOff(w http.ResponseWriter, r *http.Request) {
	id := auth.From(r.Context())
	var raw struct {
		StartsOn string `json:"starts_on"`
		EndsOn   string `json:"ends_on"`
		Kind     string `json:"kind"`
		Reason   string `json:"reason"`
		HalfDay  bool   `json:"half_day"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 8192)).Decode(&raw); err != nil {
		s.writeJSON(w, http.StatusBadRequest, map[string]string{"error": "malformed"})
		return
	}
	date := func(v string) time.Time { d, _ := time.Parse("2006-01-02", strings.TrimSpace(v)); return d }
	req, err := s.timeoff.Ask(r.Context(), id.OrgID, id.PrincipalID, timeoff.Params{StartsOn: date(raw.StartsOn), EndsOn: date(raw.EndsOn), Kind: raw.Kind, Reason: raw.Reason, HalfDay: raw.HalfDay, Acknowledged: true})
	if errors.Is(err, timeoff.ErrInvalid) {
		s.writeJSON(w, http.StatusBadRequest, map[string]string{"error": strings.TrimPrefix(err.Error(), "timeoff: invalid request: ")})
		return
	}
	if err != nil {
		s.log.ErrorContext(r.Context(), "app ask time off", "error", err)
		s.writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "could not send your request"})
		return
	}
	s.writeJSON(w, http.StatusCreated, appTimeOff(req))
}

// postAppTimeOffDecide: POST /app/time-off/{id}/decide {approve, note}.
func (s *Server) postAppTimeOffDecide(w http.ResponseWriter, r *http.Request) {
	id := auth.From(r.Context())
	var in struct {
		Approve bool   `json:"approve"`
		Note    string `json:"note"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 4096)).Decode(&in); err != nil {
		s.writeJSON(w, http.StatusBadRequest, map[string]string{"error": "malformed"})
		return
	}
	if err := s.timeoff.Decide(r.Context(), id.OrgID, id.PrincipalID, r.PathValue("id"), in.Approve, in.Note); err != nil {
		s.writeJSON(w, http.StatusForbidden, map[string]string{"error": "that request is not yours to decide"})
		return
	}
	s.writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}
