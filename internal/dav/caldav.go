package dav

import (
	"context"
	"crypto/sha1"
	"errors"
	"fmt"
	"net/http"
	"path"
	"strconv"
	"strings"
	"time"

	"github.com/emersion/go-ical"
	"github.com/emersion/go-webdav"
	"github.com/emersion/go-webdav/caldav"

	"github.com/Embernet-ai/hearth/internal/calendar"
)

// The window a calendar app is shown: a year back and two years ahead, which is what the web feed does and then some.
const (
	windowBack  = -365 * 24 * time.Hour
	windowAhead = 2 * 365 * 24 * time.Hour
)

type calBackend struct{ s *Server }

func calHome() string      { return CalPrefix + "/me/calendars/" }
func calPrincipal() string { return CalPrefix + "/me/" }

// calRef is a calendar collection: mine, or a colleague's shared with me.
type calRef struct {
	owner string // empty for my own
}

func (r calRef) path() string {
	if r.owner == "" {
		return calHome() + "mine/"
	}
	return calHome() + "shared-" + r.owner + "/"
}

// parseCalPath splits a request path into its calendar and the object name, if any.
func parseCalPath(p string) (ref calRef, name string, ok bool) {
	p = strings.TrimPrefix(path.Clean(p), CalPrefix)
	parts := strings.Split(strings.Trim(p, "/"), "/")
	if len(parts) < 3 || parts[0] != "me" || parts[1] != "calendars" {
		return calRef{}, "", false
	}
	switch {
	case parts[2] == "mine":
	case strings.HasPrefix(parts[2], "shared-"):
		ref.owner = strings.TrimPrefix(parts[2], "shared-")
	default:
		return calRef{}, "", false
	}
	if len(parts) == 4 {
		name = parts[3]
	}
	if len(parts) > 4 {
		return calRef{}, "", false
	}
	return ref, name, true
}

func (b *calBackend) CurrentUserPrincipal(ctx context.Context) (string, error) {
	return calPrincipal(), nil
}
func (b *calBackend) CalendarHomeSetPath(ctx context.Context) (string, error) { return calHome(), nil }

func (b *calBackend) CreateCalendar(ctx context.Context, c *caldav.Calendar) error {
	return webdav.NewHTTPError(http.StatusForbidden, errors.New("your calendar is made for you; add events to it"))
}

func (b *calBackend) ListCalendars(ctx context.Context) ([]caldav.Calendar, error) {
	w := whoFrom(ctx)
	out := []caldav.Calendar{{Path: calRef{}.path(), Name: "Hearth", Description: "Your Hearth calendar",
		SupportedComponentSet: []string{"VEVENT"}, MaxResourceSize: 1 << 20}}
	if b.s.share != nil {
		shared, err := b.s.share.SharedWithMe(ctx, w.org, w.principal)
		if err != nil {
			return nil, err
		}
		for _, sh := range shared {
			out = append(out, caldav.Calendar{Path: calRef{owner: sh.OwnerID}.path(), Name: sh.OwnerName, Description: sh.OwnerName + "'s calendar, shared with you",
				SupportedComponentSet: []string{"VEVENT"}, MaxResourceSize: 1 << 20, ReadOnly: !sh.CanEdit})
		}
	}
	return out, nil
}

func (b *calBackend) GetCalendar(ctx context.Context, p string) (*caldav.Calendar, error) {
	ref, name, ok := parseCalPath(p)
	if !ok || name != "" {
		return nil, webdav.NewHTTPError(http.StatusNotFound, errors.New("no such calendar"))
	}
	all, err := b.ListCalendars(ctx)
	if err != nil {
		return nil, err
	}
	for i := range all {
		if all[i].Path == ref.path() {
			return &all[i], nil
		}
	}
	return nil, webdav.NewHTTPError(http.StatusNotFound, errors.New("no such calendar"))
}

// entries are what the calendar holds in the window, with the writable ones marked.
func (b *calBackend) entries(ctx context.Context, ref calRef) ([]calendar.Entry, error) {
	w := whoFrom(ctx)
	now := time.Now()
	from, to := now.Add(windowBack), now.Add(windowAhead)
	var es []calendar.Entry
	var err error
	if ref.owner == "" {
		es, err = b.s.cal.Between(ctx, w.org, w.principal, from, to)
	} else if b.s.share != nil {
		es, err = b.s.share.SharedBetween(ctx, w.org, w.principal, []string{ref.owner}, from, to)
	}
	if err != nil {
		return nil, err
	}
	// A repeating event is one calendar file with its rule, not a file per occurrence, so its occurrences are left out here.
	out := es[:0]
	for _, e := range es {
		if e.SeriesID == "" {
			out = append(out, e)
		}
	}
	return out, nil
}

