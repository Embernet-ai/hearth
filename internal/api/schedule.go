package api

// Scheduling and the time clock, for the Schedule & Time tab, the phone, and agents.
//
//	GET   /v1/schedule/shifts?from&to&site_id&person_id&unpublished=1   the schedule for a window
//	POST  /v1/schedule/shifts                                          add a shift (repeat, several people, a template)
//	PATCH /v1/schedule/shifts/{id}                                     change one
//	POST  /v1/schedule/shifts/{id}/archive                             {"archive":true|false}: remove or restore; scope one|following|all|range (from, to) takes a long-term shift off in one step
//	POST  /v1/schedule/shifts/{id}/respond                             {"confirm":true|false}: accept or decline your shift
//	POST  /v1/schedule/publish                                         {"from","to","site_id"}
//	POST  /v1/schedule/copy-week, /v1/schedule/templates, /v1/schedule/templates/apply
//	GET|POST|PATCH /v1/schedule/positions, POST /v1/schedule/positions/{id}/archive
//	GET   /v1/schedule/sites, PATCH /v1/schedule/sites/{id}            a location's coordinates and clock-in rules
//	POST  /v1/schedule/sites                                           {"company_id","name","location","lat","lng","radius_m","timezone"} adds a location
//	GET   /v1/schedule/companies                                       the companies a location can be added under
//	GET|PUT /v1/schedule/settings
//	GET|POST /v1/schedule/requests, POST /v1/schedule/requests/{id}/decide|cancel   swaps, drops, claims
//	GET|POST /v1/schedule/availability, POST /v1/schedule/availability/{id}/decide|archive
//	GET|PATCH /v1/schedule/profile, PUT /v1/schedule/profile/notify|notes|kiosk-pin,
//	POST /v1/schedule/wages, /v1/schedule/documents (+ /{id}/archive)
//	POST  /v1/time-clock/in|out|kiosk, GET /v1/time-clock/now|flagged, POST /v1/time-clock/flagged/{id}/review
//	GET   /v1/schedule/summary                                         the KPI strip
//	GET   /v1/payroll/gusto?from&to                                    approved time per pay period, as a CSV for Gusto
//
// Who may do what is the store's: managers build the schedule, anybody who may decide a person's time off decides their
// swaps, drops, claims and availability, admins hold wages and settings, and everybody else works with their own. A swap, a
// drop or a claim is never approved by anything but a person. Every change is audit logged. An agent has each as a tool
// (ScheduleTools).

import (
	"encoding/csv"
	"errors"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/Embernet-ai/hearth/internal/agents"
	"github.com/Embernet-ai/hearth/internal/geoproxy"
	"github.com/Embernet-ai/hearth/internal/platform/httpx"
	"github.com/Embernet-ai/hearth/internal/schedule"
	"github.com/Embernet-ai/hearth/internal/timelog"
)

// WithSchedule switches the scheduling routes on. Nil leaves them answering 404.
func (s *Service) WithSchedule(st schedule.Store) *Service {
	s.sched = st
	return s
}

func (s *Service) scheduleRoutes(mux *http.ServeMux) {
	h := s.scheduleOn
	mux.HandleFunc("GET /v1/schedule/shifts", h(s.listShifts))
	mux.HandleFunc("POST /v1/schedule/shifts", h(s.createShifts))
	mux.HandleFunc("PATCH /v1/schedule/shifts/{id}", h(s.changeShift))
	mux.HandleFunc("POST /v1/schedule/shifts/{id}/archive", h(s.archiveShift))
	mux.HandleFunc("POST /v1/schedule/shifts/{id}/respond", h(s.respondShift))
	mux.HandleFunc("POST /v1/schedule/publish", h(s.publishShifts))
	mux.HandleFunc("POST /v1/schedule/copy-week", h(s.copyWeek))
	mux.HandleFunc("GET /v1/schedule/templates", h(s.listTemplates))
	mux.HandleFunc("POST /v1/schedule/templates", h(s.saveTemplate))
	mux.HandleFunc("POST /v1/schedule/templates/apply", h(s.applyTemplate))
	mux.HandleFunc("GET /v1/schedule/positions", h(s.listPositions))
	mux.HandleFunc("POST /v1/schedule/positions", h(s.savePosition))
	mux.HandleFunc("PATCH /v1/schedule/positions/{id}", h(s.savePosition))
	mux.HandleFunc("POST /v1/schedule/positions/{id}/archive", h(s.archivePosition))
	mux.HandleFunc("GET /v1/schedule/sites", h(s.listSites))
	mux.HandleFunc("POST /v1/schedule/sites", h(s.createSite))
	// The map the phone's location screen draws, from the same geo service the web page uses.
	mux.HandleFunc("GET /v1/geo/tiles/{z}/{x}/{file}", h(geoproxy.Tile))
	mux.HandleFunc("GET /v1/geo/glyphs/{stack}/{file}", h(geoproxy.Glyphs))
	mux.HandleFunc("GET /v1/geo/style.json", h(geoproxy.Query("/v1/style.json")))
	mux.HandleFunc("GET /v1/geo/search", h(geoproxy.Query("/v1/search")))
	mux.HandleFunc("GET /v1/geo/reverse", h(geoproxy.Query("/v1/reverse")))
	mux.HandleFunc("GET /v1/geo/timezone", h(geoproxy.Query("/v1/timezone")))
	mux.HandleFunc("GET /v1/geo/status", h(geoproxy.Query("/v1/status")))
	mux.HandleFunc("GET /v1/schedule/companies", h(s.listSiteCompanies))
	mux.HandleFunc("PATCH /v1/schedule/sites/{id}", h(s.setSite))
	mux.HandleFunc("GET /v1/schedule/settings", h(s.getSettings))
	mux.HandleFunc("PUT /v1/schedule/settings", h(s.putSettings))
	mux.HandleFunc("GET /v1/schedule/requests", h(s.listShiftRequests))
	mux.HandleFunc("POST /v1/schedule/requests", h(s.askShiftRequest))
	mux.HandleFunc("POST /v1/schedule/requests/{id}/decide", h(s.decideShiftRequest))
	mux.HandleFunc("POST /v1/schedule/requests/{id}/cancel", h(s.cancelShiftRequest))
	mux.HandleFunc("GET /v1/schedule/availability", h(s.listAvailability))
	mux.HandleFunc("POST /v1/schedule/availability", h(s.setAvailability))
	mux.HandleFunc("POST /v1/schedule/availability/{id}/decide", h(s.decideAvailability))
	mux.HandleFunc("POST /v1/schedule/availability/{id}/archive", h(s.archiveAvailability))
	mux.HandleFunc("GET /v1/schedule/profile", h(s.getProfile))
	mux.HandleFunc("PATCH /v1/schedule/profile", h(s.patchProfile))
	mux.HandleFunc("PUT /v1/schedule/profile/notify", h(s.putNotify))
	mux.HandleFunc("PUT /v1/schedule/profile/notes", h(s.putNotes))
	mux.HandleFunc("PUT /v1/schedule/profile/kiosk-pin", h(s.putKioskPIN))
	mux.HandleFunc("POST /v1/schedule/wages", h(s.addWage))
	mux.HandleFunc("POST /v1/schedule/wages/{id}/archive", h(s.archiveWage))
	mux.HandleFunc("POST /v1/schedule/documents", h(s.addDocument))
	mux.HandleFunc("POST /v1/schedule/documents/{id}/archive", h(s.archiveDocument))
	mux.HandleFunc("POST /v1/time-clock/in", h(s.clockIn))
	mux.HandleFunc("POST /v1/time-clock/out", h(s.clockOut))
	mux.HandleFunc("POST /v1/time-clock/kiosk", h(s.kioskPunch))
	mux.HandleFunc("GET /v1/time-clock/now", h(s.clockNow))
	mux.HandleFunc("GET /v1/time-clock/flagged", h(s.flaggedPunches))
	mux.HandleFunc("POST /v1/time-clock/flagged/{id}/review", h(s.reviewPunch))
	mux.HandleFunc("GET /v1/schedule/summary", h(s.scheduleSummary))
	mux.HandleFunc("GET /v1/payroll/gusto", h(s.gustoCSV))
}

