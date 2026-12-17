package api

// The Machine over the API and as connector tools: post to its locked channel as the system, and read and change its scheduled
// jobs. Admin only, every use audited in internal/machine. The tools are these routes run through their own handlers with the
// caller's own identity, like time off and scheduling.

import (
	"errors"
	"net/http"

	"github.com/Embernet-ai/hearth/internal/agents"
	"github.com/Embernet-ai/hearth/internal/channels"
	"github.com/Embernet-ai/hearth/internal/machine"
)

// WithMachine turns on The Machine's routes and tools.
func (s *Service) WithMachine(m *machine.Service) *Service {
	s.machine = m
	return s
}

func (s *Service) machineRoutes(mux *http.ServeMux) {
	h := s.machineAdmin
	mux.HandleFunc("GET /v1/machine", h(s.machineGet))
	mux.HandleFunc("POST /v1/machine/post", h(s.machinePost))
	mux.HandleFunc("GET /v1/machine/jobs", h(s.machineJobs))
	mux.HandleFunc("POST /v1/machine/jobs", h(s.machineJobAdd))
	mux.HandleFunc("PATCH /v1/machine/jobs/{id}", h(s.machineJobSet))
	mux.HandleFunc("GET /v1/machine/pending", h(s.machinePending))
	mux.HandleFunc("POST /v1/machine/jobs/{id}/done", h(s.machineRunDone))
	mux.HandleFunc("PUT /v1/machine/settings", h(s.machineSettings))
	mux.HandleFunc("GET /v1/machine/holidays", h(s.machineHolidays))
	mux.HandleFunc("POST /v1/machine/holidays", h(s.machineHolidaySet))
}

// machineAdmin is the gate on every Machine route and tool: an owner or a super admin, nobody else. A person who is not gets a
// plain refusal, and a deployment without The Machine gets a 404.
func (s *Service) machineAdmin(h http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if s.machine == nil {
			writeErr(w, http.StatusNotFound, "not found")
			return
		}
		c := from(r)
		if err := s.RequireAdmin(r.Context(), &agents.Caller{OrgID: c.OrgID, Subjects: c.Subjects}, "use The Machine"); err != nil {
			writeErr(w, http.StatusForbidden, err.Error())
			return
		}
		h(w, r)
	}
}

func machineErr(w http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, machine.ErrInvalid):
		writeErr(w, http.StatusBadRequest, err.Error())
	case errors.Is(err, machine.ErrNotFound):
		writeErr(w, http.StatusNotFound, "not found")
	case errors.Is(err, channels.ErrLocked):
		writeErr(w, http.StatusForbidden, err.Error())
	default:
		writeErr(w, http.StatusInternalServerError, "could not do that")
	}
}

func (s *Service) machineGet(w http.ResponseWriter, r *http.Request) {
	c := from(r)
	info, err := s.machine.Ensure(r.Context(), c.OrgID)
	if err != nil {
		machineErr(w, err)
		return
	}
	st, err := s.machine.GetSettings(r.Context(), c.OrgID)
	if err != nil {
		machineErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"channel_id": info.ChannelID, "name": machine.Name, "enabled": st.Enabled, "timezone": st.Timezone})
}

func (s *Service) machinePost(w http.ResponseWriter, r *http.Request) {
	c := from(r)
	var b struct {
		Body string `json:"body"`
	}
	if err := decode(r, &b); err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	m, err := s.machine.PostAs(r.Context(), c.OrgID, c.PrincipalID, b.Body)
	if err != nil {
		machineErr(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, map[string]any{"message_id": m.ID, "channel_id": *m.ChannelID})
}

func (s *Service) machineJobs(w http.ResponseWriter, r *http.Request) {
	jobs, err := s.machine.Jobs(r.Context(), from(r).OrgID, r.URL.Query().Get("archived") == "1")
	if err != nil {
		machineErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"jobs": jobs})
}