// repeater is the repeating-events layer, when the store has one.
func (b *calBackend) repeater() *calendar.SeriesService {
	if r, ok := b.s.cal.(calendar.Repeater); ok {
		return r.Series()
	}
	return nil
}

// series are the repeating events on a calendar: the person's own and their departments', or a colleague's.
func (b *calBackend) series(ctx context.Context, ref calRef) ([]*calendar.Series, error) {
	ss := b.repeater()
	if ss == nil {
		return nil, nil
	}
	w := whoFrom(ctx)
	if ref.owner == "" {
		return ss.ListFor(ctx, w.org, w.principal)
	}
	cals, err := b.ListCalendars(ctx)
	if err != nil {
		return nil, err
	}
	for _, c := range cals {
		if c.Path == ref.path() {
			return ss.OwnedBy(ctx, w.org, ref.owner)
		}
	}
	return nil, nil
}

// names maps the id of each event to the name an app gave it.
func (b *calBackend) names(ctx context.Context, kind string) (byName map[string]string, byID map[string]resource, err error) {
	w := whoFrom(ctx)
	rows, err := b.s.db.Query(ctx, `SELECT name, object_id, uid FROM dav_resources WHERE principal_id = $1 AND kind = $2`, w.principal, kind)
	if err != nil {
		return nil, nil, err
	}
	defer rows.Close()
	byName, byID = map[string]string{}, map[string]resource{}
	for rows.Next() {
		var n, id, uid string
		if err := rows.Scan(&n, &id, &uid); err != nil {
			return nil, nil, err
		}
		byName[n] = id
		byID[id] = resource{name: n, uid: uid}
	}
	return byName, byID, rows.Err()
}

type resource struct{ name, uid string }

func (b *calBackend) remember(ctx context.Context, kind, name, objectID, uid string) error {
	w := whoFrom(ctx)
	_, err := b.s.db.Exec(ctx, `INSERT INTO dav_resources (principal_id, kind, name, object_id, uid) VALUES ($1,$2,$3,$4,$5)
		ON CONFLICT (principal_id, kind, name) DO UPDATE SET object_id = EXCLUDED.object_id, uid = EXCLUDED.uid`, w.principal, kind, name, objectID, uid)
	return err
}

func (b *calBackend) forget(ctx context.Context, kind, objectID string) {
	w := whoFrom(ctx)
	_, _ = b.s.db.Exec(ctx, `DELETE FROM dav_resources WHERE principal_id = $1 AND kind = $2 AND object_id = $3`, w.principal, kind, objectID)
}

func (b *calBackend) objects(ctx context.Context, ref calRef) ([]caldav.CalendarObject, error) {
	es, err := b.entries(ctx, ref)
	if err != nil {
		return nil, err
	}
	_, byID, err := b.names(ctx, "event")
	if err != nil {
		return nil, err
	}
	w := whoFrom(ctx)
	out := make([]caldav.CalendarObject, 0, len(es))
	for _, e := range es {
		if e.ID == "" {
			continue
		}
		r := byID[e.ID]
		name := r.name
		if name == "" {
			name = e.ID + ".ics"
		}
		out = append(out, b.alarms(ctx, toObject(ref.path()+name, e, r.uid), w.principal, e.ID, e.AllDay))
	}
	ser, err := b.series(ctx, ref)
	if err != nil {
		return nil, err
	}
	for _, x := range ser {
		r := byID[x.ID]
		name := r.name
		if name == "" {
			name = x.ID + ".ics"
		}
		out = append(out, b.alarms(ctx, seriesObject(ref.path()+name, x), w.principal, x.ID, x.AllDay))
	}
	return out, nil
}

// found is what a name points at: a single event, or a whole repeating series.
type found struct {
	entry  *calendar.Entry
	series *calendar.Series
	id     string
}

func (b *calBackend) lookup(ctx context.Context, ref calRef, name string) (found, error) {
	byName, _, err := b.names(ctx, "event")
	if err != nil {
		return found{}, err
	}
	id, ok := byName[name]
	if !ok {
		id = strings.TrimSuffix(name, ".ics")
	}
	f := found{id: id}
	es, err := b.entries(ctx, ref)
	if err != nil {
		return found{}, err
	}
	for i := range es {
		if es[i].ID == id {
			f.entry = &es[i]
			return f, nil
		}
	}
	ser, err := b.series(ctx, ref)
	if err != nil {
		return found{}, err
	}
	for _, x := range ser {
		if x.ID == id {
			f.series = x
			return f, nil
		}
	}
	return f, nil
}

