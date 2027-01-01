package calendar

import (
	"context"
	"fmt"
	"sort"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
)

// Reminders are the minutes before an event a person is told it is about to start, in the inbox and on their devices, the way every other
// notification reaches them. They belong to the person and the event, so a colleague's reminder for a shared event is their own.
//
// Nothing is stored until a person picks one: a timed event reminds ten minutes before and an all day event not at all (DefaultFor). The job
// (Run, once a minute) writes one notification per person, event and lead time, and the notification's own dedupe key makes a second run, or a
// second Hearth, write nothing more.

// ReminderTitle is what a reminder says: when the event starts, on the clock of the person told (n.In), or that it is today when it has no
// start time (an all-day event starts at midnight and "starts at 00:00" would be wrong).
func ReminderTitle(n Note) string {
	if n.AllDay {
		return n.Title + " is today"
	}
	loc := n.In
	if loc == nil {
		loc = time.Local
	}
	return n.Title + " starts at " + n.At.In(loc).Format("15:04")
}

// WhenText is a time as a person in loc reads it, for an invitation, a change or a cancel. An all-day event is a date, the same date for
// everybody, so it carries no clock.
func WhenText(at time.Time, allDay bool, loc *time.Location) string {
	if at.IsZero() {
		return ""
	}
	if allDay {
		return at.Format("Mon Jan 2")
	}
	if loc == nil {
		loc = time.Local
	}
	return at.In(loc).Format("Mon Jan 2 at 15:04")
}

// NoteReminder is the kind of note a reminder is told as.
const NoteReminder = "reminder"

// MaxLead is the longest reminder, a day, and MaxReminders the most one event keeps.
const (
	MaxLead      = 24 * 60
	MaxReminders = 5
)

// DefaultFor is what an event reminds before when its person never chose.
func DefaultFor(allDay bool) []int {
	if allDay {
		return nil
	}
	return []int{10}
}

// Clean keeps the lead times that make sense: whole minutes from 0 to a day, each once, at most five, soonest last.
func Clean(in []int) []int {
	seen := map[int]bool{}
	var out []int
	for _, m := range in {
		if m < 0 || m > MaxLead || seen[m] {
			continue
		}
		seen[m] = true
		out = append(out, m)
	}
	sort.Sort(sort.Reverse(sort.IntSlice(out)))
	if len(out) > MaxReminders {
		out = out[:MaxReminders]
	}
	return out
}

// ItemOf is what a reminder is kept against: the event, or for one occurrence of a repeating event the series it belongs to.
func ItemOf(id string) string {
	if sid, _, ok := ParseOccurrenceID(id); ok {
		return sid
	}
	return id
}

// ParseMinutes reads the form's choice: "-1" or "" is none, otherwise one lead time in minutes.
func ParseMinutes(v string) (mins []int, set bool) {
	v = strings.TrimSpace(v)
	if v == "" {
		return nil, false
	}
	var n int
	if _, err := fmt.Sscanf(v, "%d", &n); err != nil {
		return nil, false
	}
	if n < 0 {
		return []int{}, true
	}
	return Clean([]int{n}), true
}

// Upcoming is one event a store outside Postgres says starts in a window: the person it belongs to, the id reminders are kept under, and when.
type Upcoming struct {
	Org, Who, Item, Title, Place string
	StartsAt                     time.Time
	AllDay                       bool
}

// ReminderSource is a store that keeps events somewhere of its own (EmberOPS). Upcoming lists the events of every person that start in [from, to),
// one read per person at most, each with its own timeout. Only an event that is the person's own is listed, so a private event reaches its
// owner and the people invited to it (Run adds those) and nobody else.
type ReminderSource interface {
	Upcoming(ctx context.Context, from, to time.Time) ([]Upcoming, error)
}

// Reminders keeps and sends them.
type Reminders struct {
	db   *pgxpool.Pool
	ser  *SeriesService
	note Notifier
	src  ReminderSource
	// lastSource is how many events the source listed on the last run, so a tick that rings nothing can be told from a source that saw nothing.
	lastSource atomic.Int64
	// zones says which zone a person reads their clock in. Nil reads the company's for everybody.
	zones ZoneSource
}

// ZoneSource is where a person's zone is read (internal/userzone.Service).
type ZoneSource interface {
	Of(ctx context.Context, principalID string) *time.Location
}

