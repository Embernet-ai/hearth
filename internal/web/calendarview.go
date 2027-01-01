package web

// The calendar's views and its left list: Month, Week and Day (Google Calendar,
// https://support.google.com/calendar/answer/6110849), a small month beside them
// (https://support.google.com/calendar/answer/37082), a list of calendars to show and hide with a colour each
// (https://support.google.com/calendar/answer/37100 and https://support.google.com/calendar/answer/37102), the day's agenda
// on the right, and the built-in holiday calendars (https://support.google.com/calendar/answer/13748).

import (
	"context"
	"net/http"
	"net/url"
	"sort"
	"strings"
	"time"

	"github.com/Embernet-ai/hearth/internal/auth"
	cal "github.com/Embernet-ai/hearth/internal/calendar"
	"github.com/Embernet-ai/hearth/internal/core"
	"github.com/Embernet-ai/hearth/internal/notify"
	"github.com/Embernet-ai/hearth/internal/schedule"
)

// CalItem is one calendar in the left list.
type CalItem struct {
	// Key is what the list stores and what an entry names: "me", a person's id, a department's id or a holiday calendar.
	Key, Name, Group, Color string
	On                      bool
}

// CalList is a titled run of calendars in the left list.
type CalList struct {
	Title string
	Items []CalItem
}

// CalMini is one day of the small month.
type CalMini struct {
	Date                              time.Time
	Href                              string
	InMonth, Today, Selected, InFocus bool
}

// CalPage is what the calendar draws besides the entries: the view, the window, the left list and the right-hand agenda.
type CalPage struct {
	// View is month, week or day. Date is the day in focus, as 2006-01-02.
	View, Date string
	// Heading is the words over the grid, such as "December 2026".
	Heading string
	// Prev, Next and Today are the addresses of the buttons of the same name.
	Prev, Next, Today string
	// Month and Year are the focus's own, for the pickers, and Years the years on offer.
	Month, Year int
	Years       []int
	// Views are the three addresses that switch the view, keeping the day.
	Views map[string]string
	// Cols are the days of a week or a day, with their entries; for a month the grid is Days.
	Cols []calendarDay
	// Mini is the small month, and MiniPrev, MiniNext move it.
	Mini               [][]CalMini
	MiniHeading        string
	MiniPrev, MiniNext string
	// Agenda is the focus day's entries, and AgendaOf whose calendar they are.
	Agenda   []cal.Entry
	AgendaOf string
	// Lists is the left list; Colors the colour of every calendar a key names, which is also the colour of its entries.
	Lists  []CalList
	Colors map[string]string
	// Guests are the people from the office an event can invite.
	Guests []docsPerson
	// Me is the signed-in person's own id, and Here is this page's address, which a colour change returns to.
	Me, Here string
	// Holidays are the built-in holiday calendars on offer.
	Holidays []CalItem
	// Person is "" for one's own calendars, or the colleague whose calendar is open.
	Person string
}

// calView reads the view and the day in focus from the address: v=month|week|day, and date=2006-01-02 or the picker's y and m (or
// the older month=2006-01).
func calView(r *http.Request, now time.Time) (view string, focus time.Time) {
	q := r.URL.Query()
	view = q.Get("v")
	if view != "week" && view != "day" {
		view = "month"
	}
	loc := now.Location()
	today := startOfDay(now)
	focus = today
	switch {
	case q.Get("date") != "":
		if d, err := time.ParseInLocation("2006-01-02", q.Get("date"), loc); err == nil {
			focus = d
		}
	case q.Get("y") != "" && q.Get("m") != "":
		if d, err := time.ParseInLocation("2006-1", q.Get("y")+"-"+q.Get("m"), loc); err == nil {
			focus = onceInMonth(d, today)
		}
	case q.Get("month") != "":
		if d, err := time.ParseInLocation("2006-01", q.Get("month"), loc); err == nil {
			focus = onceInMonth(d, today)
		}
	}
	return view, focus
}

