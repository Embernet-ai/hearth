package web

// Schedule & Time: the schedule grid, the approvals rail, the time clock, a location's geofence and each person's
// "Scheduling & time" tab. See internal/schedule for the rules; this file only draws them and passes forms to the store.
// Every action here is also a /v1 route and an assistant tool (internal/api/schedule.go).

import (
	"context"
	"encoding/csv"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/Embernet-ai/hearth/internal/auth"
	"github.com/Embernet-ai/hearth/internal/core"
	"github.com/Embernet-ai/hearth/internal/notify"
	"github.com/Embernet-ai/hearth/internal/platform/httpx"
	"github.com/Embernet-ai/hearth/internal/schedule"
	"github.com/Embernet-ai/hearth/internal/timelog"
	"github.com/Embernet-ai/hearth/internal/timeoff"
)

// SchedulePage is everything the Schedule & Time tab draws. Times are precomputed in the location's own clock.
type SchedulePage struct {
	Caps     schedule.Capabilities
	Settings schedule.Settings
	Sites    []schedule.Site
	// Companies are the companies a new location can be added under (managers, on the Locations page).
	Companies []schedule.CompanyRef
	// AddOpen opens the Add location panel (/schedule/locations?add=1).
	AddOpen bool
	SiteID  string
	Site    *schedule.Site
	// SiteTimezone is the clock every time on the page is in.
	SiteTimezone string
	Positions    []schedule.Position
	People       []schedule.PersonRef
	View         string // week, day or month
	Group        string // employee, position or location
	Filter       string // open, unpublished, overtime, pending: the KPI a click went through
	Anchor       string // the date the view is on, YYYY-MM-DD
	Prev, Next   string
	RangeLabel   string
	Days         []SchedDay
	SelectedDay  string
	Rows         []SchedRow
	Foot         []SchedFoot
	KPI          *schedule.Summary
	KPILabor     string
	KPIOvertime  string
	KPIHours     string
	Unpublished  int
	Templates    []string

	// The rail.
	TimeOffToDecide []*timeoff.Request
	Requests        []SchedRequest
	Availability    []SchedAvail
	NowIn           []SchedPunch
	NowLate         []SchedShift
	Flagged         []SchedPunch
	// Mine is the caller's own upcoming shifts, and Open the open shifts they could claim.
	Mine      []SchedShift
	Open      []SchedShift
	MyRequest []SchedRequest
	ClockedIn bool
	Message   string
	// WeekISO is the first day of the week the view starts on, for the forms that copy and publish.
	WeekISO string
	// RangeFrom and RangeTo are the window the publish button covers.
	RangeFrom, RangeTo string
	Unpublishable      int
	PayFrom, PayTo     string
	CanPayroll         bool

	// Section is the subscreen being drawn: schedule, shifts, positions, requests, availability, clock, approvals,
	// locations, settings or payroll. Each has its own address under /schedule.
	Section string
	// PersonID is whose schedule and time every subscreen shows; empty with Everyone set is the whole team. It is the
	// signed-in person unless a manager picked somebody else, and anybody who is not a manager only ever gets themselves.
	PersonID   string
	PersonName string
	Me         string
	Everyone   bool
	// Narrowed is a manager who picked one other person: the approvals queue then holds only what that person asked for.
	Narrowed bool
	// Picker is who a manager may pick, the signed-in person first. Empty for everybody else.
	Picker []schedule.PersonRef
	// Upcoming is the shown person's shifts in the next three weeks (everybody's when the whole team is shown).
	Upcoming []SchedShift
	// Swappable is the other people's published shifts the signed-in person could ask to swap for.
	Swappable []SchedShift
	// PersonAvail is the shown person's availability and time unavailable.
	PersonAvail []SchedAvail
	// Add is an add-a-shift form that was refused, with what was typed in it, so the screen draws it again with the reason and
	// nothing has to be picked a second time.
	Add *SchedAdd
}

// SchedAdd is the add-a-shift form as it was sent, and why it was refused.
type SchedAdd struct {
	Error                                                         string
	Date, Start, End, Break, Site, Position, Repeat, Every, Until string
	Notes                                                         string
	People                                                        []string
	Publish, Override                                             bool
}

// addFormFields are the add-a-shift form's own fields, carried to the screen that draws the form again.
var addFormFields = []string{"date", "start", "end", "break_minutes", "site_id", "position_id", "person_id", "repeat", "every_weeks", "repeat_until", "notes", "publish", "override"}

// shiftRefused sends a refused add-a-shift form back to the Shifts screen, where the form is always in view, with the reason and
// everything that was typed or picked. Showing only an error page lost the form, and the assignee with it.
func (s *Server) shiftRefused(w http.ResponseWriter, r *http.Request, msg string) {
	q := url.Values{"add_error": {msg}}
	for _, k := range []string{"site", "view", "group", "d", "filter", "person"} {
		if v := r.FormValue("keep_" + k); v != "" {
			q.Set(k, v)
		}
	}
	for _, k := range addFormFields {
		for _, v := range r.Form[k] {
			q.Add("add_"+k, v)
		}
	}
	http.Redirect(w, r, "/schedule/shifts?"+q.Encode(), http.StatusSeeOther)
}

type SchedDay struct {
	Date     string
	Label    string
	Short    string
	Today    bool
	Selected bool
}

type SchedShift struct {
	ID            string
	SiteID        string
	SiteName      string
	PositionID    string
	PositionName  string
	PositionColor string
	PersonID      string
	PersonName    string
	Notes         string
	BreakMinutes  int
	Status        string
	Open          bool
	Label         string // 8:00a to 4:00p
	Date          string
	Start         string // HH:MM, for the form
	End           string
	DayLabel      string
	Mine          bool
	Draft         bool
	HoursText     string
	// Series is true when this day belongs to a long-term (repeating) shift; Repeats says how, in words, and the first and last
	// day of the series on this person's row bound the date range a manager can remove.
	Series  bool
	Repeats string
}

type SchedCell struct {
	Date   string
	Shifts []SchedShift
	Hours  float64
	// Off is who is out on this day, from approved time off: "Out" on a person's own row, names on the month block.
	Off []string
}

type SchedRow struct {
	Key   string
	Name  string
	Hours string
	Open  bool
	Cells []SchedCell
}

type SchedFoot struct {
	Date  string
	Hours string
	Heads int
}

type SchedRequest struct {
	ID          string
	Kind        string
	KindLabel   string
	Requester   string
	RequesterID string
	Target      string
	Comment     string
	Status      string
	DeciderName string
	Decision    string
	Summary     string
	Other       string
	WarnText    []string
	Mine        bool
	// Decide is a pending request the signed-in person may approve or deny.
	Decide bool
}

type SchedPunch struct {
	EntryID    string
	PersonID   string
	Person     string
	Site       string
	Source     string
	Flagged    bool
	FlagReason string
	InLabel    string
	OutLabel   string
	Distance   string
}

func clock12(t time.Time) string {
	s := t.Format("3:04pm")
	s = strings.Replace(s, ":00", "", 1)
	return strings.TrimSuffix(s, "m")
}

func (s *Server) wantSchedule(w http.ResponseWriter, r *http.Request) bool {
	if s.schedule == nil {
		s.fail(w, r, http.StatusNotFound, "Scheduling is not switched on here.")
		return false
	}
	return true
}

func (s *Server) schedFail(w http.ResponseWriter, r *http.Request, err error) {
	var msg string
	status := http.StatusBadRequest
	switch {
	case errors.Is(err, schedule.ErrDenied):
		status, msg = http.StatusForbidden, "That is not something your account can do."
	case errors.Is(err, schedule.ErrNotFound):
		status, msg = http.StatusNotFound, "That could not be found."
	case errors.Is(err, schedule.ErrInvalid):
		msg = strings.TrimPrefix(err.Error(), "schedule: invalid request: ")
	case errors.Is(err, schedule.ErrNeedsOverride):
		status, msg = http.StatusConflict, "A certification this position needs has expired. Tick the override box to schedule it anyway; the override is logged."
	case errors.Is(err, schedule.ErrBlocked):
		status, msg = http.StatusConflict, "This location does not allow a punch from where you are."
	case errors.Is(err, schedule.ErrTooEarly):
		status, msg = http.StatusConflict, "It is too early to clock in for that shift."
	case errors.Is(err, schedule.ErrBadPIN):
		status, msg = http.StatusForbidden, "That PIN did not work."
	case errors.Is(err, schedule.ErrAlreadyRunning):
		status, msg = http.StatusConflict, "You are already clocked in."
	default:
		s.log.ErrorContext(r.Context(), "schedule", "error", err)
		status, msg = http.StatusInternalServerError, "That did not work. Try again."
	}
	s.fail(w, r, status, msg)
}

func (s *Server) schedBack(w http.ResponseWriter, r *http.Request, msg string) {
	q := url.Values{"done": {msg}}
	for _, k := range []string{"site", "view", "group", "d", "filter", "person"} {
		if v := r.FormValue("keep_" + k); v != "" {
			q.Set(k, v)
		}
	}
	// A form on a subscreen comes back to that subscreen, with the same person picked.
	path := "/schedule"
	if sec := r.FormValue("keep_section"); sec != "" && sec != "schedule" && schedSections[sec] {
		path += "/" + sec
	}
	http.Redirect(w, r, path+"?"+q.Encode(), http.StatusSeeOther)
}

func warnText(ws []schedule.Warning) string {
	parts := make([]string, 0, len(ws))
	for _, w := range ws {
		parts = append(parts, w.Message)
	}
	return strings.Join(parts, " ")
}