// WithZones says where each person's zone is read, so an all-day event reminds at the person's own midnight.
func (r *Reminders) WithZones(z ZoneSource) *Reminders { r.zones = z; return r }

func (r *Reminders) zoneOf(ctx context.Context, principalID string) *time.Location {
	if r.zones == nil {
		return time.Local
	}
	return r.zones.Of(ctx, principalID)
}

// allDayPad is how far an all-day event's own midnight can sit from the midnight of the person reminded: the widest two zones differ by
// 26 hours (UTC+14 and UTC-12). The windows are widened by it, and the exact moment is worked out per person.
const allDayPad = 26 * time.Hour

// SourceStats is what the source says it found and dropped on its last read, when it says.
func (r *Reminders) SourceStats() string {
	if st, ok := r.src.(interface{ LastStats() string }); ok {
		return st.LastStats()
	}
	return ""
}

// SourceEvents is how many events the source listed on the last run.
func (r *Reminders) SourceEvents() int { return int(r.lastSource.Load()) }

// WithSource says where events that are not in Postgres are read from, so they remind as well.
func (r *Reminders) WithSource(s ReminderSource) *Reminders { r.src = s; return r }

// NewReminders is the reminder store over Postgres. ser expands repeating events.
func NewReminders(db *pgxpool.Pool, ser *SeriesService) *Reminders {
	return &Reminders{db: db, ser: ser}
}

// WithNotifier says who tells people.
func (r *Reminders) WithNotifier(n Notifier) *Reminders { r.note = n; return r }

var (
	shared   *Reminders
	sharedMu sync.RWMutex
)

// Use makes r the reminders the page and the calendar apps' endpoint read and write. There is one per Hearth.
func Use(r *Reminders) { sharedMu.Lock(); shared = r; sharedMu.Unlock() }

// RemindersService is the one in use, or nil where reminders are not on.
func RemindersService() *Reminders { sharedMu.RLock(); defer sharedMu.RUnlock(); return shared }

// Set keeps a person's reminders for an event or a repeating event. An empty list turns them off.
func (r *Reminders) Set(ctx context.Context, orgID, principalID, itemID string, minutes []int) error {
	minutes = Clean(minutes)
	if minutes == nil {
		minutes = []int{}
	}
	_, err := r.db.Exec(ctx, `
		INSERT INTO calendar_reminders (org_id, principal_id, item_id, minutes) VALUES ($1, $2, $3, $4)
		ON CONFLICT (principal_id, item_id) DO UPDATE SET minutes = EXCLUDED.minutes, updated_at = now()`,
		orgID, principalID, ItemOf(itemID), minutes)
	if err != nil {
		return fmt.Errorf("calendar: set reminders: %w", err)
	}
	return nil
}

// Get is a person's reminders for an event, and whether they ever chose.
func (r *Reminders) Get(ctx context.Context, principalID, itemID string) ([]int, bool) {
	var m []int
	if err := r.db.QueryRow(ctx, `SELECT minutes FROM calendar_reminders WHERE principal_id = $1 AND item_id = $2`, principalID, ItemOf(itemID)).Scan(&m); err != nil {
		return nil, false
	}
	return m, true
}

// For is what a person is reminded of for an event: what they chose, or the default.
func (r *Reminders) For(ctx context.Context, principalID, itemID string, allDay bool) []int {
	if m, ok := r.Get(ctx, principalID, itemID); ok {
		return m
	}
	return DefaultFor(allDay)
}

// StartFor is the instant an event starts for a person who reads their clock in loc. A timed event is one instant for everybody, so it
// starts when it starts. An all-day event is a date: it is the midnight that opens that date on the person's own clock, so a reminder
// set for it rings in Mexico City when 5 January begins in Mexico City and not when it begins in Cleveland. The date is read where the
// event was written (anchor, the zone the start itself carries when none is named).
func StartFor(start time.Time, allDay bool, anchor, loc *time.Location) time.Time {
	if !allDay {
		return start
	}
	if anchor == nil {
		anchor = start.Location() // the date as the event's own store wrote it (the company zone from Postgres, the store's clock from EmberOPS)
	}
	if loc == nil {
		loc = time.Local
	}
	y, m, d := start.In(anchor).Date()
	return time.Date(y, m, d, 0, 0, 0, 0, loc)
}

