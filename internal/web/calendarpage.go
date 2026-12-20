package web

// The calendar, and the feed a phone subscribes to.
//
// The feed endpoint is the interesting one, and it is the reason this file has
// a handler registered outside the authenticated mux. A calendar application
// fetches a URL on a timer forever: it holds no cookie, it cannot be redirected
// to a sign-in page, and there is nobody sitting in front of it to type a
// password. So the URL carries a token and the handler resolves it itself.

import (
	"errors"
	"fmt"
	"net/http"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/Embernet-ai/hearth/internal/auth"
	cal "github.com/Embernet-ai/hearth/internal/calendar"
	"github.com/Embernet-ai/hearth/internal/dav"
	"github.com/Embernet-ai/hearth/internal/plant"
)

// monthOf reads the month being viewed, defaulting to the one containing today.
func monthOf(r *http.Request) time.Time {
	now := time.Now()
	first := time.Date(now.Year(), now.Month(), 1, 0, 0, 0, 0, time.Local)
	if v := r.URL.Query().Get("month"); v != "" {
		if d, err := time.ParseInLocation("2006-01", v, time.Local); err == nil {
			first = d
		}
	}
	return first
}

func (s *Server) getCalendar(w http.ResponseWriter, r *http.Request) { s.calendarPage(w, r, nil) }

// calendarPage draws the calendar. fresh is an app password just made, shown once on this render and nowhere else.
func (s *Server) calendarPage(w http.ResponseWriter, r *http.Request, fresh *DAVNew) {
	id := auth.From(r.Context())

	from := monthOf(r)
	to := from.AddDate(0, 1, 0)

	// The Executive Calendar, the company view and one employee's calendar are for the Executive team and super admins. A person
	// who asks for one and is not is refused here, on the server, whatever the page showed them.
	view, person := strings.TrimSpace(r.URL.Query().Get("view")), strings.TrimSpace(r.URL.Query().Get("person"))
	acc, ex := s.execAccess(r)
	if (view == "exec" || view == "all" || person != "") && (!acc.All || (view == "exec" && acc.SpaceID == "")) {
		s.fail(w, r, http.StatusForbidden, "that calendar is for the Executive team")
		return
	}

	entries, err := s.calendar.Between(r.Context(), id.OrgID, id.PrincipalID, from, to)
	if err != nil {
		s.log.ErrorContext(r.Context(), "calendar", "error", err)
		s.fail(w, r, http.StatusInternalServerError, "could not read the calendar")
		return
	}

	// Colleagues' calendars shared with this person, drawn over their own when ticked. Sharing is the Postgres calendar's; a
	// deployment whose calendar is kept elsewhere simply has no sharing section.
	sharing := s.calendarSharing(r, from, to, &entries, view == "" && person == "")
	var execPage *ExecPage
	if ex != nil {
		execPage = &ExecPage{On: acc.All, View: view, Person: person, SpaceID: acc.SpaceID, SpaceName: acc.SpaceName, PrivateOn: ex.PrivateEvents()}
		if acc.All {
			var perr error
			if entries, perr = s.execEntries(r, ex, acc, execPage, entries, from, to); perr != nil {
				s.log.ErrorContext(r.Context(), "calendar executive", "error", perr)
				s.fail(w, r, http.StatusInternalServerError, "could not read the calendar")
				return
			}
		}
	}
	s.linkEventNotes(r, id.OrgID, entries)

	// Whether they already have a feed. The token itself is never shown again,
	// because only its hash is stored, so the page offers to replace rather
	// than to reveal.
	hasFeed, feedMade, err := s.calendar.HasFeed(r.Context(), id.PrincipalID)
	if err != nil {
		s.log.ErrorContext(r.Context(), "calendar feed state", "error", err)
		s.fail(w, r, http.StatusInternalServerError, "could not read your feed")
		return
	}

	// The departments an event can belong to. A failure here costs the picker,
	// not the page: somebody reading their month should not lose it because a
	// dropdown they were not going to use did not load.
	var departments []*plant.Space
	if s.plant != nil {
		if tree, err := s.plant.SpaceTree(r.Context(), id.OrgID, id.Subjects); err == nil {
			for _, sp := range tree {
				if sp.Depth == 0 {
					departments = append(departments, sp)
				}
			}
		}
		// The Executive Calendar is always one of the places an Executive event can go.
		if acc.SpaceID != "" {
			has := false
			for _, d := range departments {
				has = has || d.ID == acc.SpaceID
			}
			if !has {
				departments = append([]*plant.Space{{ID: acc.SpaceID, Name: acc.SpaceName}}, departments...)
			}
		}
	}

	s.render(w, r, "calendar", page{
		Title:       "Calendar",
		Entries:     entries,
		Month:       from,
		Days:        monthGrid(from, entries),
		PrevMonth:   from.AddDate(0, -1, 0).Format("2006-01"),
		NextMonth:   from.AddDate(0, 1, 0).Format("2006-01"),
		Departments: departments,
		HasFeed:     hasFeed,
		FeedMadeAt:  feedMade,
		// Set only by the handler that issues one, and only for that one
		// render. It is never read back from anywhere.
		FeedToken: strings.TrimSpace(r.URL.Query().Get("token")),
		BaseURL:   s.baseURL,
		Meet:      &MeetPage{On: s.meetOn()},
		Sharing:   sharing,
		Exec:      execPage,
		DAV:       s.davPage(r, fresh),
	})
}

