package calendar

import (
	"context"
	"errors"
	"fmt"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

// Scope is which occurrences a change or a removal reaches.
type Scope string

const (
	// ScopeThis is the one occurrence.
	ScopeThis Scope = "this"
	// ScopeFollowing is this occurrence and every later one.
	ScopeFollowing Scope = "following"
	// ScopeAll is the whole series.
	ScopeAll Scope = "all"
)

// ParseScope reads a form value, defaulting to the one occurrence, the least a person can mean.
func ParseScope(v string) Scope {
	switch Scope(strings.ToLower(strings.TrimSpace(v))) {
	case ScopeAll:
		return ScopeAll
	case ScopeFollowing:
		return ScopeFollowing
	}
	return ScopeThis
}

const occPrefix = "ser:"

// OccurrenceID names one occurrence of a series: ser:<series>:<original start, unix seconds>.
func OccurrenceID(seriesID string, original time.Time) string {
	return occPrefix + seriesID + ":" + strconv.FormatInt(original.Unix(), 10)
}

// ParseOccurrenceID is the reverse. ok is false for an id that is not an occurrence.
func ParseOccurrenceID(id string) (seriesID string, original time.Time, ok bool) {
	if !strings.HasPrefix(id, occPrefix) {
		return "", time.Time{}, false
	}
	parts := strings.Split(strings.TrimPrefix(id, occPrefix), ":")
	if len(parts) != 2 {
		return "", time.Time{}, false
	}
	if _, err := uuid.Parse(parts[0]); err != nil {
		return "", time.Time{}, false
	}
	sec, err := strconv.ParseInt(parts[1], 10, 64)
	if err != nil {
		return "", time.Time{}, false
	}
	return parts[0], time.Unix(sec, 0).UTC(), true
}

// IsOccurrence reports whether an id names an occurrence of a repeating event.
func IsOccurrence(id string) bool { _, _, ok := ParseOccurrenceID(id); return ok }

// Series is a repeating event: its first occurrence, its rule, and what differs from the rule.
type Series struct {
	ID, OrgID    string
	PrincipalID  string // the owner when it is a person's own
	SpaceID      string // the department when it is a department's
	Title, Notes string
	Place        string
	StartsAt     time.Time
	EndsAt       time.Time
	AllDay       bool
	TZ           string
	Rule         string
	UID          string
	Private      bool
	Archived     bool
	Skips        []time.Time
	Changes      []Change
}

// Change is one occurrence that differs from the rest, found by where it began.
type Change struct {
	Original     time.Time
	Title, Notes string
	Place        string
	StartsAt     time.Time
	EndsAt       time.Time
	AllDay       bool
}

// Location is the zone the rule is worked out in.
func (s *Series) Location() *time.Location {
	if loc, err := time.LoadLocation(s.TZ); err == nil {
		return loc
	}
	return time.UTC
}

// Expand lists the occurrences that touch the window, with skipped ones left out and changed ones drawn as changed.
func (s *Series) Expand(from, to time.Time) ([]Entry, error) {
	loc := s.Location()
	r, err := ParseRule(s.Rule, s.StartsAt, loc)
	if err != nil {
		return nil, err
	}
	dur := s.EndsAt.Sub(s.StartsAt)
	skip := map[int64]bool{}
	for _, t := range s.Skips {
		skip[t.Unix()] = true
	}
	changed := map[int64]Change{}
	for _, c := range s.Changes {
		changed[c.Original.Unix()] = c
	}
	words := Describe(s.Rule, loc)
	var out []Entry
	mk := func(orig time.Time, title, notes, place string, st, en time.Time, all, ch bool) Entry {
		return Entry{ID: OccurrenceID(s.ID, orig), Kind: KindEvent, Title: title, Notes: notes, Place: place,
			StartsAt: st, EndsAt: en, AllDay: all, SeriesID: s.ID, Repeats: words, Changed: ch, Private: s.Private, OwnerID: s.PrincipalID, SpaceID: s.SpaceID}
	}
	for _, t := range r.Between(from.Add(-dur).Add(-time.Second), to, true) {
		if len(out) > 5000 {
			break
		}
		if skip[t.Unix()] {
			continue
		}
		if _, isChanged := changed[t.Unix()]; isChanged {
			continue
		}
		out = append(out, mk(t, s.Title, s.Notes, s.Place, t, t.Add(dur), s.AllDay, false))
	}
	// A changed occurrence is where it was moved to, which may be a window that its original start is not in.
	for _, c := range s.Changes {
		if skip[c.Original.Unix()] || !c.StartsAt.Before(to) || c.EndsAt.Before(from) {
			continue
		}
		out = append(out, mk(c.Original, c.Title, c.Notes, c.Place, c.StartsAt, c.EndsAt, c.AllDay, true))
	}
	sort.Slice(out, func(i, j int) bool { return out[i].StartsAt.Before(out[j].StartsAt) })
	return out, nil
}

// Occurrences are the original starts of every occurrence from the first, up to max, ignoring skips and changes.
func (s *Series) occurrences(max int) []time.Time {
	r, err := ParseRule(s.Rule, s.StartsAt, s.Location())
	if err != nil {
		return nil
	}
	it := r.Iterator()
	var out []time.Time
	for len(out) < max {
		t, ok := it()
		if !ok {
			break
		}
		out = append(out, t)
	}
	return out
}

// ErrNotARepeat is an id or action that does not fit a repeating event.
var ErrNotARepeat = errors.New("calendar: that is not a repeating event")

// Checker answers whether a person may change a colleague's calendar, from the sharing the stores already keep.
type Checker interface {
	SharedWithMe(ctx context.Context, orgID, viewerID string) ([]Shared, error)
}

// SeriesService keeps repeating events in Postgres.
type SeriesService struct {
	db    *pgxpool.Pool
	share Checker
}

// NewSeries builds the service. share may be nil, which leaves colleagues' calendars out.
func NewSeries(db *pgxpool.Pool, share Checker) *SeriesService {
	return &SeriesService{db: db, share: share}
}

func zoneName(t time.Time, want string) string {
	if want != "" {
		return want
	}
	if n := t.Location().String(); n != "" {
		return n
	}
	return "UTC"
}

// Create makes a repeating event owned by the actor, or by a department when p.SpaceID is set.
func (s *SeriesService) Create(ctx context.Context, orgID, actorID string, p Params) (*Entry, error) {
	return s.createFor(ctx, orgID, actorID, "", p)
}

// createFor makes it on ownerID's own calendar when ownerID is set.
func (s *SeriesService) createFor(ctx context.Context, orgID, actorID, ownerID string, p Params) (*Entry, error) {
	if err := p.validate(); err != nil {
		return nil, err
	}
	end := p.EndsAt
	if end.IsZero() || !end.After(p.StartsAt) {
		if p.AllDay {
			end = p.StartsAt
		} else {
			end = p.StartsAt.Add(time.Hour)
		}
	}
	tz := zoneName(p.StartsAt, p.TZ)
	loc, err := time.LoadLocation(tz)
	if err != nil {
		return nil, fmt.Errorf("%w: zone %q", ErrRule, tz)
	}
	if _, err := ParseRule(p.Rule, p.StartsAt, loc); err != nil {
		return nil, err
	}
	owner := actorID
	if ownerID != "" {
		owner = ownerID
	}
	id := uuid.NewString()
	uid := p.UID
	if uid == "" {
		uid = id + "@hearth"
	}
	_, err = s.db.Exec(ctx, `
		INSERT INTO calendar_series (id, org_id, principal_id, space_id, title, notes, location, starts_at, ends_at, all_day, tzid, rrule, uid, created_by, private)
		SELECT $1, $2,
		       CASE WHEN $3 = '' THEN $4::uuid ELSE NULL END,
		       (SELECT id FROM spaces WHERE org_id = $2 AND id = NULLIF($3,'')::uuid AND deleted_at IS NULL),
		       $5, $6, $7, $8, $9, $10, $11, $12, $13, $14::uuid, $15 AND $3 = ''
		WHERE $3 = '' OR EXISTS (SELECT 1 FROM spaces WHERE org_id = $2 AND id = NULLIF($3,'')::uuid AND deleted_at IS NULL)`,
		id, orgID, p.SpaceID, owner, strings.TrimSpace(p.Title), strings.TrimSpace(p.Notes), strings.TrimSpace(p.Place),
		p.StartsAt, end, p.AllDay, tz, strings.TrimPrefix(p.Rule, "RRULE:"), uid, actorID, p.Private)
	if err != nil {
		return nil, fmt.Errorf("calendar: create series: %w", err)
	}
	ser, err := s.Get(ctx, orgID, id)
	if err != nil {
		return nil, fmt.Errorf("%w: that department is not here", ErrNotFound)
	}
	return &Entry{ID: OccurrenceID(id, p.StartsAt), Kind: KindEvent, Title: ser.Title, StartsAt: ser.StartsAt, EndsAt: ser.EndsAt,
		AllDay: ser.AllDay, SeriesID: id, Repeats: Describe(ser.Rule, ser.Location())}, nil
}

const seriesCols = `s.id::text, s.org_id::text, COALESCE(s.principal_id::text,''), COALESCE(s.space_id::text,''), s.title, s.notes, s.location,
	s.starts_at, s.ends_at, s.all_day, s.tzid, s.rrule, s.uid, s.deleted_at IS NOT NULL, s.private`

func scanSeries(row pgx.Row) (*Series, error) {
	var x Series
	if err := row.Scan(&x.ID, &x.OrgID, &x.PrincipalID, &x.SpaceID, &x.Title, &x.Notes, &x.Place, &x.StartsAt, &x.EndsAt, &x.AllDay, &x.TZ, &x.Rule, &x.UID, &x.Archived, &x.Private); err != nil {
		return nil, err
	}
	return &x, nil
}

// Get reads one series with its exceptions, whether or not it is archived.
func (s *SeriesService) Get(ctx context.Context, orgID, id string) (*Series, error) {
	if _, err := uuid.Parse(id); err != nil {
		return nil, ErrNotFound
	}
	x, err := scanSeries(s.db.QueryRow(ctx, `SELECT `+seriesCols+` FROM calendar_series s WHERE s.id = $1 AND s.org_id = $2`, id, orgID))
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	if err := s.loadExceptions(ctx, []*Series{x}); err != nil {
		return nil, err
	}
	return x, nil
}

func (s *SeriesService) loadExceptions(ctx context.Context, all []*Series) error {
	if len(all) == 0 {
		return nil
	}
	byID := map[string]*Series{}
	ids := make([]string, 0, len(all))
	for _, x := range all {
		byID[x.ID] = x
		ids = append(ids, x.ID)
	}
	rows, err := s.db.Query(ctx, `SELECT series_id::text, original_start, skipped, title, notes, location, starts_at, ends_at, all_day
		FROM calendar_series_exceptions WHERE series_id = ANY($1::uuid[])`, ids)
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		var sid string
		var orig time.Time
		var skipped bool
		var c Change
		var st, en *time.Time
		if err := rows.Scan(&sid, &orig, &skipped, &c.Title, &c.Notes, &c.Place, &st, &en, &c.AllDay); err != nil {
			return err
		}
		x := byID[sid]
		if skipped {
			x.Skips = append(x.Skips, orig)
			continue
		}
		c.Original = orig
		if st != nil {
			c.StartsAt = *st
		}
		if en != nil {
			c.EndsAt = *en
		}
		x.Changes = append(x.Changes, c)
	}
	return rows.Err()
}