func (b *calBackend) GetCalendarObject(ctx context.Context, p string, req *caldav.CalendarCompRequest) (*caldav.CalendarObject, error) {
	ref, name, ok := parseCalPath(p)
	if !ok || name == "" {
		return nil, webdav.NewHTTPError(http.StatusNotFound, errors.New("no such event"))
	}
	f, err := b.lookup(ctx, ref, name)
	if err != nil {
		return nil, err
	}
	_, byID, err := b.names(ctx, "event")
	if err != nil {
		return nil, err
	}
	switch {
	case f.series != nil:
		o := b.alarms(ctx, seriesObject(ref.path()+name, f.series), whoFrom(ctx).principal, f.series.ID, f.series.AllDay)
		return &o, nil
	case f.entry != nil:
		o := b.alarms(ctx, toObject(ref.path()+name, *f.entry, byID[f.entry.ID].uid), whoFrom(ctx).principal, f.entry.ID, f.entry.AllDay)
		return &o, nil
	}
	return nil, webdav.NewHTTPError(http.StatusNotFound, errors.New("no such event"))
}

func (b *calBackend) ListCalendarObjects(ctx context.Context, p string, req *caldav.CalendarCompRequest) ([]caldav.CalendarObject, error) {
	ref, _, ok := parseCalPath(p)
	if !ok {
		return nil, webdav.NewHTTPError(http.StatusNotFound, errors.New("no such calendar"))
	}
	return b.objects(ctx, ref)
}

func (b *calBackend) QueryCalendarObjects(ctx context.Context, p string, q *caldav.CalendarQuery) ([]caldav.CalendarObject, error) {
	ref, _, ok := parseCalPath(p)
	if !ok {
		return nil, webdav.NewHTTPError(http.StatusNotFound, errors.New("no such calendar"))
	}
	objs, err := b.objects(ctx, ref)
	if err != nil {
		return nil, err
	}
	return caldav.Filter(q, objs)
}

// writable says whether this entry may be changed over DAV: a plain event on a calendar the person owns or may edit. Work that is
// due, a maintenance job, a department's event and an imported Google event are changed where they live.
func writable(e calendar.Entry, ref calRef, canEdit bool) bool {
	if e.Kind != calendar.KindEvent {
		return false
	}
	if ref.owner == "" {
		return e.OwnerName == "" && !e.Shared
	}
	return canEdit && e.Editable
}

func (b *calBackend) canEditShared(ctx context.Context, ref calRef) bool {
	if ref.owner == "" {
		return true
	}
	cals, err := b.ListCalendars(ctx)
	if err != nil {
		return false
	}
	for _, c := range cals {
		if c.Path == ref.path() {
			return !c.ReadOnly
		}
	}
	return false
}