func (s *Service) scheduleOn(h http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if s.sched == nil {
			writeErr(w, http.StatusNotFound, "not found")
			return
		}
		h(w, r)
	}
}

func schedErr(w http.ResponseWriter, err error, ws []schedule.Warning) {
	switch {
	case errors.Is(err, schedule.ErrNeedsOverride):
		writeJSON(w, http.StatusConflict, map[string]any{"error": "a certification for this position has expired; a manager can schedule it anyway with override", "warnings": ws, "needs_override": true})
	case errors.Is(err, schedule.ErrDenied):
		writeErr(w, http.StatusForbidden, "you cannot do that")
	case errors.Is(err, schedule.ErrNotFound):
		writeErr(w, http.StatusNotFound, "not found")
	case errors.Is(err, schedule.ErrInvalid):
		var fe schedule.FieldErrors
		if errors.As(err, &fe) {
			writeJSON(w, http.StatusUnprocessableEntity, map[string]any{"error": strings.TrimPrefix(err.Error(), "schedule: invalid request: "), "fields": fe})
			return
		}
		writeErr(w, http.StatusBadRequest, strings.TrimPrefix(err.Error(), "schedule: invalid request: "))
	case errors.Is(err, schedule.ErrBlocked):
		writeErr(w, http.StatusConflict, "this location does not allow a punch from where you are")
	case errors.Is(err, schedule.ErrTooEarly):
		writeErr(w, http.StatusConflict, "it is too early to clock in for that shift")
	case errors.Is(err, schedule.ErrBadPIN):
		writeErr(w, http.StatusForbidden, "that PIN did not work")
	case errors.Is(err, schedule.ErrAlreadyRunning):
		writeErr(w, http.StatusConflict, "you are already clocked in")
	default:
		writeErr(w, http.StatusInternalServerError, "could not do that")
	}
}

func dayOf(v string) (time.Time, bool) {
	d, err := time.Parse("2006-01-02", strings.TrimSpace(v))
	return d, err == nil
}

func dayPtr(v *string) (*time.Time, bool) {
	if v == nil || *v == "" {
		return nil, true
	}
	d, ok := dayOf(*v)
	return &d, ok
}

func window(r *http.Request) (time.Time, time.Time, bool) {
	q := r.URL.Query()
	from, ok1 := parseWhen(q.Get("from"))
	to, ok2 := parseWhen(q.Get("to"))
	return from, to, ok1 && ok2 && to.After(from)
}

// parseWhen reads an instant (RFC 3339) or a date (YYYY-MM-DD, taken as UTC midnight).
func parseWhen(v string) (time.Time, bool) {
	v = strings.TrimSpace(v)
	if t, err := time.Parse(time.RFC3339, v); err == nil {
		return t, true
	}
	return dayOf(v)
}

func (s *Service) listShifts(w http.ResponseWriter, r *http.Request) {
	c := from(r)
	f, t, ok := window(r)
	if !ok {
		writeErr(w, http.StatusBadRequest, "from and to are dates or times, and to is after from")
		return
	}
	q := r.URL.Query()
	rows, err := s.sched.Shifts(r.Context(), c.OrgID, c.PrincipalID, schedule.ShiftFilter{From: f, To: t, SiteID: q.Get("site_id"), PersonID: q.Get("person_id"), Unpublished: q.Get("unpublished") == "1"})
	if err != nil {
		schedErr(w, err, nil)
		return
	}
	if rows == nil {
		rows = []schedule.Shift{}
	}
	writeJSON(w, http.StatusOK, map[string]any{"shifts": rows})
}

type shiftBody struct {
	SiteID       string    `json:"site_id"`
	PositionID   string    `json:"position_id"`
	PersonIDs    []string  `json:"person_ids"`
	StartsAt     time.Time `json:"starts_at"`
	EndsAt       time.Time `json:"ends_at"`
	BreakMinutes int       `json:"break_minutes"`
	Notes        string    `json:"notes"`
	Repeat       string    `json:"repeat"`
	EveryWeeks   int       `json:"every_weeks"`
	RepeatUntil  string    `json:"repeat_until"`
	Publish      bool      `json:"publish"`
	Override     bool      `json:"override"`
	OverrideNote string    `json:"override_note"`
	Template     string    `json:"template"`
}

func (s *Service) createShifts(w http.ResponseWriter, r *http.Request) {
	c := from(r)
	var b shiftBody
	if err := decode(r, &b); err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	until, ok := dayPtr(&b.RepeatUntil)
	if !ok {
		writeErr(w, http.StatusBadRequest, "repeat_until is YYYY-MM-DD")
		return
	}
	p := schedule.ShiftParams{SiteID: b.SiteID, PositionID: b.PositionID, PersonIDs: b.PersonIDs, StartsAt: b.StartsAt, EndsAt: b.EndsAt,
		BreakMinutes: b.BreakMinutes, Notes: b.Notes, Repeat: b.Repeat, EveryWeeks: b.EveryWeeks, Publish: b.Publish, Override: b.Override,
		OverrideNote: b.OverrideNote, Template: b.Template}
	if until != nil {
		p.RepeatUntil = *until
	}
	made, ws, err := s.sched.CreateShifts(r.Context(), c.OrgID, c.PrincipalID, p)
	if err != nil {
		schedErr(w, err, ws)
		return
	}
	writeJSON(w, http.StatusCreated, map[string]any{"shifts": made, "warnings": nonNilWarnings(ws)})
}

func nonNilWarnings(ws []schedule.Warning) []schedule.Warning {
	if ws == nil {
		return []schedule.Warning{}
	}
	return ws
}

func (s *Service) changeShift(w http.ResponseWriter, r *http.Request) {
	c := from(r)
	var b struct {
		SiteID       *string    `json:"site_id"`
		PositionID   *string    `json:"position_id"`
		PersonID     *string    `json:"person_id"`
		StartsAt     *time.Time `json:"starts_at"`
		EndsAt       *time.Time `json:"ends_at"`
		BreakMinutes *int       `json:"break_minutes"`
		Notes        *string    `json:"notes"`
		Override     bool       `json:"override"`
		OverrideNote string     `json:"override_note"`
	}
	if err := decode(r, &b); err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	sh, ws, err := s.sched.ChangeShift(r.Context(), c.OrgID, c.PrincipalID, r.PathValue("id"), schedule.ShiftChange{SiteID: b.SiteID, PositionID: b.PositionID,
		PersonID: b.PersonID, StartsAt: b.StartsAt, EndsAt: b.EndsAt, BreakMinutes: b.BreakMinutes, Notes: b.Notes, Override: b.Override, OverrideNote: b.OverrideNote})
	if err != nil {
		schedErr(w, err, ws)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"shift": sh, "warnings": nonNilWarnings(ws)})
}

