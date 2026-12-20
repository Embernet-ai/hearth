package web

// Video meetings on the company's own LiveKit server. Hearth keeps who started what and signs the short token a browser joins with;
// the call itself runs between the browser and the meetings server. The service is internal/meetings.

import (
	"errors"
	"net/http"
	"net/url"
	"strings"

	"github.com/Embernet-ai/hearth/internal/auth"
	"github.com/Embernet-ai/hearth/internal/meetings"
)

// MeetPage is the data of the meetings pages.
type MeetPage struct {
	On      bool
	Open    []*meetings.Meeting
	Recent  []*meetings.Meeting
	DialIn  string
	Join    *meetings.Join
	Meeting *meetings.Meeting
	Notice  string
	Error   string
	// Me is the signed-in person, so the page can tell which meetings are theirs to end.
	Me string
	// Admin is an admin or super admin, who may end any meeting going on.
	Admin bool
}

func (s *Server) meetOn() bool { return s.meet != nil && s.meet.On() }

func (s *Server) meetErr(w http.ResponseWriter, r *http.Request, err error) {
	switch {
	case errors.Is(err, meetings.ErrOff):
		s.fail(w, r, http.StatusNotFound, err.Error())
	case errors.Is(err, meetings.ErrNotFound):
		s.fail(w, r, http.StatusNotFound, "that meeting is not there")
	case errors.Is(err, meetings.ErrNoRecorder):
		s.fail(w, r, http.StatusConflict, err.Error())
	case errors.Is(err, meetings.ErrInvalid):
		s.fail(w, r, http.StatusBadRequest, strings.TrimPrefix(err.Error(), "meetings: "))
	default:
		s.log.ErrorContext(r.Context(), "meetings", "error", err)
		s.fail(w, r, http.StatusBadGateway, "the meetings server did not answer, try again in a moment")
	}
}

// meetData reads what the meetings screen shows. False means an error was already answered.
func (s *Server) meetData(w http.ResponseWriter, r *http.Request) (*MeetPage, bool) {
	id := auth.From(r.Context())
	pg := MeetPage{On: s.meetOn(), Me: id.PrincipalID, Notice: r.URL.Query().Get("notice")}
	pg.Admin, _ = s.auth.IsAdmin(r.Context(), id.OrgID, id.PrincipalID)
	if pg.On {
		pg.DialIn = s.meet.DialInNumber()
		var err error
		if pg.Open, err = s.meet.Open(r.Context(), id.OrgID, id.PrincipalID); err != nil {
			s.meetErr(w, r, err)
			return nil, false
		}
		if pg.Recent, err = s.meet.Recent(r.Context(), id.OrgID, id.PrincipalID); err != nil {
			s.meetErr(w, r, err)
			return nil, false
		}
	}
	return &pg, true
}

// getMeetings sends the old Meetings address to the meetings inside Chat.
func (s *Server) getMeetings(w http.ResponseWriter, r *http.Request) {
	to := "/chat/meetings"
	if n := r.URL.Query().Get("notice"); n != "" {
		to += "?notice=" + url.QueryEscape(n)
	}
	http.Redirect(w, r, to, http.StatusSeeOther)
}

// postMeetingStart starts a meeting from the Meetings page (a title), from an event (event) or from a chat room (channel), and
// goes straight into it. A second person pressing the same button joins the first one's meeting.
func (s *Server) postMeetingStart(w http.ResponseWriter, r *http.Request) {
	if !s.meetOn() {
		s.meetErr(w, r, meetings.ErrOff)
		return
	}
	if err := r.ParseForm(); err != nil {
		s.fail(w, r, http.StatusBadRequest, "malformed form")
		return
	}
	id := auth.From(r.Context())
	m, err := s.meet.Start(r.Context(), id.OrgID, id.PrincipalID, meetings.StartParams{
		Title: r.FormValue("title"), EventID: r.FormValue("event"), ChannelID: r.FormValue("channel"),
	})
	if err != nil {
		s.meetErr(w, r, err)
		return
	}
	http.Redirect(w, r, "/meetings/"+url.PathEscape(m.ID), http.StatusSeeOther)
}

func (s *Server) getMeeting(w http.ResponseWriter, r *http.Request) {
	if !s.meetOn() {
		s.meetErr(w, r, meetings.ErrOff)
		return
	}
	id := auth.From(r.Context())
	j, err := s.meet.Join(r.Context(), id.OrgID, id.PrincipalID, id.DisplayName, r.PathValue("id"))
	if err != nil {
		s.meetErr(w, r, err)
		return
	}
	s.render(w, r, "meeting", page{Title: j.Title, Meet: &MeetPage{On: true, Join: j, Me: id.PrincipalID, DialIn: j.DialIn}})
}

// postMeetingVerb is end, record and record-stop on a meeting the person started.
func (s *Server) postMeetingVerb(w http.ResponseWriter, r *http.Request) {
	if !s.meetOn() {
		s.meetErr(w, r, meetings.ErrOff)
		return
	}
	id := auth.From(r.Context())
	mid := r.PathValue("id")
	var err error
	notice := ""
	switch r.PathValue("verb") {
	case "end":
		if admin, _ := s.auth.IsAdmin(r.Context(), id.OrgID, id.PrincipalID); admin {
			err = s.meet.EndAsAdmin(r.Context(), id.OrgID, id.PrincipalID, mid)
		} else {
			err = s.meet.End(r.Context(), id.OrgID, id.PrincipalID, mid)
		}
		notice = "The meeting has ended."
	case "record":
		err, notice = s.meet.StartRecording(r.Context(), id.OrgID, id.PrincipalID, mid), "Recording."
	case "record-stop":
		err, notice = s.meet.StopRecording(r.Context(), id.OrgID, id.PrincipalID, mid), "Recording stopped."
	default:
		s.fail(w, r, http.StatusNotFound, "no such action")
		return
	}
	if err != nil {
		s.meetErr(w, r, err)
		return
	}
	if r.PathValue("verb") == "end" {
		http.Redirect(w, r, "/chat/meetings?notice="+url.QueryEscape(notice), http.StatusSeeOther)
		return
	}
	http.Redirect(w, r, "/meetings/"+url.PathEscape(mid), http.StatusSeeOther)
}