func (b *calBackend) putCalendarObject(ctx context.Context, p string, cal *ical.Calendar, opts *caldav.PutCalendarObjectOptions) (*caldav.CalendarObject, error) {
	w := whoFrom(ctx)
	ref, name, ok := parseCalPath(p)
	if !ok || name == "" || !strings.HasSuffix(name, ".ics") {
		return nil, webdav.NewHTTPError(http.StatusNotFound, errors.New("no such calendar"))
	}
	canEdit := b.canEditShared(ctx, ref)
	if !canEdit {
		return nil, webdav.NewHTTPError(http.StatusForbidden, errors.New("this calendar is read only for you"))
	}
	in, err := fromICal(cal)
	if err != nil {
		return nil, webdav.NewHTTPError(http.StatusForbidden, err)
	}
	if in.params.Rule != "" && b.repeater() == nil {
		return nil, webdav.NewHTTPError(http.StatusForbidden, errors.New("repeating events are not on in this deployment"))
	}
	old, err := b.lookup(ctx, ref, name)
	if err != nil {
		return nil, err
	}
	if opts != nil {
		if opts.IfNoneMatch.IsWildcard() && (old.entry != nil || old.series != nil) {
			return nil, webdav.NewHTTPError(http.StatusPreconditionFailed, errors.New("it exists"))
		}
		if opts.IfMatch.IsSet() && (old.entry != nil || old.series != nil) {
			tag, item, allDay := "", "", false
			if old.series != nil {
				tag, item, allDay = seriesETag(old.series), old.series.ID, old.series.AllDay
			} else {
				tag, item, allDay = etagOf(*old.entry, in.uid), old.entry.ID, old.entry.AllDay
			}
			plain := tag
			if rs := calendar.RemindersService(); rs != nil && w.principal != "" {
				tag = withReminderTag(tag, rs.For(ctx, w.principal, item, allDay))
			}
			// an app that kept the tag from before reminders were part of it still matches
			m, merr := opts.IfMatch.MatchETag(tag)
			if merr == nil && !m {
				m, merr = opts.IfMatch.MatchETag(plain)
			}
			if merr != nil || !m {
				return nil, webdav.NewHTTPError(http.StatusPreconditionFailed, errors.New("it changed"))
			}
		}
	}
	// An event the person was invited to is the organizer's. A calendar app may send it back, and what it may change is the person's own reminder
	// and nothing else: the event, its guests and everyone else's reminders stay as they are.
	if old.entry != nil && old.entry.GuestOf {
		e := old.entry
		if in.params.Rule != "" || in.params.Title != e.Title || in.params.Notes != e.Notes || in.params.Place != e.Place || in.params.AllDay != e.AllDay ||
			!in.params.StartsAt.Equal(e.StartsAt) || !in.params.EndsAt.Equal(e.EndsAt) {
			return nil, webdav.NewHTTPError(http.StatusForbidden, errors.New("that event is the organizer's; you can change your own reminder on it and nothing else"))
		}
		return b.GetCalendarObject(ctx, p, nil)
	}
	if old.entry != nil && !writable(*old.entry, ref, canEdit) {
		return nil, webdav.NewHTTPError(http.StatusForbidden, errors.New("that entry is changed where it comes from"))
	}
	if old.series != nil && !seriesWritable(old.series, w.principal, ref, canEdit) {
		return nil, webdav.NewHTTPError(http.StatusForbidden, errors.New("that repeating event is changed where it comes from"))
	}

	// A repeating event that stays one: the series is rewritten in place and keeps its id and the app's name for it.
	if in.params.Rule != "" && old.series != nil {
		if err := b.repeater().Replace(ctx, w.org, w.principal, old.series.ID, in.params, in.skips, in.changes); err != nil {
			return nil, webdav.NewHTTPError(http.StatusForbidden, err)
		}
		if err := b.remember(ctx, "event", name, old.series.ID, in.uid); err != nil {
			return nil, err
		}
		return b.GetCalendarObject(ctx, p, nil)
	}

	var made *calendar.Entry
	if ref.owner == "" {
		made, err = b.s.cal.Create(ctx, w.org, w.principal, in.params)
	} else {
		if b.s.share == nil {
			return nil, webdav.NewHTTPError(http.StatusForbidden, errors.New("shared calendars are off"))
		}
		made, err = b.s.share.CreateOn(ctx, w.org, w.principal, ref.owner, in.params)
	}
	if err != nil {
		return nil, webdav.NewHTTPError(http.StatusForbidden, err)
	}
	// A new repeating event carries its excluded dates and changed occurrences with it.
	if made.SeriesID != "" && (len(in.skips) > 0 || len(in.changes) > 0) {
		if err := b.repeater().Replace(ctx, w.org, w.principal, made.SeriesID, in.params, in.skips, in.changes); err != nil {
			return nil, webdav.NewHTTPError(http.StatusForbidden, err)
		}
	}
	// A single event that became a repeating one, or the reverse: the old one is removed and the app's name follows the new.
	switch {
	case old.entry != nil:
		if ref.owner == "" {
			err = b.s.cal.Delete(ctx, w.org, w.principal, old.id)
		} else {
			err = b.s.share.DeleteShared(ctx, w.org, w.principal, old.id)
		}
	case old.series != nil:
		err = b.repeater().Remove(ctx, w.org, w.principal, calendar.OccurrenceID(old.series.ID, old.series.StartsAt), calendar.ScopeAll)
	}
	if err != nil {
		return nil, err
	}
	b.forget(ctx, "event", old.id)
	objectID := made.ID
	if made.SeriesID != "" {
		objectID = made.SeriesID
	}
	if err := b.remember(ctx, "event", name, objectID, in.uid); err != nil {
		return nil, err
	}
	return b.GetCalendarObject(ctx, p, nil)
}

func (b *calBackend) DeleteCalendarObject(ctx context.Context, p string) error {
	w := whoFrom(ctx)
	ref, name, ok := parseCalPath(p)
	if !ok || name == "" {
		return webdav.NewHTTPError(http.StatusNotFound, errors.New("no such event"))
	}
	f, err := b.lookup(ctx, ref, name)
	if err != nil {
		return err
	}
	canEdit := b.canEditShared(ctx, ref)
	switch {
	case f.series != nil:
		if !seriesWritable(f.series, w.principal, ref, canEdit) {
			return webdav.NewHTTPError(http.StatusForbidden, errors.New("that repeating event is changed where it comes from"))
		}
		err = b.repeater().Remove(ctx, w.org, w.principal, calendar.OccurrenceID(f.series.ID, f.series.StartsAt), calendar.ScopeAll)
	case f.entry != nil:
		if !writable(*f.entry, ref, canEdit) {
			return webdav.NewHTTPError(http.StatusForbidden, errors.New("that entry is changed where it comes from"))
		}
		if ref.owner == "" {
			err = b.s.cal.Delete(ctx, w.org, w.principal, f.id)
		} else {
			err = b.s.share.DeleteShared(ctx, w.org, w.principal, f.id)
		}
	default:
		return webdav.NewHTTPError(http.StatusNotFound, errors.New("no such event"))
	}
	if err != nil {
		return err
	}
	b.forget(ctx, "event", f.id)
	return nil
}