type due struct {
	org, who, item, title, place string
	start                        time.Time
	allDay                       bool
	// anchor is the zone an all-day event's date was written in.
	anchor *time.Location
	chosen []int
	has    bool
}

// Run tells every person whose reminder falls in [now-5 minutes, now+1 minute), and answers how many notes it wrote or tried to. A missed
// minute is caught by the next run; a note already written is not written again.
func (r *Reminders) Run(ctx context.Context, now time.Time) (int, error) {
	if r.note == nil {
		return 0, nil
	}
	from, to := now.Add(-5*time.Minute), now.Add(time.Minute)
	lo, hi := from.Add(-allDayPad), to.Add(time.Duration(MaxLead)*time.Minute+allDayPad)
	var items []due
	rows, err := r.db.Query(ctx, `
		SELECT e.id::text, e.org_id::text, e.principal_id::text, e.title, COALESCE(e.location, ''), e.starts_at, e.all_day, c.minutes
		FROM calendar_events e
		LEFT JOIN calendar_reminders c ON c.principal_id = e.principal_id AND c.item_id = e.id::text
		WHERE e.deleted_at IS NULL AND e.principal_id IS NOT NULL AND e.starts_at >= $1 AND e.starts_at < $2`,
		lo, hi)
	if err != nil {
		return 0, fmt.Errorf("calendar: reminders: %w", err)
	}
	for rows.Next() {
		var d due
		if err := rows.Scan(&d.item, &d.org, &d.who, &d.title, &d.place, &d.start, &d.allDay, &d.chosen); err != nil {
			rows.Close()
			return 0, err
		}
		d.has = d.chosen != nil
		items = append(items, d)
	}
	rows.Close()
	// A guest is reminded of an event they were invited to, with the lead time they chose or the default, unless they answered no. The
	// event is the organizer's one record, so the time is the organizer's; the choice is the guest's own.
	gs, err := r.db.Query(ctx, `
		SELECT e.id::text, e.org_id::text, t.principal_id::text, e.title, COALESCE(e.location, ''), e.starts_at, e.all_day, c.minutes
		FROM calendar_events e
		JOIN calendar_attendees t ON t.event_id = e.id::text AND t.org_id = e.org_id
		LEFT JOIN calendar_reminders c ON c.principal_id = t.principal_id AND c.item_id = e.id::text
		WHERE e.deleted_at IS NULL AND t.response <> 'no' AND e.starts_at >= $1 AND e.starts_at < $2`,
		lo, hi)
	if err != nil {
		return 0, fmt.Errorf("calendar: guest reminders: %w", err)
	}
	for gs.Next() {
		var d due
		if err := gs.Scan(&d.item, &d.org, &d.who, &d.title, &d.place, &d.start, &d.allDay, &d.chosen); err != nil {
			gs.Close()
			return 0, err
		}
		d.has = d.chosen != nil
		items = append(items, d)
	}
	gs.Close()
	guests := map[string][]string{} // series id to the people invited to it who did not answer no
	if r.ser != nil {
		ga, err := r.db.Query(ctx, `
			SELECT t.event_id, t.principal_id::text FROM calendar_attendees t
			WHERE t.response <> 'no' AND t.event_id IN (SELECT id::text FROM calendar_series WHERE deleted_at IS NULL)`)
		if err != nil {
			return 0, fmt.Errorf("calendar: guest reminders: %w", err)
		}
		for ga.Next() {
			var sid, who string
			if err := ga.Scan(&sid, &who); err == nil {
				guests[sid] = append(guests[sid], who)
			}
		}
		ga.Close()
	}
	if r.ser != nil {
		owners, err := r.db.Query(ctx, `SELECT DISTINCT org_id::text, principal_id::text FROM calendar_series WHERE deleted_at IS NULL AND principal_id IS NOT NULL`)
		if err != nil {
			return 0, fmt.Errorf("calendar: reminders: %w", err)
		}
		type own struct{ org, who string }
		var os []own
		for owners.Next() {
			var o own
			if err := owners.Scan(&o.org, &o.who); err == nil {
				os = append(os, o)
			}
		}
		owners.Close()
		for _, o := range os {
			list, err := r.ser.OwnedBy(ctx, o.org, o.who)
			if err != nil {
				continue
			}
			for _, x := range list {
				occ, err := x.Expand(lo, hi)
				if err != nil {
					continue
				}
				for _, e := range occ {
					chosen, has := r.Get(ctx, o.who, x.ID)
					items = append(items, due{org: o.org, who: o.who, item: x.ID, title: e.Title, place: e.Place, start: e.StartsAt, allDay: e.AllDay, anchor: x.Location(), chosen: chosen, has: has})
					for _, g := range guests[x.ID] {
						gc, ghas := r.Get(ctx, g, x.ID)
						items = append(items, due{org: o.org, who: g, item: x.ID, title: e.Title, place: e.Place, start: e.StartsAt, allDay: e.AllDay, anchor: x.Location(), chosen: gc, has: ghas})
					}
				}
			}
		}
	}
	var srcErr error
	if r.src != nil {
		sctx, cancel := context.WithTimeout(ctx, 40*time.Second)
		ups, err := r.src.Upcoming(sctx, lo, hi)
		cancel()
		r.lastSource.Store(int64(len(ups)))
		if err != nil {
			srcErr = fmt.Errorf("calendar: reminders from the event store: %w", err)
		}
		key := func(who, title string, at time.Time) string {
			return who + "|" + strings.ToLower(strings.TrimSpace(title)) + "|" + fmt.Sprint(at.Unix())
		}
		seen := map[string]bool{}
		for _, d := range items {
			seen[key(d.who, d.title, d.start)] = true
		}
		var ids []string
		orgOf := map[string]string{}
		for _, u := range ups {
			if seen[key(u.Who, u.Title, u.StartsAt)] {
				continue // the same event in both stores rings once
			}
			org := u.Org
			if org == "" {
				if o, ok := orgOf[u.Who]; ok {
					org = o
				} else if err := r.db.QueryRow(ctx, `SELECT org_id::text FROM principals WHERE id::text = $1`, u.Who).Scan(&org); err == nil {
					orgOf[u.Who] = org
				}
			}
			if org == "" {
				continue
			}
			seen[key(u.Who, u.Title, u.StartsAt)] = true
			chosen, has := r.Get(ctx, u.Who, u.Item)
			items = append(items, due{org: org, who: u.Who, item: u.Item, title: u.Title, place: u.Place, start: u.StartsAt, allDay: u.AllDay, chosen: chosen, has: has})
			ids = append(ids, u.Item)
		}
		// the people invited to those events are reminded with their own choice, unless they answered no
		if len(ids) > 0 {
			ga, err := r.db.Query(ctx, `SELECT event_id, principal_id::text, org_id::text FROM calendar_attendees WHERE response <> 'no' AND event_id = ANY($1::text[])`, ids)
			if err == nil {
				type gst struct{ id, who, org string }
				var gl []gst
				for ga.Next() {
					var g gst
					if ga.Scan(&g.id, &g.who, &g.org) == nil {
						gl = append(gl, g)
					}
				}
				ga.Close()
				base := append([]due(nil), items...)
				for _, g := range gl {
					for _, d := range base {
						if d.item == g.id && d.who != g.who && !seen[key(g.who, d.title, d.start)] {
							seen[key(g.who, d.title, d.start)] = true
							gc, ghas := r.Get(ctx, g.who, g.id)
							items = append(items, due{org: g.org, who: g.who, item: g.id, title: d.title, place: d.place, start: d.start, allDay: d.allDay, chosen: gc, has: ghas})
						}
					}
				}
			}
		}
	}
	sent := 0
	for _, d := range items {
		mins := d.chosen
		if !d.has {
			mins = DefaultFor(d.allDay)
		}
		loc := r.zoneOf(ctx, d.who)
		start := StartFor(d.start, d.allDay, d.anchor, loc)
		for _, m := range mins {
			at := start.Add(-time.Duration(m) * time.Minute)
			if at.Before(from) || !at.Before(to) {
				continue
			}
			r.note.Tell(ctx, Note{OrgID: d.org, To: d.who, Kind: NoteReminder, EventKey: d.item, Title: d.title, At: start, Place: d.place, AllDay: d.allDay, In: loc, Stamp: fmt.Sprintf("%d:%d", start.Unix(), m)})
			sent++
		}
	}
	return sent, srcErr
}