// schedSections are the subscreens of the tool, each at /schedule/<name> (the schedule itself is /schedule). A section
// that only a manager or an admin may open says so here; the page and the navigation read the same table.
var schedSections = map[string]bool{"schedule": true, "shifts": true, "positions": true, "requests": true, "availability": true,
	"clock": true, "approvals": true, "locations": true, "settings": true, "payroll": true}

// getSchedule draws the tool: the subscreen the address names, for the person the picker names.
func (s *Server) getSchedule(w http.ResponseWriter, r *http.Request) {
	if !s.wantSchedule(w, r) {
		return
	}
	section := strings.TrimPrefix(strings.TrimPrefix(r.URL.Path, "/schedule"), "/")
	if section == "" {
		section = "schedule"
	}
	if !schedSections[section] {
		s.fail(w, r, http.StatusNotFound, "That part of Schedule & Time does not exist.")
		return
	}
	id := auth.From(r.Context())
	ctx := r.Context()
	q := r.URL.Query()
	caps, err := s.schedule.Caps(ctx, id.OrgID, id.PrincipalID)
	if err != nil {
		s.schedFail(w, r, err)
		return
	}
	set, err := s.schedule.Settings(ctx, id.OrgID)
	if err != nil {
		s.schedFail(w, r, err)
		return
	}
	if (section == "positions" || section == "locations") && !caps.Manage || (section == "settings" || section == "payroll") && !caps.Admin {
		s.schedFail(w, r, schedule.ErrDenied)
		return
	}
	pg := &SchedulePage{Caps: caps, Settings: set, Message: q.Get("done"), CanPayroll: caps.Admin, Section: section, Me: id.PrincipalID, PersonID: id.PrincipalID}
	if pg.Sites, err = s.schedule.Sites(ctx, id.OrgID, id.PrincipalID); err != nil {
		s.schedFail(w, r, err)
		return
	}
	pg.Positions, _ = s.schedule.Positions(ctx, id.OrgID, false)
	if section == "locations" && caps.Manage {
		if pg.Companies, err = s.schedule.Companies(ctx, id.OrgID, id.PrincipalID); err != nil {
			s.schedFail(w, r, err)
			return
		}
		pg.AddOpen = q.Get("add") == "1"
	}
	pg.SiteID = q.Get("site")
	for i := range pg.Sites {
		if pg.Sites[i].ID == pg.SiteID {
			pg.Site = &pg.Sites[i]
		}
	}
	if pg.Site == nil {
		pg.SiteID = ""
		for i := range pg.Sites {
			if pg.Sites[i].Schedulable {
				pg.Site = &pg.Sites[i]
				break
			}
		}
	}
	tz := ""
	if pg.Site != nil {
		tz = pg.Site.Timezone
	}
	loc := time.UTC
	if tz != "" {
		if l, err := time.LoadLocation(tz); err == nil {
			loc = l
		}
	}
	pg.SiteTimezone = loc.String()

	pg.View = q.Get("view")
	if pg.View != "day" && pg.View != "month" {
		pg.View = "week"
	}
	pg.Group = q.Get("group")
	if pg.Group != "position" && pg.Group != "location" {
		pg.Group = "employee"
	}
	pg.Filter = q.Get("filter")
	now := time.Now().In(loc)
	anchor := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, loc)
	if d, err := time.ParseInLocation("2006-01-02", q.Get("d"), loc); err == nil {
		anchor = d
	}
	pg.Anchor = anchor.Format("2006-01-02")
	start, end := schedRange(pg.View, anchor, set.WeekStarts, loc)
	switch pg.View {
	case "day":
		pg.Prev, pg.Next = start.AddDate(0, 0, -1).Format("2006-01-02"), start.AddDate(0, 0, 1).Format("2006-01-02")
		pg.RangeLabel = start.Format("Monday, 2 January 2006")
	case "month":
		pg.Prev, pg.Next = start.AddDate(0, -1, 0).Format("2006-01-02"), start.AddDate(0, 1, 0).Format("2006-01-02")
		pg.RangeLabel = start.Format("January 2006")
	default:
		pg.Prev, pg.Next = start.AddDate(0, 0, -7).Format("2006-01-02"), start.AddDate(0, 0, 7).Format("2006-01-02")
		pg.RangeLabel = start.Format("2 Jan") + " to " + end.AddDate(0, 0, -1).Format("2 Jan 2006")
	}
	if msg := q.Get("add_error"); msg != "" && caps.Manage {
		pg.Add = &SchedAdd{Error: msg, Date: q.Get("add_date"), Start: q.Get("add_start"), End: q.Get("add_end"), Break: q.Get("add_break_minutes"),
			Site: q.Get("add_site_id"), Position: q.Get("add_position_id"), Repeat: q.Get("add_repeat"), Every: q.Get("add_every_weeks"),
			Until: q.Get("add_repeat_until"), Notes: q.Get("add_notes"), People: q["add_person_id"], Publish: q.Get("add_publish") != "", Override: q.Get("add_override") != ""}
	}
	pg.WeekISO = WeekStartISO(anchor, set.WeekStarts, loc)
	pg.RangeFrom, pg.RangeTo = start.Format("2006-01-02"), end.Format("2006-01-02")
	pg.PayFrom, pg.PayTo = start.Format("2006-01-02"), end.AddDate(0, 0, -1).Format("2006-01-02")
	sel := anchor
	pg.SelectedDay = sel.Format("2006-01-02")
	for d := start; d.Before(end); d = d.AddDate(0, 0, 1) {
		pg.Days = append(pg.Days, SchedDay{Date: d.Format("2006-01-02"), Label: d.Format("Mon 2"), Short: d.Format("Mon"),
			Today: d.Format("2006-01-02") == now.Format("2006-01-02"), Selected: d.Format("2006-01-02") == pg.SelectedDay})
	}

	if caps.Manage {
		if pg.People, err = s.schedule.People(ctx, id.OrgID, id.PrincipalID); err != nil {
			s.schedFail(w, r, err)
			return
		}
		// The picker: the signed-in manager first, then everybody they manage. A person who is not on the list is not pickable.
		pg.Picker = []schedule.PersonRef{{ID: id.PrincipalID}}
		known := map[string]bool{id.PrincipalID: true}
		for _, p := range pg.People {
			if p.ID == id.PrincipalID {
				pg.Picker[0] = p
				continue
			}
			known[p.ID] = true
			pg.Picker = append(pg.Picker, p)
		}
		switch pick := q.Get("person"); {
		case pick == "all" || pick == "":
			// The main view is everybody's assigned schedule; a person is shown only when somebody is picked.
			pg.PersonID, pg.Everyone = "", true
		case pick == "me":
			pg.PersonID = id.PrincipalID
		case pick != "" && known[pick]:
			pg.PersonID = pick
			pg.Narrowed = pick != id.PrincipalID
		}
		for _, p := range pg.Picker {
			if p.ID == pg.PersonID {
				pg.PersonName = p.Name
			}
		}
	}
	// A manager's grid is the person they picked. Everybody else keeps the grid their organization's settings give them
	// (their own shifts, or everybody's published ones when employees see all), so nothing they could see is taken away.
	gridPerson := ""
	if caps.Manage {
		gridPerson = pg.PersonID
	}
	shifts, err := s.schedule.Shifts(ctx, id.OrgID, id.PrincipalID, schedule.ShiftFilter{From: start, To: end, SiteID: pg.SiteID, PersonID: gridPerson, Unpublished: caps.Manage})
	if err != nil {
		s.schedFail(w, r, err)
		return
	}
	if caps.Manage {
		pg.Templates, _ = s.schedule.Templates(ctx, id.OrgID, id.PrincipalID)
		if pg.KPI, err = s.schedule.Summary(ctx, id.OrgID, id.PrincipalID, start, end); err == nil {
			pg.KPIHours = fmt.Sprintf("%.1f", pg.KPI.ScheduledHours)
			pg.KPIOvertime = fmt.Sprintf("%.1f", pg.KPI.OvertimeHours)
			if caps.Admin {
				pg.KPILabor = fmt.Sprintf("%.2f", float64(pg.KPI.LaborCents)/100)
			}
			pg.Unpublished = pg.KPI.Unpublished
		}
		pg.Unpublishable = pg.Unpublished
	}
	pg.build(shifts, id.PrincipalID, loc, start, end)
	if offs, oerr := s.schedule.ApprovedOff(ctx, id.OrgID, start, end); oerr == nil {
		pg.markOff(offs)
	} else {
		s.log.WarnContext(ctx, "schedule: approved time off", "error", oerr)
	}

	// The rail: time off, swaps, drops and claims, and availability, for whoever decides them.
	if s.timeoff != nil {
		pg.TimeOffToDecide, _ = s.timeoff.ToDecide(ctx, id.OrgID, id.PrincipalID)
		var pend []*timeoff.Request
		for _, t := range pg.TimeOffToDecide {
			if t.Status == "pending" {
				pend = append(pend, t)
			}
		}
		pg.TimeOffToDecide = pend
	}
	// Requests: the pending ones the signed-in person decides (the queue), and the ones that belong to the person shown.
	decide := map[string]bool{}
	var queue []schedule.Request
	if reqs, err := s.schedule.Requests(ctx, id.OrgID, id.PrincipalID, "decide"); err == nil {
		queue = reqs
		for _, x := range reqs {
			if x.Status == "pending" {
				decide[x.ID] = true
			}
			if x.Status == "pending" && pg.Section == "approvals" {
				sr := schedRequest(x, loc, id.PrincipalID)
				sr.Decide = true
				pg.Requests = append(pg.Requests, sr)
			}
		}
	}
	seen := map[string]bool{}
	add := func(x schedule.Request) {
		if seen[x.ID] {
			return
		}
		seen[x.ID] = true
		sr := schedRequest(x, loc, id.PrincipalID)
		sr.Decide = decide[x.ID]
		pg.MyRequest = append(pg.MyRequest, sr)
	}
	if mine, err := s.schedule.Requests(ctx, id.OrgID, id.PrincipalID, "mine"); err == nil && (pg.Everyone || pg.PersonID == id.PrincipalID) {
		for _, x := range mine {
			add(x)
		}
	}
	for _, x := range queue {
		if pg.Everyone || x.RequesterID == pg.PersonID || (pg.PersonID != id.PrincipalID && x.TargetID == pg.PersonID) {
			add(x)
		}
	}
	days := []string{"Sunday", "Monday", "Tuesday", "Wednesday", "Thursday", "Friday", "Saturday"}
	pendingAvail := map[string]bool{}
	if av, err := s.schedule.Availabilities(ctx, id.OrgID, id.PrincipalID, "", true); err == nil {
		for _, a := range av {
			pendingAvail[a.ID] = true
			pg.Availability = append(pg.Availability, SchedAvail{ID: a.ID, PersonID: a.PersonID, Person: a.Person, Text: availText(a, days), Status: a.Status, Pending: true, Decide: true})
		}
	}
	// The shown person's availability. For the whole team it is every manageable person's.
	if pg.Section == "availability" {
		who := []string{pg.PersonID}
		if pg.Everyone {
			who = who[:0]
			for _, p := range pg.Picker {
				who = append(who, p.ID)
			}
		}
		for _, pid := range who {
			av, err := s.schedule.Availabilities(ctx, id.OrgID, id.PrincipalID, pid, false)
			if err != nil {
				continue
			}
			for _, a := range av {
				pg.PersonAvail = append(pg.PersonAvail, SchedAvail{ID: a.ID, PersonID: a.PersonID, Person: a.Person, Text: availText(a, days), Status: a.Status, Pending: a.Status == "pending", Decide: pendingAvail[a.ID]})
			}
		}
	}
	if now, err := s.schedule.ClockNow(ctx, id.OrgID, id.PrincipalID); err == nil {
		for _, p := range now.ClockedIn {
			if p.PersonID == id.PrincipalID {
				pg.ClockedIn = true
			}
			if pg.Everyone || p.PersonID == pg.PersonID || !caps.Manage {
				pg.NowIn = append(pg.NowIn, schedPunch(p, loc))
			}
		}
		for _, p := range now.Flagged {
			if pg.Everyone || pg.Section == "approvals" || p.PersonID == pg.PersonID || !caps.Manage {
				pg.Flagged = append(pg.Flagged, schedPunch(p, loc))
			}
		}
		for _, sh := range now.Late {
			if pg.Everyone || sh.PersonID == pg.PersonID {
				pg.NowLate = append(pg.NowLate, schedShift(sh, id.PrincipalID, loc))
			}
		}
	}
	if pg.Narrowed {
		keep := pg.TimeOffToDecide[:0:0]
		for _, t := range pg.TimeOffToDecide {
			if t.RequesterID == pg.PersonID {
				keep = append(keep, t)
			}
		}
		pg.TimeOffToDecide = keep
		reqs := pg.Requests[:0:0]
		for _, x := range pg.Requests {
			if x.RequesterID == pg.PersonID {
				reqs = append(reqs, x)
			}
		}
		pg.Requests = reqs
		av := pg.Availability[:0:0]
		for _, x := range pg.Availability {
			if x.PersonID == pg.PersonID {
				av = append(av, x)
			}
		}
		pg.Availability = av
		fl := pg.Flagged[:0:0]
		for _, x := range pg.Flagged {
			if x.PersonID == pg.PersonID {
				fl = append(fl, x)
			}
		}
		pg.Flagged = fl
	}
	// The next three weeks: the signed-in person's own shifts (for giving away and swapping), the shown person's, the open
	// ones anybody could claim, and the others' published shifts a swap could ask for.
	upcoming, err := s.schedule.Shifts(ctx, id.OrgID, id.PrincipalID, schedule.ShiftFilter{From: time.Now(), To: time.Now().AddDate(0, 0, 21), Unpublished: caps.Manage})
	if err == nil {
		for _, sh := range upcoming {
			x := schedShift(sh, id.PrincipalID, loc)
			switch {
			case sh.Open():
				if sh.PublishedAt != nil || caps.Manage {
					pg.Open = append(pg.Open, x)
				}
			default:
				if sh.PersonID == id.PrincipalID {
					pg.Mine = append(pg.Mine, x)
				} else if sh.PublishedAt != nil {
					pg.Swappable = append(pg.Swappable, x)
				}
			}
			if !sh.Open() && (pg.Everyone || sh.PersonID == pg.PersonID) {
				pg.Upcoming = append(pg.Upcoming, x)
			}
		}
	}
	s.render(w, r, "schedule", page{Title: "Schedule & Time", Schedule: pg})
}