func (s *Service) machineJobAdd(w http.ResponseWriter, r *http.Request) {
	c := from(r)
	var b struct {
		Name  string `json:"name"`
		Kind  string `json:"kind"`
		RunAt string `json:"run_at"`
		Days  []int  `json:"days"`
		Body  string `json:"body"`
	}
	if err := decode(r, &b); err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	j, err := s.machine.AddJob(r.Context(), c.OrgID, c.PrincipalID, machine.JobParams{Name: b.Name, Kind: b.Kind, RunAt: b.RunAt, Days: b.Days, Body: b.Body})
	if err != nil {
		machineErr(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, j)
}

func (s *Service) machineJobSet(w http.ResponseWriter, r *http.Request) {
	c := from(r)
	var b struct {
		Name     *string `json:"name"`
		RunAt    *string `json:"run_at"`
		Days     *[]int  `json:"days"`
		Body     *string `json:"body"`
		Enabled  *bool   `json:"enabled"`
		Archived *bool   `json:"archived"`
	}
	if err := decode(r, &b); err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	j, err := s.machine.ChangeJob(r.Context(), c.OrgID, c.PrincipalID, r.PathValue("id"),
		machine.JobPatch{Name: b.Name, RunAt: b.RunAt, Days: b.Days, Body: b.Body, Enabled: b.Enabled, Archived: b.Archived})
	if err != nil {
		machineErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, j)
}

func (s *Service) machinePending(w http.ResponseWriter, r *http.Request) {
	runs, err := s.machine.Pending(r.Context(), from(r).OrgID)
	if err != nil {
		machineErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"pending": runs})
}

func (s *Service) machineRunDone(w http.ResponseWriter, r *http.Request) {
	c := from(r)
	var b struct {
		Day    string `json:"day"`
		Result string `json:"result"`
	}
	if err := decode(r, &b); err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	run, err := s.machine.CompleteRun(r.Context(), c.OrgID, c.PrincipalID, r.PathValue("id"), b.Day, b.Result)
	if err != nil {
		machineErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, run)
}

func (s *Service) machineSettings(w http.ResponseWriter, r *http.Request) {
	c := from(r)
	var b struct {
		Enabled  *bool   `json:"enabled"`
		Timezone *string `json:"timezone"`
	}
	if err := decode(r, &b); err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	st, err := s.machine.SetSettings(r.Context(), c.OrgID, c.PrincipalID, b.Enabled, b.Timezone)
	if err != nil {
		machineErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, st)
}

func (s *Service) machineHolidays(w http.ResponseWriter, r *http.Request) {
	hs, err := s.machine.Holidays(r.Context(), from(r).OrgID)
	if err != nil {
		machineErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"holidays": hs})
}

func (s *Service) machineHolidaySet(w http.ResponseWriter, r *http.Request) {
	c := from(r)
	var b struct {
		Day    string `json:"day"`
		Name   string `json:"name"`
		Remove bool   `json:"remove"`
	}
	if err := decode(r, &b); err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	if err := s.machine.SetHoliday(r.Context(), c.OrgID, c.PrincipalID, b.Day, b.Name, b.Remove); err != nil {
		machineErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true})
}

