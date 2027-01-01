package stores

import (
	"context"
	"errors"
	"fmt"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/google/uuid"

	"github.com/Embernet-ai/hearth/internal/calendar"
	"github.com/Embernet-ai/hearth/internal/emberops"
	"github.com/Embernet-ai/hearth/internal/emberops/mapping"
)

// CalendarPeople is what Hearth knows about whose calendar is whose: which
// departments a person is in or manages, who a feed token belongs to, and the
// Google events cached for them. *calendar.Service provides it.
type CalendarPeople interface {
	FeedOwner(ctx context.Context, token string) (orgID, principalID, name string, err error)
	SpacesOf(ctx context.Context, principalID string) ([]string, error)
	Between(ctx context.Context, orgID, principalID string, from, to time.Time) ([]calendar.Entry, error)
}

var _ CalendarPeople = (*calendar.Service)(nil)

// Calendar keeps events in EmberOPS (Event). A personal event is Private and
// owned by the person; a department's is Public with its hearth_space. The
// work due on someone's calendar is read from their Tasks and Work Orders in
// EmberOPS. Feed tokens, and Google events cached for a person, stay in
// Hearth (Google is not in the addon, and a token is Hearth's own credential).
//
// Which department events a person sees is Hearth's rule (the departments they
// are in or manage, read through PG), so the page and the feed agree. Deleting
// is the person's own EmberOPS permission: they can remove an event they own;
// a department manager removing someone else's event is refused unless
// EmberOPS lets them.
type Calendar struct {
	calendar.Store
	Base
	Dir Directory
	PG  CalendarPeople

	statsMu sync.Mutex
	stats   string

	// ListPeople reads the people; left nil it is Dir.People. The last list that worked is kept for the tick after a failed read.
	ListPeople func(context.Context) ([]Person, error)
	peopleMu   sync.Mutex
	people     []Person
	peopleAt   time.Time
}

// LastStats says what the last Upcoming read found and dropped, for the tick line in the log.
func (s *Calendar) LastStats() string { s.statsMu.Lock(); defer s.statsMu.Unlock(); return s.stats }

var _ calendar.ReminderSource = (*Calendar)(nil)

// upcomingCall bounds each read of one person's events, and of the list of people.
const upcomingCall = 15 * time.Second

// peopleList reads the people every time, so somebody who signed in a minute ago is read on the next tick. The list was kept for 10 minutes once, and an
// event made by a person new inside that time rang nothing until it ran out (found in the live proof of 2.56.115). When the read fails it answers with the
// last list that worked and says so in the error, so one failed call costs nobody their reminder.
func (s *Calendar) peopleList(ctx context.Context) ([]Person, error) {
	ctx, cancel := context.WithTimeout(ctx, upcomingCall)
	defer cancel()
	list := s.ListPeople
	if list == nil {
		list = s.Dir.People
	}
	ps, err := list(ctx)
	s.peopleMu.Lock()
	defer s.peopleMu.Unlock()
	if err != nil {
		if len(s.people) == 0 {
			return nil, err
		}
		return s.people, fmt.Errorf("the list of people could not be read, the one from %s is used: %w", s.peopleAt.Format(time.RFC3339), err)
	}
	s.people, s.peopleAt = ps, time.Now()
	return ps, nil
}