// WeekStartISO is the first day of the week holding t, as a date string.
func WeekStartISO(t time.Time, weekStarts int, loc *time.Location) string {
	return schedule.WeekStart(t, weekStarts, loc).Format("2006-01-02")
}

func schedRange(view string, anchor time.Time, weekStarts int, loc *time.Location) (time.Time, time.Time) {
	switch view {
	case "day":
		return anchor, anchor.AddDate(0, 0, 1)
	case "month":
		first := time.Date(anchor.Year(), anchor.Month(), 1, 0, 0, 0, 0, loc)
		s := schedule.WeekStart(first, weekStarts, loc)
		lastDay := time.Date(anchor.Year(), anchor.Month()+1, 0, 0, 0, 0, 0, loc)
		e := schedule.WeekStart(lastDay, weekStarts, loc).AddDate(0, 0, 7)
		return s, e
	default:
		s := schedule.WeekStart(anchor, weekStarts, loc)
		return s, s.AddDate(0, 0, 7)
	}
}

func schedShift(sh schedule.Shift, me string, loc *time.Location) SchedShift {
	st, en := sh.StartsAt.In(loc), sh.EndsAt.In(loc)
	return SchedShift{ID: sh.ID, SiteID: sh.SiteID, SiteName: sh.SiteName, PositionID: sh.PositionID, PositionName: sh.PositionName,
		PositionColor: sh.PositionColor, PersonID: sh.PersonID, PersonName: sh.PersonName, Notes: sh.Notes, BreakMinutes: sh.BreakMinutes,
		Status: sh.Status, Open: sh.Open(), Date: st.Format("2006-01-02"), Start: st.Format("15:04"), End: en.Format("15:04"),
		Label: clock12(st) + " to " + clock12(en), DayLabel: st.Format("Mon 2 Jan"), Mine: sh.PersonID == me, Draft: sh.PublishedAt == nil,
		HoursText: strconv.FormatFloat(sh.Hours(), 'f', -1, 64) + " h", Series: sh.SeriesID != "", Repeats: repeatWords(sh.RepeatRule)}
}

// repeatWords says a stored repeat rule in plain words: "weekdays:until:2027-04-02" is "Every weekday until 2 Apr 2027".
func repeatWords(rule string) string {
	parts := strings.Split(rule, ":")
	until := func(v string) string {
		if t, err := time.Parse("2006-01-02", v); err == nil {
			return " until " + t.Format("2 Jan 2006")
		}
		return ""
	}
	switch {
	case len(parts) == 3 && parts[0] == "weekdays":
		return "Every weekday" + until(parts[2])
	case len(parts) == 4 && parts[0] == "weeks":
		n, _ := strconv.Atoi(parts[1])
		if n <= 1 {
			return "Every week" + until(parts[3])
		}
		return "Every " + strconv.Itoa(n) + " weeks" + until(parts[3])
	}
	return ""
}

func schedRequest(x schedule.Request, loc *time.Location, me string) SchedRequest {
	out := SchedRequest{ID: x.ID, Kind: x.Kind, Requester: x.Requester, RequesterID: x.RequesterID, Target: x.Target, Comment: x.Comment,
		Status: x.Status, DeciderName: x.DeciderName, Decision: x.DecisionNote, Mine: x.RequesterID == me}
	switch x.Kind {
	case "swap":
		out.KindLabel = "Swap"
	case "drop":
		out.KindLabel = "Give away"
	default:
		out.KindLabel = "Claim"
	}
	if x.Shift != nil {
		s := schedShift(*x.Shift, me, loc)
		out.Summary = s.DayLabel + ", " + s.Label + " at " + s.SiteName
		if s.PositionName != "" {
			out.Summary += " (" + s.PositionName + ")"
		}
	}
	if x.OtherShift != nil {
		o := schedShift(*x.OtherShift, me, loc)
		out.Other = x.Target + ": " + o.DayLabel + ", " + o.Label
	}
	for _, w := range x.Warnings {
		out.WarnText = append(out.WarnText, w.Message)
	}
	return out
}

func schedPunch(p schedule.Punch, loc *time.Location) SchedPunch {
	x := SchedPunch{EntryID: p.EntryID, PersonID: p.PersonID, Person: p.Person, Site: p.Site, Source: p.Source, Flagged: p.Flagged,
		FlagReason: p.FlagReason, InLabel: p.In.In(loc).Format("Mon 2 Jan, 3:04pm")}
	if p.Out != nil {
		x.OutLabel = p.Out.In(loc).Format("3:04pm")
	}
	if p.DistanceM != nil {
		x.Distance = strconv.FormatFloat(*p.DistanceM, 'f', 0, 64) + " m from the center"
	}
	return x
}

