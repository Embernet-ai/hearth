package web

// The Documents side panels: Keep-style notes, meeting notes made from a calendar event, the video meeting beside a document, the person's own
// dictionary, and when a document was last opened. Each answers JSON for the editor, and each does only what the person could already do through
// the pages: notes are the person's own Hearth notes, events are the ones on their calendar, and the meeting is a meeting they may start.

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/Embernet-ai/hearth/internal/auth"
	cal "github.com/Embernet-ai/hearth/internal/calendar"
	"github.com/Embernet-ai/hearth/internal/docs"
	"github.com/Embernet-ai/hearth/internal/meetings"
)

// fillOpened sets LastOpened on the rows the list is about to show, for the person looking.
func (s *Server) fillOpened(ctx context.Context, personID string, rows []*docs.Row) {
	if len(rows) == 0 {
		return
	}
	ids := make([]string, 0, len(rows))
	for _, r := range rows {
		if r != nil && r.Document != nil {
			ids = append(ids, r.ID)
		}
	}
	opened, err := s.docs.OpenedAt(ctx, personID, ids)
	if err != nil {
		s.log.ErrorContext(ctx, "load last opened", "error", err)
		return
	}
	for _, r := range rows {
		if r != nil && r.Document != nil {
			if t, ok := opened[r.ID]; ok {
				t := t
				r.LastOpened = &t
			}
		}
	}
}

func (s *Server) jsonBody(w http.ResponseWriter, r *http.Request, v any) bool {
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 256<<10)).Decode(v); err != nil {
		s.writeJSON(w, http.StatusBadRequest, map[string]string{"error": "malformed request"})
		return false
	}
	return true
}

func (s *Server) panelErr(w http.ResponseWriter, code int, msg string) {
	s.writeJSON(w, code, map[string]string{"error": msg})
}

// ---- the person's dictionary ----------------------------------------------------------------------------------------------