// seriesWritable: a person's own repeating events, or a colleague's who gave them edit. A department's are changed in Hearth.
func seriesWritable(x *calendar.Series, principal string, ref calRef, canEdit bool) bool {
	if x.SpaceID != "" {
		return false
	}
	if ref.owner == "" {
		return x.PrincipalID == principal
	}
	return canEdit
}

// toObject draws an entry as the one event of a calendar file.
func toObject(p string, e calendar.Entry, uid string) caldav.CalendarObject {
	if uid == "" {
		uid = e.ID + "@hearth"
	}
	cal := ical.NewCalendar()
	cal.Props.SetText(ical.PropVersion, "2.0")
	cal.Props.SetText(ical.PropProductID, "-//Fireball Industries//Hearth//EN")
	ev := ical.NewEvent()
	ev.Props.SetText(ical.PropUID, uid)
	ev.Props.SetDateTime(ical.PropDateTimeStamp, e.StartsAt.UTC())
	if e.AllDay {
		ev.Props.SetDate(ical.PropDateTimeStart, e.StartsAt)
		end := e.EndsAt
		if end.Before(e.StartsAt) {
			end = e.StartsAt
		}
		ev.Props.SetDate(ical.PropDateTimeEnd, end.AddDate(0, 0, 1))
	} else {
		ev.Props.SetDateTime(ical.PropDateTimeStart, e.StartsAt.UTC())
		end := e.EndsAt
		if !end.After(e.StartsAt) {
			end = e.StartsAt.Add(time.Hour)
		}
		ev.Props.SetDateTime(ical.PropDateTimeEnd, end.UTC())
	}
	ev.Props.SetText(ical.PropSummary, e.Title)
	if e.Notes != "" {
		ev.Props.SetText(ical.PropDescription, e.Notes)
	}
	if e.Place != "" {
		ev.Props.SetText(ical.PropLocation, e.Place)
	}
	if e.Kind == calendar.KindDue {
		ev.Props.SetText(ical.PropTransparency, "TRANSPARENT")
	}
	cal.Children = append(cal.Children, ev.Component)
	return caldav.CalendarObject{Path: p, ModTime: time.Unix(0, 0).UTC(), ETag: etagOf(e, uid), Data: cal}
}

// etagOf changes whenever anything an app can see changes.
func etagOf(e calendar.Entry, uid string) string {
	h := sha1.Sum([]byte(fmt.Sprintf("%s|%s|%s|%s|%s|%d|%d|%t|%s", e.ID, uid, e.Title, e.Notes, e.Place, e.StartsAt.Unix(), e.EndsAt.Unix(), e.AllDay, e.Kind)))
	return fmt.Sprintf("%x", h[:8])
}

// parsedEvent is what one calendar file says: the event, and for a repeating one its skipped and changed occurrences.
type parsedEvent struct {
	// alarms are the minutes before the start the file's VALARMs fire, and hasAlarms whether the file said anything about them at all
	alarms    []int
	hasAlarms bool
	params    calendar.Params
	uid       string
	skips     []time.Time
	changes   []calendar.Change
}

