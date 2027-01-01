package web

// GET /calendar.json?from=RFC3339&to=RFC3339: the signed-in person's calendar for a window, as the phone app reads it. It is the same
// call the page makes (s.calendar.Between: their events, their departments', the work due to them, time off and holidays), with
// invitations answered and repeats expanded, so what the phone shows is what the page shows. Writes use the page's own forms
// (POST /calendar, /calendar/{id}/edit, /calendar/{id}/respond, /calendar/{id}/delete), which a device token reaches.

import (
	"net/http"
	"sort"
	"time"

	"github.com/Embernet-ai/hearth/internal/auth"
	cal "github.com/Embernet-ai/hearth/internal/calendar"
)

type calJSONAttendee struct {
	ID       string `json:"id"`
	Name     string `json:"name"`
	Response string `json:"response"`
}

type calJSONEvent struct {
	ID         string            `json:"id"`
	Kind       string            `json:"kind"`
	Title      string            `json:"title"`
	Notes      string            `json:"notes,omitempty"`
	Place      string            `json:"place,omitempty"`
	Starts     time.Time         `json:"starts"`
	Ends       time.Time         `json:"ends"`
	AllDay     bool              `json:"all_day"`
	DocumentID string            `json:"document_id,omitempty"`
	Owner      string            `json:"owner,omitempty"`
	Private    bool              `json:"private,omitempty"`
	Busy       bool              `json:"busy,omitempty"`
	Repeats    string            `json:"repeats,omitempty"`
	Guest      bool              `json:"guest,omitempty"`
	Organizer  string            `json:"organizer,omitempty"`
	MyResponse string            `json:"my_response,omitempty"`
	Attendees  []calJSONAttendee `json:"attendees,omitempty"`
	Editable   bool              `json:"editable,omitempty"`
	Link       string            `json:"link,omitempty"`
}

func (s *Server) getCalendarJSON(w http.ResponseWriter, r *http.Request) {
	id := auth.From(r.Context())
	from, err1 := time.Parse(time.RFC3339, r.URL.Query().Get("from"))
	to, err2 := time.Parse(time.RFC3339, r.URL.Query().Get("to"))
	if err1 != nil || err2 != nil || !to.After(from) || to.Sub(from) > 100*24*time.Hour {
		s.writeJSON(w, http.StatusBadRequest, map[string]string{"error": "from and to are required (RFC 3339), at most 100 days apart"})
		return
	}
	es, err := s.calendar.Between(r.Context(), id.OrgID, id.PrincipalID, from, to)
	if err != nil {
		s.log.ErrorContext(r.Context(), "calendar json", "error", err)
		s.writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "could not read the calendar"})
		return
	}
	// A store reviewer's account sees its own events and nothing of the company's shared calendars.
	if id.Reviewer {
		own := es[:0]
		for _, e := range es {
			if e.OwnerID == id.PrincipalID {
				own = append(own, e)
			}
		}
		es = own
	}
	// holidays=hol:us&holidays=hol:ar adds the holiday calendars the phone has ticked, the same read-only all-day entries the page draws
	for _, key := range r.URL.Query()["holidays"] {
		es = append(es, cal.HolidayEntries(key, from, to)...)
	}
	// The phone reads the times in the zone the person picked, and an all-day event is on the same date for everybody.
	inZone(es, s.loc(r))
	sort.SliceStable(es, func(i, j int) bool { return es[i].StartsAt.Before(es[j].StartsAt) })
	out := make([]calJSONEvent, 0, len(es))
	for _, e := range es {
		x := calJSONEvent{ID: e.ID, Kind: string(e.Kind), Title: e.Title, Notes: e.Notes, Place: e.Place, Starts: e.StartsAt, Ends: e.EndsAt,
			AllDay: e.AllDay, DocumentID: e.DocumentID, Owner: e.OwnerName, Private: e.Private, Busy: e.Masked, Repeats: e.Repeats,
			Guest: e.GuestOf, Organizer: e.Organizer, MyResponse: e.MyResponse, Editable: e.Editable, Link: e.Link}
		for _, a := range e.Attendees {
			x.Attendees = append(x.Attendees, calJSONAttendee{ID: a.ID, Name: a.Name, Response: a.Response})
		}
		out = append(out, x)
	}
	// the holiday calendars on offer, so the phone lists the same five the page does, in the same order
	hols := make([]map[string]string, 0, len(cal.HolidayCalendars))
	for _, h := range cal.HolidayCalendars {
		hols = append(hols, map[string]string{"key": h.Key, "name": h.Name})
	}
	s.writeJSON(w, http.StatusOK, map[string]any{"events": out, "holiday_calendars": hols})
}