func (s *Service) archiveShift(w http.ResponseWriter, r *http.Request) {
	c := from(r)
	var b struct {
		Archive *bool  `json:"archive"`
		Scope   string `json:"scope"` // one (default), following, all or range
		From    string `json:"from"`  // YYYY-MM-DD, with scope range
		To      string `json:"to"`
	}
	if r.ContentLength != 0 {
		if err := decode(r, &b); err != nil {
			writeErr(w, http.StatusBadRequest, err.Error())
			return
		}
	}
	archive := b.Archive == nil || *b.Archive
	rm := schedule.Removal{Scope: b.Scope}
	if b.Scope == schedule.RemoveRange {
		from, ok1 := dayOf(b.From)
		to, ok2 := dayOf(b.To)
		if !ok1 || !ok2 {
			writeErr(w, http.StatusBadRequest, "from and to are YYYY-MM-DD")
			return
		}
		rm.From, rm.To = from, to
	}
	n, err := s.sched.ArchiveShifts(r.Context(), c.OrgID, c.PrincipalID, r.PathValue("id"), archive, rm)
	if err != nil {
		schedErr(w, err, nil)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"id": r.PathValue("id"), "archived": archive, "count": n})
}

func (s *Service) respondShift(w http.ResponseWriter, r *http.Request) {
	c := from(r)
	var b struct {
		Confirm bool `json:"confirm"`
	}
	if err := decode(r, &b); err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	if err := s.sched.Respond(r.Context(), c.OrgID, c.PrincipalID, r.PathValue("id"), b.Confirm); err != nil {
		schedErr(w, err, nil)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"id": r.PathValue("id"), "confirmed": b.Confirm})
}

func (s *Service) publishShifts(w http.ResponseWriter, r *http.Request) {
	c := from(r)
	var b struct {
		From   string `json:"from"`
		To     string `json:"to"`
		SiteID string `json:"site_id"`
	}
	if err := decode(r, &b); err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	f, ok1 := parseWhen(b.From)
	t, ok2 := parseWhen(b.To)
	if !ok1 || !ok2 || !t.After(f) {
		writeErr(w, http.StatusBadRequest, "from and to are dates or times, and to is after from")
		return
	}
	n, err := s.sched.Publish(r.Context(), c.OrgID, c.PrincipalID, f, t, b.SiteID)
	if err != nil {
		schedErr(w, err, nil)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"published": n})
}

func (s *Service) copyWeek(w http.ResponseWriter, r *http.Request) {
	c := from(r)
	var b struct {
		From   string `json:"from"`
		To     string `json:"to"`
		SiteID string `json:"site_id"`
	}
	if err := decode(r, &b); err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	f, ok1 := parseWhen(b.From)
	t, ok2 := parseWhen(b.To)
	if !ok1 || !ok2 {
		writeErr(w, http.StatusBadRequest, "from and to are the first days of the two weeks")
		return
	}
	n, err := s.sched.CopyWeek(r.Context(), c.OrgID, c.PrincipalID, f, t, b.SiteID)
	if err != nil {
		schedErr(w, err, nil)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"copied": n})
}

func (s *Service) listTemplates(w http.ResponseWriter, r *http.Request) {
	c := from(r)
	l, err := s.sched.Templates(r.Context(), c.OrgID, c.PrincipalID)
	if err != nil {
		schedErr(w, err, nil)
		return
	}
	if l == nil {
		l = []string{}
	}
	writeJSON(w, http.StatusOK, map[string]any{"templates": l})
}

func (s *Service) saveTemplate(w http.ResponseWriter, r *http.Request) {
	c := from(r)
	var b struct {
		Name      string `json:"name"`
		WeekStart string `json:"week_start"`
		SiteID    string `json:"site_id"`
	}
	if err := decode(r, &b); err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	ws, ok := parseWhen(b.WeekStart)
	if !ok {
		writeErr(w, http.StatusBadRequest, "week_start is a date")
		return
	}
	n, err := s.sched.SaveWeekTemplate(r.Context(), c.OrgID, c.PrincipalID, b.Name, ws, b.SiteID)
	if err != nil {
		schedErr(w, err, nil)
		return
	}
	writeJSON(w, http.StatusCreated, map[string]any{"saved": n})
}

func (s *Service) applyTemplate(w http.ResponseWriter, r *http.Request) {
	c := from(r)
	var b struct {
		Name      string `json:"name"`
		WeekStart string `json:"week_start"`
	}
	if err := decode(r, &b); err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	ws, ok := parseWhen(b.WeekStart)
	if !ok {
		writeErr(w, http.StatusBadRequest, "week_start is a date")
		return
	}
	n, err := s.sched.ApplyTemplate(r.Context(), c.OrgID, c.PrincipalID, b.Name, ws)
	if err != nil {
		schedErr(w, err, nil)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"applied": n})
}

func (s *Service) listPositions(w http.ResponseWriter, r *http.Request) {
	c := from(r)
	l, err := s.sched.Positions(r.Context(), c.OrgID, r.URL.Query().Get("archived") == "1")
	if err != nil {
		schedErr(w, err, nil)
		return
	}
	if l == nil {
		l = []schedule.Position{}
	}
	writeJSON(w, http.StatusOK, map[string]any{"positions": l})
}

func (s *Service) savePosition(w http.ResponseWriter, r *http.Request) {
	c := from(r)
	var b struct {
		Name             string `json:"name"`
		Color            string `json:"color"`
		RequiresDocument string `json:"requires_document"`
	}
	if err := decode(r, &b); err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	pos, err := s.sched.SavePosition(r.Context(), c.OrgID, c.PrincipalID, schedule.Position{ID: r.PathValue("id"), Name: b.Name, Color: b.Color, RequiresDocument: b.RequiresDocument})
	if err != nil {
		schedErr(w, err, nil)
		return
	}
	status := http.StatusCreated
	if r.PathValue("id") != "" {
		status = http.StatusOK
	}
	writeJSON(w, status, pos)
}

func (s *Service) archivePosition(w http.ResponseWriter, r *http.Request) {
	c := from(r)
	var b struct {
		Archive *bool `json:"archive"`
	}
	if r.ContentLength != 0 {
		if err := decode(r, &b); err != nil {
			writeErr(w, http.StatusBadRequest, err.Error())
			return
		}
	}
	archive := b.Archive == nil || *b.Archive
	if err := s.sched.ArchivePosition(r.Context(), c.OrgID, c.PrincipalID, r.PathValue("id"), archive); err != nil {
		schedErr(w, err, nil)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"id": r.PathValue("id"), "archived": archive})
}

func (s *Service) listSites(w http.ResponseWriter, r *http.Request) {
	c := from(r)
	l, err := s.sched.Sites(r.Context(), c.OrgID, c.PrincipalID)
	if err != nil {
		schedErr(w, err, nil)
		return
	}
	if l == nil {
		l = []schedule.Site{}
	}
	writeJSON(w, http.StatusOK, map[string]any{"sites": l})
}

