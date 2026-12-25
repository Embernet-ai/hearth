package web

// Video meetings on the company's own LiveKit server. Hearth keeps who started what and signs the short token a browser joins with;
// the call itself runs between the browser and the meetings server. The service is internal/meetings.

import (
	"errors"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"github.com/Embernet-ai/hearth/internal/assistant"
	"github.com/Embernet-ai/hearth/internal/auth"
	"github.com/Embernet-ai/hearth/internal/channels"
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
	// Captions says a transcription model is connected, so the room can write live captions.
	Captions bool
	// AudioOnly joins with the camera off, as a huddle does.
	AudioOnly bool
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
	// A huddle is a quick voice call in a conversation: the same meeting, joined with the camera off, with a line in the conversation so the others can
	// join with a click. Pressing it while a call is already going on in that conversation joins that call and says nothing more.
	huddle := r.FormValue("huddle") == "1" && r.FormValue("channel") != ""
	// A call is a huddle in a one-on-one conversation: the same room, and the line it leaves in the conversation is what rings the other
	// person, because a direct message already pushes to their phone and browser.
	call := huddle && r.FormValue("call") == "1"
	title := r.FormValue("title")
	fresh := false
	if huddle {
		if title == "" {
			title = "Huddle"
			if call {
				title = "Call"
			}
		}
		fresh = s.meet.ForChannel(r.Context(), id.OrgID, r.FormValue("channel")) == nil
	}
	m, err := s.meet.Start(r.Context(), id.OrgID, id.PrincipalID, meetings.StartParams{
		Title: title, EventID: r.FormValue("event"), ChannelID: r.FormValue("channel"),
	})
	if err != nil {
		s.meetErr(w, r, err)
		return
	}
	to := "/meetings/" + url.PathEscape(m.ID)
	if huddle {
		to += "?audio=1"
		if fresh && s.channels != nil {
			line := huddleLine(call)
			if _, err := s.channels.Post(r.Context(), id.OrgID, id.Subjects, channels.PostParams{ChannelID: m.ChannelID, Body: line + s.publicBase(r) + to}); err != nil {
				s.log.WarnContext(r.Context(), "huddle notice", "error", err)
			}
		}
	}
	http.Redirect(w, r, to, http.StatusSeeOther)
}

// huddleLine is the line left in a conversation when a huddle or a call starts. In a one-on-one conversation it is the ring: the other
// person's phone and browser are pushed for it like for any direct message.
func huddleLine(call bool) string {
	if call {
		return "is calling. Join: "
	}
	return "started a huddle. Join: "
}

func (s *Server) getMeeting(w http.ResponseWriter, r *http.Request) {
	if !s.meetOn() {
		s.meetErr(w, r, meetings.ErrOff)
		return
	}
	id := auth.From(r.Context())
	j, err := s.meet.Join(r.Context(), id.OrgID, id.PrincipalID, s.chatNameOf(r.Context(), id.OrgID, id.PrincipalID, id.DisplayName), r.PathValue("id"))
	if err != nil {
		s.meetErr(w, r, err)
		return
	}
	s.render(w, r, "meeting", page{Title: j.Title, Meet: &MeetPage{On: true, Join: j, Me: id.PrincipalID, DialIn: j.DialIn, Captions: s.ai != nil && s.ai.TranscribeEnabled(), AudioOnly: r.URL.Query().Get("audio") == "1"}})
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

// postMeetingBreakout gives a person in a meeting the address and token of one of its breakout rooms. The host decides who goes where, in the room; this
// only lets somebody who may be in the meeting enter a room of it.
func (s *Server) postMeetingBreakout(w http.ResponseWriter, r *http.Request) {
	if !s.meetOn() {
		s.writeJSON(w, http.StatusServiceUnavailable, map[string]string{"error": "meetings are not set up"})
		return
	}
	id := auth.From(r.Context())
	n, err := strconv.Atoi(r.PathValue("n"))
	if err != nil {
		s.writeJSON(w, http.StatusNotFound, map[string]string{"error": "no such room"})
		return
	}
	j, err := s.meet.BreakoutJoin(r.Context(), id.OrgID, id.PrincipalID, s.chatNameOf(r.Context(), id.OrgID, id.PrincipalID, id.DisplayName), r.PathValue("id"), n)
	if err != nil {
		s.writeJSON(w, http.StatusNotFound, map[string]string{"error": "no such room"})
		return
	}
	s.writeJSON(w, http.StatusOK, map[string]any{"url": j.URL, "token": j.Token, "room": n})
}

// postMeetingTranscribe turns a few seconds of one person's audio in a meeting into words with the company's own model. The words go back to that browser,
// which tells the others over the room, so no audio and no text is kept.
func (s *Server) postMeetingTranscribe(w http.ResponseWriter, r *http.Request) {
	if !s.meetOn() || s.ai == nil || !s.ai.TranscribeEnabled() {
		s.writeJSON(w, http.StatusServiceUnavailable, map[string]any{"error": "No transcription model is connected, so there are no captions.", "off": true})
		return
	}
	id := auth.From(r.Context())
	if _, err := s.meet.Member(r.Context(), id.OrgID, id.PrincipalID, r.PathValue("id")); err != nil {
		s.writeJSON(w, http.StatusNotFound, map[string]string{"error": "no such meeting"})
		return
	}
	audio, err := io.ReadAll(http.MaxBytesReader(w, r.Body, assistant.MaxTranscribeBytes))
	if err != nil || len(audio) == 0 {
		s.writeJSON(w, http.StatusBadRequest, map[string]string{"error": "there was no audio"})
		return
	}
	ctx, stop := s.assistContext(r)
	defer stop()
	text, err := s.ai.Transcribe(ctx, id.OrgID, id.PrincipalID, audio, "audio.webm")
	if err != nil {
		s.log.WarnContext(r.Context(), "meeting captions", "error", err)
		s.writeJSON(w, http.StatusBadGateway, map[string]string{"error": "the model could not write captions"})
		return
	}
	s.writeJSON(w, http.StatusOK, map[string]string{"text": text})
}

// postMeetingBreakoutsClose closes the breakout rooms of a meeting the person started.
func (s *Server) postMeetingBreakoutsClose(w http.ResponseWriter, r *http.Request) {
	if !s.meetOn() {
		s.writeJSON(w, http.StatusServiceUnavailable, map[string]string{"error": "meetings are not set up"})
		return
	}
	id := auth.From(r.Context())
	if err := s.meet.CloseBreakouts(r.Context(), id.OrgID, id.PrincipalID, r.PathValue("id")); err != nil {
		s.writeJSON(w, http.StatusForbidden, map[string]string{"error": "only the person who started the meeting closes its rooms"})
		return
	}
	s.writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

// getMeetingOfChannel says which meeting is going on in a conversation the person is in, so the conversation can show a huddle in progress.
func (s *Server) getMeetingOfChannel(w http.ResponseWriter, r *http.Request) {
	if !s.meetOn() {
		s.writeJSON(w, http.StatusOK, map[string]string{"id": ""})
		return
	}
	id := auth.From(r.Context())
	open, err := s.meet.Open(r.Context(), id.OrgID, id.PrincipalID)
	if err != nil {
		s.writeJSON(w, http.StatusOK, map[string]string{"id": ""})
		return
	}
	for _, m := range open {
		if m.ChannelID == r.PathValue("cid") {
			s.writeJSON(w, http.StatusOK, map[string]string{"id": m.ID, "title": m.Title, "by": m.StartedByName})
			return
		}
	}
	s.writeJSON(w, http.StatusOK, map[string]string{"id": ""})
}