var machineTools = []crmTool{
	{name: "machine_post", method: "POST", path: "/v1/machine/post", write: true,
		desc:  "Post a message in The Machine, the company's locked system channel, as the system (admins). People cannot post there; this is how an assistant speaks in it. Mention people as @handle. Every post is audited with who asked.",
		props: map[string]any{"body": p("string", "The message.")}, required: []string{"body"}},
	{name: "machine_info", method: "GET", path: "/v1/machine", desc: "The Machine's channel id, whether it is switched on, and the time zone its mornings run in (admins)."},
	{name: "machine_jobs", method: "GET", path: "/v1/machine/jobs", desc: "List The Machine's scheduled jobs (admins): the daily report check and any added since. Each has an id, a kind (daily_reports, post, or prompt), a time of day, the weekdays it fires on (0 Sunday to 6 Saturday), whether it is on, and the last day it ran.",
		props: map[string]any{"archived": p("string", "Optional. 1 to include archived jobs.")}},
	{name: "machine_job_add", method: "POST", path: "/v1/machine/jobs", write: true,
		desc: "Add a scheduled job to The Machine (admins). kind post says body in the channel at the time. kind prompt hands body to an MCP client at the time: read machine_pending, do what it says, post the answer with machine_post, then close it with machine_run_done. kind daily_reports adds another daily report check.",
		props: map[string]any{"name": p("string", "What the job is called."), "kind": p("string", "post, prompt or daily_reports."), "run_at": p("string", "Optional. 24-hour time like 08:00 in the org's zone. Default 08:00."),
			"days": map[string]any{"type": "array", "items": map[string]any{"type": "integer"}, "description": "Optional. Weekdays it fires on, 0 Sunday to 6 Saturday. Default Monday to Friday."},
			"body": p("string", "The message for a post job, the instruction for a prompt job.")},
		required: []string{"name", "kind"}},
	{name: "machine_job_set", method: "PATCH", path: "/v1/machine/jobs/{id}", write: true,
		desc: "Change a Machine job (admins): its name, time, weekdays, text, whether it is on, or archive it (archived true) and bring it back (archived false). Nothing is deleted.",
		props: map[string]any{"id": p("string", "The job id from machine_jobs."), "name": p("string", "Optional."), "run_at": p("string", "Optional. 24-hour time like 08:00."),
			"days": map[string]any{"type": "array", "items": map[string]any{"type": "integer"}, "description": "Optional. Weekdays, 0 Sunday to 6 Saturday."},
			"body": p("string", "Optional."), "enabled": p("boolean", "Optional."), "archived": p("boolean", "Optional.")},
		required: []string{"id"}},
	{name: "machine_pending", method: "GET", path: "/v1/machine/pending", desc: "The prompts The Machine has handed over and nobody has finished (admins): each job of kind prompt that came due, with its day and its text. Do what it says, then close it with machine_run_done."},
	{name: "machine_run_done", method: "POST", path: "/v1/machine/jobs/{id}/done", write: true,
		desc:     "Say a pending Machine prompt has been run (admins), with what came of it. id is the job id from machine_pending.",
		props:    map[string]any{"id": p("string", "The job id."), "day": p("string", "Optional. YYYY-MM-DD from machine_pending. Default the oldest waiting."), "result": p("string", "Optional. What was done.")},
		required: []string{"id"}},
	{name: "machine_settings_set", method: "PUT", path: "/v1/machine/settings", write: true,
		desc:  "Switch The Machine on or off and set the time zone its mornings run in (admins).",
		props: map[string]any{"enabled": p("boolean", "Optional."), "timezone": p("string", "Optional. A zone name like America/New_York.")}},
	{name: "machine_holidays", method: "GET", path: "/v1/machine/holidays", desc: "The company holidays The Machine knows (admins). Nobody is chased for a daily report on one."},
	{name: "machine_holiday_set", method: "POST", path: "/v1/machine/holidays", write: true,
		desc:     "Add a company holiday, or take one off with remove true (admins). Nobody is chased for a daily report on that day.",
		props:    map[string]any{"day": p("string", "YYYY-MM-DD."), "name": p("string", "Optional. What the day is."), "remove": p("boolean", "Optional. True takes it off.")},
		required: []string{"day"}},
}

// MachineTools is The Machine as connector tools, or nil when it is not switched on.
func (s *Service) MachineTools() agents.ToolSet {
	if s.machine == nil {
		return nil
	}
	mux := http.NewServeMux()
	s.machineRoutes(mux)
	t := &crmMCP{mux: mux, byKey: map[string]crmTool{}, tools: machineTools, changes: "The Machine"}
	for _, x := range machineTools {
		t.byKey[x.name] = x
	}
	return t
}