// onceInMonth is today when the month is this one, and the first of the month otherwise.
func onceInMonth(first, today time.Time) time.Time {
	if first.Year() == today.Year() && first.Month() == today.Month() {
		return today
	}
	return time.Date(first.Year(), first.Month(), 1, 0, 0, 0, 0, first.Location())
}

// calWindow is the days a view reads: the month's grid, the week, or the day. to is exclusive.
func calWindow(view string, focus time.Time) (from, to time.Time) {
	switch view {
	case "week":
		from = startOfDay(focus)
		for from.Weekday() != time.Sunday {
			from = from.AddDate(0, 0, -1)
		}
		return from, from.AddDate(0, 0, 7)
	case "day":
		return startOfDay(focus), startOfDay(focus).AddDate(0, 0, 1)
	}
	first := time.Date(focus.Year(), focus.Month(), 1, 0, 0, 0, 0, focus.Location())
	from = first
	for from.Weekday() != time.Sunday {
		from = from.AddDate(0, 0, -1)
	}
	to = first.AddDate(0, 1, 0)
	for to.Weekday() != time.Sunday {
		to = to.AddDate(0, 0, 1)
	}
	return from, to
}

// calStep is the day a Previous or Next button goes to.
func calStep(view string, focus time.Time, dir int, today time.Time) time.Time {
	switch view {
	case "week":
		return focus.AddDate(0, 0, 7*dir)
	case "day":
		return focus.AddDate(0, 0, dir)
	}
	return onceInMonth(time.Date(focus.Year(), focus.Month()+time.Month(dir), 1, 0, 0, 0, 0, focus.Location()), today)
}

func calHeading(view string, focus, from time.Time) string {
	switch view {
	case "week":
		end := from.AddDate(0, 0, 6)
		if from.Month() == end.Month() {
			return from.Format("Jan 2") + " to " + end.Format("2, 2006")
		}
		if from.Year() == end.Year() {
			return from.Format("Jan 2") + " to " + end.Format("Jan 2, 2006")
		}
		return from.Format("Jan 2, 2006") + " to " + end.Format("Jan 2, 2006")
	case "day":
		return focus.Format("Monday, January 2, 2006")
	}
	return focus.Format("January 2006")
}

// calQuery builds the address of a view on a day, keeping the person or the Executive view that is open.
func calQuery(view string, d time.Time, keep string) string {
	return "/calendar?v=" + view + "&date=" + d.Format("2006-01-02") + keep
}

// calDays lays a window out as days with their entries, one per day, for the week and the day view.
func calDays(from, to time.Time, entries []cal.Entry) []calendarDay {
	today := time.Now().In(from.Location())
	var cols []calendarDay
	for d := from; d.Before(to); d = d.AddDate(0, 0, 1) {
		c := calendarDay{Date: d, InMonth: true, Today: sameDay(d, today)}
		for _, e := range entries {
			if !e.StartsAt.After(endOfDay(d)) && !e.EndsAt.Before(startOfDay(d)) {
				c.Entries = append(c.Entries, e)
			}
		}
		cols = append(cols, c)
	}
	return cols
}

// calMini is the small month around the focus day. Its days open that day in the view now on screen.
func calMini(view string, focus time.Time, keep string) ([][]CalMini, string) {
	first := time.Date(focus.Year(), focus.Month(), 1, 0, 0, 0, 0, focus.Location())
	start := first
	for start.Weekday() != time.Sunday {
		start = start.AddDate(0, 0, -1)
	}
	end := first.AddDate(0, 1, 0)
	for end.Weekday() != time.Sunday {
		end = end.AddDate(0, 0, 1)
	}
	wFrom, wTo := calWindow(view, focus)
	var weeks [][]CalMini
	var wk []CalMini
	now := time.Now().In(focus.Location())
	for d := start; d.Before(end); d = d.AddDate(0, 0, 1) {
		wk = append(wk, CalMini{Date: d, Href: calQuery(view, d, keep), InMonth: d.Month() == first.Month(), Today: sameDay(d, now), Selected: sameDay(d, focus),
			InFocus: view == "week" && !d.Before(wFrom) && d.Before(wTo)})
		if len(wk) == 7 {
			weeks = append(weeks, wk)
			wk = nil
		}
	}
	return weeks, first.Format("January 2006")
}