// Upcoming is what the reminders job reads: every person's own events that start in [from, to), from EmberOPS. It is one read for each person and
// no more, each with its own timeout, so a slow EmberOPS costs the tick that person's events and not the minute. A department's event has no
// owner to remind and is left out, and a private event is only ever listed under its owner (PersonEvents answers for one person).
func (s *Calendar) Upcoming(ctx context.Context, from, to time.Time) ([]calendar.Upcoming, error) {
	people, err := s.peopleList(ctx)
	if err != nil && len(people) == 0 {
		return nil, err
	}
	var first error
	if err != nil {
		first = err // the last good list is used, and the tick says so
	}
	var out []calendar.Upcoming
	var nRows, dSpace, dOwner, dDeleted, dTime, nErr int
	defer func() {
		s.statsMu.Lock()
		s.stats = fmt.Sprintf("people=%d rows=%d listed=%d errors=%d dropped(space=%d owner=%d deleted=%d outside=%d)", len(people), nRows, len(out), nErr, dSpace, dOwner, dDeleted, dTime)
		s.statsMu.Unlock()
	}()
	for _, p := range people {
		if p.Email == "" || p.ID == "" {
			continue
		}
		c, cancel := context.WithTimeout(ctx, upcomingCall)
		rows, err := s.C.PersonEvents(c, p.Email, fmt.Sprint(s.tsv(to)), fmt.Sprint(s.tsv(from)), false)
		cancel()
		if err != nil {
			nErr++
			if first == nil {
				first = err
			}
			continue
		}
		for _, r := range rows {
			nRows++
			if r.S("hearth_space") != "" {
				dSpace++
				continue
			}
			if !strings.EqualFold(r.S("owner"), p.Email) {
				dOwner++
				continue
			}
			if r.S("hearth_deleted_at") != "" {
				dDeleted++
				continue
			}
			at := r.T("starts_on", s.loc()).In(s.loc()) // in the site zone, so the note reads the time the way the person lives it, not in UTC
			if at.Before(from) || !at.Before(to) {
				dTime++
				continue
			}
			out = append(out, calendar.Upcoming{Who: p.ID, Item: idOf(r), Title: r.S("subject"), Place: r.S("hearth_location"), StartsAt: at, AllDay: r.B("all_day")})
		}
	}
	return out, first
}

var _ calendar.Store = (*Calendar)(nil)

var eventFields = []string{"name", "hearth_id", "subject", "description", "hearth_location", "starts_on", "ends_on",
	"all_day", "event_type", "hearth_space", "owner", "hearth_deleted_at"}

func (s *Calendar) Create(ctx context.Context, orgID, actorID string, p calendar.Params) (*calendar.Entry, error) {
	if strings.TrimSpace(p.Title) == "" {
		return nil, errors.New("calendar: an event needs a title")
	}
	if p.StartsAt.IsZero() {
		return nil, errors.New("calendar: an event needs a start")
	}
	if p.EndsAt.Before(p.StartsAt) {
		return nil, errors.New("calendar: it cannot finish before it starts")
	}
	end := p.EndsAt
	if end.IsZero() {
		end = p.StartsAt.Add(time.Hour)
	}
	// EmberOPS (Frappe) stores an Event that ends the second it starts with no end at all, and every window read filters on the end, so
	// the event was saved and never shown: all day events (the form sends the same day for both) and any with an end equal to the
	// start. All day ends at the close of its day; any other gets an hour, as an event with no end does.
	if p.AllDay {
		p.StartsAt, end = allDayBounds(p.StartsAt, end, s.loc())
	} else if !end.After(p.StartsAt) {
		end = p.StartsAt.Add(time.Hour)
	}
	e := &calendar.Entry{ID: uuid.NewString(), Kind: calendar.KindEvent, Title: strings.TrimSpace(p.Title),
		Notes: strings.TrimSpace(p.Notes), Place: strings.TrimSpace(p.Place), StartsAt: p.StartsAt, EndsAt: end, AllDay: p.AllDay}
	rec := mapping.Rec{"id": e.ID, "title": e.Title, "notes": e.Notes, "location": e.Place,
		"starts_at": e.StartsAt.UTC().Format(time.RFC3339), "ends_at": e.EndsAt.UTC().Format(time.RFC3339), "all_day": e.AllDay}
	if p.SpaceID == "" {
		rec["principal_id"] = actorID // personal
	} else {
		rec["space_id"] = p.SpaceID
	}
	doc := mapping.TZ{Loc: s.loc()}.EventDoc(rec)
	delete(doc, "doctype")
	delete(doc, "hearth_id")
	// The person writing it owns it. When they write as themselves EmberOPS sets that anyway; when Hearth writes for them as its
	// service account (the assistant connector has no EmberOPS token of its own to give) the owner would be the service account and
	// the event would never show on the person's own calendar, so the owner is named here, as the migration names it.
	delete(doc, "owner")
	if p.SpaceID == "" {
		if emails, err := s.Dir.Emails(ctx); err == nil && emails[actorID] != "" {
			doc["owner"] = emails[actorID]
		}
	}
	if _, err := s.C.Upsert(ctx, "Event", e.ID, doc); err != nil {
		return nil, err
	}
	return e, nil
}