// fromICal reads a calendar file: one event, or a repeating event with its RRULE, EXDATEs and RECURRENCE-ID overrides.
func fromICal(cal *ical.Calendar) (*parsedEvent, error) {
	var master *ical.Component
	var overrides []*ical.Component
	for _, c := range cal.Children {
		if c.Name != ical.CompEvent {
			continue
		}
		if c.Props.Get(ical.PropRecurrenceID) != nil {
			overrides = append(overrides, c)
			continue
		}
		if master != nil {
			return nil, errors.New("send one event at a time")
		}
		master = c
	}
	if master == nil {
		if len(overrides) > 0 {
			return nil, errors.New("a changed occurrence needs the repeating event it belongs to in the same file")
		}
		return nil, errors.New("there is no event in that file")
	}
	p, tz, err := eventParams(master)
	if err != nil {
		return nil, err
	}
	out := &parsedEvent{params: p}
	out.alarms, out.hasAlarms = alarmsOf(master, p.StartsAt, p.EndsAt)
	out.uid, _ = master.Props.Text(ical.PropUID)
	out.params.UID = out.uid
	out.params.TZ = tz
	rr := master.Props.Get(ical.PropRecurrenceRule)
	if rr == nil {
		if master.Props.Get(ical.PropRecurrenceDates) != nil || len(overrides) > 0 {
			return nil, errors.New("a list of dates without a rule is not supported; add each day as its own event")
		}
		return out, nil
	}
	if len(master.Props.Values(ical.PropRecurrenceRule)) > 1 {
		return nil, errors.New("only one repeat rule is supported")
	}
	if master.Props.Get(ical.PropRecurrenceDates) != nil {
		return nil, errors.New("extra dates (RDATE) are not supported; add each day as its own event")
	}
	out.params.Rule = strings.TrimPrefix(rr.Value, "RRULE:")
	loc, lerr := time.LoadLocation(tz)
	if lerr != nil {
		loc = time.UTC
	}
	for _, ex := range master.Props.Values(ical.PropExceptionDates) {
		for _, v := range strings.Split(ex.Value, ",") {
			cp := ical.Prop{Name: ex.Name, Params: ex.Params, Value: strings.TrimSpace(v)}
			t, err := cp.DateTime(loc)
			if err != nil {
				return nil, fmt.Errorf("an excluded date is not a date: %w", err)
			}
			out.skips = append(out.skips, originalOf(t, cp.ValueType() == ical.ValueDate, out.params))
		}
	}
	for _, o := range overrides {
		rid := o.Props.Get(ical.PropRecurrenceID)
		if r := rid.Params.Get("RANGE"); strings.EqualFold(r, "THISANDFUTURE") {
			return nil, errors.New("changes to this and all future occurrences are sent as a new series; they are not supported in one file")
		}
		orig, err := rid.DateTime(loc)
		if err != nil {
			return nil, fmt.Errorf("a changed occurrence has no usable date: %w", err)
		}
		op, _, err := eventParams(o)
		if err != nil {
			return nil, err
		}
		out.changes = append(out.changes, calendar.Change{Original: originalOf(orig, rid.ValueType() == ical.ValueDate, out.params), Title: op.Title, Notes: op.Notes,
			Place: op.Place, StartsAt: op.StartsAt, EndsAt: op.EndsAt, AllDay: op.AllDay})
	}
	return out, nil
}

// originalOf puts an excluded or changed date on the occurrence it names: a date for an all day series is that day's midnight in the
// series' zone, which is where the rule puts the occurrence.
func originalOf(t time.Time, dateOnly bool, p calendar.Params) time.Time {
	if !dateOnly {
		return t
	}
	loc := p.StartsAt.Location()
	return time.Date(t.Year(), t.Month(), t.Day(), p.StartsAt.Hour(), p.StartsAt.Minute(), p.StartsAt.Second(), 0, loc)
}

// eventParams reads the details one VEVENT carries, and the zone its start is in.
func eventParams(ev *ical.Component) (calendar.Params, string, error) {
	title, _ := ev.Props.Text(ical.PropSummary)
	if strings.TrimSpace(title) == "" {
		title = "(no title)"
	}
	p := calendar.Params{Title: title}
	p.Notes, _ = ev.Props.Text(ical.PropDescription)
	p.Place, _ = ev.Props.Text(ical.PropLocation)
	sp := ev.Props.Get(ical.PropDateTimeStart)
	if sp == nil {
		return p, "", errors.New("the event has no start")
	}
	tz := "UTC"
	if z := sp.Params.Get(ical.ParamTimezoneID); z != "" {
		if _, err := time.LoadLocation(z); err == nil {
			tz = z
		}
	}
	loc, _ := time.LoadLocation(tz)
	start, err := sp.DateTime(loc)
	if err != nil {
		return p, "", fmt.Errorf("the start is not a date: %w", err)
	}
	p.StartsAt = start
	p.AllDay = sp.ValueType() == ical.ValueDate
	if ep := ev.Props.Get(ical.PropDateTimeEnd); ep != nil {
		end, err := ep.DateTime(loc)
		if err != nil {
			return p, "", fmt.Errorf("the end is not a date: %w", err)
		}
		p.EndsAt = end
	} else if dp := ev.Props.Get(ical.PropDuration); dp != nil {
		if d, derr := dp.Duration(); derr == nil {
			p.EndsAt = start.Add(d)
		}
	}
	if p.AllDay {
		// An all day event ends the day before its exclusive end date, which is how Hearth stores it.
		if p.EndsAt.After(p.StartsAt) {
			p.EndsAt = p.EndsAt.AddDate(0, 0, -1)
		} else {
			p.EndsAt = p.StartsAt
		}
	}
	return p, tz, nil
}