// build lays the shifts out in rows and cells for the view, applying the KPI filter.
func (pg *SchedulePage) build(shifts []schedule.Shift, me string, loc *time.Location, start, end time.Time) {
	// Overtime people, for the overtime filter.
	var over map[string]bool
	if pg.Filter == "overtime" {
		over = map[string]bool{}
		spans := map[string][]schedule.Span{}
		for _, sh := range shifts {
			if sh.PersonID != "" {
				spans[sh.PersonID] = append(spans[sh.PersonID], schedule.Span{Start: sh.StartsAt, End: sh.EndsAt, Break: sh.BreakMinutes})
			}
		}
		for p, sp := range spans {
			if _, o := schedule.Overtime(sp, float64(pg.Settings.OvertimeHours), pg.Settings.WeekStarts, loc); o > 0 {
				over[p] = true
			}
		}
	}
	keep := func(sh schedule.Shift) bool {
		switch pg.Filter {
		case "open":
			return sh.Open()
		case "unpublished":
			return sh.PublishedAt == nil
		case "overtime":
			return over[sh.PersonID]
		}
		return true
	}
	rowsBy := map[string]*SchedRow{}
	var order []string
	dayIdx := map[string]int{}
	for i, d := range pg.Days {
		dayIdx[d.Date] = i
	}
	newRow := func(k, name string, open bool) *SchedRow {
		r := &SchedRow{Key: k, Name: name, Open: open, Cells: make([]SchedCell, len(pg.Days))}
		for i, d := range pg.Days {
			r.Cells[i].Date = d.Date
		}
		return r
	}
	rowsBy["open"] = newRow("open", "Open shifts", true)
	// Month view is one block of days, whatever the grouping.
	monthly := pg.View == "month"
	heads := make([]map[string]bool, len(pg.Days))
	hours := make([]float64, len(pg.Days))
	for i := range heads {
		heads[i] = map[string]bool{}
	}
	if !monthly && pg.Group == "employee" {
		for _, p := range pg.People {
			rowsBy["e:"+p.ID] = newRow("e:"+p.ID, p.Name, false)
			order = append(order, "e:"+p.ID)
		}
	}
	if !monthly && pg.Group == "position" {
		for _, p := range pg.Positions {
			rowsBy["p:"+p.ID] = newRow("p:"+p.ID, p.Name, false)
			order = append(order, "p:"+p.ID)
		}
		rowsBy["p:"] = newRow("p:", "No position", false)
		order = append(order, "p:")
	}
	if !monthly && pg.Group == "location" {
		for _, x := range pg.Sites {
			if x.Schedulable {
				rowsBy["l:"+x.ID] = newRow("l:"+x.ID, x.Name, false)
				order = append(order, "l:"+x.ID)
			}
		}
	}
	if monthly {
		rowsBy["all"] = newRow("all", "Everyone", false)
		order = append(order, "all")
	}
	for _, sh := range shifts {
		if !keep(sh) {
			continue
		}
		x := schedShift(sh, me, loc)
		i, ok := dayIdx[x.Date]
		if !ok {
			continue
		}
		var k string
		switch {
		case monthly:
			k = "all"
		case sh.Open():
			k = "open"
		case pg.Group == "position":
			k = "p:" + sh.PositionID
		case pg.Group == "location":
			k = "l:" + sh.SiteID
		default:
			k = "e:" + sh.PersonID
		}
		row := rowsBy[k]
		if row == nil {
			// A person not on the picker list (hidden, or archived) still shows where they are scheduled.
			row = newRow(k, sh.PersonName, false)
			rowsBy[k] = row
			order = append(order, k)
		}
		row.Cells[i].Shifts = append(row.Cells[i].Shifts, x)
		if !sh.Open() {
			row.Cells[i].Hours += sh.Hours()
			hours[i] += sh.Hours()
			heads[i][sh.PersonID] = true
		}
	}
	if !monthly {
		pg.Rows = append(pg.Rows, *rowsBy["open"])
	}
	for _, k := range order {
		r := rowsBy[k]
		var h float64
		for _, c := range r.Cells {
			h += c.Hours
		}
		r.Hours = strconv.FormatFloat(h, 'f', 1, 64)
		if h == 0 && pg.Filter != "" && !hasShifts(r) {
			continue
		}
		pg.Rows = append(pg.Rows, *r)
	}
	for i, d := range pg.Days {
		pg.Foot = append(pg.Foot, SchedFoot{Date: d.Date, Hours: strconv.FormatFloat(hours[i], 'f', 1, 64), Heads: len(heads[i])})
	}
}

// markOff puts approved time off on the grid: the same time off Time off and the calendars show, wherever it is kept.
func (pg *SchedulePage) markOff(offs []schedule.Off) {
	names := map[string]string{}
	for _, p := range pg.People {
		names[p.ID] = p.Name
	}
	for ri := range pg.Rows {
		row := &pg.Rows[ri]
		if row.Open {
			continue
		}
		for ci := range row.Cells {
			day, err := time.Parse("2006-01-02", row.Cells[ci].Date)
			if err != nil {
				continue
			}
			for _, o := range offs {
				if day.Before(o.StartsOn) || day.After(o.EndsOn) {
					continue
				}
				switch {
				case row.Key == "e:"+o.PersonID:
					row.Cells[ci].Off = []string{"Out"}
				case strings.HasPrefix(row.Key, "e:"):
				case names[o.PersonID] != "" && row.Key == "all":
					row.Cells[ci].Off = append(row.Cells[ci].Off, names[o.PersonID])
				}
			}
		}
	}
}

func hasShifts(r *SchedRow) bool {
	for _, c := range r.Cells {
		if len(c.Shifts) > 0 {
			return true
		}
	}
	return false
}

// ---- shift forms ---------------------------------------------------------------

// formLocation is the clock a form's times are written in: the location's own.
func (s *Server) formLocation(ctx context.Context, orgID, actorID, siteID string) *time.Location {
	sites, err := s.schedule.Sites(ctx, orgID, actorID)
	if err == nil {
		for _, x := range sites {
			if x.ID == siteID && x.Timezone != "" {
				if l, err := time.LoadLocation(x.Timezone); err == nil {
					return l
				}
			}
		}
	}
	return time.UTC
}

func parseLocal(date, clock string, loc *time.Location) (time.Time, error) {
	return time.ParseInLocation("2006-01-02 15:04", strings.TrimSpace(date)+" "+strings.TrimSpace(clock), loc)
}

func (s *Server) postScheduleShift(w http.ResponseWriter, r *http.Request) {
	if !s.wantSchedule(w, r) {
		return
	}
	id := auth.From(r.Context())
	if err := r.ParseForm(); err != nil {
		s.fail(w, r, http.StatusBadRequest, "malformed form")
		return
	}
	loc := s.formLocation(r.Context(), id.OrgID, id.PrincipalID, r.FormValue("site_id"))
	st, err1 := parseLocal(r.FormValue("date"), r.FormValue("start"), loc)
	en, err2 := parseLocal(r.FormValue("date"), r.FormValue("end"), loc)
	if err1 != nil || err2 != nil {
		s.shiftRefused(w, r, "Give the date and the start and end times.")
		return
	}
	if !en.After(st) {
		en = en.AddDate(0, 0, 1) // an overnight shift ends the next morning
	}
	brk, _ := strconv.Atoi(r.FormValue("break_minutes"))
	every, _ := strconv.Atoi(r.FormValue("every_weeks"))
	until, _ := time.ParseInLocation("2006-01-02", r.FormValue("repeat_until"), loc)
	p := schedule.ShiftParams{SiteID: r.FormValue("site_id"), PositionID: r.FormValue("position_id"), PersonIDs: r.Form["person_id"], StartsAt: st, EndsAt: en,
		BreakMinutes: brk, Notes: r.FormValue("notes"), Repeat: r.FormValue("repeat"), EveryWeeks: every, RepeatUntil: until,
		Publish: r.FormValue("publish") != "", Override: r.FormValue("override") != "", OverrideNote: r.FormValue("override_note"),
		Template: r.FormValue("template")}
	made, warns, err := s.schedule.CreateShifts(r.Context(), id.OrgID, id.PrincipalID, p)
	if err != nil {
		switch {
		case errors.Is(err, schedule.ErrNeedsOverride) && len(warns) > 0:
			s.shiftRefused(w, r, warnText(warns)+" Tick the override box to schedule it anyway; the override is logged.")
		case errors.Is(err, schedule.ErrInvalid):
			s.shiftRefused(w, r, strings.TrimPrefix(err.Error(), "schedule: invalid request: "))
		default:
			s.schedFail(w, r, err)
		}
		return
	}
	msg := fmt.Sprintf("%d shift%s added.", len(made), sPlural(len(made)))
	if len(warns) > 0 {
		msg += " Heads up: " + warnText(warns)
	}
	s.schedBack(w, r, msg)
}

func sPlural(n int) string {
	if n == 1 {
		return ""
	}
	return "s"
}