// Archives is true: removing an Event marks hearth_deleted_at on it, and Restore clears the mark.
func (s *Calendar) Archives() bool { return true }

// findEvent reads the one EmberOPS Event with this Hearth id, deleted or not. Upsert creates a record that is
// missing, so a mark is only ever written to one that was found.
func (s *Calendar) findEvent(ctx context.Context, id string) (emberops.Row, bool, error) {
	rows, err := s.C.List(ctx, emberops.ListQuery{Doctype: "Event", Fields: []string{"name", "hearth_id", "hearth_deleted_at"}, Limit: 1,
		Filters: []emberops.Filter{emberops.F("hearth_id", id)}})
	if err != nil || len(rows) == 0 {
		return nil, false, err
	}
	return rows[0], true, nil
}

// Delete archives the event: the Event stays in EmberOPS with hearth_deleted_at set, off every calendar.
func (s *Calendar) Delete(ctx context.Context, orgID, actorID, id string) error {
	return s.mark(ctx, orgID, actorID, id, true)
}

// Restore brings an archived event back.
func (s *Calendar) Restore(ctx context.Context, orgID, actorID, id string) error {
	return s.mark(ctx, orgID, actorID, id, false)
}

func (s *Calendar) mark(ctx context.Context, orgID, actorID, id string, archive bool) error {
	// A person's own event first, through the addon: Frappe hides a Private event from the service account, so the resource API
	// cannot see it. The addon answers only for this person's own and ones they take part in.
	if emails, err := s.Dir.Emails(ctx); err == nil && emails[actorID] != "" {
		mine, err := s.C.PersonEvent(ctx, emails[actorID], id)
		if err != nil {
			return err
		}
		if mine != nil {
			if (mine.S("hearth_deleted_at") != "") == archive {
				return calendar.ErrNotFound // already in that state
			}
			if _, _, err := s.C.PersonEventArchive(ctx, emails[actorID], id, archive); err != nil {
				return err
			}
			return s.recordArchive(ctx, orgID, actorID, id, archive)
		}
	}
	r, found, err := s.findEvent(ctx, id)
	if err != nil {
		return err
	}
	if found {
		archived := r.S("hearth_deleted_at") != ""
		if archived == archive {
			return calendar.ErrNotFound // already in that state
		}
		var v any
		if archive {
			now := time.Now().UTC()
			v = s.ts(&now)
		}
		if _, err := s.C.Upsert(ctx, "Event", id, map[string]any{"hearth_deleted_at": v}); err != nil {
			if isForbidden(err) {
				return calendar.ErrNotFound
			}
			return err
		}
		return s.recordArchive(ctx, orgID, actorID, id, archive)
	}
	// Not an EmberOPS event: it may be one a connector brought into Hearth's own table.
	if s.Store != nil {
		if archive {
			return s.Store.Delete(ctx, orgID, actorID, id)
		}
		return s.Store.Restore(ctx, orgID, actorID, id)
	}
	return calendar.ErrNotFound
}

func (s *Calendar) recordArchive(ctx context.Context, orgID, actorID, id string, archive bool) error {
	if rec, ok := s.Store.(interface {
		RecordArchive(ctx context.Context, orgID, actorID, id string, archived bool) error
	}); ok {
		return rec.RecordArchive(ctx, orgID, actorID, id, archive)
	}
	return nil
}

