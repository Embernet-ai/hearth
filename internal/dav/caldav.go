package dav

import (
	"context"
	"crypto/sha1"
	"errors"
	"fmt"
	"net/http"
	"path"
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
	if ref.owner == "" {
		return b.s.cal.Between(ctx, w.org, w.principal, from, to)
	}
	if b.s.share == nil {
		return nil, nil
	}
	return b.s.share.SharedBetween(ctx, w.org, w.principal, []string{ref.owner}, from, to)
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
		out = append(out, toObject(ref.path()+name, e, r.uid))
	}
	return out, nil
}

func (b *calBackend) find(ctx context.Context, ref calRef, name string) (*calendar.Entry, string, error) {
	byName, _, err := b.names(ctx, "event")
	if err != nil {
		return nil, "", err
	}
	id, ok := byName[name]
	if !ok {
		id = strings.TrimSuffix(name, ".ics")
	}
	es, err := b.entries(ctx, ref)
	if err != nil {
		return nil, "", err
	}
	for i := range es {
		if es[i].ID == id {
			return &es[i], id, nil
		}
	}
	return nil, id, nil
}

func (b *calBackend) GetCalendarObject(ctx context.Context, p string, req *caldav.CalendarCompRequest) (*caldav.CalendarObject, error) {
	ref, name, ok := parseCalPath(p)
	if !ok || name == "" {
		return nil, webdav.NewHTTPError(http.StatusNotFound, errors.New("no such event"))
	}
	e, _, err := b.find(ctx, ref, name)
	if err != nil {
		return nil, err
	}
	if e == nil {
		return nil, webdav.NewHTTPError(http.StatusNotFound, errors.New("no such event"))
	}
	_, byID, err := b.names(ctx, "event")
	if err != nil {
		return nil, err
	}
	o := toObject(ref.path()+name, *e, byID[e.ID].uid)
	return &o, nil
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

func (b *calBackend) PutCalendarObject(ctx context.Context, p string, cal *ical.Calendar, opts *caldav.PutCalendarObjectOptions) (*caldav.CalendarObject, error) {
	w := whoFrom(ctx)
	ref, name, ok := parseCalPath(p)
	if !ok || name == "" || !strings.HasSuffix(name, ".ics") {
		return nil, webdav.NewHTTPError(http.StatusNotFound, errors.New("no such calendar"))
	}
	canEdit := b.canEditShared(ctx, ref)
	if !canEdit {
		return nil, webdav.NewHTTPError(http.StatusForbidden, errors.New("this calendar is read only for you"))
	}
	params, uid, err := fromICal(cal)
	if err != nil {
		return nil, webdav.NewHTTPError(http.StatusForbidden, err)
	}
	old, oldID, err := b.find(ctx, ref, name)
	if err != nil {
		return nil, err
	}
	if opts != nil {
		if opts.IfNoneMatch.IsWildcard() && old != nil {
			return nil, webdav.NewHTTPError(http.StatusPreconditionFailed, errors.New("it exists"))
		}
		if old != nil && opts.IfMatch.IsSet() {
			ok, merr := opts.IfMatch.MatchETag(etagOf(*old, uid))
			if merr != nil || !ok {
				return nil, webdav.NewHTTPError(http.StatusPreconditionFailed, errors.New("it changed"))
			}
		}
	}
	if old != nil && !writable(*old, ref, canEdit) {
		return nil, webdav.NewHTTPError(http.StatusForbidden, errors.New("that entry is changed where it comes from"))
	}
	var made *calendar.Entry
	if ref.owner == "" {
		made, err = b.s.cal.Create(ctx, w.org, w.principal, params)
	} else {
		if b.s.share == nil {
			return nil, webdav.NewHTTPError(http.StatusForbidden, errors.New("shared calendars are off"))
		}
		made, err = b.s.share.CreateOn(ctx, w.org, w.principal, ref.owner, params)
	}
	if err != nil {
		return nil, webdav.NewHTTPError(http.StatusForbidden, err)
	}
	// An update is a new event in place of the old one, because the store keeps no edit. The name the app chose follows it.
	if old != nil {
		if ref.owner == "" {
			err = b.s.cal.Delete(ctx, w.org, w.principal, oldID)
		} else {
			err = b.s.share.DeleteShared(ctx, w.org, w.principal, oldID)
		}
		if err != nil {
			return nil, err
		}
		b.forget(ctx, "event", oldID)
	}
	if err := b.remember(ctx, "event", name, made.ID, uid); err != nil {
		return nil, err
	}
	o := toObject(ref.path()+name, *made, uid)
	return &o, nil
}

func (b *calBackend) DeleteCalendarObject(ctx context.Context, p string) error {
	w := whoFrom(ctx)
	ref, name, ok := parseCalPath(p)
	if !ok || name == "" {
		return webdav.NewHTTPError(http.StatusNotFound, errors.New("no such event"))
	}
	e, id, err := b.find(ctx, ref, name)
	if err != nil {
		return err
	}
	if e == nil {
		return webdav.NewHTTPError(http.StatusNotFound, errors.New("no such event"))
	}
	if !writable(*e, ref, b.canEditShared(ctx, ref)) {
		return webdav.NewHTTPError(http.StatusForbidden, errors.New("that entry is changed where it comes from"))
	}
	if ref.owner == "" {
		err = b.s.cal.Delete(ctx, w.org, w.principal, id)
	} else {
		err = b.s.share.DeleteShared(ctx, w.org, w.principal, id)
	}
	if err != nil {
		return err
	}
	b.forget(ctx, "event", id)
	return nil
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

// fromICal reads the one event an app sent. A repeating event is refused rather than kept as its first day only, because a calendar
// that quietly drops every later occurrence is worse than one that says no.
func fromICal(cal *ical.Calendar) (calendar.Params, string, error) {
	var ev *ical.Component
	for _, c := range cal.Children {
		if c.Name == ical.CompEvent {
			if ev != nil && c.Props.Get(ical.PropRecurrenceID) == nil {
				return calendar.Params{}, "", errors.New("send one event at a time")
			}
			if c.Props.Get(ical.PropRecurrenceID) != nil {
				return calendar.Params{}, "", errors.New("a changed single occurrence of a repeating event is not supported")
			}
			ev = c
		}
	}
	if ev == nil {
		return calendar.Params{}, "", errors.New("there is no event in that file")
	}
	if ev.Props.Get(ical.PropRecurrenceRule) != nil || ev.Props.Get(ical.PropRecurrenceDates) != nil {
		return calendar.Params{}, "", errors.New("repeating events are not supported yet; add each day as its own event")
	}
	uid, _ := ev.Props.Text(ical.PropUID)
	title, _ := ev.Props.Text(ical.PropSummary)
	if strings.TrimSpace(title) == "" {
		title = "(no title)"
	}
	p := calendar.Params{Title: title}
	p.Notes, _ = ev.Props.Text(ical.PropDescription)
	p.Place, _ = ev.Props.Text(ical.PropLocation)
	sp := ev.Props.Get(ical.PropDateTimeStart)
	if sp == nil {
		return calendar.Params{}, "", errors.New("the event has no start")
	}
	start, err := ev.Props.DateTime(ical.PropDateTimeStart, time.UTC)
	if err != nil {
		return calendar.Params{}, "", fmt.Errorf("the start is not a date: %w", err)
	}
	p.StartsAt = start
	p.AllDay = sp.ValueType() == ical.ValueDate
	if ep := ev.Props.Get(ical.PropDateTimeEnd); ep != nil {
		end, err := ev.Props.DateTime(ical.PropDateTimeEnd, time.UTC)
		if err != nil {
			return calendar.Params{}, "", fmt.Errorf("the end is not a date: %w", err)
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
	return p, uid, nil
}
