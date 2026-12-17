package web

// The Machine's panel in the chat: an admin sets when the daily report check runs, which days, the time zone and the company
// holidays. It is the same service the MCP tools use, so a change made here and one made by an assistant are the same change and
// both are on the audit log.

import (
	"encoding/json"
	"errors"
	"net/http"

	"github.com/Embernet-ai/hearth/internal/auth"
	"github.com/Embernet-ai/hearth/internal/machine"
)

// machineAdmin answers for the admin panel: a deployment without The Machine, or a person who is not an admin, gets a refusal.
func (s *Server) machineAdmin(w http.ResponseWriter, r *http.Request) (*auth.Identity, bool) {
	id := auth.From(r.Context())
	if s.machine == nil {
		s.writeJSON(w, http.StatusNotFound, map[string]string{"error": "not found"})
		return nil, false
	}
	if admin, _ := s.auth.IsAdmin(r.Context(), id.OrgID, id.PrincipalID); !admin {
		s.writeJSON(w, http.StatusForbidden, map[string]string{"error": "only a workspace admin changes The Machine"})
		return nil, false
	}
	return id, true
}

func (s *Server) machineFail(w http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, machine.ErrInvalid):
		s.writeJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
	case errors.Is(err, machine.ErrNotFound):
		s.writeJSON(w, http.StatusNotFound, map[string]string{"error": "not found"})
	default:
		s.log.Error("the machine", "error", err)
		s.writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "something went wrong"})
	}
}

func (s *Server) machineGet(w http.ResponseWriter, r *http.Request) {
	id, ok := s.machineAdmin(w, r)
	if !ok {
		return
	}
	st, err := s.machine.GetSettings(r.Context(), id.OrgID)
	if err != nil {
		s.machineFail(w, err)
		return
	}
	jobs, err := s.machine.Jobs(r.Context(), id.OrgID, false)
	if err != nil {
		s.machineFail(w, err)
		return
	}
	hols, err := s.machine.Holidays(r.Context(), id.OrgID)
	if err != nil {
		s.machineFail(w, err)
		return
	}
	s.writeJSON(w, http.StatusOK, map[string]any{"settings": st, "jobs": jobs, "holidays": hols})
}

func (s *Server) machineJobSave(w http.ResponseWriter, r *http.Request) {
	id, ok := s.machineAdmin(w, r)
	if !ok {
		return
	}
	var in struct {
		ID      string `json:"id"`
		RunAt   string `json:"runAt"`
		Days    []int  `json:"days"`
		Enabled bool   `json:"enabled"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 4096)).Decode(&in); err != nil {
		s.writeJSON(w, http.StatusBadRequest, map[string]string{"error": "malformed"})
		return
	}
	if _, err := s.machine.ChangeJob(r.Context(), id.OrgID, id.PrincipalID, in.ID, machine.JobPatch{RunAt: &in.RunAt, Days: &in.Days, Enabled: &in.Enabled}); err != nil {
		s.machineFail(w, err)
		return
	}
	s.writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

func (s *Server) machineSettingsSave(w http.ResponseWriter, r *http.Request) {
	id, ok := s.machineAdmin(w, r)
	if !ok {
		return
	}
	var in struct {
		Enabled  bool   `json:"enabled"`
		Timezone string `json:"timezone"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 4096)).Decode(&in); err != nil {
		s.writeJSON(w, http.StatusBadRequest, map[string]string{"error": "malformed"})
		return
	}
	if _, err := s.machine.SetSettings(r.Context(), id.OrgID, id.PrincipalID, &in.Enabled, &in.Timezone); err != nil {
		s.machineFail(w, err)
		return
	}
	s.writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

func (s *Server) machineHolidaySave(w http.ResponseWriter, r *http.Request) {
	id, ok := s.machineAdmin(w, r)
	if !ok {
		return
	}
	var in struct {
		Day    string `json:"day"`
		Name   string `json:"name"`
		Remove bool   `json:"remove"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 4096)).Decode(&in); err != nil {
		s.writeJSON(w, http.StatusBadRequest, map[string]string{"error": "malformed"})
		return
	}
	if err := s.machine.SetHoliday(r.Context(), id.OrgID, id.PrincipalID, in.Day, in.Name, in.Remove); err != nil {
		s.machineFail(w, err)
		return
	}
	s.writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}