func (s *Server) postScheduleShiftChange(w http.ResponseWriter, r *http.Request) {
	if !s.wantSchedule(w, r) {
		return
	}
	id := auth.From(r.Context())
	if err := r.ParseForm(); err != nil {
		s.fail(w, r, http.StatusBadRequest, "malformed form")
		return
	}
	site := r.FormValue("site_id")
	loc := s.formLocation(r.Context(), id.OrgID, id.PrincipalID, site)
	c := schedule.ShiftChange{Override: r.FormValue("override") != "", OverrideNote: r.FormValue("override_note")}
	if r.FormValue("date") != "" {
		st, e1 := parseLocal(r.FormValue("date"), r.FormValue("start"), loc)
		en, e2 := parseLocal(r.FormValue("date"), r.FormValue("end"), loc)
		if e1 != nil || e2 != nil {
			s.fail(w, r, http.StatusBadRequest, "Give the date and the start and end times.")
			return
		}
		if !en.After(st) {
			en = en.AddDate(0, 0, 1)
		}
		c.StartsAt, c.EndsAt = &st, &en
	}
	if site != "" {
		c.SiteID = &site
	}
	if v, ok := r.Form["position_id"]; ok && len(v) > 0 {
		c.PositionID = &v[0]
	}
	if v, ok := r.Form["person_id"]; ok && len(v) > 0 {
		c.PersonID = &v[0]
	}
	if v := r.FormValue("break_minutes"); v != "" {
		n, _ := strconv.Atoi(v)
		c.BreakMinutes = &n
	}
	if _, ok := r.Form["notes"]; ok {
		n := r.FormValue("notes")
		c.Notes = &n
	}
	_, warns, err := s.schedule.ChangeShift(r.Context(), id.OrgID, id.PrincipalID, r.PathValue("id"), c)
	if err != nil {
		if errors.Is(err, schedule.ErrNeedsOverride) && len(warns) > 0 {
			s.fail(w, r, http.StatusConflict, warnText(warns)+" Tick the override box to schedule it anyway; the override is logged.")
			return
		}
		s.schedFail(w, r, err)
		return
	}
	msg := "Shift changed."
	if len(warns) > 0 {
		msg += " Heads up: " + warnText(warns)
	}
	s.schedBack(w, r, msg)
}

func (s *Server) postScheduleShiftArchive(w http.ResponseWriter, r *http.Request) {
	if !s.wantSchedule(w, r) {
		return
	}
	id := auth.From(r.Context())
	if err := r.ParseForm(); err != nil {
		s.fail(w, r, http.StatusBadRequest, "malformed form")
		return
	}
	archive := r.FormValue("restore") == ""
	rm := schedule.Removal{Scope: r.FormValue("scope")}
	if rm.Scope == schedule.RemoveRange {
		from, e1 := time.Parse("2006-01-02", r.FormValue("from"))
		to, e2 := time.Parse("2006-01-02", r.FormValue("to"))
		if e1 != nil || e2 != nil {
			s.fail(w, r, http.StatusBadRequest, "Pick the first and last day to remove.")
			return
		}
		rm.From, rm.To = from, to
	}
	n, err := s.schedule.ArchiveShifts(r.Context(), id.OrgID, id.PrincipalID, r.PathValue("id"), archive, rm)
	if err != nil {
		s.schedFail(w, r, err)
		return
	}
	days := "1 day"
	if n != 1 {
		days = strconv.Itoa(n) + " days"
	}
	if archive {
		s.schedBack(w, r, "Removed "+days+" from the schedule. They can be restored from the archive.")
		return
	}
	s.schedBack(w, r, "Restored "+days+".")
}

func (s *Server) postScheduleShiftRespond(w http.ResponseWriter, r *http.Request) {
	if !s.wantSchedule(w, r) {
		return
	}
	id := auth.From(r.Context())
	if err := r.ParseForm(); err != nil {
		s.fail(w, r, http.StatusBadRequest, "malformed form")
		return
	}
	confirm := r.FormValue("confirm") == "1"
	if err := s.schedule.Respond(r.Context(), id.OrgID, id.PrincipalID, r.PathValue("id"), confirm); err != nil {
		s.schedFail(w, r, err)
		return
	}
	if confirm {
		s.schedBack(w, r, "Shift confirmed.")
		return
	}
	s.schedBack(w, r, "Shift declined. Your manager has been told.")
}

func (s *Server) postSchedulePublish(w http.ResponseWriter, r *http.Request) {
	if !s.wantSchedule(w, r) {
		return
	}
	id := auth.From(r.Context())
	if err := r.ParseForm(); err != nil {
		s.fail(w, r, http.StatusBadRequest, "malformed form")
		return
	}
	loc := s.formLocation(r.Context(), id.OrgID, id.PrincipalID, r.FormValue("site"))
	f, e1 := time.ParseInLocation("2006-01-02", r.FormValue("from"), loc)
	t, e2 := time.ParseInLocation("2006-01-02", r.FormValue("to"), loc)
	if e1 != nil || e2 != nil {
		s.fail(w, r, http.StatusBadRequest, "Choose the dates to publish.")
		return
	}
	n, err := s.schedule.Publish(r.Context(), id.OrgID, id.PrincipalID, f, t, r.FormValue("site"))
	if err != nil {
		s.schedFail(w, r, err)
		return
	}
	s.schedBack(w, r, fmt.Sprintf("Published %d shift%s. The people on them have been told and the shifts are on their calendars.", n, sPlural(n)))
}

func (s *Server) postScheduleCopyWeek(w http.ResponseWriter, r *http.Request) {
	if !s.wantSchedule(w, r) {
		return
	}
	id := auth.From(r.Context())
	if err := r.ParseForm(); err != nil {
		s.fail(w, r, http.StatusBadRequest, "malformed form")
		return
	}
	loc := s.formLocation(r.Context(), id.OrgID, id.PrincipalID, r.FormValue("site"))
	f, e1 := time.ParseInLocation("2006-01-02", r.FormValue("from"), loc)
	t, e2 := time.ParseInLocation("2006-01-02", r.FormValue("to"), loc)
	if e1 != nil || e2 != nil {
		s.fail(w, r, http.StatusBadRequest, "Choose the two weeks.")
		return
	}
	n, err := s.schedule.CopyWeek(r.Context(), id.OrgID, id.PrincipalID, f, t, r.FormValue("site"))
	if err != nil {
		s.schedFail(w, r, err)
		return
	}
	s.schedBack(w, r, fmt.Sprintf("Copied %d shift%s. They are unpublished until you publish.", n, sPlural(n)))
}

func (s *Server) postScheduleTemplate(w http.ResponseWriter, r *http.Request) {
	if !s.wantSchedule(w, r) {
		return
	}
	id := auth.From(r.Context())
	if err := r.ParseForm(); err != nil {
		s.fail(w, r, http.StatusBadRequest, "malformed form")
		return
	}
	loc := s.formLocation(r.Context(), id.OrgID, id.PrincipalID, r.FormValue("site"))
	ws, err := time.ParseInLocation("2006-01-02", r.FormValue("week"), loc)
	if err != nil {
		s.fail(w, r, http.StatusBadRequest, "Choose the week.")
		return
	}
	if name := strings.TrimSpace(r.FormValue("save_as")); name != "" {
		n, err := s.schedule.SaveWeekTemplate(r.Context(), id.OrgID, id.PrincipalID, name, ws, r.FormValue("site"))
		if err != nil {
			s.schedFail(w, r, err)
			return
		}
		s.schedBack(w, r, fmt.Sprintf("Saved %d shift%s as the template %q.", n, sPlural(n), name))
		return
	}
	n, err := s.schedule.ApplyTemplate(r.Context(), id.OrgID, id.PrincipalID, r.FormValue("apply"), ws)
	if err != nil {
		s.schedFail(w, r, err)
		return
	}
	s.schedBack(w, r, fmt.Sprintf("Laid down %d shift%s from the template. They are unpublished until you publish.", n, sPlural(n)))
}

// ---- requests, availability, positions, locations, settings ---------------------

func (s *Server) postScheduleAsk(w http.ResponseWriter, r *http.Request) {
	if !s.wantSchedule(w, r) {
		return
	}
	id := auth.From(r.Context())
	if err := r.ParseForm(); err != nil {
		s.fail(w, r, http.StatusBadRequest, "malformed form")
		return
	}
	_, err := s.schedule.Ask(r.Context(), id.OrgID, id.PrincipalID, schedule.RequestParams{Kind: r.FormValue("kind"), ShiftID: r.FormValue("shift_id"),
		OtherShiftID: r.FormValue("other_shift_id"), Comment: r.FormValue("comment")})
	if err != nil {
		s.schedFail(w, r, err)
		return
	}
	s.schedBack(w, r, "Request sent. Your manager decides it; nothing changes until they do.")
}

func (s *Server) postScheduleDecide(w http.ResponseWriter, r *http.Request) {
	if !s.wantSchedule(w, r) {
		return
	}
	id := auth.From(r.Context())
	if err := r.ParseForm(); err != nil {
		s.fail(w, r, http.StatusBadRequest, "malformed form")
		return
	}
	approve := r.FormValue("approve") == "1"
	_, warns, err := s.schedule.Decide(r.Context(), id.OrgID, id.PrincipalID, r.PathValue("id"), approve, r.FormValue("note"))
	if err != nil {
		s.schedFail(w, r, err)
		return
	}
	msg := "Denied."
	if approve {
		msg = "Approved. The shifts are updated."
		if len(warns) > 0 {
			msg += " Heads up: " + warnText(warns)
		}
	}
	s.schedBack(w, r, msg)
}

func (s *Server) postScheduleCancelRequest(w http.ResponseWriter, r *http.Request) {
	if !s.wantSchedule(w, r) {
		return
	}
	id := auth.From(r.Context())
	if err := s.schedule.CancelRequest(r.Context(), id.OrgID, id.PrincipalID, r.PathValue("id")); err != nil {
		s.schedFail(w, r, err)
		return
	}
	s.schedBack(w, r, "Request withdrawn.")
}

func schedMinutes(v string) *int {
	v = strings.TrimSpace(v)
	if v == "" {
		return nil
	}
	t, err := time.Parse("15:04", v)
	if err != nil {
		return nil
	}
	n := t.Hour()*60 + t.Minute()
	return &n
}