// Archived lists the events the person could restore: their own in EmberOPS, then any in Hearth's own table.
func (s *Calendar) Archived(ctx context.Context, orgID, actorID string, limit int) ([]calendar.Entry, error) {
	emails, err := s.Dir.Emails(ctx)
	if err != nil {
		return nil, err
	}
	var out []calendar.Entry
	if me := emails[actorID]; me != "" {
		evs, err := s.C.PersonEvents(ctx, me, "", "", true)
		if err != nil {
			return nil, err
		}
		sort.SliceStable(evs, func(i, j int) bool { return evs[i].S("starts_on") > evs[j].S("starts_on") })
		if len(evs) > 100 {
			evs = evs[:100]
		}
		for _, r := range evs {
			out = append(out, calendar.Entry{ID: idOf(r), Kind: calendar.KindEvent, Title: r.S("subject"), Notes: r.S("description"),
				Place: r.S("hearth_location"), StartsAt: r.T("starts_on", s.loc()), EndsAt: r.T("ends_on", s.loc()), AllDay: r.B("all_day")})
		}
	}
	if s.Store != nil {
		if more, err := s.Store.Archived(ctx, orgID, actorID, limit); err == nil {
			out = append(out, more...)
		}
	}
	if limit > 0 && len(out) > limit {
		out = out[:limit]
	}
	return out, nil
}