// entryKey is the calendar an entry sits on. In the company view and one person's calendar every entry belongs to its owner.
func entryKey(e cal.Entry, me string, byPerson bool) string {
	switch {
	case e.Key != "":
		return e.Key
	case byPerson && e.OwnerID != "":
		// the company view and a picked person's view colour by person, even for an event filed under a department
		return e.OwnerID
	case e.SpaceID != "":
		return e.SpaceID
	case e.OwnerID != "" && e.OwnerID != me:
		return e.OwnerID
	}
	if byPerson {
		return me
	}
	return "me"
}

// shownCalendars is the set of calendars ticked: the ones in the address when the person has just ticked, otherwise what they saved,
// otherwise their own and their departments.
func (s *Server) shownCalendars(r *http.Request, pr cal.Prefs, prefs map[string]cal.Pref, defaults []string) map[string]bool {
	id := auth.From(r.Context())
	q := r.URL.Query()
	set := map[string]bool{}
	switch {
	case q.Get("set") == "1":
		keys := q["cal"]
		for _, k := range keys {
			set[k] = true
		}
		if pr != nil {
			if err := pr.SetShown(r.Context(), id.OrgID, id.PrincipalID, keys); err != nil {
				s.log.WarnContext(r.Context(), "calendar list save", "error", err)
			}
		}
	case prefs[cal.ListSaved].Shown:
		for k, p := range prefs {
			if p.Shown && k != cal.ListSaved {
				set[k] = true
			}
		}
	default:
		for _, k := range defaults {
			set[k] = true
		}
	}
	// an older address, ?with=<person>, still draws that person
	for _, w := range q["with"] {
		set[w] = true
	}
	return set
}

// calColors gives every key its colour: the person's choice, else the colour the key always has.
func calColors(prefs map[string]cal.Pref, pins map[string]string, me string, keys []string) map[string]string {
	out := map[string]string{}
	var free []string
	for _, k := range keys {
		pin := pins[k]
		if k == "me" {
			pin = pins[me]
		}
		switch c := prefs[k].Color; {
		case c != "":
			out[k] = c
		case pin != "":
			out[k] = pin
		default:
			free = append(free, k)
		}
	}
	for k, c := range cal.DistinctColors(free) {
		out[k] = c
	}
	return out
}

func uniq(in []string) []string {
	seen := map[string]bool{}
	var out []string
	for _, k := range in {
		if k != "" && !seen[k] {
			seen[k] = true
			out = append(out, k)
		}
	}
	sort.Strings(out)
	return out
}

// agendaOf is the focus day's entries, all-day first and then by start.
func agendaOf(entries []cal.Entry, day time.Time) []cal.Entry {
	var out []cal.Entry
	for _, e := range entries {
		if !e.StartsAt.After(endOfDay(day)) && !e.EndsAt.Before(startOfDay(day)) {
			out = append(out, e)
		}
	}
	sort.SliceStable(out, func(i, j int) bool {
		if out[i].AllDay != out[j].AllDay {
			return out[i].AllDay
		}
		return out[i].StartsAt.Before(out[j].StartsAt)
	})
	return out
}

// postCalendarPin pins a person to a colour for everyone, or "" lets the palette colour them again. Super admins only.
func (s *Server) postCalendarPin(w http.ResponseWriter, r *http.Request) {
	id := auth.From(r.Context())
	pr, ok := s.calendar.(interface {
		SetPin(ctx context.Context, orgID, personID, color string) error
	})
	if !ok || !id.Subjects.Super() {
		s.fail(w, r, http.StatusForbidden, "only a super admin pins a calendar colour")
		return
	}
	if err := r.ParseForm(); err != nil {
		s.fail(w, r, http.StatusBadRequest, "malformed form")
		return
	}
	if err := pr.SetPin(r.Context(), id.OrgID, strings.TrimSpace(r.FormValue("person")), strings.TrimSpace(r.FormValue("color"))); err != nil {
		s.fail(w, r, http.StatusBadRequest, "that is not a person or a colour")
		return
	}
	http.Redirect(w, r, backToCalendar(r.FormValue("back")), http.StatusSeeOther)
}