// calendarDay is one cell of the month grid.
type calendarDay struct {
	Date    time.Time
	InMonth bool
	Today   bool
	Entries []cal.Entry
}

// monthGrid lays the month out as whole weeks, Sunday first.
//
// Built here rather than in the template because a template that does date
// arithmetic is a template nobody can test. The leading and trailing days
// belong to the neighbouring months and are marked, so the grid is rectangular
// and the eye is not asked to reflow it.
// Returned as whole weeks rather than a flat run of days, so the template
// ranges twice and needs no arithmetic at all. A flat list would need the
// template to work out where every seventh cell falls, which means a helper
// doing modulo in a template, which is the point at which the layout stops
// being reviewable.
func monthGrid(first time.Time, entries []cal.Entry) [][]calendarDay {
	start := first
	for start.Weekday() != time.Sunday {
		start = start.AddDate(0, 0, -1)
	}
	end := first.AddDate(0, 1, 0)
	for end.Weekday() != time.Sunday {
		end = end.AddDate(0, 0, 1)
	}

	today := time.Now()
	var weeks [][]calendarDay
	var week []calendarDay
	for d := start; d.Before(end); d = d.AddDate(0, 0, 1) {
		day := calendarDay{
			Date:    d,
			InMonth: d.Month() == first.Month(),
			Today:   sameDay(d, today),
		}
		for _, e := range entries {
			// An event spans days, so a cell shows it when the day falls
			// anywhere inside it rather than only on the day it began.
			if !e.StartsAt.After(endOfDay(d)) && !e.EndsAt.Before(startOfDay(d)) {
				day.Entries = append(day.Entries, e)
			}
		}
		week = append(week, day)
		if len(week) == 7 {
			weeks = append(weeks, week)
			week = nil
		}
	}
	if len(week) > 0 {
		weeks = append(weeks, week)
	}
	return weeks
}

func startOfDay(t time.Time) time.Time {
	return time.Date(t.Year(), t.Month(), t.Day(), 0, 0, 0, 0, t.Location())
}
func endOfDay(t time.Time) time.Time {
	return startOfDay(t).AddDate(0, 0, 1).Add(-time.Nanosecond)
}

// sameDay lives in dashboard.go. Two of it would be two answers to the same
// question, which is exactly the sort of thing that drifts.

