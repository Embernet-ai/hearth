package web

// A chat message becomes a calendar event. The people in the message's thread are invited, the same way an event made on the calendar
// invites its guests, so each of them gets the invitation and can answer it. Nothing about the chat changes.

import (
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"time"

	"github.com/Embernet-ai/hearth/internal/auth"
	cal "github.com/Embernet-ai/hearth/internal/calendar"
)

// plainBody is a message as a person reads it, without the invisible filler a media-only message carries.
func plainBody(b string) string { return strings.TrimSpace(strings.ReplaceAll(b, "\u200b", "")) }

// eventTitle is the first line of the message, cut to a length that fits a calendar cell.
func eventTitle(b string) string {
	line := strings.TrimSpace(strings.SplitN(plainBody(b), "\n", 2)[0])
	r := []rune(line)
	if len(r) > 80 {
		line = strings.TrimSpace(string(r[:79])) + "\u2026"
	}
	if line == "" {
		line = "Follow up from chat"
	}
	return line
}

func (s *Server) messageLink(chID, msgID string) string {
	return strings.TrimRight(s.baseURL, "/") + "/chat/" + chID + "?m=" + msgID
}

// getChatEvent: GET /chat/api/messages/{id}/event. What the event would start as, and who is in the thread.
func (s *Server) getChatEvent(w http.ResponseWriter, r *http.Request) {
	id := auth.From(r.Context())
	src, err := s.channels.EventSourceOf(r.Context(), id.OrgID, id.PrincipalID, r.PathValue("id"))
	if err != nil {
		s.chatErr(w, err)
		return
	}
	reach := map[string]bool{}
	for _, p := range s.menuPeople(r) {
		reach[p.ID] = true
	}
	thread := []menuPerson{}
	for _, m := range src.People {
		if reach[m.PrincipalID] {
			thread = append(thread, menuPerson{ID: m.PrincipalID, Name: m.Name})
		}
	}
	start := time.Now().Add(time.Hour).Truncate(time.Hour)
	where := "a direct message"
	if src.Channel != "" {
		where = "#" + src.Channel
	}
	notes := fmt.Sprintf("%s, in %s:\n%s\n\n%s", src.Author, where, plainBody(src.Body), s.messageLink(src.ChannelID, r.PathValue("id")))
	s.writeJSON(w, http.StatusOK, map[string]any{
		"title": eventTitle(src.Body), "notes": notes, "starts": start.Format("2006-01-02T15:04"), "ends": start.Add(time.Hour).Format("2006-01-02T15:04"),
		"thread": thread, "people": s.menuPeople(r), "me": id.PrincipalID,
	})
}

// postChatEvent: POST /chat/api/messages/{id}/event {title, notes, place, starts, ends, allDay, guests}.
func (s *Server) postChatEvent(w http.ResponseWriter, r *http.Request) {
	id := auth.From(r.Context())
	msgID := r.PathValue("id")
	var in struct {
		Title  string   `json:"title"`
		Notes  string   `json:"notes"`
		Place  string   `json:"place"`
		Starts string   `json:"starts"`
		Ends   string   `json:"ends"`
		AllDay bool     `json:"allDay"`
		Guests []string `json:"guests"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<16)).Decode(&in); err != nil {
		s.menuErr(w, http.StatusBadRequest, "malformed request")
		return
	}
	if _, err := s.channels.CanReadMessage(r.Context(), id.OrgID, id.PrincipalID, msgID); err != nil {
		s.chatErr(w, err)
		return
	}
	start, err := parseWhen(in.Starts, in.AllDay, s.loc(r))
	if err != nil {
		s.menuErr(w, http.StatusBadRequest, "that is not a date and time")
		return
	}
	end := start.Add(time.Hour)
	if v := strings.TrimSpace(in.Ends); v != "" {
		if parsed, err := parseWhen(v, in.AllDay, s.loc(r)); err == nil {
			end = parsed
		}
	} else if in.AllDay {
		end = start
	}
	p := cal.Params{Title: in.Title, Notes: in.Notes, Place: in.Place, StartsAt: start, EndsAt: end, AllDay: in.AllDay, TZ: start.Location().String()}
	made, err := s.calendar.Create(r.Context(), id.OrgID, id.PrincipalID, p)
	if err != nil {
		s.log.WarnContext(r.Context(), "event from message refused", "error", err)
		s.menuErr(w, http.StatusBadRequest, strings.TrimPrefix(err.Error(), "calendar: "))
		return
	}
	// eventGuests keeps only people this person may reach, so an id sent by hand cannot invite anyone else.
	guests := s.eventGuests(r, id.PrincipalID, in.Guests)
	if len(guests) > 0 {
		s.inviteGuests(r, id.PrincipalID, made, p, guests)
	}
	s.writeJSON(w, http.StatusOK, map[string]any{"id": made.ID, "invited": len(guests), "url": "/calendar?date=" + start.Format("2006-01-02")})
}
