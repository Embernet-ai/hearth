package web

// Meetings and room booking live inside Chat: they are two panes of the chat screen, beside the conversation list, at
// /chat/meetings and /chat/booking. Starting a meeting, joining one that is going, scheduling one on the calendar, and booking a room
// all happen there. The old /meetings and /rooms addresses redirect here.

import (
	"net/http"

	"github.com/Embernet-ai/hearth/internal/auth"
	"github.com/Embernet-ai/hearth/internal/channels"
)

// chatPane draws the chat screen with a pane in the place of a conversation.
func (s *Server) chatPane(w http.ResponseWriter, r *http.Request, pane, title string, fill func(*page) bool) {
	id := auth.From(r.Context())
	var rail []*channels.Channel
	if s.channels != nil {
		var err error
		if rail, err = s.channels.List(r.Context(), id.OrgID, id.PrincipalID); err != nil {
			s.log.ErrorContext(r.Context(), "channel rail", "error", err)
		}
	}
	p := page{Title: title, Channels: rail, ChatPane: pane}
	if !fill(&p) {
		return
	}
	s.render(w, r, "channels", p)
}

func (s *Server) getChatMeetings(w http.ResponseWriter, r *http.Request) {
	s.chatPane(w, r, "meetings", "Meetings", func(p *page) bool {
		m, ok := s.meetData(w, r)
		p.Meet = m
		return ok
	})
}

func (s *Server) getChatBooking(w http.ResponseWriter, r *http.Request) {
	s.chatPane(w, r, "booking", "Room booking", func(p *page) bool {
		ws, ok := s.roomsData(w, r)
		p.WS = ws
		return ok
	})
}