func (s *Server) postCalendarEvent(w http.ResponseWriter, r *http.Request) {
	id := auth.From(r.Context())
	if err := r.ParseForm(); err != nil {
		s.fail(w, r, http.StatusBadRequest, "malformed form")
		return
	}

	allDay := r.FormValue("all_day") != ""
	start, err := parseWhen(r.FormValue("starts"), allDay)
	if err != nil {
		s.fail(w, r, http.StatusBadRequest, "that is not a date and time")
		return
	}
	end := start.Add(time.Hour)
	if v := strings.TrimSpace(r.FormValue("ends")); v != "" {
		if parsed, err := parseWhen(v, allDay); err == nil {
			end = parsed
		}
	} else if allDay {
		end = start
	}

	params := cal.Params{
		Title:    r.FormValue("title"),
		Notes:    r.FormValue("notes"),
		Place:    r.FormValue("location"),
		StartsAt: start, EndsAt: end, AllDay: allDay,
		SpaceID: strings.TrimSpace(r.FormValue("department")),
		Private: r.FormValue("private") != "",
	}
	// The Executive Calendar takes events from the Executive team and super admins only.
	back := "/calendar?month=" + start.Format("2006-01")
	if params.SpaceID != "" {
		if ex, ok := s.calendar.(cal.Executive); ok {
			if space, _ := ex.ExecutiveSpace(r.Context(), id.OrgID); space != "" && space == params.SpaceID {
				if acc, _ := ex.ExecutiveAccess(r.Context(), id.OrgID, id.PrincipalID); !acc.All {
					s.fail(w, r, http.StatusForbidden, "that calendar is for the Executive team")
					return
				}
				back += "&view=exec"
			}
		}
	}
	rule, rerr := repeatRule(r, start)
	if rerr != nil {
		s.fail(w, r, http.StatusBadRequest, strings.TrimPrefix(rerr.Error(), "calendar: "))
		return
	}
	params.Rule, params.TZ = rule, start.Location().String()
	var err2 error
	// An event for a colleague whose calendar was shared with edit rights goes on their calendar.
	if owner := strings.TrimSpace(r.FormValue("calendar")); owner != "" && owner != id.PrincipalID {
		sh, ok := s.calendar.(cal.Sharing)
		if !ok {
			s.fail(w, r, http.StatusNotFound, "calendars are not shared on this deployment")
			return
		}
		_, err2 = sh.CreateOn(r.Context(), id.OrgID, id.PrincipalID, owner, params)
	} else {
		_, err2 = s.calendar.Create(r.Context(), id.OrgID, id.PrincipalID, params)
	}
	if err := err2; err != nil {
		s.log.WarnContext(r.Context(), "create event refused", "error", err)
		s.fail(w, r, http.StatusBadRequest, strings.TrimPrefix(err.Error(), "calendar: "))
		return
	}
	http.Redirect(w, r, back, http.StatusSeeOther)
}

// parseWhen accepts the two shapes the form produces: a date for an all-day
// event, and a local date and time for anything else.
func parseWhen(v string, allDay bool) (time.Time, error) {
	v = strings.TrimSpace(v)
	if allDay {
		return time.ParseInLocation("2006-01-02", v, time.Local)
	}
	// datetime-local, which sends no zone. Parsed in the server's zone, which
	// is the estate's, because the alternative is guessing at the browser's.
	return time.ParseInLocation("2006-01-02T15:04", v, time.Local)
}

// repeatRule reads the page's repeat controls into a rule, or "" when the event does not repeat.
func repeatRule(r *http.Request, start time.Time) (string, error) {
	f := cal.RuleForm{Freq: r.FormValue("repeat"), Days: r.Form["days"], MonthMode: r.FormValue("month_mode"), End: r.FormValue("end"), Start: start}
	f.Interval, _ = strconv.Atoi(strings.TrimSpace(r.FormValue("interval")))
	f.Count, _ = strconv.Atoi(strings.TrimSpace(r.FormValue("count")))
	if u := strings.TrimSpace(r.FormValue("until")); u != "" {
		d, err := time.ParseInLocation("2006-01-02", u, time.Local)
		if err != nil {
			return "", fmt.Errorf("that last day is not a date")
		}
		// The whole of the last day counts.
		f.Until = d.AddDate(0, 0, 1).Add(-time.Second)
	}
	return cal.BuildRule(f)
}