// postCalendarColor saves the colour a person gave one calendar. "" puts it back.
func (s *Server) postCalendarColor(w http.ResponseWriter, r *http.Request) {
	id := auth.From(r.Context())
	pr, ok := s.calendar.(cal.Prefs)
	if !ok {
		s.fail(w, r, http.StatusNotFound, "colours are not kept on this deployment")
		return
	}
	if err := r.ParseForm(); err != nil {
		s.fail(w, r, http.StatusBadRequest, "malformed form")
		return
	}
	if err := pr.SetColor(r.Context(), id.OrgID, id.PrincipalID, strings.TrimSpace(r.FormValue("target")), strings.TrimSpace(r.FormValue("color"))); err != nil {
		s.fail(w, r, http.StatusBadRequest, "that is not a colour")
		return
	}
	http.Redirect(w, r, backToCalendar(r.FormValue("back")), http.StatusSeeOther)
}

// backToCalendar keeps a return address on the calendar page, whatever the form said.
func backToCalendar(back string) string {
	u, err := url.Parse(back)
	if err != nil || u.Host != "" || u.Scheme != "" || u.Path != "/calendar" {
		return "/calendar"
	}
	return "/calendar?" + u.RawQuery
}

// eventGuests are the people from the office named on the add form, each checked against the people this person may reach, so a guest id
// from nowhere adds nobody.
func (s *Server) eventGuests(r *http.Request, me string, asked []string) []docsPerson {
	if len(asked) == 0 {
		return nil
	}
	people, err := s.assignable(r)
	if err != nil {
		return nil
	}
	byID := map[string]string{}
	for _, p := range people {
		byID[p.ID] = p.Name
	}
	var out []docsPerson
	seen := map[string]bool{me: true}
	for _, g := range asked {
		g = strings.TrimSpace(g)
		if name, ok := byID[g]; ok && !seen[g] {
			seen[g] = true
			out = append(out, docsPerson{ID: g, Name: name})
		}
	}
	return out
}

// guestStore is the attendee list of the calendar store, or nil when this deployment keeps none.
func (s *Server) guestStore() *cal.Attendees {
	if gs, ok := s.calendar.(cal.GuestStore); ok {
		return gs.Guests()
	}
	return nil
}

func guestIDs(gs []docsPerson) []string {
	var ids []string
	for _, g := range gs {
		ids = append(ids, g.ID)
	}
	return ids
}

// inviteGuests makes the people named guests of the event the organizer just made. The event stays one record: nothing is copied onto
// the guests' calendars. They read the organizer's event, so a change or a cancel reaches them, and each is told by the inbox, by push, and by
// mail as they asked to be told.
func (s *Server) inviteGuests(r *http.Request, owner string, made *cal.Entry, p cal.Params, guests []docsPerson) {
	att := s.guestStore()
	if att == nil || made == nil {
		return
	}
	id := auth.From(r.Context())
	info := cal.Entry{Title: strings.TrimSpace(p.Title), StartsAt: p.StartsAt, AllDay: p.AllDay, Place: strings.TrimSpace(p.Place)}
	if _, err := att.Invite(r.Context(), id.OrgID, owner, id.PrincipalID, cal.KeyOf(made.ID), info, guestIDs(guests)); err != nil {
		s.log.WarnContext(r.Context(), "invite guests", "event", made.ID, "error", err)
	}
}