func (s *Service) createSite(w http.ResponseWriter, r *http.Request) {
	c := from(r)
	var in schedule.NewSite
	if err := decode(r, &in); err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	x, err := s.sched.CreateSite(r.Context(), c.OrgID, c.PrincipalID, in)
	if err != nil {
		schedErr(w, err, nil)
		return
	}
	writeJSON(w, http.StatusCreated, x)
}

func (s *Service) listSiteCompanies(w http.ResponseWriter, r *http.Request) {
	c := from(r)
	l, err := s.sched.Companies(r.Context(), c.OrgID, c.PrincipalID)
	if err != nil {
		schedErr(w, err, nil)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"companies": l})
}

func (s *Service) setSite(w http.ResponseWriter, r *http.Request) {
	c := from(r)
	var u schedule.SiteUpdate
	if err := decode(r, &u); err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	x, err := s.sched.SetSite(r.Context(), c.OrgID, c.PrincipalID, r.PathValue("id"), u)
	if err != nil {
		schedErr(w, err, nil)
		return
	}
	writeJSON(w, http.StatusOK, x)
}

func (s *Service) getSettings(w http.ResponseWriter, r *http.Request) {
	c := from(r)
	st, err := s.sched.Settings(r.Context(), c.OrgID)
	if err != nil {
		schedErr(w, err, nil)
		return
	}
	writeJSON(w, http.StatusOK, st)
}

func (s *Service) putSettings(w http.ResponseWriter, r *http.Request) {
	c := from(r)
	st, err := s.sched.Settings(r.Context(), c.OrgID)
	if err != nil {
		schedErr(w, err, nil)
		return
	}
	// A partial body changes only what it names.
	var b struct {
		WeekStarts         *int  `json:"week_starts"`
		OvertimeHours      *int  `json:"overtime_hours"`
		ClopeningRestHours *int  `json:"clopening_rest_hours"`
		EmployeesSeeAll    *bool `json:"employees_see_all"`
		ShiftAcceptance    *bool `json:"shift_acceptance"`
		AllowDrops         *bool `json:"allow_drops"`
		AllowSwaps         *bool `json:"allow_swaps"`
		RestrictToMatch    *bool `json:"restrict_to_match"`
	}
	if err := decode(r, &b); err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	if b.WeekStarts != nil {
		st.WeekStarts = *b.WeekStarts
	}
	if b.OvertimeHours != nil {
		st.OvertimeHours = *b.OvertimeHours
	}
	if b.ClopeningRestHours != nil {
		st.ClopeningRestHours = *b.ClopeningRestHours
	}
	for dst, v := range map[*bool]*bool{&st.EmployeesSeeAll: b.EmployeesSeeAll, &st.ShiftAcceptance: b.ShiftAcceptance, &st.AllowDrops: b.AllowDrops,
		&st.AllowSwaps: b.AllowSwaps, &st.RestrictToMatch: b.RestrictToMatch} {
		if v != nil {
			*dst = *v
		}
	}
	if err := s.sched.SetSettings(r.Context(), c.OrgID, c.PrincipalID, st); err != nil {
		schedErr(w, err, nil)
		return
	}
	writeJSON(w, http.StatusOK, st)
}

func (s *Service) listShiftRequests(w http.ResponseWriter, r *http.Request) {
	c := from(r)
	l, err := s.sched.Requests(r.Context(), c.OrgID, c.PrincipalID, r.URL.Query().Get("scope"))
	if err != nil {
		schedErr(w, err, nil)
		return
	}
	if l == nil {
		l = []schedule.Request{}
	}
	writeJSON(w, http.StatusOK, map[string]any{"requests": l})
}

func (s *Service) askShiftRequest(w http.ResponseWriter, r *http.Request) {
	c := from(r)
	var p schedule.RequestParams
	if err := decode(r, &p); err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	x, err := s.sched.Ask(r.Context(), c.OrgID, c.PrincipalID, p)
	if err != nil {
		schedErr(w, err, nil)
		return
	}
	writeJSON(w, http.StatusCreated, x)
}

func (s *Service) decideShiftRequest(w http.ResponseWriter, r *http.Request) {
	c := from(r)
	var b struct {
		Approve bool   `json:"approve"`
		Note    string `json:"note"`
	}
	if err := decode(r, &b); err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	x, ws, err := s.sched.Decide(r.Context(), c.OrgID, c.PrincipalID, r.PathValue("id"), b.Approve, b.Note)
	if err != nil {
		schedErr(w, err, nil)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"request": x, "warnings": nonNilWarnings(ws)})
}

func (s *Service) cancelShiftRequest(w http.ResponseWriter, r *http.Request) {
	c := from(r)
	if err := s.sched.CancelRequest(r.Context(), c.OrgID, c.PrincipalID, r.PathValue("id")); err != nil {
		schedErr(w, err, nil)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"id": r.PathValue("id"), "status": "cancelled"})
}

func (s *Service) listAvailability(w http.ResponseWriter, r *http.Request) {
	c := from(r)
	q := r.URL.Query()
	l, err := s.sched.Availabilities(r.Context(), c.OrgID, c.PrincipalID, q.Get("person_id"), q.Get("pending") == "1")
	if err != nil {
		schedErr(w, err, nil)
		return
	}
	if l == nil {
		l = []schedule.Availability{}
	}
	writeJSON(w, http.StatusOK, map[string]any{"availability": l})
}

func (s *Service) setAvailability(w http.ResponseWriter, r *http.Request) {
	c := from(r)
	var b struct {
		PersonID  string  `json:"person_id"`
		Weekday   *int    `json:"weekday"`
		StartsOn  *string `json:"starts_on"`
		EndsOn    *string `json:"ends_on"`
		StartsMin *int    `json:"starts_min"`
		EndsMin   *int    `json:"ends_min"`
		Available bool    `json:"available"`
	}
	if err := decode(r, &b); err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	so, ok1 := dayPtr(b.StartsOn)
	eo, ok2 := dayPtr(b.EndsOn)
	if !ok1 || !ok2 {
		writeErr(w, http.StatusBadRequest, "dates are YYYY-MM-DD")
		return
	}
	x, err := s.sched.SetAvailability(r.Context(), c.OrgID, c.PrincipalID, b.PersonID, schedule.AvailabilityParams{Weekday: b.Weekday, StartsOn: so, EndsOn: eo,
		StartsMin: b.StartsMin, EndsMin: b.EndsMin, Available: b.Available})
	if err != nil {
		schedErr(w, err, nil)
		return
	}
	writeJSON(w, http.StatusCreated, x)
}

func (s *Service) decideAvailability(w http.ResponseWriter, r *http.Request) {
	c := from(r)
	var b struct {
		Approve bool `json:"approve"`
	}
	if err := decode(r, &b); err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	if err := s.sched.DecideAvailability(r.Context(), c.OrgID, c.PrincipalID, r.PathValue("id"), b.Approve); err != nil {
		schedErr(w, err, nil)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"id": r.PathValue("id"), "approved": b.Approve})
}

func (s *Service) archiveAvailability(w http.ResponseWriter, r *http.Request) {
	c := from(r)
	if err := s.sched.ArchiveAvailability(r.Context(), c.OrgID, c.PrincipalID, r.PathValue("id")); err != nil {
		schedErr(w, err, nil)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"id": r.PathValue("id"), "archived": true})
}

func (s *Service) getProfile(w http.ResponseWriter, r *http.Request) {
	c := from(r)
	x, err := s.sched.Profile(r.Context(), c.OrgID, c.PrincipalID, r.URL.Query().Get("person_id"))
	if err != nil {
		schedErr(w, err, nil)
		return
	}
	writeJSON(w, http.StatusOK, x)
}