// seriesObject draws a repeating event as one calendar file: the first occurrence with its rule and excluded dates, then each changed
// occurrence with its RECURRENCE-ID.
func seriesObject(p string, x *calendar.Series) caldav.CalendarObject {
	loc := x.Location()
	cal := ical.NewCalendar()
	cal.Props.SetText(ical.PropVersion, "2.0")
	cal.Props.SetText(ical.PropProductID, "-//Fireball Industries//Hearth//EN")
	uid := x.UID
	if uid == "" {
		uid = x.ID + "@hearth"
	}
	ev := func(title, notes, place string, st, en time.Time, all bool) *ical.Event {
		e := ical.NewEvent()
		e.Props.SetText(ical.PropUID, uid)
		e.Props.SetDateTime(ical.PropDateTimeStamp, time.Unix(0, 0).UTC())
		setTime := func(name string, t time.Time) {
			if all {
				e.Props.SetDate(name, t.In(loc))
				return
			}
			e.Props.SetDateTime(name, t.In(loc))
			if prop := e.Props.Get(name); prop != nil && loc != time.UTC {
				prop.Value = t.In(loc).Format("20060102T150405")
				prop.Params.Set(ical.ParamTimezoneID, loc.String())
			}
		}
		setTime(ical.PropDateTimeStart, st)
		if all {
			e.Props.SetDate(ical.PropDateTimeEnd, en.In(loc).AddDate(0, 0, 1))
		} else {
			setTime(ical.PropDateTimeEnd, en)
		}
		e.Props.SetText(ical.PropSummary, title)
		if notes != "" {
			e.Props.SetText(ical.PropDescription, notes)
		}
		if place != "" {
			e.Props.SetText(ical.PropLocation, place)
		}
		return e
	}
	m := ev(x.Title, x.Notes, x.Place, x.StartsAt, x.EndsAt, x.AllDay)
	rr := ical.NewProp(ical.PropRecurrenceRule)
	rr.Value = x.Rule
	m.Props.Set(rr)
	for _, sk := range x.Skips {
		ex := ical.NewProp(ical.PropExceptionDates)
		if x.AllDay {
			ex.SetValueType(ical.ValueDate)
			ex.Value = sk.In(loc).Format("20060102")
		} else if loc == time.UTC {
			ex.Value = sk.UTC().Format("20060102T150405Z")
		} else {
			ex.Value = sk.In(loc).Format("20060102T150405")
			ex.Params.Set(ical.ParamTimezoneID, loc.String())
		}
		m.Props.Add(ex)
	}
	cal.Children = append(cal.Children, m.Component)
	for _, c := range x.Changes {
		o := ev(c.Title, c.Notes, c.Place, c.StartsAt, c.EndsAt, c.AllDay)
		rid := ical.NewProp(ical.PropRecurrenceID)
		if x.AllDay {
			rid.SetValueType(ical.ValueDate)
			rid.Value = c.Original.In(loc).Format("20060102")
		} else if loc == time.UTC {
			rid.Value = c.Original.UTC().Format("20060102T150405Z")
		} else {
			rid.Value = c.Original.In(loc).Format("20060102T150405")
			rid.Params.Set(ical.ParamTimezoneID, loc.String())
		}
		o.Props.Set(rid)
		cal.Children = append(cal.Children, o.Component)
	}
	return caldav.CalendarObject{Path: p, ModTime: time.Unix(0, 0).UTC(), ETag: seriesETag(x), Data: cal}
}

func seriesETag(x *calendar.Series) string {
	h := sha1.New()
	fmt.Fprintf(h, "%s|%s|%s|%s|%s|%d|%d|%t|%s|%s", x.ID, x.UID, x.Title, x.Notes, x.Place, x.StartsAt.Unix(), x.EndsAt.Unix(), x.AllDay, x.TZ, x.Rule)
	for _, s := range x.Skips {
		fmt.Fprintf(h, "|x%d", s.Unix())
	}
	for _, c := range x.Changes {
		fmt.Fprintf(h, "|c%d,%s,%s,%s,%d,%d,%t", c.Original.Unix(), c.Title, c.Notes, c.Place, c.StartsAt.Unix(), c.EndsAt.Unix(), c.AllDay)
	}
	return fmt.Sprintf("%x", h.Sum(nil)[:8])
}

