package web

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"strings"

	"github.com/Embernet-ai/hearth/internal/auth"
	"github.com/Embernet-ai/hearth/internal/channels"
)

// chatNameOf is what chat calls this person: their nickname when they have one, their own name when they do not. The signed-in
// identity carries only the real name, so anything that speaks for the person in chat (an alert, a call tile) asks here.
func (s *Server) chatNameOf(ctx context.Context, orgID, principalID, fallback string) string {
	n, err := s.channels.NamesOf(ctx, orgID, principalID)
	if err != nil || n.Shown == "" {
		return fallback
	}
	return n.Shown
}

// chatNicknames says who the signed-in person is in chat and whether they may change anybody's nickname. An admin here is the same
// admin chat settings already use: the owner, or a super admin from the sign-in's claims.
func (s *Server) chatNicknames(w http.ResponseWriter, r *http.Request) {
	id := auth.From(r.Context())
	n, err := s.channels.NamesOf(r.Context(), id.OrgID, id.PrincipalID)
	if err != nil {
		s.chatErr(w, err)
		return
	}
	admin, _ := s.auth.IsAdmin(r.Context(), id.OrgID, id.PrincipalID)
	s.writeJSON(w, http.StatusOK, map[string]any{"me": map[string]string{"id": id.PrincipalID, "real": n.Real, "nickname": n.Nickname, "name": n.Shown},
		"admin": admin, "max": channels.MaxNickname})
}

// chatSetNickname sets or clears one person's chat nickname. The person {id} is the caller (or "me") for their own, or anybody for an
// admin; the server decides, and records it in the audit log.
func (s *Server) chatSetNickname(w http.ResponseWriter, r *http.Request) {
	id := auth.From(r.Context())
	target := r.PathValue("id")
	if target == "me" {
		target = id.PrincipalID
	}
	var in struct {
		Nickname string `json:"nickname"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 2048)).Decode(&in); err != nil {
		s.writeJSON(w, http.StatusBadRequest, map[string]string{"error": "malformed"})
		return
	}
	admin, _ := s.auth.IsAdmin(r.Context(), id.OrgID, id.PrincipalID)
	nick, err := s.channels.SetNickname(r.Context(), id.OrgID, id.PrincipalID, target, admin, in.Nickname)
	switch {
	case errors.Is(err, channels.ErrNicknameForbidden):
		s.writeJSON(w, http.StatusForbidden, map[string]string{"error": strings.TrimPrefix(err.Error(), "channels: ")})
		return
	case errors.Is(err, channels.ErrNicknameLong), errors.Is(err, channels.ErrNicknameBad):
		s.writeJSON(w, http.StatusBadRequest, map[string]string{"error": strings.TrimPrefix(err.Error(), "channels: ")})
		return
	case err != nil:
		s.chatErr(w, err)
		return
	}
	n, _ := s.channels.NamesOf(r.Context(), id.OrgID, target)
	s.writeJSON(w, http.StatusOK, map[string]string{"id": target, "nickname": nick, "real": n.Real, "name": n.Shown})
}