// Between is a person's own events, their departments' events, the work
// assigned to them that falls due in the window, and their Google events.
func (s *Calendar) Between(ctx context.Context, orgID, principalID string, from, to time.Time) ([]calendar.Entry, error) {
	if to.Before(from) {
		from, to = to, from
	}
	emails, err := s.Dir.Emails(ctx)
	if err != nil {
		return nil, err
	}
	me := emails[principalID]
	spaces, err := s.PG.SpacesOf(ctx, principalID)
	if err != nil {
		return nil, err
	}
	var out []calendar.Entry

	// Events: owned by them, or in one of their departments.
	var spaceNames []any
	nameOf := map[string]string{} // Frappe name -> space name
	nameID := map[string]string{} // Frappe name -> hearth id
	if len(spaces) > 0 {
		var ids []any
		for _, id := range spaces {
			ids = append(ids, id)
		}
		rows, err := s.C.List(ctx, emberops.ListQuery{Doctype: "Hearth Space", Fields: []string{"name", "hearth_id", "space_name"}, Limit: 500, Reference: true,
			Filters: []emberops.Filter{{Field: "hearth_id", Op: "in", Value: ids}}})
		if err != nil {
			return nil, err
		}
		for _, r := range rows {
			spaceNames = append(spaceNames, r.S("name"))
			nameOf[r.S("name")], nameID[r.S("name")] = r.S("space_name"), r.S("hearth_id")
		}
	}
	// Their departments' events, read as the service account (they are Public). Their own personal events are Private, which
	// Frappe hides from the service account, so those come through the addon, which answers for this person only.
	var evs []emberops.Row
	if len(spaceNames) > 0 {
		rows, err := s.C.ListAll(ctx, emberops.ListQuery{Doctype: "Event", Fields: eventFields, OrderBy: "starts_on asc",
			Filters: []emberops.Filter{{Field: "starts_on", Op: "<", Value: s.tsv(to)}, {Field: "ends_on", Op: ">=", Value: s.tsv(from)},
				{Field: "hearth_deleted_at", Op: "is", Value: "not set"}, {Field: "hearth_space", Op: "in", Value: spaceNames}}}, 2000)
		if err != nil {
			return nil, err
		}
		evs = append(evs, rows...)
	}
	if me != "" {
		rows, err := s.C.PersonEvents(ctx, me, fmt.Sprint(s.tsv(to)), fmt.Sprint(s.tsv(from)), false)
		if err != nil {
			return nil, err
		}
		evs = append(evs, rows...)
	}
	seen := map[string]bool{}
	for _, r := range evs {
		sp := r.S("hearth_space")
		if sp != "" {
			if _, mine := nameOf[sp]; !mine {
				continue // a department they do not belong to
			}
		} else if r.S("owner") != me {
			continue
		}
		if n := r.S("name"); seen[n] {
			continue
		} else {
			seen[n] = true
		}
		out = append(out, calendar.Entry{ID: idOf(r), Kind: calendar.KindEvent, Title: r.S("subject"), Notes: r.S("description"),
			Place: r.S("hearth_location"), StartsAt: r.T("starts_on", s.loc()), EndsAt: r.T("ends_on", s.loc()), AllDay: r.B("all_day"),
			OwnerName: nameOf[sp]})
	}

	// Work due, assigned to them and not finished: two reads, tasks and work orders.
	if me != "" {
		for _, q := range []struct{ dt, title, due string }{{"Task", "subject", "hearth_due_at"}, {"Maintenance Work Order", "title", "planned_end"}} {
			rows, err := s.C.ListAll(ctx, emberops.ListQuery{Doctype: q.dt, Fields: []string{"hearth_id", q.title, q.due}, OrderBy: q.due + " asc",
				Filters: []emberops.Filter{emberops.F("hearth_primary_assignee", me),
					{Field: "status", Op: "not in", Value: []any{"Completed", "Cancelled"}},
					{Field: "hearth_deleted_at", Op: "is", Value: "not set"},
					{Field: q.due, Op: ">=", Value: s.tsv(from)}, {Field: q.due, Op: "<", Value: s.tsv(to)}}}, 2000)
			if err != nil {
				return nil, err
			}
			for _, r := range rows {
				title := r.S(q.title)
				if title == "" {
					title = "Untitled"
				}
				at := r.T(q.due, s.loc())
				out = append(out, calendar.Entry{ID: "due-" + r.S("hearth_id"), Kind: calendar.KindDue, Title: title, AllDay: true,
					StartsAt: at, EndsAt: at, DocumentID: r.S("hearth_id")})
			}
		}
	}

	// Google events are cached in Hearth, and so are the events the Microsoft 365 and Google Workspace connectors bring in
	// (ConnectEvents), which Hearth keeps in its own table.
	if all, err := s.PG.Between(ctx, orgID, principalID, from, to); err == nil {
		// An event Hearth made is in EmberOps and, from before the move (and from time off approved while both were
		// written), in Hearth's own table too. The same event twice read as two rows, "Out: Jeff Ryan" twice on one
		// day, so a Postgres copy is dropped when EmberOps already gave the same title, window and all-day flag.
		seen := map[string]bool{}
		key := func(e calendar.Entry) string {
			return fmt.Sprintf("%s|%d|%d|%t", strings.ToLower(strings.TrimSpace(e.Title)), e.StartsAt.Unix(), e.EndsAt.Unix(), e.AllDay)
		}
		for _, e := range out {
			if e.Kind == calendar.KindEvent {
				seen[key(e)] = true
			}
		}
		for _, e := range all {
			if e.Kind == calendar.KindGoogle || e.Kind == calendar.KindEvent {
				if e.Kind == calendar.KindEvent && seen[key(e)] {
					continue
				}
				out = append(out, e)
			}
		}
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].StartsAt.Before(out[j].StartsAt) })
	return out, nil
}

// Feed answers a subscribed calendar. The token is Hearth's; the events are
// read as the service client, because nobody is signed in, and limited to the
// token owner's by Between.
func (s *Calendar) Feed(ctx context.Context, token string, now time.Time) (string, []calendar.Entry, error) {
	orgID, principalID, name, err := s.PG.FeedOwner(ctx, token)
	if err != nil {
		return "", nil, err
	}
	entries, err := s.Between(ctx, orgID, principalID, now.AddDate(0, -1, 0), now.AddDate(1, 0, 0))
	if err != nil {
		return "", nil, err
	}
	return name, entries, nil
}