func (s *Server) postScheduleAvailability(w http.ResponseWriter, r *http.Request) {
	if !s.wantSchedule(w, r) {
		return
	}
	id := auth.From(r.Context())
	if err := r.ParseForm(); err != nil {
		s.fail(w, r, http.StatusBadRequest, "malformed form")
		return
	}
	p := schedule.AvailabilityParams{Available: r.FormValue("available") == "1", StartsMin: schedMinutes(r.FormValue("from_time")), EndsMin: schedMinutes(r.FormValue("to_time"))}
	if p.EndsMin != nil && *p.EndsMin == 0 {
		m := 1440
		p.EndsMin = &m
	}
	if wd := r.FormValue("weekday"); wd != "" {
		n, err := strconv.Atoi(wd)
		if err != nil {
			s.fail(w, r, http.StatusBadRequest, "Choose a day of the week.")
			return
		}
		p.Weekday = &n
	} else {
		a, e1 := time.Parse("2006-01-02", r.FormValue("starts_on"))
		b, e2 := time.Parse("2006-01-02", r.FormValue("ends_on"))
		if e1 != nil || e2 != nil {
			s.fail(w, r, http.StatusBadRequest, "Choose a day of the week, or the first and last dates.")
			return
		}
		p.StartsOn, p.EndsOn = &a, &b
	}
	if _, err := s.schedule.SetAvailability(r.Context(), id.OrgID, id.PrincipalID, r.FormValue("person_id"), p); err != nil {
		s.schedFail(w, r, err)
		return
	}
	if back := r.FormValue("back"); back != "" && strings.HasPrefix(back, "/") && !strings.HasPrefix(back, "//") {
		http.Redirect(w, r, back, http.StatusSeeOther)
		return
	}
	s.schedBack(w, r, "Saved. Your manager approves availability changes.")
}

func (s *Server) postScheduleAvailabilityDecide(w http.ResponseWriter, r *http.Request) {
	if !s.wantSchedule(w, r) {
		return
	}
	id := auth.From(r.Context())
	if err := r.ParseForm(); err != nil {
		s.fail(w, r, http.StatusBadRequest, "malformed form")
		return
	}
	if r.FormValue("remove") != "" {
		if err := s.schedule.ArchiveAvailability(r.Context(), id.OrgID, id.PrincipalID, r.PathValue("id")); err != nil {
			s.schedFail(w, r, err)
			return
		}
	} else if err := s.schedule.DecideAvailability(r.Context(), id.OrgID, id.PrincipalID, r.PathValue("id"), r.FormValue("approve") == "1"); err != nil {
		s.schedFail(w, r, err)
		return
	}
	if back := r.FormValue("back"); back != "" && strings.HasPrefix(back, "/") && !strings.HasPrefix(back, "//") {
		http.Redirect(w, r, back, http.StatusSeeOther)
		return
	}
	s.schedBack(w, r, "Done.")
}

func (s *Server) postSchedulePosition(w http.ResponseWriter, r *http.Request) {
	if !s.wantSchedule(w, r) {
		return
	}
	id := auth.From(r.Context())
	if err := r.ParseForm(); err != nil {
		s.fail(w, r, http.StatusBadRequest, "malformed form")
		return
	}
	pid := r.PathValue("id")
	if r.FormValue("archive") != "" || r.FormValue("restore") != "" {
		if err := s.schedule.ArchivePosition(r.Context(), id.OrgID, id.PrincipalID, pid, r.FormValue("restore") == ""); err != nil {
			s.schedFail(w, r, err)
			return
		}
		s.schedBack(w, r, "Done.")
		return
	}
	if _, err := s.schedule.SavePosition(r.Context(), id.OrgID, id.PrincipalID, schedule.Position{ID: pid, Name: r.FormValue("name"), Color: r.FormValue("color"),
		RequiresDocument: r.FormValue("requires_document")}); err != nil {
		s.schedFail(w, r, err)
		return
	}
	s.schedBack(w, r, "Position saved.")
}

func formFloat(r *http.Request, k string) *float64 {
	v := strings.TrimSpace(r.FormValue(k))
	if v == "" {
		return nil
	}
	f, err := strconv.ParseFloat(v, 64)
	if err != nil {
		return nil
	}
	return &f
}

func formInt(r *http.Request, k string) *int {
	v := strings.TrimSpace(r.FormValue(k))
	if v == "" {
		return nil
	}
	n, err := strconv.Atoi(v)
	if err != nil {
		return nil
	}
	return &n
}

func (s *Server) postScheduleSite(w http.ResponseWriter, r *http.Request) {
	if !s.wantSchedule(w, r) {
		return
	}
	id := auth.From(r.Context())
	if err := r.ParseForm(); err != nil {
		s.fail(w, r, http.StatusBadRequest, "malformed form")
		return
	}
	b := func(k string) *bool { v := r.FormValue(k) != ""; return &v }
	str := func(k string) *string { v := r.FormValue(k); return &v }
	ips := strings.FieldsFunc(r.FormValue("allowed_ips"), func(c rune) bool { return c == '\n' || c == ',' || c == ' ' || c == '\r' })
	u := schedule.SiteUpdate{Name: optStr(r, "name"), Location: optStr(r, "location"), Lat: formFloat(r, "lat"), Lng: formFloat(r, "lng"), Timezone: str("timezone"), Schedulable: b("schedulable"), GeofenceOn: b("geofence_on"),
		RadiusM: formInt(r, "radius_m"), PassRule: str("pass_rule"), AppliesTo: str("applies_to"), OutsideAction: str("outside_action"),
		EarlyMinutes: formInt(r, "early_minutes"), AutoOutMins: formInt(r, "auto_out_minutes"), AllowedIPs: &ips}
	x, err := s.schedule.SetSite(r.Context(), id.OrgID, id.PrincipalID, r.PathValue("id"), u)
	if err != nil {
		s.siteFail(w, r, err)
		return
	}
	s.siteDone(w, r, x, "Saved "+x.Name+": "+siteSummary(x)+".")
}

// optStr is a text field that is left alone when the form does not carry it.
func optStr(r *http.Request, k string) *string {
	if _, ok := r.Form[k]; !ok {
		return nil
	}
	v := r.FormValue(k)
	return &v
}

// siteFail answers a refused location save. A script gets each field's message to show beside the field.
func (s *Server) siteFail(w http.ResponseWriter, r *http.Request, err error) {
	var fe schedule.FieldErrors
	if wantsJSON(r) && errors.As(err, &fe) {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusUnprocessableEntity)
		_ = json.NewEncoder(w).Encode(map[string]any{"error": strings.TrimPrefix(err.Error(), "schedule: invalid request: "), "fields": fe})
		return
	}
	s.schedFail(w, r, err)
}

// siteDone says what was saved: the name, the company, the fence and the time zone.
func (s *Server) siteDone(w http.ResponseWriter, r *http.Request, x *schedule.Site, msg string) {
	if wantsJSON(r) {
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{"ok": true, "id": x.ID, "message": msg, "site": x})
		return
	}
	r.Form.Set("keep_site", x.ID)
	s.schedBack(w, r, msg)
}

func siteSummary(x *schedule.Site) string {
	parts := []string{"under " + x.Company}
	switch {
	case x.Rules.Lat != nil && x.Rules.GeofenceOn:
		parts = append(parts, fmt.Sprintf("fence %d m around the pin", x.Rules.RadiusM))
	case x.Rules.Lat != nil:
		parts = append(parts, "pin set, geofence off")
	default:
		parts = append(parts, "no pin yet")
	}
	if x.Timezone != "" {
		parts = append(parts, x.Timezone)
	}
	if x.Schedulable {
		parts = append(parts, "people can be scheduled here")
	}
	return strings.Join(parts, ", ")
}

// postScheduleSiteNew adds a location under the company the form names.
func (s *Server) postScheduleSiteNew(w http.ResponseWriter, r *http.Request) {
	if !s.wantSchedule(w, r) {
		return
	}
	id := auth.From(r.Context())
	if err := r.ParseForm(); err != nil {
		s.fail(w, r, http.StatusBadRequest, "malformed form")
		return
	}
	in := schedule.NewSite{CompanyID: r.FormValue("company_id"), Name: r.FormValue("name"), Location: r.FormValue("location"),
		Lat: formFloat(r, "lat"), Lng: formFloat(r, "lng"), Timezone: r.FormValue("timezone"), RadiusM: formInt(r, "radius_m")}
	on := r.FormValue("schedulable") != ""
	in.Schedulable = &on
	if r.FormValue("geofence_sent") != "" {
		g := r.FormValue("geofence_on") != ""
		in.GeofenceOn = &g
	}
	x, err := s.schedule.CreateSite(r.Context(), id.OrgID, id.PrincipalID, in)
	if err != nil {
		s.siteFail(w, r, err)
		return
	}
	s.siteDone(w, r, x, "Added "+x.Name+": "+siteSummary(x)+".")
}

func (s *Server) postScheduleSettings(w http.ResponseWriter, r *http.Request) {
	if !s.wantSchedule(w, r) {
		return
	}
	id := auth.From(r.Context())
	if err := r.ParseForm(); err != nil {
		s.fail(w, r, http.StatusBadRequest, "malformed form")
		return
	}
	st := schedule.Settings{WeekStarts: 1, OvertimeHours: 40, ClopeningRestHours: 8}
	if n := formInt(r, "week_starts"); n != nil {
		st.WeekStarts = *n
	}
	if n := formInt(r, "overtime_hours"); n != nil {
		st.OvertimeHours = *n
	}
	if n := formInt(r, "clopening_rest_hours"); n != nil {
		st.ClopeningRestHours = *n
	}
	st.EmployeesSeeAll, st.ShiftAcceptance = r.FormValue("employees_see_all") != "", r.FormValue("shift_acceptance") != ""
	st.AllowDrops, st.AllowSwaps, st.RestrictToMatch = r.FormValue("allow_drops") != "", r.FormValue("allow_swaps") != "", r.FormValue("restrict_to_match") != ""
	if err := s.schedule.SetSettings(r.Context(), id.OrgID, id.PrincipalID, st); err != nil {
		s.schedFail(w, r, err)
		return
	}
	s.schedBack(w, r, "Settings saved.")
}