// visible is whose series a person sees as their own: theirs, their departments', and ones in departments they manage.
const visibleSQL = `s.org_id = $1 AND s.deleted_at IS NULL AND (
	s.principal_id = $2
	OR EXISTS (SELECT 1 FROM principal_departments pd WHERE pd.principal_id = $2 AND pd.space_id = s.space_id)
	OR EXISTS (SELECT 1 FROM space_managers m WHERE m.principal_id = $2 AND m.space_id = s.space_id)
	OR s.space_id = NULLIF($3,'')::uuid)`

// ListFor is every repeating event a person sees on their own calendar.
func (s *SeriesService) ListFor(ctx context.Context, orgID, principalID string) ([]*Series, error) {
	acc, err := execAccess(ctx, s.db, orgID, principalID)
	if err != nil {
		return nil, err
	}
	rows, err := s.db.Query(ctx, `SELECT `+seriesCols+` FROM calendar_series s WHERE `+visibleSQL+` ORDER BY s.starts_at`, orgID, principalID, acc.SpaceID)
	if err != nil {
		return nil, fmt.Errorf("calendar: series: %w", err)
	}
	defer rows.Close()
	var out []*Series
	for rows.Next() {
		x, err := scanSeries(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, x)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	return out, s.loadExceptions(ctx, out)
}

// OwnedBy is the repeating events on one person's own calendar, for a colleague it is shared with.
func (s *SeriesService) OwnedBy(ctx context.Context, orgID, ownerID string) ([]*Series, error) {
	rows, err := s.db.Query(ctx, `SELECT `+seriesCols+` FROM calendar_series s WHERE s.org_id = $1 AND s.principal_id = $2 AND s.deleted_at IS NULL ORDER BY s.starts_at`, orgID, ownerID)
	if err != nil {
		return nil, fmt.Errorf("calendar: series: %w", err)
	}
	defer rows.Close()
	var out []*Series
	for rows.Next() {
		x, err := scanSeries(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, x)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	return out, s.loadExceptions(ctx, out)
}

// Between is the occurrences on a person's own calendar that touch the window.
func (s *SeriesService) Between(ctx context.Context, orgID, principalID string, from, to time.Time) ([]Entry, error) {
	list, err := s.ListFor(ctx, orgID, principalID)
	if err != nil {
		return nil, err
	}
	return expandAll(list, from, to, false), nil
}

// SharedBetween is the occurrences on the calendars of the owners named that are shared with the viewer.
func (s *SeriesService) SharedBetween(ctx context.Context, orgID, viewerID string, owners []string, from, to time.Time) ([]Entry, error) {
	if s.share == nil {
		return nil, nil
	}
	shared, err := s.share.SharedWithMe(ctx, orgID, viewerID)
	if err != nil {
		return nil, err
	}
	edit := map[string]bool{}
	names := map[string]string{}
	for _, sh := range shared {
		edit[sh.OwnerID] = sh.CanEdit
		names[sh.OwnerID] = sh.OwnerName
	}
	acc, err := execAccess(ctx, s.db, orgID, viewerID)
	if err != nil {
		return nil, err
	}
	var out []Entry
	for _, o := range owners {
		can, seen := edit[o]
		if !seen {
			continue
		}
		list, err := s.OwnedBy(ctx, orgID, o)
		if err != nil {
			return nil, err
		}
		for _, e := range expandAll(list, from, to, true) {
			e.Editable, e.OwnerName, e.OwnerID = can, names[o], o
			out = append(out, Mask(e, viewerID, acc.Super))
		}
	}
	return out, nil
}

func expandAll(list []*Series, from, to time.Time, shared bool) []Entry {
	var out []Entry
	for _, x := range list {
		es, err := x.Expand(from, to)
		if err != nil {
			continue // a rule that no longer parses hides itself rather than the whole calendar
		}
		for i := range es {
			es[i].Shared = shared
		}
		out = append(out, es...)
	}
	return out
}

// canWrite says whether the actor may change this series: it is theirs, in a department they manage, they are a super admin, or the
// owner gave them edit on their calendar.
func (s *SeriesService) canWrite(ctx context.Context, orgID, actorID string, x *Series) (bool, error) {
	if x.PrincipalID != "" && x.PrincipalID == actorID {
		return true, nil
	}
	var ok bool
	if x.SpaceID != "" {
		if acc, err := execAccess(ctx, s.db, orgID, actorID); err == nil && acc.SpaceID == x.SpaceID {
			return true, nil
		}
		if err := s.db.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM space_managers WHERE space_id = $1 AND principal_id = $2)
			OR EXISTS (SELECT 1 FROM capability_grants g WHERE g.org_id = $3 AND g.principal_id = $2 AND g.capability = 'super_admin')`, x.SpaceID, actorID, orgID).Scan(&ok); err != nil {
			return false, err
		}
		return ok, nil
	}
	if s.share == nil {
		return false, nil
	}
	shared, err := s.share.SharedWithMe(ctx, orgID, actorID)
	if err != nil {
		return false, err
	}
	for _, sh := range shared {
		if sh.OwnerID == x.PrincipalID && sh.CanEdit {
			return true, nil
		}
	}
	return false, nil
}

func (s *SeriesService) mustWrite(ctx context.Context, orgID, actorID, id string) (*Series, error) {
	x, err := s.Get(ctx, orgID, id)
	if err != nil {
		return nil, err
	}
	ok, err := s.canWrite(ctx, orgID, actorID, x)
	if err != nil {
		return nil, err
	}
	if !ok {
		return nil, ErrNotFound
	}
	return x, nil
}

// Remove takes out an occurrence, the occurrences from it on, or the whole series. Each is kept so it can be brought back:
// one occurrence as a skip, the rest as an archived series.
func (s *SeriesService) Remove(ctx context.Context, orgID, actorID, occurrenceID string, scope Scope) error {
	id, orig, ok := ParseOccurrenceID(occurrenceID)
	if !ok {
		return ErrNotARepeat
	}
	x, err := s.mustWrite(ctx, orgID, actorID, id)
	if err != nil {
		return err
	}
	if x.Archived {
		return ErrNotFound
	}
	switch scope {
	case ScopeAll:
		_, err = s.db.Exec(ctx, `UPDATE calendar_series SET deleted_at = now() WHERE id = $1`, id)
	case ScopeFollowing:
		if !orig.After(x.StartsAt) {
			_, err = s.db.Exec(ctx, `UPDATE calendar_series SET deleted_at = now() WHERE id = $1`, id)
			break
		}
		// The tail becomes a series of its own, archived, so it can be restored on its own.
		err = s.split(ctx, x, orig, x.Title, x.Notes, x.Place, orig, x.EndsAt.Sub(x.StartsAt), x.AllDay, rebaseCount(x, orig), actorID, true, true)
	default:
		_, err = s.db.Exec(ctx, `INSERT INTO calendar_series_exceptions (series_id, original_start, skipped) VALUES ($1,$2,true)
			ON CONFLICT (series_id, original_start) DO UPDATE SET skipped = true, title = '', notes = '', location = '', starts_at = NULL, ends_at = NULL`, id, orig)
	}
	return err
}

// Change edits an occurrence, the occurrences from it on, or the whole series, with new details for the occurrence named. The new
// start and end are where that occurrence now falls: a move of the whole series shifts every occurrence by the same amount.
func (s *SeriesService) Change(ctx context.Context, orgID, actorID, occurrenceID string, scope Scope, p Params) error {
	id, orig, ok := ParseOccurrenceID(occurrenceID)
	if !ok {
		return ErrNotARepeat
	}
	if strings.TrimSpace(p.Title) == "" {
		return errors.New("calendar: an event needs a title")
	}
	x, err := s.mustWrite(ctx, orgID, actorID, id)
	if err != nil {
		return err
	}
	end := p.EndsAt
	if !end.After(p.StartsAt) {
		if p.AllDay {
			end = p.StartsAt
		} else {
			end = p.StartsAt.Add(time.Hour)
		}
	}
	title, notes, place := strings.TrimSpace(p.Title), strings.TrimSpace(p.Notes), strings.TrimSpace(p.Place)
	shift := p.StartsAt.Sub(orig)
	dur := end.Sub(p.StartsAt)
	switch scope {
	case ScopeAll:
		// Every occurrence moves by what this one moved by; the first occurrence is the series' anchor.
		ns := x.StartsAt.Add(shift)
		rule := x.Rule
		if p.Rule != "" {
			rule = strings.TrimPrefix(p.Rule, "RRULE:")
		} else {
			// a series moved to another day of the week or month repeats on that day (a drag across days does exactly this)
			rule = ShiftRule(rule, p.StartsAt, orig, x.Location())
		}
		if _, err := ParseRule(rule, ns, x.Location()); err != nil {
			return err
		}
		_, err = s.db.Exec(ctx, `UPDATE calendar_series SET title=$2, notes=$3, location=$4, starts_at=$5, ends_at=$6, all_day=$7, rrule=$8, updated_at=now() WHERE id=$1`,
			id, title, notes, place, ns, ns.Add(dur), p.AllDay, rule)
		if err == nil && shift != 0 {
			_, err = s.db.Exec(ctx, `DELETE FROM calendar_series_exceptions WHERE series_id = $1`, id)
		}
		return err
	case ScopeFollowing:
		if !orig.After(x.StartsAt) {
			return s.Change(ctx, orgID, actorID, occurrenceID, ScopeAll, p)
		}
		tail := rebaseCount(x, orig)
		if p.Rule != "" {
			tail = strings.TrimPrefix(p.Rule, "RRULE:")
		} else {
			tail = ShiftRule(tail, p.StartsAt, orig, x.Location())
		}
		return s.split(ctx, x, orig, title, notes, place, p.StartsAt, dur, p.AllDay, tail, actorID, false, shift == 0)
	default:
		_, err = s.db.Exec(ctx, `INSERT INTO calendar_series_exceptions (series_id, original_start, skipped, title, notes, location, starts_at, ends_at, all_day)
			VALUES ($1,$2,false,$3,$4,$5,$6,$7,$8)
			ON CONFLICT (series_id, original_start) DO UPDATE SET skipped=false, title=EXCLUDED.title, notes=EXCLUDED.notes, location=EXCLUDED.location,
			    starts_at=EXCLUDED.starts_at, ends_at=EXCLUDED.ends_at, all_day=EXCLUDED.all_day`,
			id, orig, title, notes, place, p.StartsAt, p.StartsAt.Add(dur), p.AllDay)
		return err
	}
}

// rebaseCount keeps a COUNT honest when a series is split: the new series gets what was left of it.
func rebaseCount(x *Series, cut time.Time) string {
	parts := strings.Split(strings.TrimPrefix(x.Rule, "RRULE:"), ";")
	for i, p := range parts {
		if !strings.HasPrefix(p, "COUNT=") {
			continue
		}
		total, _ := strconv.Atoi(strings.TrimPrefix(p, "COUNT="))
		before := 0
		for _, t := range x.occurrences(total) {
			if t.Before(cut) {
				before++
			}
		}
		if left := total - before; left > 0 {
			parts[i] = "COUNT=" + strconv.Itoa(left)
		}
	}
	return strings.Join(parts, ";")
}

// Replace overwrites a whole series from a calendar app's copy of it: the first occurrence, the rule, the skips and the changes. The
// series keeps its id, so the name the app chose for it keeps working.
func (s *SeriesService) Replace(ctx context.Context, orgID, actorID, id string, p Params, skips []time.Time, changes []Change) error {
	x, err := s.mustWrite(ctx, orgID, actorID, id)
	if err != nil {
		return err
	}
	if err := p.validate(); err != nil {
		return err
	}
	end := p.EndsAt
	if !end.After(p.StartsAt) {
		end = p.StartsAt.Add(time.Hour)
		if p.AllDay {
			end = p.StartsAt
		}
	}
	tz := zoneName(p.StartsAt, p.TZ)
	loc, err := time.LoadLocation(tz)
	if err != nil {
		return fmt.Errorf("%w: zone %q", ErrRule, tz)
	}
	if _, err := ParseRule(p.Rule, p.StartsAt, loc); err != nil {
		return err
	}
	uid := p.UID
	if uid == "" {
		uid = x.UID
	}
	tx, err := s.db.Begin(ctx)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback(ctx) }()
	if _, err := tx.Exec(ctx, `UPDATE calendar_series SET title=$2, notes=$3, location=$4, starts_at=$5, ends_at=$6, all_day=$7, tzid=$8, rrule=$9, uid=$10, updated_at=now() WHERE id=$1`,
		id, strings.TrimSpace(p.Title), strings.TrimSpace(p.Notes), strings.TrimSpace(p.Place), p.StartsAt, end, p.AllDay, tz, strings.TrimPrefix(p.Rule, "RRULE:"), uid); err != nil {
		return err
	}
	if _, err := tx.Exec(ctx, `DELETE FROM calendar_series_exceptions WHERE series_id = $1`, id); err != nil {
		return err
	}
	for _, t := range skips {
		if _, err := tx.Exec(ctx, `INSERT INTO calendar_series_exceptions (series_id, original_start, skipped) VALUES ($1,$2,true) ON CONFLICT DO NOTHING`, id, t); err != nil {
			return err
		}
	}
	for _, c := range changes {
		if _, err := tx.Exec(ctx, `INSERT INTO calendar_series_exceptions (series_id, original_start, skipped, title, notes, location, starts_at, ends_at, all_day)
			VALUES ($1,$2,false,$3,$4,$5,$6,$7,$8) ON CONFLICT DO NOTHING`, id, c.Original, c.Title, c.Notes, c.Place, c.StartsAt, c.EndsAt, c.AllDay); err != nil {
			return err
		}
	}
	return tx.Commit(ctx)
}

// Archived is the series a person removed, and the single occurrences they skipped, newest first.
func (s *SeriesService) Archived(ctx context.Context, orgID, actorID string, limit int) ([]Entry, error) {
	acc, _ := execAccess(ctx, s.db, orgID, actorID)
	exec := acc.SpaceID
	rows, err := s.db.Query(ctx, `SELECT s.id::text, s.title, s.notes, s.location, s.starts_at, s.ends_at, s.all_day
		FROM calendar_series s WHERE s.org_id = $1 AND s.deleted_at IS NOT NULL AND (s.principal_id = $2
		   OR EXISTS (SELECT 1 FROM space_managers m WHERE m.space_id = s.space_id AND m.principal_id = $2)
		   OR s.space_id = NULLIF($4,'')::uuid)
		ORDER BY s.deleted_at DESC LIMIT $3`, orgID, actorID, limit, exec)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Entry
	for rows.Next() {
		e := Entry{Kind: KindEvent}
		var id string
		if err := rows.Scan(&id, &e.Title, &e.Notes, &e.Place, &e.StartsAt, &e.EndsAt, &e.AllDay); err != nil {
			return nil, err
		}
		e.ID, e.SeriesID = OccurrenceID(id, e.StartsAt), id
		out = append(out, e)
	}
	return out, rows.Err()
}

// Restore brings back a removed series (an id for its first occurrence) or a skipped occurrence.
func (s *SeriesService) Restore(ctx context.Context, orgID, actorID, occurrenceID string) error {
	id, orig, ok := ParseOccurrenceID(occurrenceID)
	if !ok {
		return ErrNotARepeat
	}
	x, err := s.mustWrite(ctx, orgID, actorID, id)
	if err != nil {
		return err
	}
	if !orig.Equal(x.StartsAt) {
		_, err = s.db.Exec(ctx, `DELETE FROM calendar_series_exceptions WHERE series_id = $1 AND original_start = $2 AND skipped`, id, orig)
		return err
	}
	_, err = s.db.Exec(ctx, `UPDATE calendar_series SET deleted_at = NULL WHERE id = $1`, id)
	return err
}

// split ends x just before cut and starts a new series from there, carrying the skips and changes from cut on when they still line up
// (the new series starts where the old occurrence did). archived makes the new series a removed one.
func (s *SeriesService) split(ctx context.Context, x *Series, cut time.Time, title, notes, place string, start time.Time, dur time.Duration,
	allDay bool, rule, actorID string, archived, carry bool) error {

	tx, err := s.db.Begin(ctx)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback(ctx) }()
	if _, err := tx.Exec(ctx, `UPDATE calendar_series SET rrule = $2, updated_at = now() WHERE id = $1`, x.ID, withUntil(x.Rule, cut)); err != nil {
		return err
	}
	nid := uuid.NewString()
	if _, err := tx.Exec(ctx, `INSERT INTO calendar_series (id, org_id, principal_id, space_id, title, notes, location, starts_at, ends_at, all_day, tzid, rrule, uid, created_by, deleted_at, private)
		SELECT $2::uuid, org_id, principal_id, space_id, $3, $4, $5, $6, $7, $8, tzid, $9, ($2::uuid)::text || '@hearth', $10::uuid, CASE WHEN $11::boolean THEN now() END, private
		FROM calendar_series WHERE id = $1`,
		x.ID, nid, title, notes, place, start, start.Add(dur), allDay, rule, actorID, archived); err != nil {
		return err
	}
	// The people invited to the series are invited to the part that starts here, with the answers they gave.
	if _, err := tx.Exec(ctx, `INSERT INTO calendar_attendees (event_id, org_id, principal_id, organizer_id, response, invited_at, responded_at)
		SELECT $2, org_id, principal_id, organizer_id, response, invited_at, responded_at FROM calendar_attendees WHERE event_id = $1
		ON CONFLICT (event_id, principal_id) DO NOTHING`, x.ID, nid); err != nil {
		return err
	}
	if carry {
		if _, err := tx.Exec(ctx, `UPDATE calendar_series_exceptions SET series_id = $2 WHERE series_id = $1 AND original_start > $3`, x.ID, nid, cut); err != nil {
			return err
		}
	}
	// Whatever is left from the cut on no longer belongs to the old series.
	if _, err := tx.Exec(ctx, `DELETE FROM calendar_series_exceptions WHERE series_id = $1 AND original_start >= $2`, x.ID, cut); err != nil {
		return err
	}
	return tx.Commit(ctx)
}

// feedOwner is whose feed a token is, for adding their repeating events to it.
func (s *SeriesService) feedOwner(ctx context.Context, token string) (orgID, principalID string, err error) {
	err = s.db.QueryRow(ctx, `SELECT org_id::text, principal_id::text FROM calendar_feeds WHERE token_hash = $1`, hashToken(token)).Scan(&orgID, &principalID)
	if errors.Is(err, pgx.ErrNoRows) {
		return "", "", ErrNoFeed
	}
	return orgID, principalID, err
}