func (s *Service) patchProfile(w http.ResponseWriter, r *http.Request) {
	c := from(r)
	var b struct {
		PersonID           string    `json:"person_id"`
		PositionIDs        *[]string `json:"position_ids"`
		SiteIDs            *[]string `json:"site_ids"`
		PayType            *string   `json:"pay_type"`
		MinutesPerWeek     *int      `json:"minutes_per_week"`
		RateCents          *int      `json:"rate_cents"`
		HireDate           *string   `json:"hire_date"`
		EmployeeNumber     *string   `json:"employee_number"`
		HiddenFromSchedule *bool     `json:"hidden_from_schedule"`
		GeofenceExempt     *bool     `json:"geofence_exempt"`
		ShiftAlarmMinutes  *int      `json:"shift_alarm_minutes"`
		ShiftAlarmChannel  *string   `json:"shift_alarm_channel"`
	}
	if err := decode(r, &b); err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	hd, ok := dayPtr(b.HireDate)
	if !ok {
		writeErr(w, http.StatusBadRequest, "hire_date is YYYY-MM-DD")
		return
	}
	person := b.PersonID
	if person == "" {
		person = c.PrincipalID
	}
	if err := s.sched.SetProfile(r.Context(), c.OrgID, c.PrincipalID, person, schedule.ProfileUpdate{PositionIDs: b.PositionIDs, SiteIDs: b.SiteIDs, PayType: b.PayType,
		MinutesPerWeek: b.MinutesPerWeek, RateCents: b.RateCents, HireDate: hd, EmployeeNumber: b.EmployeeNumber, HiddenFromSchedule: b.HiddenFromSchedule,
		GeofenceExempt: b.GeofenceExempt, ShiftAlarmMinutes: b.ShiftAlarmMinutes, ShiftAlarmChannel: b.ShiftAlarmChannel}); err != nil {
		schedErr(w, err, nil)
		return
	}
	x, err := s.sched.Profile(r.Context(), c.OrgID, c.PrincipalID, person)
	if err != nil {
		schedErr(w, err, nil)
		return
	}
	writeJSON(w, http.StatusOK, x)
}

func (s *Service) putNotify(w http.ResponseWriter, r *http.Request) {
	c := from(r)
	var b struct {
		PersonID  string   `json:"person_id"`
		NotifyIDs []string `json:"notify_ids"`
	}
	if err := decode(r, &b); err != nil || b.PersonID == "" {
		writeErr(w, http.StatusBadRequest, "person_id and notify_ids are needed")
		return
	}
	if err := s.sched.SetNotify(r.Context(), c.OrgID, c.PrincipalID, b.PersonID, b.NotifyIDs); err != nil {
		schedErr(w, err, nil)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"person_id": b.PersonID, "notify_ids": b.NotifyIDs})
}

func (s *Service) putNotes(w http.ResponseWriter, r *http.Request) {
	c := from(r)
	var b struct {
		PersonID string `json:"person_id"`
		Body     string `json:"body"`
	}
	if err := decode(r, &b); err != nil || b.PersonID == "" {
		writeErr(w, http.StatusBadRequest, "person_id and body are needed")
		return
	}
	if err := s.sched.SetNotes(r.Context(), c.OrgID, c.PrincipalID, b.PersonID, b.Body); err != nil {
		schedErr(w, err, nil)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"person_id": b.PersonID})
}

func (s *Service) putKioskPIN(w http.ResponseWriter, r *http.Request) {
	c := from(r)
	var b struct {
		PersonID string `json:"person_id"`
		PIN      string `json:"pin"`
	}
	if err := decode(r, &b); err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	if b.PersonID == "" {
		b.PersonID = c.PrincipalID
	}
	if err := s.sched.SetKioskPIN(r.Context(), c.OrgID, c.PrincipalID, b.PersonID, b.PIN); err != nil {
		schedErr(w, err, nil)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"person_id": b.PersonID, "pin_set": true})
}

func (s *Service) addWage(w http.ResponseWriter, r *http.Request) {
	c := from(r)
	var b struct {
		PersonID      string `json:"person_id"`
		PositionID    string `json:"position_id"`
		RateCents     int    `json:"rate_cents"`
		EffectiveFrom string `json:"effective_from"`
	}
	if err := decode(r, &b); err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	d, ok := dayOf(b.EffectiveFrom)
	if !ok || b.PersonID == "" {
		writeErr(w, http.StatusBadRequest, "person_id and effective_from (YYYY-MM-DD) are needed")
		return
	}
	x, err := s.sched.AddWage(r.Context(), c.OrgID, c.PrincipalID, b.PersonID, schedule.Wage{PositionID: b.PositionID, RateCents: b.RateCents, EffectiveFrom: d})
	if err != nil {
		schedErr(w, err, nil)
		return
	}
	writeJSON(w, http.StatusCreated, x)
}

func (s *Service) archiveWage(w http.ResponseWriter, r *http.Request) {
	c := from(r)
	if err := s.sched.ArchiveWage(r.Context(), c.OrgID, c.PrincipalID, r.PathValue("id")); err != nil {
		schedErr(w, err, nil)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"id": r.PathValue("id"), "archived": true})
}

func (s *Service) addDocument(w http.ResponseWriter, r *http.Request) {
	c := from(r)
	var b struct {
		PersonID    string  `json:"person_id"`
		Name        string  `json:"name"`
		Description string  `json:"description"`
		FileKey     string  `json:"file_key"`
		ExpiresOn   *string `json:"expires_on"`
	}
	if err := decode(r, &b); err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	exp, ok := dayPtr(b.ExpiresOn)
	if !ok || b.PersonID == "" {
		writeErr(w, http.StatusBadRequest, "person_id is needed, and expires_on is YYYY-MM-DD")
		return
	}
	x, err := s.sched.AddDocument(r.Context(), c.OrgID, c.PrincipalID, b.PersonID, schedule.Document{Name: b.Name, Description: b.Description, FileKey: b.FileKey, ExpiresOn: exp})
	if err != nil {
		schedErr(w, err, nil)
		return
	}
	writeJSON(w, http.StatusCreated, x)
}

func (s *Service) archiveDocument(w http.ResponseWriter, r *http.Request) {
	c := from(r)
	if err := s.sched.ArchiveDocument(r.Context(), c.OrgID, c.PrincipalID, r.PathValue("id")); err != nil {
		schedErr(w, err, nil)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"id": r.PathValue("id"), "archived": true})
}

type punchBody struct {
	SiteID    string   `json:"site_id"`
	ShiftID   string   `json:"shift_id"`
	Source    string   `json:"source"`
	Lat       *float64 `json:"lat"`
	Lng       *float64 `json:"lng"`
	AccuracyM *float64 `json:"accuracy_m"`
	Note      string   `json:"note"`
	PersonID  string   `json:"person_id"`
	PIN       string   `json:"pin"`
}

func (b punchBody) params(r *http.Request) schedule.PunchParams {
	return schedule.PunchParams{SiteID: b.SiteID, ShiftID: b.ShiftID, Source: b.Source, Note: b.Note,
		Fix: schedule.Fix{Lat: b.Lat, Lng: b.Lng, AccuracyM: b.AccuracyM, IP: httpx.ClientIP(r.Context())}}
}