// ---- the time clock ----------------------------------------------------------

func (s *Server) postScheduleClock(w http.ResponseWriter, r *http.Request) {
	if !s.wantSchedule(w, r) {
		return
	}
	id := auth.From(r.Context())
	if err := r.ParseForm(); err != nil {
		s.fail(w, r, http.StatusBadRequest, "malformed form")
		return
	}
	p := schedule.PunchParams{SiteID: r.FormValue("site_id"), ShiftID: r.FormValue("shift_id"), Source: "phone", Note: r.FormValue("note"),
		Fix: schedule.Fix{Lat: formFloat(r, "lat"), Lng: formFloat(r, "lng"), AccuracyM: formFloat(r, "accuracy_m"), IP: httpx.ClientIP(r.Context())}}
	if r.FormValue("source") == "web" {
		p.Source = "web"
	}
	var msg string
	if r.FormValue("do") == "out" {
		x, err := s.schedule.ClockOut(r.Context(), id.OrgID, id.PrincipalID, p)
		if err != nil {
			s.schedFail(w, r, err)
			return
		}
		msg = "Clocked out."
		if x.Flagged {
			msg += " This punch was flagged for your manager: " + x.FlagReason + "."
		}
	} else {
		x, err := s.schedule.ClockIn(r.Context(), id.OrgID, id.PrincipalID, p)
		if err != nil {
			s.schedFail(w, r, err)
			return
		}
		msg = "Clocked in."
		if x.Flagged {
			msg += " This punch was flagged for your manager: " + x.FlagReason + "."
		}
	}
	s.schedBack(w, r, msg)
}

// getScheduleKiosk is the shared tablet: pick your name, type your PIN.
func (s *Server) getScheduleKiosk(w http.ResponseWriter, r *http.Request) {
	if !s.wantSchedule(w, r) {
		return
	}
	id := auth.From(r.Context())
	sites, err := s.schedule.Sites(r.Context(), id.OrgID, id.PrincipalID)
	if err != nil {
		s.schedFail(w, r, err)
		return
	}
	pg := &SchedulePage{SiteID: r.URL.Query().Get("site"), Sites: sites, Message: r.URL.Query().Get("done")}
	if caps, err := s.schedule.Caps(r.Context(), id.OrgID, id.PrincipalID); err == nil {
		pg.Caps = caps
	}
	if pg.Caps.Manage {
		pg.People, _ = s.schedule.People(r.Context(), id.OrgID, id.PrincipalID)
	}
	s.render(w, r, "kiosk", page{Title: "Kiosk", Schedule: pg})
}

func (s *Server) postScheduleKiosk(w http.ResponseWriter, r *http.Request) {
	if !s.wantSchedule(w, r) {
		return
	}
	id := auth.From(r.Context())
	if err := r.ParseForm(); err != nil {
		s.fail(w, r, http.StatusBadRequest, "malformed form")
		return
	}
	x, err := s.schedule.KioskPunch(r.Context(), id.OrgID, id.PrincipalID, r.FormValue("person_id"), r.FormValue("pin"),
		schedule.PunchParams{SiteID: r.FormValue("site_id"), Fix: schedule.Fix{IP: httpx.ClientIP(r.Context())}})
	if err != nil {
		s.schedFail(w, r, err)
		return
	}
	msg := x.Person + " clocked in."
	if x.Out != nil {
		msg = x.Person + " clocked out."
	}
	http.Redirect(w, r, "/schedule/kiosk?site="+url.QueryEscape(r.FormValue("site_id"))+"&done="+url.QueryEscape(msg), http.StatusSeeOther)
}

func (s *Server) postScheduleReviewPunch(w http.ResponseWriter, r *http.Request) {
	if !s.wantSchedule(w, r) {
		return
	}
	id := auth.From(r.Context())
	if err := s.schedule.ReviewPunch(r.Context(), id.OrgID, id.PrincipalID, r.PathValue("id")); err != nil {
		s.schedFail(w, r, err)
		return
	}
	if back := r.FormValue("back"); back != "" && strings.HasPrefix(back, "/") && !strings.HasPrefix(back, "//") {
		http.Redirect(w, r, back, http.StatusSeeOther)
		return
	}
	s.schedBack(w, r, "Marked reviewed.")
}

// getScheduleGusto is the pay period's approved time as a Gusto hours file.
func (s *Server) getScheduleGusto(w http.ResponseWriter, r *http.Request) {
	if !s.wantSchedule(w, r) {
		return
	}
	id := auth.From(r.Context())
	f, e1 := time.Parse("2006-01-02", r.URL.Query().Get("from"))
	t, e2 := time.Parse("2006-01-02", r.URL.Query().Get("to"))
	if e1 != nil || e2 != nil || t.Before(f) {
		s.fail(w, r, http.StatusBadRequest, "Give the first and last day of the pay period.")
		return
	}
	var rows [][]string
	err := s.schedule.GustoCSV(r.Context(), id.OrgID, id.PrincipalID, f, t.AddDate(0, 0, 1), func(row []string) error { rows = append(rows, row); return nil })
	if err != nil {
		if errors.Is(err, timelog.ErrNotAllowed) {
			s.fail(w, r, http.StatusForbidden, "The payroll file is a billing tool, and that is not something your account can see.")
			return
		}
		s.schedFail(w, r, err)
		return
	}
	w.Header().Set("Content-Type", "text/csv; charset=utf-8")
	w.Header().Set("Content-Disposition", `attachment; filename="gusto-hours-`+f.Format("2006-01-02")+`-to-`+t.Format("2006-01-02")+`.csv"`)
	_ = csv.NewWriter(w).WriteAll(rows)
}

// ---- the profile tab --------------------------------------------------------------

// SchedulingProfile is a person's "Scheduling & time" tab.
type SchedulingProfile struct {
	Profile     *schedule.Profile
	Caps        schedule.Capabilities
	Self        bool
	Sites       []schedule.Site
	Positions   []schedule.Position
	Managers    []schedule.PersonRef
	HeldPos     map[string]bool
	HeldSite    map[string]bool
	HeldNotify  map[string]bool
	Weekdays    []string
	HireDate    string
	RatePerHour string
	Pay         []SchedWage
	Docs        []SchedDoc
	Avail       []SchedAvail
	Message     string
}

type SchedWage struct {
	ID           string
	PositionName string
	Rate         string
	From         string
}

type SchedDoc struct {
	ID          string
	Name        string
	Description string
	FileKey     string
	Expires     string
	Expired     bool
}

type SchedAvail struct {
	ID       string
	PersonID string
	Person   string
	Text     string
	Status   string
	Pending  bool
	// Decide is a pending change the signed-in person may approve or deny.
	Decide bool
}

func (s *Server) getPersonScheduling(w http.ResponseWriter, r *http.Request) {
	if !s.wantSchedule(w, r) {
		return
	}
	id := auth.From(r.Context())
	person := r.PathValue("id")
	prof, err := s.schedule.Profile(r.Context(), id.OrgID, id.PrincipalID, person)
	if err != nil {
		s.schedFail(w, r, err)
		return
	}
	caps, _ := s.schedule.Caps(r.Context(), id.OrgID, id.PrincipalID)
	sp := &SchedulingProfile{Profile: prof, Caps: caps, Self: person == id.PrincipalID, HeldPos: map[string]bool{}, HeldSite: map[string]bool{}, HeldNotify: map[string]bool{},
		Weekdays: []string{"Sunday", "Monday", "Tuesday", "Wednesday", "Thursday", "Friday", "Saturday"}, Message: r.URL.Query().Get("done")}
	sp.Sites, _ = s.schedule.Sites(r.Context(), id.OrgID, id.PrincipalID)
	sp.Positions, _ = s.schedule.Positions(r.Context(), id.OrgID, false)
	if caps.Manage {
		sp.Managers, _ = s.schedule.People(r.Context(), id.OrgID, id.PrincipalID)
	}
	for _, x := range prof.PositionIDs {
		sp.HeldPos[x] = true
	}
	for _, x := range prof.SiteIDs {
		sp.HeldSite[x] = true
	}
	for _, x := range prof.NotifyIDs {
		sp.HeldNotify[x] = true
	}
	if prof.HireDate != nil {
		sp.HireDate = prof.HireDate.Format("2006-01-02")
	}
	if prof.RateCents != nil {
		sp.RatePerHour = fmt.Sprintf("%.2f", float64(*prof.RateCents)/100)
	}
	for _, x := range prof.Wages {
		sp.Pay = append(sp.Pay, SchedWage{ID: x.ID, PositionName: x.PositionName, Rate: fmt.Sprintf("%.2f", float64(x.RateCents)/100), From: x.EffectiveFrom.Format("2 Jan 2006")})
	}
	now := time.Now()
	for _, x := range prof.Documents {
		d := SchedDoc{ID: x.ID, Name: x.Name, Description: x.Description, FileKey: x.FileKey, Expired: x.Expired(now)}
		if x.ExpiresOn != nil {
			d.Expires = x.ExpiresOn.Format("2 Jan 2006")
		}
		sp.Docs = append(sp.Docs, d)
	}
	for _, a := range prof.Availability {
		sp.Avail = append(sp.Avail, SchedAvail{ID: a.ID, Text: availText(a, sp.Weekdays), Status: a.Status, Pending: a.Status == "pending"})
	}
	sort.SliceStable(sp.Avail, func(i, j int) bool { return sp.Avail[i].Text < sp.Avail[j].Text })
	s.render(w, r, "scheduling", page{Title: prof.PersonName + ": Scheduling & time", Scheduling: sp})
}

