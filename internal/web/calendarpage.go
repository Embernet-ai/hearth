package web

// The calendar, and the feed a phone subscribes to.
//
// The feed endpoint is the interesting one, and it is the reason this file has
// a handler registered outside the authenticated mux. A calendar application
// fetches a URL on a timer forever: it holds no cookie, it cannot be redirected
// to a sign-in page, and there is nobody sitting in front of it to type a
// password. So the URL carries a token and the handler resolves it itself.

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/Embernet-ai/hearth/internal/auth"
	cal "github.com/Embernet-ai/hearth/internal/calendar"
	"github.com/Embernet-ai/hearth/internal/dav"
	"github.com/Embernet-ai/hearth/internal/plant"
	"github.com/Embernet-ai/hearth/internal/userzone"
)

func (s *Server) getCalendar(w http.ResponseWriter, r *http.Request) { s.calendarPage(w, r, nil) }

// calendarPage draws the calendar. fresh is an app password just made, shown once on this render and nowhere else.
func (s *Server) calendarPage(w http.ResponseWriter, r *http.Request, fresh *DAVNew) {
	id := auth.From(r.Context())

	// A tap on an invitation, change, cancel or answer (push, inbox or mail) lands on the event's own day, with its box open.
	if to := s.eventLanding(r); to != "" {
		http.Redirect(w, r, to, http.StatusSeeOther)
		return
	}

	// Every day, week and hour on this page is the person's own: their zone, with daylight saving read from it.
	loc := s.loc(r)
	now := time.Now().In(loc)
	vw, focus := calView(r, now)
	from, to := calWindow(vw, focus)

	// The Executive Calendar and the company view are for super admins. A person who asks for one and is not is refused here, on the
	// server, whatever the page showed them.
	view, person := strings.TrimSpace(r.URL.Query().Get("view")), strings.TrimSpace(r.URL.Query().Get("person"))
	acc, ex := s.execAccess(r)
	if (view == "exec" || view == "all") && (!acc.All || (view == "exec" && acc.SpaceID == "")) {
		s.fail(w, r, http.StatusForbidden, "that calendar is for super admins")
		return
	}
	sh, _ := s.calendar.(cal.Sharing)
	// One colleague's calendar opens for a super admin, and for anybody it is shared with or who is on a team or in a department with
	// them. Anybody else is refused.
	var open *cal.Shared
	if person != "" && person != id.PrincipalID && !acc.All {
		if sh != nil {
			if others, err := sh.SharedWithMe(r.Context(), id.OrgID, id.PrincipalID); err == nil {
				for i := range others {
					if others[i].OwnerID == person {
						open = &others[i]
					}
				}
			}
		}
		if open == nil {
			s.fail(w, r, http.StatusForbidden, "that calendar is not shared with you")
			return
		}
	}

	entries, err := s.calendar.Between(r.Context(), id.OrgID, id.PrincipalID, from, to)
	if err != nil {
		s.log.ErrorContext(r.Context(), "calendar", "error", err)
		s.fail(w, r, http.StatusInternalServerError, "could not read the calendar")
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

	// Colleagues' calendars: the ones shared with this person and their teammates'. Sharing is the Postgres calendar's; a deployment whose
	// calendar is kept elsewhere simply has no such lists.
	sharing := s.calendarSharing(r, nil)
	pr, _ := s.calendar.(cal.Prefs)
	var prefs map[string]cal.Pref
	if pr != nil {
		if p, err := pr.CalendarPrefs(r.Context(), id.PrincipalID); err == nil {
			prefs = p
		}
	}
	if prefs == nil {
		prefs = map[string]cal.Pref{}
	}

	// The left list.
	var inDepts map[string]bool
	if sp, ok := s.calendar.(interface {
		SpacesOf(context.Context, string) ([]string, error)
	}); ok {
		if ids, err := sp.SpacesOf(r.Context(), id.PrincipalID); err == nil {
			inDepts = map[string]bool{}
			for _, d := range ids {
				inDepts[d] = true
			}
		}
	}
	present := map[string]bool{}
	for _, e := range entries {
		present[entryKey(e, id.PrincipalID, false)] = true
	}
	var deptItems []CalItem
	var defaults = []string{"me"}
	if s.schedule != nil {
		defaults = append(defaults, vacationsKey)
	}
	for _, d := range departments {
		if inDepts != nil && !inDepts[d.ID] && !present[d.ID] {
			continue
		}
		deptItems = append(deptItems, CalItem{Key: d.ID, Name: d.Name})
		defaults = append(defaults, d.ID)
	}
	// the holiday calendars sit right under My calendar and show from the start
	var hols []CalItem
	for _, h := range cal.HolidayCalendars {
		hols = append(hols, CalItem{Key: h.Key, Name: h.Name})
		if h.ShownByDefault() {
			defaults = append(defaults, h.Key)
		}
	}
	shown := s.shownCalendars(r, pr, prefs, defaults)
	lists := []CalList{
		{Title: "My calendars", Items: []CalItem{{Key: "me", Name: "My calendar"}}},
		{Title: "Holidays", Items: hols},
	}
	// Vacations is everybody's approved time off, visible to the whole company, listed under My calendar.
	if s.schedule != nil {
		lists = append(lists, CalList{Title: "Vacations", Items: []CalItem{{Key: vacationsKey, Name: "Vacations"}}})
	}
	var mates, shared []CalItem
	if sharing != nil {
		for _, o := range sharing.Others {
			switch {
			case o.Mate:
				mates = append(mates, CalItem{Key: o.OwnerID, Name: o.OwnerName, Group: o.Group})
			case !o.Implicit:
				shared = append(shared, CalItem{Key: o.OwnerID, Name: o.OwnerName})
			}
		}
	}
	sort.SliceStable(mates, func(i, j int) bool {
		if mates[i].Group != mates[j].Group {
			return mates[i].Group < mates[j].Group
		}
		return mates[i].Name < mates[j].Name
	})
	if len(mates) > 0 {
		lists = append(lists, CalList{Title: "My team", Items: mates})
	}
	if len(shared) > 0 {
		lists = append(lists, CalList{Title: "Shared with me", Items: shared})
	}
	if len(deptItems) > 0 {
		lists = append(lists, CalList{Title: "Departments", Items: deptItems})
	}
	known := map[string]bool{}
	for li := range lists {
		for i := range lists[li].Items {
			lists[li].Items[i].On = shown[lists[li].Items[i].Key]
			known[lists[li].Items[i].Key] = true
		}
	}

	var execPage *ExecPage
	byPerson := view == "all" || person != ""
	switch {
	case ex != nil && acc.All:
		execPage = &ExecPage{On: true, View: view, Person: person, SpaceID: acc.SpaceID, SpaceName: acc.SpaceName, PrivateOn: ex.PrivateEvents()}
		if entries, err = s.execEntries(r, ex, acc, execPage, entries, from, to); err != nil {
			s.log.ErrorContext(r.Context(), "calendar executive", "error", err)
			s.fail(w, r, http.StatusInternalServerError, "could not read the calendar")
			return
		}
	case open != nil:
		execPage = &ExecPage{PrivateOn: true}
		if entries, err = sh.SharedBetween(r.Context(), id.OrgID, id.PrincipalID, []string{person}, from, to); err != nil {
			s.log.ErrorContext(r.Context(), "calendar person", "error", err)
			s.fail(w, r, http.StatusInternalServerError, "could not read the calendar")
			return
		}
		execPage.Legend = []docsPerson{{ID: person, Name: open.OwnerName}}
	case ex != nil:
		execPage = &ExecPage{PrivateOn: ex.PrivateEvents()}
	}
	if view == "" && person == "" {
		// the ticked colleagues' events, then the ticked holiday calendars, then whatever is not ticked comes off
		if sharing != nil && sh != nil {
			var with []string
			for _, o := range sharing.Others {
				if shown[o.OwnerID] {
					with = append(with, o.OwnerID)
				}
			}
			sharing.With = with
			if len(with) > 0 {
				if extra, err := sh.SharedBetween(r.Context(), id.OrgID, id.PrincipalID, with, from, to); err == nil {
					entries = append(entries, extra...)
				}
			}
		}
		// Approved time off is one calendar for the company. The "Out" events the approval also files on a department's calendar
		// are the same days, so they come off the department lists and show here once, under Vacations.
		entries = dropOutEvents(entries)
		if shown[vacationsKey] && s.schedule != nil {
			if offs, err := s.schedule.ApprovedOff(r.Context(), id.OrgID, from, to); err == nil {
				entries = append(entries, vacationEntries(offs)...)
			}
		}
		for _, h := range cal.HolidayCalendars {
			if shown[h.Key] {
				entries = append(entries, cal.HolidayEntries(h.Key, from, to)...)
			}
		}
		var kept []cal.Entry
		for _, e := range entries {
			k := entryKey(e, id.PrincipalID, false)
			if known[k] && !shown[k] {
				continue
			}
			kept = append(kept, e)
		}
		entries = kept
	}
	inZone(entries, loc)
	sort.SliceStable(entries, func(i, j int) bool { return entries[i].StartsAt.Before(entries[j].StartsAt) })
	var keys []string
	for i := range entries {
		entries[i].Key = entryKey(entries[i], id.PrincipalID, byPerson)
		keys = append(keys, entries[i].Key)
	}
	for _, l := range lists {
		for _, it := range l.Items {
			keys = append(keys, it.Key)
		}
	}
	var pins map[string]string
	if pp, ok := s.calendar.(interface {
		Pins(context.Context, string) (map[string]string, error)
	}); ok {
		pins, _ = pp.Pins(r.Context(), id.OrgID)
	}
	colors := calColors(prefs, pins, id.PrincipalID, uniq(append(keys, "me")))
	for li := range lists {
		for i := range lists[li].Items {
			lists[li].Items[i].Color = colors[lists[li].Items[i].Key]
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

	keep := ""
	if view != "" {
		keep += "&view=" + url.QueryEscape(view)
	}
	if person != "" {
		keep += "&person=" + url.QueryEscape(person)
	}
	today := startOfDay(now)
	cp := &CalPage{
		View: vw, Date: focus.Format("2006-01-02"), Heading: calHeading(vw, focus, from),
		Prev: calQuery(vw, calStep(vw, focus, -1, today), keep), Next: calQuery(vw, calStep(vw, focus, 1, today), keep), Today: calQuery(vw, today, keep),
		Month: int(focus.Month()), Year: focus.Year(),
		Views: map[string]string{"month": calQuery("month", focus, keep), "week": calQuery("week", focus, keep), "day": calQuery("day", focus, keep)},
		Lists: lists, Colors: colors, Me: id.PrincipalID, Here: r.URL.RequestURI(), Person: person,
		Agenda: agendaOf(entries, focus),
	}
	for y := focus.Year() - 5; y <= focus.Year()+5; y++ {
		cp.Years = append(cp.Years, y)
	}
	cp.Mini, cp.MiniHeading = calMini(vw, focus, keep)
	mp := time.Date(focus.Year(), focus.Month()-1, 1, 0, 0, 0, 0, loc)
	mn := time.Date(focus.Year(), focus.Month()+1, 1, 0, 0, 0, 0, loc)
	cp.MiniPrev, cp.MiniNext = calQuery(vw, onceInMonth(mp, today), keep), calQuery(vw, onceInMonth(mn, today), keep)
	switch {
	case person != "" && open != nil:
		cp.AgendaOf = open.OwnerName
	case person != "" && execPage != nil:
		for _, p := range execPage.People {
			if p.ID == person {
				cp.AgendaOf = p.Name
			}
		}
	}
	if vw != "month" {
		cp.Cols = calDays(from, to, entries)
	}
	if people, err := s.assignable(r); err == nil {
		for _, p := range people {
			if p.ID != id.PrincipalID && !p.Automation {
				cp.Guests = append(cp.Guests, docsPerson{ID: p.ID, Name: p.Name})
			}
		}
	}

	pgd := page{
		Title:       "Calendar",
		Entries:     entries,
		Month:       focus,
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
		Cal:       cp,
		// A calendar uses the whole width of the window: the month needs it for titles to read.
		Wide: true,
	}
	if vw == "month" {
		pgd.Days = monthGrid(time.Date(focus.Year(), focus.Month(), 1, 0, 0, 0, 0, loc), entries)
		pgd.PrevMonth = focus.AddDate(0, -1, 0).Format("2006-01")
		pgd.NextMonth = focus.AddDate(0, 1, 0).Format("2006-01")
	}
	s.render(w, r, "calendar", pgd)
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

	today := time.Now().In(first.Location())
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
	start, err := parseWhen(r.FormValue("starts"), allDay, s.loc(r))
	if err != nil {
		s.fail(w, r, http.StatusBadRequest, "that is not a date and time")
		return
	}
	end := start.Add(time.Hour)
	if v := strings.TrimSpace(r.FormValue("ends")); v != "" {
		if parsed, err := parseWhen(v, allDay, s.loc(r)); err == nil {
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
	back := "/calendar?date=" + start.Format("2006-01-02")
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
	guests := s.eventGuests(r, id.PrincipalID, r.Form["guests"])
	var err2 error
	var made *cal.Entry
	// An event for a colleague whose calendar was shared with edit rights goes on their calendar.
	if owner := strings.TrimSpace(r.FormValue("calendar")); owner != "" && owner != id.PrincipalID {
		sh, ok := s.calendar.(cal.Sharing)
		if !ok {
			s.fail(w, r, http.StatusNotFound, "calendars are not shared on this deployment")
			return
		}
		made, err2 = sh.CreateOn(r.Context(), id.OrgID, id.PrincipalID, owner, params)
	} else {
		made, err2 = s.calendar.Create(r.Context(), id.OrgID, id.PrincipalID, params)
	}
	if err := err2; err != nil {
		s.log.WarnContext(r.Context(), "create event refused", "error", err)
		s.fail(w, r, http.StatusBadRequest, strings.TrimPrefix(err.Error(), "calendar: "))
		return
	}
	s.setReminder(r, id.OrgID, id.PrincipalID, made.ID)
	if err2 == nil && len(guests) > 0 {
		owner := id.PrincipalID
		if o := strings.TrimSpace(r.FormValue("calendar")); o != "" {
			owner = o
		}
		s.inviteGuests(r, owner, made, params, guests)
	}
	http.Redirect(w, r, back, http.StatusSeeOther)
}

// parseWhen accepts the two shapes the form produces: a date for an all-day
// event, and a local date and time for anything else.
//
// A datetime-local box sends no zone, so it is read in the zone of the person who typed it (loc), with daylight saving read from that
// zone on that day. An all-day date is a date and not an instant: it is anchored to the company zone, the zone every all-day event
// already sits in, and is shown as the same date to everybody (userzone.Float).
func parseWhen(v string, allDay bool, loc *time.Location) (time.Time, error) {
	v = strings.TrimSpace(v)
	if allDay {
		return time.ParseInLocation("2006-01-02", v, time.Local)
	}
	if loc == nil {
		loc = time.Local
	}
	return userzone.ParseLocal("2006-01-02T15:04", v, loc)
}

// repeatRule reads the page's repeat controls into a rule, or "" when the event does not repeat.
func repeatRule(r *http.Request, start time.Time) (string, error) {
	f := cal.RuleForm{Freq: r.FormValue("repeat"), Days: r.Form["days"], MonthMode: r.FormValue("month_mode"), End: r.FormValue("end"), Start: start}
	f.Interval, _ = strconv.Atoi(strings.TrimSpace(r.FormValue("interval")))
	f.Count, _ = strconv.Atoi(strings.TrimSpace(r.FormValue("count")))
	if u := strings.TrimSpace(r.FormValue("until")); u != "" {
		d, err := time.ParseInLocation("2006-01-02", u, start.Location())
		if err != nil {
			return "", fmt.Errorf("that last day is not a date")
		}
		// The whole of the last day counts.
		f.Until = d.AddDate(0, 0, 1).Add(-time.Second)
	}
	return cal.BuildRule(f)
}

// postCalendarEdit changes an event. A repeating one is changed for this occurrence, this and the following ones, or all of them; a single
// one in place. Either way its guests read the organizer's event, so they see the change, and each is told. The guest list on the form,
// when it carries one (guests_set), becomes the event's guest list.
func (s *Server) postCalendarEdit(w http.ResponseWriter, r *http.Request) {
	id := auth.From(r.Context())
	if err := r.ParseForm(); err != nil {
		s.fail(w, r, http.StatusBadRequest, "malformed form")
		return
	}
	evID := r.PathValue("id")
	allDay := r.FormValue("all_day") != ""
	start, err := parseWhen(r.FormValue("starts"), allDay, s.loc(r))
	if err != nil {
		s.fail(w, r, http.StatusBadRequest, "that is not a date and time")
		return
	}
	end := start.Add(time.Hour)
	if v := strings.TrimSpace(r.FormValue("ends")); v != "" {
		if parsed, perr := parseWhen(v, allDay, s.loc(r)); perr == nil {
			end = parsed
		}
	} else if allDay {
		end = start
	}
	params := cal.Params{Title: r.FormValue("title"), Notes: r.FormValue("notes"), Place: r.FormValue("location"), StartsAt: start, EndsAt: end, AllDay: allDay}
	if cal.IsOccurrence(evID) {
		rep, ok := s.calendar.(cal.Repeater)
		if !ok {
			s.fail(w, r, http.StatusNotFound, "repeating events are not on in this deployment")
			return
		}
		err = rep.ChangeScoped(r.Context(), id.OrgID, id.PrincipalID, evID, cal.ParseScope(r.FormValue("scope")), params)
	} else if up, ok := s.calendar.(cal.Updater); ok {
		err = up.Update(r.Context(), id.OrgID, id.PrincipalID, evID, params)
	} else {
		s.fail(w, r, http.StatusNotFound, "events cannot be changed on this deployment")
		return
	}
	switch {
	case errors.Is(err, cal.ErrNotFound), errors.Is(err, cal.ErrNotARepeat):
		s.fail(w, r, http.StatusForbidden, "that is not yours to change")
		return
	case err != nil:
		s.fail(w, r, http.StatusBadRequest, strings.TrimPrefix(err.Error(), "calendar: "))
		return
	}
	if r.FormValue("guests_set") != "" {
		s.setGuests(r, evID, params, s.eventGuests(r, id.PrincipalID, r.Form["guests"]))
	}
	s.setReminder(r, id.OrgID, id.PrincipalID, evID)
	http.Redirect(w, r, backToCalendar(r.FormValue("back")), http.StatusSeeOther)
}

// postCalendarRespond is a guest's answer to an invitation: yes, no or maybe. The organizer is told.
func (s *Server) postCalendarRespond(w http.ResponseWriter, r *http.Request) {
	id := auth.From(r.Context())
	_ = r.ParseForm()
	gs, ok := s.calendar.(cal.GuestStore)
	if !ok || gs.Guests() == nil {
		s.fail(w, r, http.StatusNotFound, "invitations are not on in this deployment")
		return
	}
	if _, ok := cal.ParseAnswer(r.FormValue("answer")); !ok {
		s.fail(w, r, http.StatusBadRequest, "answer yes, no or maybe")
		return
	}
	switch err := gs.Guests().Respond(r.Context(), id.OrgID, id.PrincipalID, cal.KeyOf(r.PathValue("id")), r.FormValue("answer")); {
	case errors.Is(err, cal.ErrNotFound):
		s.fail(w, r, http.StatusForbidden, "you were not invited to that")
		return
	case err != nil:
		s.log.ErrorContext(r.Context(), "answer an invitation", "error", err)
		s.fail(w, r, http.StatusInternalServerError, "could not save your answer")
		return
	}
	http.Redirect(w, r, backToCalendar(r.FormValue("back")), http.StatusSeeOther)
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

// calendarSharing reads the sharing section: the calendars shared with this person or open to them as a teammate, the grants they have made, and
// the people and teams to give theirs to. It adds nothing to the page's entries: the page decides which calendars are ticked.
func (s *Server) calendarSharing(r *http.Request, with []string) *CalSharePage {
	sh, ok := s.calendar.(cal.Sharing)
	if !ok {
		return nil
	}
	id := auth.From(r.Context())
	pg := &CalSharePage{With: with}
	var err error
	if pg.Others, err = sh.SharedWithMe(r.Context(), id.OrgID, id.PrincipalID); err != nil {
		s.log.WarnContext(r.Context(), "shared calendars", "error", err)
		return nil
	}
	pg.Mine, _ = sh.MyShares(r.Context(), id.OrgID, id.PrincipalID)
	if people, err := s.assignable(r); err == nil {
		for _, p := range people {
			if p.ID != id.PrincipalID && !p.Automation {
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

// eventLanding is the address of the day an event is on, with the event's id after the hash so the page opens its box, for a request of
// /calendar?event=<id> that names no date. It answers only for an event that is the viewer's own or that names the viewer as a guest, or
// for a super admin; any other request is drawn as the plain calendar. "" means draw the page.
func (s *Server) eventLanding(r *http.Request) string {
	ev := strings.TrimSpace(r.URL.Query().Get("event"))
	if ev == "" || r.URL.Query().Get("date") != "" {
		return ""
	}
	gs, ok := s.calendar.(cal.GuestStore)
	if !ok || gs.Guests() == nil {
		return ""
	}
	id := auth.From(r.Context())
	key := cal.KeyOf(ev)
	e, found := gs.Guests().Info(r.Context(), id.OrgID, key)
	if !found {
		return ""
	}
	mine := e.OwnerID == id.PrincipalID
	if !mine {
		if list, err := gs.Guests().List(r.Context(), id.OrgID, key); err == nil {
			for _, a := range list {
				mine = mine || a.ID == id.PrincipalID
			}
		}
	}
	if acc, _ := s.execAccess(r); !mine && !acc.All {
		return ""
	}
	day := e.StartsAt
	if _, was, occ := cal.ParseOccurrenceID(ev); occ {
		day = was
	} else if today := startOfDay(time.Now()); e.SeriesID != "" && day.Before(today) {
		day = today
	}
	return "/calendar?v=day&date=" + day.In(time.Local).Format("2006-01-02") + "#ev-" + ev
}

// setReminder keeps the reminder the form chose for the person who saved it. A form with no reminder field (a drag, a calendar app) leaves what
// was chosen alone.
func (s *Server) setReminder(r *http.Request, orgID, principalID, eventID string) {
	rs := cal.RemindersService()
	mins, set := cal.ParseMinutes(r.FormValue("reminder"))
	if rs == nil || !set || eventID == "" {
		return
	}
	if err := rs.Set(r.Context(), orgID, principalID, eventID, mins); err != nil {
		s.log.WarnContext(r.Context(), "set reminder", "event", eventID, "error", err)
	}
}