func (s *Service) clockIn(w http.ResponseWriter, r *http.Request) {
	c := from(r)
	var b punchBody
	if err := decode(r, &b); err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	x, err := s.sched.ClockIn(r.Context(), c.OrgID, c.PrincipalID, b.params(r))
	if err != nil {
		schedErr(w, err, nil)
		return
	}
	writeJSON(w, http.StatusCreated, x)
}

func (s *Service) clockOut(w http.ResponseWriter, r *http.Request) {
	c := from(r)
	var b punchBody
	if r.ContentLength != 0 {
		if err := decode(r, &b); err != nil {
			writeErr(w, http.StatusBadRequest, err.Error())
			return
		}
	}
	x, err := s.sched.ClockOut(r.Context(), c.OrgID, c.PrincipalID, b.params(r))
	if err != nil {
		schedErr(w, err, nil)
		return
	}
	writeJSON(w, http.StatusOK, x)
}

func (s *Service) kioskPunch(w http.ResponseWriter, r *http.Request) {
	c := from(r)
	var b punchBody
	if err := decode(r, &b); err != nil || b.PersonID == "" {
		writeErr(w, http.StatusBadRequest, "person_id, pin and site_id are needed")
		return
	}
	x, err := s.sched.KioskPunch(r.Context(), c.OrgID, c.PrincipalID, b.PersonID, b.PIN, b.params(r))
	if err != nil {
		schedErr(w, err, nil)
		return
	}
	writeJSON(w, http.StatusOK, x)
}

func (s *Service) clockNow(w http.ResponseWriter, r *http.Request) {
	c := from(r)
	x, err := s.sched.ClockNow(r.Context(), c.OrgID, c.PrincipalID)
	if err != nil {
		schedErr(w, err, nil)
		return
	}
	writeJSON(w, http.StatusOK, x)
}

func (s *Service) flaggedPunches(w http.ResponseWriter, r *http.Request) {
	c := from(r)
	l, err := s.sched.FlaggedPunches(r.Context(), c.OrgID, c.PrincipalID)
	if err != nil {
		schedErr(w, err, nil)
		return
	}
	if l == nil {
		l = []schedule.Punch{}
	}
	writeJSON(w, http.StatusOK, map[string]any{"punches": l})
}

func (s *Service) reviewPunch(w http.ResponseWriter, r *http.Request) {
	c := from(r)
	if err := s.sched.ReviewPunch(r.Context(), c.OrgID, c.PrincipalID, r.PathValue("id")); err != nil {
		schedErr(w, err, nil)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"entry_id": r.PathValue("id"), "reviewed": true})
}

func (s *Service) scheduleSummary(w http.ResponseWriter, r *http.Request) {
	c := from(r)
	f, t, ok := window(r)
	if !ok {
		writeErr(w, http.StatusBadRequest, "from and to are dates or times, and to is after from")
		return
	}
	x, err := s.sched.Summary(r.Context(), c.OrgID, c.PrincipalID, f, t)
	if err != nil {
		schedErr(w, err, nil)
		return
	}
	writeJSON(w, http.StatusOK, x)
}

func (s *Service) gustoCSV(w http.ResponseWriter, r *http.Request) {
	c := from(r)
	f, t, ok := window(r)
	if !ok {
		writeErr(w, http.StatusBadRequest, "from and to are the first and last day of the pay period")
		return
	}
	// "to" is the last day of the period, so the window runs to the end of it.
	t = t.AddDate(0, 0, 1)
	// Buffered so a refusal part way (the time report's permission) is a plain status and not half a file.
	var rows [][]string
	err := s.sched.GustoCSV(r.Context(), c.OrgID, c.PrincipalID, f, t, func(row []string) error { rows = append(rows, row); return nil })
	if err != nil {
		if errors.Is(err, schedule.ErrDenied) || errors.Is(err, timelog.ErrNotAllowed) {
			writeErr(w, http.StatusForbidden, "the payroll file needs the same access as the time report")
			return
		}
		schedErr(w, err, nil)
		return
	}
	w.Header().Set("Content-Type", "text/csv; charset=utf-8")
	w.Header().Set("Content-Disposition", `attachment; filename="gusto-hours-`+f.Format("2006-01-02")+`-to-`+t.AddDate(0, 0, -1).Format("2006-01-02")+`.csv"`)
	cw := csv.NewWriter(w)
	_ = cw.WriteAll(rows)
}

var _ = strconv.Itoa