func availText(a schedule.Availability, days []string) string {
	what := "Not available"
	if a.Available {
		what = "Available"
	}
	var when string
	if a.Weekday != nil {
		when = "Every " + days[*a.Weekday]
	} else if a.StartsOn != nil && a.EndsOn != nil {
		when = a.StartsOn.Format("2 Jan 2006")
		if !a.StartsOn.Equal(*a.EndsOn) {
			when += " to " + a.EndsOn.Format("2 Jan 2006")
		}
	}
	span := "all day"
	if a.StartsMin != nil && a.EndsMin != nil {
		span = fmt.Sprintf("%02d:%02d to %02d:%02d", *a.StartsMin/60, *a.StartsMin%60, *a.EndsMin/60%24, *a.EndsMin%60)
	}
	return when + ": " + what + ", " + span
}

func (s *Server) postPersonScheduling(w http.ResponseWriter, r *http.Request) {
	if !s.wantSchedule(w, r) {
		return
	}
	id := auth.From(r.Context())
	if err := r.ParseForm(); err != nil {
		s.fail(w, r, http.StatusBadRequest, "malformed form")
		return
	}
	person := r.PathValue("id")
	back := "/people/" + person + "/scheduling?done="
	var u schedule.ProfileUpdate
	switch r.FormValue("section") {
	case "work":
		pos, sites := r.Form["position_id"], r.Form["site_id"]
		u.PositionIDs, u.SiteIDs = &pos, &sites
		if err := s.schedule.SetProfile(r.Context(), id.OrgID, id.PrincipalID, person, u); err != nil {
			s.schedFail(w, r, err)
			return
		}
		if r.FormValue("with_notify") != "" {
			if err := s.schedule.SetNotify(r.Context(), id.OrgID, id.PrincipalID, person, r.Form["notify_id"]); err != nil {
				s.schedFail(w, r, err)
				return
			}
		}
	case "pay":
		pt := r.FormValue("pay_type")
		u.PayType = &pt
		if v := strings.TrimSpace(r.FormValue("rate")); v != "" {
			f, err := strconv.ParseFloat(v, 64)
			if err != nil || f < 0 {
				s.fail(w, r, http.StatusBadRequest, "The hourly rate is a number such as 18.50.")
				return
			}
			c := int(f*100 + 0.5)
			u.RateCents = &c
		}
		if d, err := time.Parse("2006-01-02", r.FormValue("hire_date")); err == nil {
			u.HireDate = &d
		}
		en := strings.TrimSpace(r.FormValue("employee_number"))
		u.EmployeeNumber = &en
		h, g := r.FormValue("hidden_from_schedule") != "", r.FormValue("geofence_exempt") != ""
		u.HiddenFromSchedule, u.GeofenceExempt = &h, &g
		if err := s.schedule.SetProfile(r.Context(), id.OrgID, id.PrincipalID, person, u); err != nil {
			s.schedFail(w, r, err)
			return
		}
	case "prefs":
		if n := formInt(r, "hours_per_week"); n != nil {
			m := *n * 60
			u.MinutesPerWeek = &m
		}
		u.ShiftAlarmMinutes = formInt(r, "shift_alarm_minutes")
		ch := r.FormValue("shift_alarm_channel")
		u.ShiftAlarmChannel = &ch
		if err := s.schedule.SetProfile(r.Context(), id.OrgID, id.PrincipalID, person, u); err != nil {
			s.schedFail(w, r, err)
			return
		}
	case "wage":
		f, err := strconv.ParseFloat(strings.TrimSpace(r.FormValue("rate")), 64)
		d, err2 := time.Parse("2006-01-02", r.FormValue("effective_from"))
		if err != nil || err2 != nil || f < 0 {
			s.fail(w, r, http.StatusBadRequest, "Give the hourly rate and the date it starts.")
			return
		}
		if _, err := s.schedule.AddWage(r.Context(), id.OrgID, id.PrincipalID, person, schedule.Wage{PositionID: r.FormValue("position_id"), RateCents: int(f*100 + 0.5), EffectiveFrom: d}); err != nil {
			s.schedFail(w, r, err)
			return
		}
	case "wage-remove":
		if err := s.schedule.ArchiveWage(r.Context(), id.OrgID, id.PrincipalID, r.FormValue("wage_id")); err != nil {
			s.schedFail(w, r, err)
			return
		}
	case "document":
		var exp *time.Time
		if d, err := time.Parse("2006-01-02", r.FormValue("expires_on")); err == nil {
			exp = &d
		}
		if _, err := s.schedule.AddDocument(r.Context(), id.OrgID, id.PrincipalID, person, schedule.Document{Name: r.FormValue("name"), Description: r.FormValue("description"),
			FileKey: strings.TrimSpace(r.FormValue("file_key")), ExpiresOn: exp}); err != nil {
			s.schedFail(w, r, err)
			return
		}
	case "document-remove":
		if err := s.schedule.ArchiveDocument(r.Context(), id.OrgID, id.PrincipalID, r.FormValue("document_id")); err != nil {
			s.schedFail(w, r, err)
			return
		}
	case "notes":
		if err := s.schedule.SetNotes(r.Context(), id.OrgID, id.PrincipalID, person, r.FormValue("body")); err != nil {
			s.schedFail(w, r, err)
			return
		}
	case "pin":
		if err := s.schedule.SetKioskPIN(r.Context(), id.OrgID, id.PrincipalID, person, strings.TrimSpace(r.FormValue("pin"))); err != nil {
			s.schedFail(w, r, err)
			return
		}
	default:
		s.fail(w, r, http.StatusBadRequest, "Unknown section.")
		return
	}
	http.Redirect(w, r, back+url.QueryEscape("Saved."), http.StatusSeeOther)
}

// ---- notifications -----------------------------------------------------------------

// NewScheduleNotifier tells people about shifts and requests, through the inbox, which also rings their devices.
func NewScheduleNotifier(n *notify.Service) schedule.Notifier { return scheduleNotifier{n} }

type scheduleNotifier struct{ n *notify.Service }

func (t scheduleNotifier) ShiftsPublished(ctx context.Context, orgID, actorID string, personIDs []string, count int) {
	title := "your schedule changed"
	if count == 1 {
		title = "a shift was put on your schedule"
	}
	for _, p := range personIDs {
		if p == actorID {
			continue
		}
		_, _ = t.n.Deliver(ctx, notify.Delivery{OrgID: orgID, PrincipalID: p, Reason: notify.ReasonAssigned, Ref: core.Ref{Type: core.EntityShift, ID: orgID},
			Title: title, ActorID: actorID, DedupeKey: "shifts-published:" + p + ":" + strconv.FormatInt(time.Now().UnixNano(), 10)})
	}
}

func (t scheduleNotifier) RequestMade(ctx context.Context, orgID string, r *schedule.Request, deciders []string) {
	for _, a := range deciders {
		_, _ = t.n.Deliver(ctx, notify.Delivery{OrgID: orgID, PrincipalID: a, Reason: notify.ReasonAssigned,
			Ref: core.Ref{Type: core.EntityShiftRequest, ID: r.ID}, Title: "a shift request from " + r.Requester + " (" + r.Kind + ")", ActorID: r.RequesterID,
			DedupeKey: "shift-asked:" + r.ID})
	}
}

func (t scheduleNotifier) RequestDecided(ctx context.Context, orgID, deciderID string, r *schedule.Request) {
	for _, p := range uniqStrings(r.RequesterID, r.TargetID) {
		if p == deciderID {
			continue
		}
		_, _ = t.n.Deliver(ctx, notify.Delivery{OrgID: orgID, PrincipalID: p, Reason: notify.ReasonChanged,
			Ref: core.Ref{Type: core.EntityShiftRequest, ID: r.ID}, Title: "a shift request (" + r.Kind + "): " + r.Status, ActorID: deciderID,
			DedupeKey: "shift-decided:" + r.ID + ":" + p})
	}
}

// ShiftAlarm tells a person their shift is coming up. The channel they chose (email, push or both) decides how it reaches them:
// every notification lands in their inbox, rings their devices when they have push on, and is mailed under their email setting.
func (t scheduleNotifier) ShiftAlarm(ctx context.Context, orgID, personID string, sh schedule.Shift, channel string) {
	loc := time.UTC
	if sh.StartsAt.Location() != nil {
		loc = sh.StartsAt.Location()
	}
	title := "your shift at " + sh.SiteName + " starts at " + clock12(sh.StartsAt.In(loc))
	_, _ = t.n.Deliver(ctx, notify.Delivery{OrgID: orgID, PrincipalID: personID, Reason: notify.ReasonDueSoon, Ref: core.Ref{Type: core.EntityShift, ID: sh.ID},
		Title: title, DedupeKey: "shift-alarm:" + sh.ID + ":" + sh.StartsAt.Format(time.RFC3339)})
}

func uniqStrings(in ...string) []string {
	seen := map[string]bool{}
	var out []string
	for _, x := range in {
		if x != "" && !seen[x] {
			seen[x] = true
			out = append(out, x)
		}
	}
	return out
}