// postCalendarEdit changes a repeating event: this occurrence, this and the following ones, or all of them.
func (s *Server) postCalendarEdit(w http.ResponseWriter, r *http.Request) {
	id := auth.From(r.Context())
	if err := r.ParseForm(); err != nil {
		s.fail(w, r, http.StatusBadRequest, "malformed form")
		return
	}
	rep, ok := s.calendar.(cal.Repeater)
	if !ok {
		s.fail(w, r, http.StatusNotFound, "repeating events are not on in this deployment")
		return
	}
	allDay := r.FormValue("all_day") != ""
	start, err := parseWhen(r.FormValue("starts"), allDay)
	if err != nil {
		s.fail(w, r, http.StatusBadRequest, "that is not a date and time")
		return
	}
	end := start.Add(time.Hour)
	if v := strings.TrimSpace(r.FormValue("ends")); v != "" {
		if parsed, perr := parseWhen(v, allDay); perr == nil {
			end = parsed
		}
	} else if allDay {
		end = start
	}
	params := cal.Params{Title: r.FormValue("title"), Notes: r.FormValue("notes"), Place: r.FormValue("location"), StartsAt: start, EndsAt: end, AllDay: allDay}
	err = rep.ChangeScoped(r.Context(), id.OrgID, id.PrincipalID, r.PathValue("id"), cal.ParseScope(r.FormValue("scope")), params)
	switch {
	case errors.Is(err, cal.ErrNotFound), errors.Is(err, cal.ErrNotARepeat):
		s.fail(w, r, http.StatusForbidden, "that is not yours to change")
		return
	case err != nil:
		s.fail(w, r, http.StatusBadRequest, strings.TrimPrefix(err.Error(), "calendar: "))
		return
	}
	http.Redirect(w, r, "/calendar?month="+start.Format("2006-01"), http.StatusSeeOther)
}

func (s *Server) deleteCalendarEvent(w http.ResponseWriter, r *http.Request) {
	id := auth.From(r.Context())
	_ = r.ParseForm()
	var err error
	if rep, ok := s.calendar.(cal.Repeater); ok {
		err = rep.RemoveScoped(r.Context(), id.OrgID, id.PrincipalID, r.PathValue("id"), cal.ParseScope(r.FormValue("scope")))
	} else {
		err = s.calendar.Delete(r.Context(), id.OrgID, id.PrincipalID, r.PathValue("id"))
	}
	if errors.Is(err, cal.ErrNotFound) {
		// Not theirs: it may be on a calendar whose owner gave them edit rights.
		if sh, ok := s.calendar.(cal.Sharing); ok {
			err = sh.DeleteShared(r.Context(), id.OrgID, id.PrincipalID, r.PathValue("id"))
		}
	}
	switch {
	case errors.Is(err, cal.ErrNotFound):
		s.fail(w, r, http.StatusForbidden, "that is not yours to remove")
		return
	case err != nil:
		s.log.ErrorContext(r.Context(), "delete event", "error", err)
		s.fail(w, r, http.StatusInternalServerError, "could not remove it")
		return
	}
	http.Redirect(w, r, "/calendar", http.StatusSeeOther)
}

// postCalendarFeed issues or rotates the subscribable URL.
//
// The token comes back in the redirect exactly once, because only its hash is
// stored and there is no way to show it again. Rotating is what revoking a
// leaked URL looks like: the previous one stops resolving immediately.
func (s *Server) postCalendarFeed(w http.ResponseWriter, r *http.Request) {
	id := auth.From(r.Context())
	if err := r.ParseForm(); err != nil {
		s.fail(w, r, http.StatusBadRequest, "malformed form")
		return
	}

	if r.FormValue("action") == "revoke" {
		if err := s.calendar.RevokeFeed(r.Context(), id.PrincipalID); err != nil {
			s.log.ErrorContext(r.Context(), "revoke feed", "error", err)
			s.fail(w, r, http.StatusInternalServerError, "could not revoke it")
			return
		}
		http.Redirect(w, r, "/calendar", http.StatusSeeOther)
		return
	}

	token, err := s.calendar.IssueFeed(r.Context(), id.OrgID, id.PrincipalID)
	if err != nil {
		s.log.ErrorContext(r.Context(), "issue feed", "error", err)
		s.fail(w, r, http.StatusInternalServerError, "could not make a feed")
		return
	}
	http.Redirect(w, r, "/calendar?token="+token, http.StatusSeeOther)
}