// PutCalendarObject saves what an app sent, and keeps the reminders its VALARMs say for the person who sent it.
func (b *calBackend) PutCalendarObject(ctx context.Context, p string, cal *ical.Calendar, opts *caldav.PutCalendarObjectOptions) (*caldav.CalendarObject, error) {
	obj, err := b.putCalendarObject(ctx, p, cal, opts)
	if err != nil {
		return nil, err
	}
	rs := calendar.RemindersService()
	if rs == nil {
		return obj, nil
	}
	in, perr := fromICal(cal)
	if perr != nil {
		return obj, nil
	}
	w := whoFrom(ctx)
	ref, name, ok := parseCalPath(p)
	if !ok {
		return obj, nil
	}
	if f, ferr := b.lookup(ctx, ref, name); ferr == nil {
		item := f.id
		if f.series != nil {
			item = f.series.ID
		}
		// A PUT is the whole event, so a file with no VALARM says the person has no reminder: that is saved as an empty list, not left as it was.
		_ = rs.Set(ctx, w.org, w.principal, item, in.alarms)
		// the tag the app gets back has to be the one the next read gives, and the reminders are part of it
		if o2, gerr := b.GetCalendarObject(ctx, p, nil); gerr == nil && o2 != nil {
			return o2, nil
		}
	}
	return obj, nil
}

// withReminderTag is an event's tag with the reader's own reminders folded in, so a second device sees a changed reminder as a changed event.
// Reminders are kept per person, so the tag is per person too, and a PUT's If-Match is checked against the same tag (reminderTagFor).
func withReminderTag(tag string, mins []int) string {
	h := sha1.New()
	fmt.Fprint(h, tag)
	for _, m := range mins {
		fmt.Fprintf(h, "|r%d", m)
	}
	return fmt.Sprintf("%s-%x", tag, h.Sum(nil)[:3])
}

// alarms puts the person's reminders on an object as VALARMs, which is how every calendar app reads them.
func (b *calBackend) alarms(ctx context.Context, o caldav.CalendarObject, principal, item string, allDay bool) caldav.CalendarObject {
	rs := calendar.RemindersService()
	if rs == nil || principal == "" {
		return o
	}
	mins := rs.For(ctx, principal, item, allDay)
	o.ETag = withReminderTag(o.ETag, mins)
	if len(mins) == 0 {
		return o
	}
	for _, c := range o.Data.Children {
		if c.Name != ical.CompEvent || c.Props.Get(ical.PropRecurrenceID) != nil {
			continue
		}
		for _, m := range mins {
			a := ical.NewComponent(ical.CompAlarm)
			a.Props.SetText(ical.PropAction, "DISPLAY")
			title, _ := c.Props.Text(ical.PropSummary)
			a.Props.SetText(ical.PropDescription, title)
			tr := ical.NewProp(ical.PropTrigger)
			tr.SetValueType(ical.ValueDuration)
			tr.Value = "-PT" + strconv.Itoa(m) + "M"
			a.Props.Set(tr)
			c.Children = append(c.Children, a)
		}
	}
	return o
}

// alarmsOf reads the minutes before the start of each VALARM of an event, and says whether the event had any. A trigger can be written four
// ways and all four are read: a duration before the start ("-PT15M"), zero at the start ("PT0S", "P0D", "-PT0M", which apps send for "at the
// time of the event"), a duration before the end (RELATED=END, turned into minutes before the start with the event's own length), and an
// exact time (VALUE=DATE-TIME, turned into minutes before the start). Only a trigger after the start has no place in a reminder, which is
// minutes before, so it is the one kind left out, and a reminder that would fall before the reminders' longest lead is cut by Clean.
func alarmsOf(ev *ical.Component, start, end time.Time) ([]int, bool) {
	var out []int
	has := false
	for _, c := range ev.Children {
		if c.Name != ical.CompAlarm {
			continue
		}
		has = true
		tr := c.Props.Get(ical.PropTrigger)
		if tr == nil {
			continue
		}
		var before time.Duration
		if strings.EqualFold(tr.Params.Get(ical.ParamValue), "DATE-TIME") {
			at, err := tr.DateTime(time.UTC)
			if err != nil || start.IsZero() {
				continue
			}
			before = start.Sub(at)
		} else {
			tmp := ical.Prop{Name: ical.PropTrigger, Value: strings.TrimSpace(tr.Value)}
			d, err := tmp.Duration()
			if err != nil {
				continue
			}
			before = -d // a negative duration is before the anchor
			if strings.EqualFold(tr.Params.Get(ical.ParamRelated), "END") && !end.IsZero() && !start.IsZero() {
				before -= end.Sub(start) // measured from the end, so it is the event's length less than the same lead before the start
			}
		}
		if before < 0 {
			continue // after the start: a reminder is minutes before
		}
		out = append(out, int(before/time.Minute))
	}
	return calendar.Clean(out), has
}