func (s *Server) getDictionary(w http.ResponseWriter, r *http.Request) {
	id := auth.From(r.Context())
	words, err := s.docs.Words(r.Context(), id.PrincipalID)
	if err != nil {
		s.panelErr(w, http.StatusInternalServerError, "your dictionary could not be read")
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	s.writeJSON(w, http.StatusOK, map[string]any{"words": words})
}

func (s *Server) postDictionary(w http.ResponseWriter, r *http.Request) {
	id := auth.From(r.Context())
	if id.Guest {
		s.panelErr(w, http.StatusForbidden, "a guest has no dictionary")
		return
	}
	var b struct {
		Word   string `json:"word"`
		Remove bool   `json:"remove"`
	}
	if !s.jsonBody(w, r, &b) {
		return
	}
	var err error
	if b.Remove {
		err = s.docs.RemoveWord(r.Context(), id.PrincipalID, strings.TrimSpace(b.Word))
	} else {
		err = s.docs.AddWord(r.Context(), id.OrgID, id.PrincipalID, b.Word)
	}
	if err != nil {
		code := http.StatusInternalServerError
		if err == docs.ErrWord {
			code = http.StatusBadRequest
		}
		s.panelErr(w, code, strings.TrimPrefix(err.Error(), "docs: "))
		return
	}
	s.getDictionary(w, r)
}

// ---- notes beside the document --------------------------------------------------------------------------------------------

func (s *Server) getDocNotes(w http.ResponseWriter, r *http.Request) {
	id := auth.From(r.Context())
	if _, _, ok := s.canEditDoc(r, id, r.PathValue("id")); !ok {
		s.panelErr(w, http.StatusNotFound, "no such document")
		return
	}
	list, err := s.docs.List(r.Context(), id.OrgID, id.Subjects, docs.ListParams{Kind: docs.KindNote, Limit: 60})
	if err != nil {
		s.panelErr(w, http.StatusInternalServerError, "the notes could not be read")
		return
	}
	type n struct {
		ID      string    `json:"id"`
		Title   string    `json:"title"`
		Body    string    `json:"body"`
		Updated time.Time `json:"updated"`
	}
	out := []n{}
	for _, d := range list {
		body := d.Body
		if len(body) > 4000 {
			body = body[:4000]
		}
		out = append(out, n{d.ID, d.Title, body, d.UpdatedAt})
	}
	w.Header().Set("Cache-Control", "no-store")
	s.writeJSON(w, http.StatusOK, map[string]any{"notes": out})
}

func (s *Server) postDocNote(w http.ResponseWriter, r *http.Request) {
	id := auth.From(r.Context())
	if _, _, ok := s.canEditDoc(r, id, r.PathValue("id")); !ok {
		s.panelErr(w, http.StatusNotFound, "no such document")
		return
	}
	var b struct {
		Title string `json:"title"`
		Text  string `json:"text"`
	}
	if !s.jsonBody(w, r, &b) {
		return
	}
	b.Title, b.Text = strings.TrimSpace(b.Title), strings.TrimSpace(b.Text)
	if b.Title == "" {
		b.Title = firstLine(b.Text, 60)
	}
	if b.Title == "" {
		s.panelErr(w, http.StatusBadRequest, "a note needs some words")
		return
	}
	d, err := s.docs.Create(r.Context(), id.OrgID, id.Subjects, docs.CreateParams{Kind: docs.KindNote, Title: b.Title, Body: b.Text})
	if err != nil {
		s.log.ErrorContext(r.Context(), "make a note", "error", err)
		s.panelErr(w, http.StatusInternalServerError, "the note could not be saved")
		return
	}
	s.writeJSON(w, http.StatusOK, map[string]any{"id": d.ID, "title": d.Title})
}

func firstLine(t string, n int) string {
	t = strings.TrimSpace(strings.SplitN(t, "\n", 2)[0])
	if r := []rune(t); len(r) > n {
		t = string(r[:n])
	}
	return t
}

// ---- meeting notes from a calendar event ----------------------------------------------------------------------------------

func (s *Server) getDocEvents(w http.ResponseWriter, r *http.Request) {
	id := auth.From(r.Context())
	if _, _, ok := s.canEditDoc(r, id, r.PathValue("id")); !ok {
		s.panelErr(w, http.StatusNotFound, "no such document")
		return
	}
	now := time.Now()
	entries, err := s.calendar.Between(r.Context(), id.OrgID, id.PrincipalID, now.Add(-24*time.Hour), now.Add(14*24*time.Hour))
	if err != nil {
		s.panelErr(w, http.StatusInternalServerError, "the calendar could not be read")
		return
	}
	type ev struct {
		ID     string    `json:"id"`
		Title  string    `json:"title"`
		Starts time.Time `json:"starts"`
		Place  string    `json:"place"`
		Notes  string    `json:"notes"`
		Doc    string    `json:"doc,omitempty"`
	}
	ids := []string{}
	for _, e := range entries {
		if e.Kind == "event" || e.Kind == "" {
			ids = append(ids, e.ID)
		}
	}
	links, _ := s.docs.EventNotes(r.Context(), id.OrgID, ids)
	out := []ev{}
	for _, e := range entries {
		if string(e.Kind) != "event" {
			continue
		}
		out = append(out, ev{e.ID, e.Title, e.StartsAt, e.Place, e.Notes, links[e.ID]})
	}
	linked, _ := s.docs.EventOf(r.Context(), id.OrgID, r.PathValue("id"))
	w.Header().Set("Cache-Control", "no-store")
	s.writeJSON(w, http.StatusOK, map[string]any{"events": out, "linked": linked})
}

// meetingNotesBody is the page a meeting's notes start from: the event, then the places to write.
func meetingNotesBody(title string, at time.Time, place, agenda string) string {
	var b strings.Builder
	fmt.Fprintf(&b, "# %s\n\n**Date:** %s\n\n", title, at.Format("Monday, January 2, 2006 15:04"))
	if place != "" {
		fmt.Fprintf(&b, "**Where:** %s\n\n", place)
	}
	b.WriteString("## Agenda\n\n")
	if strings.TrimSpace(agenda) != "" {
		b.WriteString(strings.TrimSpace(agenda) + "\n\n")
	} else {
		b.WriteString("1. \n\n")
	}
	b.WriteString("## Notes\n\n\n## Decisions\n\n\n## Action items\n\n- [ ] \n")
	return b.String()
}

func (s *Server) postDocMeetingNotes(w http.ResponseWriter, r *http.Request) {
	id := auth.From(r.Context())
	if _, _, ok := s.canEditDoc(r, id, r.PathValue("id")); !ok {
		s.panelErr(w, http.StatusNotFound, "no such document")
		return
	}
	var b struct {
		EventID string `json:"event_id"`
	}
	if !s.jsonBody(w, r, &b) || b.EventID == "" {
		if b.EventID == "" {
			s.panelErr(w, http.StatusBadRequest, "pick an event")
		}
		return
	}
	now := time.Now()
	entries, err := s.calendar.Between(r.Context(), id.OrgID, id.PrincipalID, now.Add(-24*time.Hour), now.Add(14*24*time.Hour))
	if err != nil {
		s.panelErr(w, http.StatusInternalServerError, "the calendar could not be read")
		return
	}
	for _, e := range entries {
		if e.ID != b.EventID || string(e.Kind) != "event" {
			continue
		}
		d, err := s.docs.Create(r.Context(), id.OrgID, id.Subjects, docs.CreateParams{
			Kind: docs.KindDoc, Title: "Notes: " + e.Title + ", " + e.StartsAt.Format("2006-01-02"),
			Body: meetingNotesBody(e.Title, e.StartsAt, e.Place, e.Notes),
		})
		if err != nil {
			s.log.ErrorContext(r.Context(), "make meeting notes", "error", err)
			s.panelErr(w, http.StatusInternalServerError, "the notes could not be made")
			return
		}
		if err := s.docs.LinkEvent(r.Context(), id.OrgID, d.ID, e.ID, id.PrincipalID); err != nil {
			s.log.ErrorContext(r.Context(), "link meeting notes", "error", err)
		}
		s.writeJSON(w, http.StatusOK, map[string]any{"id": d.ID, "url": "/write/" + d.ID})
		return
	}
	s.panelErr(w, http.StatusNotFound, "that event is not on your calendar")
}

// linkEventNotes gives each calendar entry that has meeting notes its document, so the calendar page links to them.
func (s *Server) linkEventNotes(r *http.Request, orgID string, entries []cal.Entry) {
	ids := make([]string, 0, len(entries))
	for _, e := range entries {
		if e.DocumentID == "" && !e.Masked {
			ids = append(ids, e.ID)
		}
	}
	links, err := s.docs.EventNotes(r.Context(), orgID, ids)
	if err != nil || len(links) == 0 {
		return
	}
	for i := range entries {
		if entries[i].DocumentID == "" {
			entries[i].DocumentID = links[entries[i].ID]
		}
	}
}

// ---- the video meeting beside a document ----------------------------------------------------------------------------------

func (s *Server) getDocMeet(w http.ResponseWriter, r *http.Request) {
	id := auth.From(r.Context())
	if _, _, ok := s.canEditDoc(r, id, r.PathValue("id")); !ok {
		s.panelErr(w, http.StatusNotFound, "no such document")
		return
	}
	s.writeJSON(w, http.StatusOK, map[string]any{"on": s.meetOn()})
}

func (s *Server) postDocMeet(w http.ResponseWriter, r *http.Request) {
	id := auth.From(r.Context())
	d, _, ok := s.canEditDoc(r, id, r.PathValue("id"))
	if !ok {
		s.panelErr(w, http.StatusNotFound, "no such document")
		return
	}
	if !s.meetOn() {
		s.panelErr(w, http.StatusConflict, "video meetings are not set up yet: an admin installs the Video meetings app")
		return
	}
	m, err := s.meet.Start(r.Context(), id.OrgID, id.PrincipalID, meetings.StartParams{Title: d.Title})
	if err != nil {
		s.log.ErrorContext(r.Context(), "start a meeting from a document", "error", err)
		s.panelErr(w, http.StatusInternalServerError, "the meeting could not be started")
		return
	}
	s.writeJSON(w, http.StatusOK, map[string]any{"id": m.ID, "url": "/meetings/" + url.PathEscape(m.ID) + "?frame=1"})
}