// getCalendarFeed serves the .ics. No session, by necessity.
//
// Registered outside the authenticated mux, and it must stay there: a redirect
// to /login is not something a calendar application can follow, so putting this
// behind auth turns every subscription into a silent failure.
func (s *Server) getCalendarFeed(w http.ResponseWriter, r *http.Request) {
	token := strings.TrimSuffix(r.PathValue("token"), ".ics")

	name, entries, err := s.calendar.Feed(r.Context(), token, time.Now())
	switch {
	case errors.Is(err, cal.ErrNoFeed):
		// Flat 404 with no detail. A token is a credential, and telling the
		// holder of a wrong one whether they were close is telling them
		// something.
		http.NotFound(w, r)
		return
	case err != nil:
		s.log.ErrorContext(r.Context(), "calendar feed", "error", err)
		http.Error(w, "could not build the calendar", http.StatusInternalServerError)
		return
	}

	w.Header().Set("Content-Type", "text/calendar; charset=utf-8")
	w.Header().Set("Content-Disposition", `inline; filename="`+cal.FeedFilename(name)+`"`)
	// Never cached by anything in between. This URL carries a credential and
	// its content is somebody's movements.
	w.Header().Set("Cache-Control", "private, no-store")
	_, _ = w.Write([]byte(cal.ICS(name+" · Hearth", s.baseURL, entries, time.Now())))
}

// CalSharePage is the calendar sharing section: whose calendars are drawn over this one, who has been given this person's, and the
// people and teams to give it to.
type CalSharePage struct {
	// With are the owners ticked, Others the calendars shared with this person, Mine the grants they have made.
	With   []string
	Others []cal.Shared
	Mine   []cal.Share
	People []docsPerson
	Teams  []calTeam
}

type docsPerson struct{ ID, Name string }
type calTeam struct{ ID, Name string }

// calendarSharing reads the sharing section and adds the ticked colleagues' events to the entries.
func (s *Server) calendarSharing(r *http.Request, from, to time.Time, entries *[]cal.Entry, draw bool) *CalSharePage {
	sh, ok := s.calendar.(cal.Sharing)
	if !ok {
		return nil
	}
	id := auth.From(r.Context())
	pg := &CalSharePage{With: r.URL.Query()["with"]}
	var err error
	if pg.Others, err = sh.SharedWithMe(r.Context(), id.OrgID, id.PrincipalID); err != nil {
		s.log.WarnContext(r.Context(), "shared calendars", "error", err)
		return nil
	}
	pg.Mine, _ = sh.MyShares(r.Context(), id.OrgID, id.PrincipalID)
	if !draw {
		pg.With = nil
	}
	if len(pg.With) > 0 {
		if extra, err := sh.SharedBetween(r.Context(), id.OrgID, id.PrincipalID, pg.With, from, to); err == nil {
			*entries = append(*entries, extra...)
			sort.SliceStable(*entries, func(i, j int) bool { return (*entries)[i].StartsAt.Before((*entries)[j].StartsAt) })
		}
	}
	if people, err := s.assignable(r); err == nil {
		for _, p := range people {
			if p.ID != id.PrincipalID {
				pg.People = append(pg.People, docsPerson{ID: p.ID, Name: p.Name})
			}
		}
	}
	if s.teams != nil {
		if ts, err := s.teams.List(r.Context(), id.OrgID); err == nil {
			for _, t := range ts {
				pg.Teams = append(pg.Teams, calTeam{ID: t.ID, Name: t.Name})
			}
		}
	}
	return pg
}