// GuestEvent reads one event by its Hearth id as its organizer, for a guest who was invited to it. Frappe hides a Private event from
// everybody but its owner, so it is read through the addon, for the organizer alone. nil means the organizer has no such event, or it was archived.
func (s *Calendar) GuestEvent(ctx context.Context, organizerID, id string) (*calendar.Entry, error) {
	emails, err := s.Dir.Emails(ctx)
	if err != nil || emails[organizerID] == "" {
		return nil, err
	}
	r, err := s.C.PersonEvent(ctx, emails[organizerID], id)
	if err != nil || r == nil || r.S("hearth_deleted_at") != "" {
		return nil, err
	}
	return &calendar.Entry{ID: id, Kind: calendar.KindEvent, Title: r.S("subject"), Notes: r.S("description"), Place: r.S("hearth_location"),
		StartsAt: r.T("starts_on", s.loc()), EndsAt: r.T("ends_on", s.loc()), AllDay: r.B("all_day")}, nil
}

var _ calendar.GuestSource = (*Calendar)(nil)
var _ calendar.Updater = (*Calendar)(nil)

// Update changes an event in place. A person's own event goes through the addon, which answers for that person alone; a department's
// is Public and is written as the service account when the person may manage it, the rule Delete already follows.
func (s *Calendar) Update(ctx context.Context, orgID, actorID, id string, p calendar.Params) error {
	if strings.TrimSpace(p.Title) == "" {
		return errors.New("calendar: an event needs a title")
	}
	if p.StartsAt.IsZero() {
		return errors.New("calendar: an event needs a start")
	}
	end := p.EndsAt
	if p.AllDay {
		p.StartsAt, end = allDayBounds(p.StartsAt, end, s.loc())
	} else if !end.After(p.StartsAt) {
		end = p.StartsAt.Add(time.Hour)
	}
	allDay := 0
	if p.AllDay {
		allDay = 1
	}
	vals := map[string]any{"subject": strings.TrimSpace(p.Title), "description": strings.TrimSpace(p.Notes), "hearth_location": strings.TrimSpace(p.Place),
		"starts_on": s.tsv(p.StartsAt), "ends_on": s.tsv(end), "all_day": allDay}
	if emails, err := s.Dir.Emails(ctx); err == nil && emails[actorID] != "" {
		found, err := s.C.PersonEventUpdate(ctx, emails[actorID], id, vals)
		if err != nil {
			return err
		}
		if found {
			return nil
		}
	}
	if r, found, err := s.findEvent(ctx, id); err != nil {
		return err
	} else if found && r.S("hearth_deleted_at") == "" {
		if _, err := s.C.Upsert(ctx, "Event", id, vals); err != nil {
			if isForbidden(err) {
				return calendar.ErrNotFound
			}
			return err
		}
		return nil
	}
	// One a connector brought into Hearth's own table.
	if u, ok := s.Store.(calendar.Updater); ok {
		return u.Update(ctx, orgID, actorID, id, p)
	}
	return calendar.ErrNotFound
}

// allDayBounds is the start and end an all day event is stored with. It is dates, so each end keeps the calendar date it was written with
// and is placed on the store's own clock: the start at its midnight and the end at the close of its last day (EmberOPS filters windows on
// the end, so an end equal to the start is never shown). Working the end out in the start's zone and then storing it in the store's, which
// is UTC unless set, moved the end into the next day and a one day event read back as two: CalDAV wrote DTSTART 20270104 and DTEND
// 20270106 for a one day event on 4 January.
func allDayBounds(start, end time.Time, loc *time.Location) (time.Time, time.Time) {
	y, m, d := start.Date()
	from := time.Date(y, m, d, 0, 0, 0, 0, loc)
	ey, em, ed := end.Date()
	last := time.Date(ey, em, ed, 23, 59, 59, 0, loc)
	if !end.After(start) || last.Before(from) {
		last = time.Date(y, m, d, 23, 59, 59, 0, loc)
	}
	return from, last
}