// setGuests makes this the event's guest list: people added are invited, people left off are taken off and told.
func (s *Server) setGuests(r *http.Request, evID string, p cal.Params, guests []docsPerson) {
	att := s.guestStore()
	if att == nil {
		return
	}
	id := auth.From(r.Context())
	key := cal.KeyOf(evID)
	owner := att.OwnerOf(r.Context(), id.OrgID, key)
	if owner == "" {
		owner = id.PrincipalID
	}
	info := cal.Entry{Title: strings.TrimSpace(p.Title), StartsAt: p.StartsAt, AllDay: p.AllDay, Place: strings.TrimSpace(p.Place)}
	if err := att.SetGuests(r.Context(), id.OrgID, owner, id.PrincipalID, key, info, guestIDs(guests)); err != nil {
		s.log.WarnContext(r.Context(), "set guests", "event", evID, "error", err)
	}
}

// NewCalendarNotifier tells people what happens to an event they were invited to, and the organizer what each guest answered: in the
// inbox, on their devices, and by mail the way they chose.
func NewCalendarNotifier(n *notify.Service) cal.Notifier { return calendarNotifier{n} }

type calendarNotifier struct{ n *notify.Service }

func (c calendarNotifier) Tell(ctx context.Context, note cal.Note) {
	// What the note says is the recipient's own clock: an event at 10:00 in Cleveland reads 09:00 to somebody in Mexico City. An all-day
	// event is a date, the same date for everybody.
	loc := c.n.ZoneOf(ctx, note.To)
	note.In = loc
	when := cal.WhenText(note.At, note.AllDay, loc)
	if note.At.IsZero() {
		when = ""
	}
	title, reason, excerpt := note.Title, notify.ReasonChanged, ""
	switch note.Kind {
	case cal.NoteInvite:
		reason, title = notify.ReasonInvited, note.Title+", "+when
		excerpt = note.Place
	case cal.NoteChanged:
		title = note.Title + " (now " + when + ")"
		excerpt = strings.TrimSpace(note.Place + " " + note.Detail)
	case cal.NoteCancelled:
		reason, title = notify.ReasonCancelled, note.Title+" ("+when+")"
		excerpt = note.Detail
	case cal.NoteAnswer:
		reason, title = notify.ReasonAnswered, note.Title+": "+note.Answer
		excerpt = when
	case cal.NoteReminder:
		reason, title = notify.ReasonDueSoon, cal.ReminderTitle(note)
		excerpt = note.Place
	}
	stamp := note.Stamp
	if stamp == "" {
		stamp = time.Now().UTC().Format(time.RFC3339Nano)
	}
	_, _ = c.n.DeliverAndMail(ctx, notify.Delivery{
		OrgID: note.OrgID, PrincipalID: note.To, Reason: reason, Title: title, Excerpt: excerpt, ActorID: note.Actor,
		Ref:       core.Ref{Type: core.EntityCalendarEvent, ID: note.EventKey},
		DedupeKey: "cal-" + note.Kind + ":" + note.EventKey + ":" + note.To + ":" + stamp,
	})
}

// vacationsKey is the calendar of everybody's approved time off.
const vacationsKey = "vacations"

// outPrefix is how the approval titles the event it files on a department's calendar.
const outPrefix = "Out: "

func dropOutEvents(in []cal.Entry) []cal.Entry {
	out := in[:0:0]
	for _, e := range in {
		if e.Kind == cal.KindEvent && strings.HasPrefix(e.Title, outPrefix) {
			continue
		}
		out = append(out, e)
	}
	return out
}

// vacationEntries turns approved time off into all-day entries on the Vacations calendar, read only.
func vacationEntries(offs []schedule.Off) []cal.Entry {
	var out []cal.Entry
	for _, o := range offs {
		out = append(out, cal.Entry{ID: "vacation:" + o.PersonID + ":" + o.StartsOn.Format("2006-01-02"), Kind: cal.KindHoliday,
			Title: "Out: " + o.Name, AllDay: true, Key: vacationsKey,
			StartsAt: o.StartsOn, EndsAt: o.EndsOn.AddDate(0, 0, 1)})
	}
	return out
}