func (s *Server) postCalendarShare(w http.ResponseWriter, r *http.Request) {
	sh, ok := s.calendar.(cal.Sharing)
	if !ok {
		s.fail(w, r, http.StatusNotFound, "calendars are not shared on this deployment")
		return
	}
	if err := r.ParseForm(); err != nil {
		s.fail(w, r, http.StatusBadRequest, "malformed form")
		return
	}
	id := auth.From(r.Context())
	kind, who := "person", r.FormValue("person")
	if t := r.FormValue("team"); t != "" {
		kind, who = "team", t
	}
	if err := sh.Share(r.Context(), id.OrgID, id.PrincipalID, kind, who, r.FormValue("edit") == "1"); err != nil {
		s.fail(w, r, http.StatusBadRequest, "pick somebody else to share with")
		return
	}
	http.Redirect(w, r, "/calendar", http.StatusSeeOther)
}

func (s *Server) postCalendarUnshare(w http.ResponseWriter, r *http.Request) {
	sh, ok := s.calendar.(cal.Sharing)
	if !ok {
		s.fail(w, r, http.StatusNotFound, "calendars are not shared on this deployment")
		return
	}
	id := auth.From(r.Context())
	if err := sh.Unshare(r.Context(), id.OrgID, id.PrincipalID, r.PathValue("id")); err != nil {
		s.fail(w, r, http.StatusNotFound, "that share is not there")
		return
	}
	http.Redirect(w, r, "/calendar", http.StatusSeeOther)
}

// DAVPage is the section for a phone or desktop calendar app: the address to give it and the app passwords made so far.
type DAVPage struct {
	// On is false when this deployment has no CalDAV endpoint.
	On        bool
	CalURL    string
	CardURL   string
	Passwords []dav.Password
	// New is the app password just made. Its secret is shown once.
	New *DAVNew
}

// DAVNew is a user name and secret that exist in the clear only on the page that made them.
type DAVNew struct{ Label, Username, Secret string }

func (s *Server) davPage(r *http.Request, fresh *DAVNew) *DAVPage {
	if s.davPW == nil {
		return &DAVPage{}
	}
	id := auth.From(r.Context())
	list, err := s.davPW.List(r.Context(), id.PrincipalID)
	if err != nil {
		s.log.ErrorContext(r.Context(), "dav passwords", "error", err)
	}
	return &DAVPage{On: true, CalURL: s.baseURL + dav.CalPrefix + "/", CardURL: s.baseURL + dav.CardPrefix + "/", Passwords: list, New: fresh}
}

// postCalendarDAV makes an app password for one device. The page it answers with is the only place the secret is ever shown.
func (s *Server) postCalendarDAV(w http.ResponseWriter, r *http.Request) {
	id := auth.From(r.Context())
	if s.davPW == nil {
		s.fail(w, r, http.StatusNotFound, "no such page")
		return
	}
	if err := r.ParseForm(); err != nil {
		s.fail(w, r, http.StatusBadRequest, "malformed form")
		return
	}
	label := strings.TrimSpace(r.FormValue("label"))
	user, secret, err := s.davPW.Issue(r.Context(), id.OrgID, id.PrincipalID, label)
	if err != nil {
		s.log.ErrorContext(r.Context(), "issue dav password", "error", err)
		s.fail(w, r, http.StatusInternalServerError, "could not make an app password")
		return
	}
	if label == "" {
		label = "My phone"
	}
	w.Header().Set("Cache-Control", "no-store")
	s.calendarPage(w, r, &DAVNew{Label: label, Username: user, Secret: secret})
}

// postCalendarDAVRemove ends one device's app password.
func (s *Server) postCalendarDAVRemove(w http.ResponseWriter, r *http.Request) {
	id := auth.From(r.Context())
	if s.davPW == nil {
		s.fail(w, r, http.StatusNotFound, "no such page")
		return
	}
	if err := s.davPW.Revoke(r.Context(), id.PrincipalID, r.PathValue("id")); err != nil {
		s.log.ErrorContext(r.Context(), "revoke dav password", "error", err)
		s.fail(w, r, http.StatusInternalServerError, "could not remove that")
		return
	}
	http.Redirect(w, r, "/calendar", http.StatusSeeOther)
}