var scheduleTools = []crmTool{
	{name: "schedule_list_shifts", method: "GET", path: "/v1/schedule/shifts", desc: "List the schedule for a window: shifts with location, position, person (empty for an open shift), times, break and whether published. Everybody sees the published schedule; managers can ask for unpublished shifts too.",
		props: map[string]any{"from": p("string", "Start, a date or an RFC 3339 time."), "to": p("string", "End, after from."), "site_id": p("string", "Optional. One location."),
			"person_id": p("string", "Optional. One person."), "unpublished": p("boolean", "Optional. Managers only: include shifts not yet published.")}, required: []string{"from", "to"}},
	{name: "schedule_create_shift", method: "POST", path: "/v1/schedule/shifts", write: true,
		desc: "Add a shift (managers). No person_ids makes an open shift; several make one each. Repeat weeks (every_weeks 1 to 8) or weekdays until repeat_until. Warnings come back for overtime over the weekly limit, clashes, unavailability, time off and position or location mismatches. An expired certification for the position refuses the shift with needs_override until a manager sets override true, which is audit logged. publish true puts it on the people's calendars.",
		props: map[string]any{"site_id": p("string", "The location."), "position_id": p("string", "Optional."), "person_ids": map[string]any{"type": "array", "items": map[string]any{"type": "string"}, "description": "Optional. Who works it; none is an open shift."},
			"starts_at": p("string", "RFC 3339."), "ends_at": p("string", "RFC 3339."), "break_minutes": p("integer", "0 to 480."), "notes": p("string", "Optional."),
			"repeat": p("string", "Optional. weeks or weekdays."), "every_weeks": p("integer", "With weeks."), "repeat_until": p("string", "YYYY-MM-DD, with repeat."),
			"publish": p("boolean", "Optional."), "override": p("boolean", "Optional. Schedule despite an expired certification."), "override_note": p("string", "Optional. Why."), "template": p("string", "Optional. Save as a named template instead.")},
		required: []string{"site_id", "starts_at", "ends_at"}},
	{name: "schedule_change_shift", method: "PATCH", path: "/v1/schedule/shifts/{id}", write: true, desc: "Change only the fields named on a shift (managers): location, position, person (empty makes it open), times, break, notes. Returns the checks as for a new shift.",
		props: map[string]any{"id": p("string", "The shift id."), "site_id": p("string", "Optional."), "position_id": p("string", "Optional."), "person_id": p("string", "Optional. Empty opens the shift."),
			"starts_at": p("string", "Optional. RFC 3339."), "ends_at": p("string", "Optional. RFC 3339."), "break_minutes": p("integer", "Optional."), "notes": p("string", "Optional."),
			"override": p("boolean", "Optional."), "override_note": p("string", "Optional.")}, required: []string{"id"}},
	{name: "schedule_archive_shift", method: "POST", path: "/v1/schedule/shifts/{id}/archive", write: true, desc: "Take a shift off the schedule and the calendar (managers), or archive false to restore it. For a long-term shift, scope following, all or range (with from and to as YYYY-MM-DD) removes the other days in one step. Nothing is deleted.",
		props: map[string]any{"id": p("string", "The shift id."), "archive": p("boolean", "Optional. Default true; false restores."),
			"scope": p("string", "Optional. one (default), following, all or range, for a long-term shift."), "from": p("string", "YYYY-MM-DD, with scope range."), "to": p("string", "YYYY-MM-DD, with scope range.")}, required: []string{"id"}},
	{name: "schedule_respond_shift", method: "POST", path: "/v1/schedule/shifts/{id}/respond", write: true, desc: "Confirm or decline a shift you were given.",
		props: map[string]any{"id": p("string", "The shift id."), "confirm": p("boolean", "True accepts, false declines.")}, required: []string{"id", "confirm"}},
	{name: "schedule_publish", method: "POST", path: "/v1/schedule/publish", write: true, desc: "Publish the unpublished shifts in a window (managers): they become visible and each assigned one goes on its person's calendar and the person is told.",
		props: map[string]any{"from": p("string", "Start."), "to": p("string", "End."), "site_id": p("string", "Optional.")}, required: []string{"from", "to"}},
	{name: "schedule_copy_week", method: "POST", path: "/v1/schedule/copy-week", write: true, desc: "Copy the week starting at from onto the week starting at to, unpublished (managers).",
		props: map[string]any{"from": p("string", "First day of the week to copy."), "to": p("string", "First day of the week to copy onto."), "site_id": p("string", "Optional.")}, required: []string{"from", "to"}},
	{name: "schedule_templates", method: "GET", path: "/v1/schedule/templates", desc: "List saved week templates (managers)."},
	{name: "schedule_save_template", method: "POST", path: "/v1/schedule/templates", write: true, desc: "Save the week starting at week_start as a named template (managers).",
		props: map[string]any{"name": p("string", "The template name."), "week_start": p("string", "First day of the week."), "site_id": p("string", "Optional.")}, required: []string{"name", "week_start"}},
	{name: "schedule_apply_template", method: "POST", path: "/v1/schedule/templates/apply", write: true, desc: "Lay a saved template on the week starting at week_start, unpublished (managers).",
		props: map[string]any{"name": p("string", "The template name."), "week_start": p("string", "First day of the week.")}, required: []string{"name", "week_start"}},
	{name: "schedule_list_positions", method: "GET", path: "/v1/schedule/positions", desc: "List positions (a job on the schedule, with its color and any certification it needs).",
		props: map[string]any{"archived": p("boolean", "Optional. Include archived ones.")}},
	{name: "schedule_save_position", method: "POST", path: "/v1/schedule/positions", write: true, desc: "Add a position (managers).",
		props: map[string]any{"name": p("string", "The position."), "color": p("string", "Optional. Hex such as #3b82f6."), "requires_document": p("string", "Optional. The name of a certification a person must hold, such as CPR.")}, required: []string{"name"}},
	{name: "schedule_archive_position", method: "POST", path: "/v1/schedule/positions/{id}/archive", write: true, desc: "Archive a position, or archive false to restore it (managers).",
		props: map[string]any{"id": p("string", "The position id."), "archive": p("boolean", "Optional. Default true.")}, required: []string{"id"}},
	{name: "schedule_list_sites", method: "GET", path: "/v1/schedule/sites", desc: "List the locations that can be scheduled, with coordinates and clock-in rules (geofence radius, allowed IPs, pass rule, outside action, earliest clock-in, auto clock-out)."},
	{name: "schedule_create_site", method: "POST", path: "/v1/schedule/sites", write: true, desc: "Add a location under a company, with its address, pin, geofence radius (default 150 m) and time zone (managers). The company is required; schedule_list_site_companies lists them.",
		props: map[string]any{"company_id": p("string", "The company that owns the location."), "name": p("string", "The location's name."), "location": p("string", "Optional. The address."),
			"lat": p("number", "Optional. The pin."), "lng": p("number", "Optional. The pin."), "radius_m": p("integer", "Optional. 25 to 1000, default 150."), "timezone": p("string", "Optional. IANA name.")},
		required: []string{"company_id", "name"}},
	{name: "schedule_list_site_companies", method: "GET", path: "/v1/schedule/companies", desc: "List the companies a location can be added under (managers)."},
	{name: "schedule_set_site", method: "PATCH", path: "/v1/schedule/sites/{id}", write: true, desc: "Set a location's coordinates, timezone, whether it is schedulable, and its clock-in rules. Only the fields named change; the change is audit logged.",
		props: map[string]any{"id": p("string", "The location (company site) id."), "name": p("string", "Optional."), "location": p("string", "Optional. The address."), "lat": p("number", "Optional."), "lng": p("number", "Optional."), "timezone": p("string", "Optional. IANA name."),
			"schedulable": p("boolean", "Optional."), "geofence_on": p("boolean", "Optional."), "radius_m": p("integer", "Optional. 25 to 1000."), "pass_rule": p("string", "Optional. or or and."),
			"applies_to": p("string", "Optional. in (clock in only) or both."), "outside_action": p("string", "Optional. flag (allow and flag) or block."),
			"early_minutes": p("integer", "Optional."), "auto_out_minutes": p("integer", "Optional."), "allowed_ips": map[string]any{"type": "array", "items": map[string]any{"type": "string"}, "description": "Optional. Addresses or CIDR ranges."}},
		required: []string{"id"}},
	{name: "schedule_get_settings", method: "GET", path: "/v1/schedule/settings", desc: "Read the company's scheduling settings: week start, overtime limit, rest gap, visibility, shift acceptance and the exchange rules."},
	{name: "schedule_put_settings", method: "PUT", path: "/v1/schedule/settings", write: true, desc: "Change the scheduling settings named (admins).",
		props: map[string]any{"week_starts": p("integer", "0 Sunday to 6."), "overtime_hours": p("integer", "Weekly hours before overtime."), "clopening_rest_hours": p("integer", "Rest gap between shifts."),
			"employees_see_all": p("boolean", "Employees see everybody's published shifts."), "shift_acceptance": p("boolean", "Employees confirm or decline shifts."), "allow_drops": p("boolean", "Give away shifts."),
			"allow_swaps": p("boolean", "Swap shifts."), "restrict_to_match": p("boolean", "Offers and swaps need the same location and position.")}},
	{name: "schedule_list_requests", method: "GET", path: "/v1/schedule/requests", desc: "List swap, drop and open-shift claim requests: by default the ones the caller may decide, with the automatic checks (overtime, eligibility, conflicts); scope mine lists the caller's own.",
		props: map[string]any{"scope": p("string", "Optional. decide (default) or mine.")}},
	{name: "schedule_ask", method: "POST", path: "/v1/schedule/requests", write: true, desc: "Ask to swap a shift (kind swap, with other_shift_id), give one away (drop) or take an open one (claim). The manager always decides; nothing approves itself.",
		props:    map[string]any{"kind": p("string", "swap, drop or claim."), "shift_id": p("string", "The shift."), "other_shift_id": p("string", "For a swap, the other person's shift."), "comment": p("string", "Optional.")},
		required: []string{"kind", "shift_id"}},
	{name: "schedule_decide_request", method: "POST", path: "/v1/schedule/requests/{id}/decide", write: true, desc: "Approve or deny a request, for the people who may decide the requester's time off. Approving carries it out and returns the checks as they stand, such as weekly overtime for a swap.",
		props: map[string]any{"id": p("string", "The request id."), "approve": p("boolean", "True approves."), "note": p("string", "Optional.")}, required: []string{"id", "approve"}},
	{name: "schedule_cancel_request", method: "POST", path: "/v1/schedule/requests/{id}/cancel", write: true, desc: "Withdraw your own pending request.",
		props: map[string]any{"id": p("string", "The request id.")}, required: []string{"id"}},
	{name: "schedule_list_availability", method: "GET", path: "/v1/schedule/availability", desc: "A person's weekly availability and time unavailable; with no person_id and pending true, the changes waiting on the caller.",
		props: map[string]any{"person_id": p("string", "Optional."), "pending": p("boolean", "Optional.")}},
	{name: "schedule_set_availability", method: "POST", path: "/v1/schedule/availability", write: true, desc: "Set weekly availability (weekday 0 Sunday to 6) or a one-off unavailability (starts_on and ends_on), with an optional start and end in minutes past midnight. A person's own change waits for their manager.",
		props: map[string]any{"person_id": p("string", "Optional. Default the caller."), "weekday": p("integer", "Optional."), "starts_on": p("string", "Optional. YYYY-MM-DD."), "ends_on": p("string", "Optional. YYYY-MM-DD."),
			"starts_min": p("integer", "Optional."), "ends_min": p("integer", "Optional."), "available": p("boolean", "True is available, false unavailable.")}, required: []string{"available"}},
	{name: "schedule_decide_availability", method: "POST", path: "/v1/schedule/availability/{id}/decide", write: true, desc: "Approve or deny an availability change.",
		props: map[string]any{"id": p("string", "The availability id."), "approve": p("boolean", "True approves.")}, required: []string{"id", "approve"}},
	{name: "schedule_get_profile", method: "GET", path: "/v1/schedule/profile", desc: "A person's Scheduling & time profile: positions, locations, pay type, preferred hours, hire date, employee number, hidden-from-schedule and geofence-exempt flags, wages (admins and the person), documents with expiry, availability, shift alarm and attendance counts.",
		props: map[string]any{"person_id": p("string", "Optional. Default the caller.")}},
	{name: "schedule_patch_profile", method: "PATCH", path: "/v1/schedule/profile", write: true, desc: "Change only the profile fields named. Managers set positions and locations; admins set pay type, rate, hire date, employee number and the two flags; the person sets their preferred hours and shift alarm.",
		props: map[string]any{"person_id": p("string", "Optional. Default the caller."), "position_ids": map[string]any{"type": "array", "items": map[string]any{"type": "string"}, "description": "Optional."},
			"site_ids": map[string]any{"type": "array", "items": map[string]any{"type": "string"}, "description": "Optional."}, "pay_type": p("string", "Optional. hourly or salary."),
			"minutes_per_week": p("integer", "Optional. Preferred hours as minutes."), "rate_cents": p("integer", "Optional. The default hourly rate."), "hire_date": p("string", "Optional. YYYY-MM-DD."),
			"employee_number": p("string", "Optional."), "hidden_from_schedule": p("boolean", "Optional."), "geofence_exempt": p("boolean", "Optional."),
			"shift_alarm_minutes": p("integer", "Optional."), "shift_alarm_channel": p("string", "Optional. email, push, both or off.")}},
	{name: "schedule_add_wage", method: "POST", path: "/v1/schedule/wages", write: true, desc: "Add a wage for a person (admins): a rate per position with the date it takes effect. The rate on the person stays the default.",
		props:    map[string]any{"person_id": p("string", "The person."), "position_id": p("string", "Optional. Empty is any position."), "rate_cents": p("integer", "Per hour."), "effective_from": p("string", "YYYY-MM-DD.")},
		required: []string{"person_id", "rate_cents", "effective_from"}},
	{name: "schedule_add_document", method: "POST", path: "/v1/schedule/documents", write: true, desc: "File a document on a person (managers), such as a CPR certification, with its expiry date. Scheduling warns when a position needs a certification that has expired.",
		props:    map[string]any{"person_id": p("string", "The person."), "name": p("string", "The document."), "description": p("string", "Optional."), "file_key": p("string", "Optional. The stored file's id."), "expires_on": p("string", "Optional. YYYY-MM-DD.")},
		required: []string{"person_id", "name"}},
	{name: "time_clock_in", method: "POST", path: "/v1/time-clock/in", write: true, desc: "Clock in: starts a time entry with the punch's evidence (position, accuracy, distance from the location's center). A punch outside the geofence is allowed and flagged for the approver.",
		props: map[string]any{"site_id": p("string", "The location, when it cannot be told from a shift."), "shift_id": p("string", "Optional."), "source": p("string", "Optional. phone or web."),
			"lat": p("number", "Optional."), "lng": p("number", "Optional."), "accuracy_m": p("number", "Optional."), "note": p("string", "Optional.")}},
	{name: "time_clock_out", method: "POST", path: "/v1/time-clock/out", write: true, desc: "Clock out: stops the running time entry.",
		props: map[string]any{"lat": p("number", "Optional."), "lng": p("number", "Optional."), "accuracy_m": p("number", "Optional.")}},
	{name: "time_clock_now", method: "GET", path: "/v1/time-clock/now", desc: "The time clock now: who is clocked in, who is late for a shift, and flagged punches. Managers see everybody; others see their own."},
	{name: "time_clock_flagged", method: "GET", path: "/v1/time-clock/flagged", desc: "Flagged punches (outside the geofence, no location, off the network, clocked out automatically) waiting for review, for the people the caller approves hours for."},
	{name: "time_clock_review", method: "POST", path: "/v1/time-clock/flagged/{id}/review", write: true, desc: "Mark a flagged punch reviewed. The punch keeps its evidence; the hours are approved or sent back in the time approvals as before.",
		props: map[string]any{"id": p("string", "The punch's time entry id.")}, required: []string{"id"}},
	{name: "schedule_summary", method: "GET", path: "/v1/schedule/summary", desc: "The KPI strip for a window (managers): scheduled hours, shifts, estimated labor (admins), overtime hours, open shifts, requests waiting, who is clocked in, unpublished shifts.",
		props: map[string]any{"from": p("string", "Start."), "to": p("string", "End.")}, required: []string{"from", "to"}},
	{name: "payroll_gusto_csv", method: "GET", path: "/v1/payroll/gusto", desc: "Approved time for a pay period as a CSV for Gusto's hours import (first name, last name, email, employee ID, regular, overtime and double overtime hours; weekly overtime over the limit). Needs the time report's access.",
		props: map[string]any{"from": p("string", "First day of the pay period, YYYY-MM-DD."), "to": p("string", "Last day of the pay period, YYYY-MM-DD.")}, required: []string{"from", "to"}},
}

// ScheduleTools is scheduling and the time clock as connector tools, or nil when it is not switched on. Each is one route run
// through its own handler with the caller's own identity, like time off.
func (s *Service) ScheduleTools() agents.ToolSet {
	if s.sched == nil {
		return nil
	}
	mux := http.NewServeMux()
	s.scheduleRoutes(mux)
	t := &crmMCP{mux: mux, byKey: map[string]crmTool{}, tools: scheduleTools, changes: "the schedule"}
	for _, x := range scheduleTools {
		t.byKey[x.name] = x
	}
	return t
}
