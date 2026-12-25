package web

// Rooms, over JSON for the chat: make one, add and remove people, rename it, archive and restore it. The same rules as the channels
// service, which refuses anything that is not a custom room (the company channels, a department's, a direct message).

import (
	"encoding/json"
	"net/http"

	"github.com/Embernet-ai/hearth/internal/auth"
	"github.com/Embernet-ai/hearth/internal/realtime"
)

func (s *Server) chatRoomChanged(channelID string) {
	s.hub.Publish(realtime.ChannelTopic(channelID), realtime.Event{Name: "message", Data: channelID})
}

func (s *Server) chatCreateRoom(w http.ResponseWriter, r *http.Request) {
	id := auth.From(r.Context())
	var in struct {
		Name   string   `json:"name"`
		People []string `json:"people"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 16384)).Decode(&in); err != nil {
		s.writeJSON(w, http.StatusBadRequest, map[string]string{"error": "malformed"})
		return
	}
	c, err := s.channels.CreateRoom(r.Context(), id.OrgID, id.PrincipalID, in.Name, in.People)
	if err != nil {
		s.chatErr(w, err)
		return
	}
	s.writeJSON(w, http.StatusOK, map[string]any{"id": c.ID, "name": c.Name})
}

func (s *Server) chatMembers(w http.ResponseWriter, r *http.Request) {
	id := auth.From(r.Context())
	chID := r.PathValue("id")
	if _, err := s.channels.Get(r.Context(), id.OrgID, id.PrincipalID, chID); err != nil {
		s.chatErr(w, err)
		return
	}
	list, err := s.channels.Members(r.Context(), chID)
	if err != nil {
		s.chatErr(w, err)
		return
	}
	out := make([]map[string]string, 0, len(list))
	for _, m := range list {
		out = append(out, map[string]string{"id": m.PrincipalID, "name": m.Name, "real": m.Real, "role": m.Role})
	}
	s.writeJSON(w, http.StatusOK, map[string]any{"members": out})
}

func (s *Server) chatAddMembers(w http.ResponseWriter, r *http.Request) {
	id := auth.From(r.Context())
	chID := r.PathValue("id")
	var in struct {
		People []string `json:"people"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 16384)).Decode(&in); err != nil {
		s.writeJSON(w, http.StatusBadRequest, map[string]string{"error": "malformed"})
		return
	}
	if err := s.channels.AddToRoom(r.Context(), id.OrgID, id.PrincipalID, chID, in.People); err != nil {
		s.chatErr(w, err)
		return
	}
	s.chatRoomChanged(chID)
	s.chatMembers(w, r)
}

func (s *Server) chatRemoveMember(w http.ResponseWriter, r *http.Request) {
	id := auth.From(r.Context())
	chID := r.PathValue("id")
	var in struct {
		Person string `json:"person"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 4096)).Decode(&in); err != nil || in.Person == "" {
		s.writeJSON(w, http.StatusBadRequest, map[string]string{"error": "malformed"})
		return
	}
	if err := s.channels.RemoveFromRoom(r.Context(), id.OrgID, id.PrincipalID, chID, in.Person); err != nil {
		s.chatErr(w, err)
		return
	}
	s.chatRoomChanged(chID)
	s.writeJSON(w, http.StatusOK, map[string]bool{"ok": true, "self": in.Person == id.PrincipalID})
}

func (s *Server) chatRenameRoom(w http.ResponseWriter, r *http.Request) {
	id := auth.From(r.Context())
	chID := r.PathValue("id")
	var in struct {
		Name string `json:"name"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 4096)).Decode(&in); err != nil {
		s.writeJSON(w, http.StatusBadRequest, map[string]string{"error": "malformed"})
		return
	}
	if err := s.channels.RenameRoom(r.Context(), id.OrgID, id.PrincipalID, chID, in.Name); err != nil {
		s.chatErr(w, err)
		return
	}
	s.chatRoomChanged(chID)
	s.writeJSON(w, http.StatusOK, map[string]string{"name": in.Name})
}

// chatSetArchived archives a room or brings it back. Nothing in it is deleted either way.
func (s *Server) chatSetArchived(w http.ResponseWriter, r *http.Request) {
	id := auth.From(r.Context())
	chID := r.PathValue("id")
	var in struct {
		Archived bool `json:"archived"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1024)).Decode(&in); err != nil {
		s.writeJSON(w, http.StatusBadRequest, map[string]string{"error": "malformed"})
		return
	}
	if err := s.channels.SetArchived(r.Context(), id.OrgID, id.PrincipalID, chID, in.Archived); err != nil {
		s.chatErr(w, err)
		return
	}
	s.chatRoomChanged(chID)
	s.writeJSON(w, http.StatusOK, map[string]bool{"archived": in.Archived})
}
