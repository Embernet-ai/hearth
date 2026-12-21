package schedule

import (
	"context"
	"errors"
	"fmt"
	"math"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/Embernet-ai/hearth/internal/audit"
)

const shiftColumns = `sh.id::text, sh.site_id::text, cs.name, COALESCE(sh.position_id::text, ''), COALESCE(po.name, ''),
	COALESCE(po.color, '#6b7280'), COALESCE(sh.principal_id::text, ''), COALESCE(p.display_name, ''), sh.starts_at, sh.ends_at,
	sh.break_minutes, sh.repeat_rule, COALESCE(sh.series_id::text, ''), sh.notes, sh.template, sh.published_at, sh.status,
	sh.archived_at IS NOT NULL
	FROM shifts sh
	JOIN company_sites cs ON cs.id = sh.site_id
	LEFT JOIN positions po ON po.id = sh.position_id
	LEFT JOIN principals p ON p.id = sh.principal_id`

func scanShift(row pgx.Row) (*Shift, error) {
	x := &Shift{}
	if err := row.Scan(&x.ID, &x.SiteID, &x.SiteName, &x.PositionID, &x.PositionName, &x.PositionColor, &x.PersonID, &x.PersonName,
		&x.StartsAt, &x.EndsAt, &x.BreakMinutes, &x.RepeatRule, &x.SeriesID, &x.Notes, &x.Template, &x.PublishedAt, &x.Status, &x.Archived); err != nil {
		return nil, err
	}
	return x, nil
}

type queryRower interface {
	QueryRow(context.Context, string, ...any) pgx.Row
	Query(context.Context, string, ...any) (pgx.Rows, error)
}

func (s *Service) shift(ctx context.Context, q queryRower, orgID, id string) (*Shift, error) {
	x, err := scanShift(q.QueryRow(ctx, `SELECT `+shiftColumns+` WHERE sh.org_id = $1 AND sh.id = $2`, orgID, id))
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, ErrNotFound
	}
	return x, err
}

// Shifts lists the schedule for a window. Everybody sees published shifts (all of them, or only their own when the
// company has set it so); managers also see the unpublished ones when they ask.
func (s *Service) Shifts(ctx context.Context, orgID, actorID string, f ShiftFilter) ([]Shift, error) {
	caps, err := s.Caps(ctx, orgID, actorID)
	if err != nil {
		return nil, err
	}
	st, err := s.Settings(ctx, orgID)
	if err != nil {
		return nil, err
	}
	rows, err := s.db.Query(ctx, `SELECT `+shiftColumns+`
		WHERE sh.org_id = $1 AND sh.archived_at IS NULL AND sh.template = '' AND sh.starts_at < $3 AND sh.ends_at > $2
		  AND ($4 = '' OR sh.site_id::text = $4) AND ($5 = '' OR sh.principal_id::text = $5)
		  AND ($6 OR (sh.published_at IS NOT NULL AND ($7 OR sh.principal_id IS NULL OR sh.principal_id::text = $8)))
		ORDER BY sh.starts_at, p.display_name NULLS FIRST, sh.id`,
		orgID, f.From, f.To, f.SiteID, f.PersonID, caps.Manage && f.Unpublished, st.EmployeesSeeAll || caps.Manage, actorID)
	if err != nil {
		return nil, fmt.Errorf("schedule: shifts: %w", err)
	}
	defer rows.Close()
	var out []Shift
	for rows.Next() {
		x, err := scanShift(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, *x)
	}
	return out, rows.Err()
}

// ---- checks ------------------------------------------------------------------

// CheckShift is every warning scheduling gives for putting sh (its person, site, position and times) on the schedule:
// weekly overtime, a clash with another shift, a rest gap too short, time marked unavailable, approved time off, a position or
// location the person is not set up for, and an expired certification. sh.ID, when set, is left out of the counts.
func (s *Service) CheckShift(ctx context.Context, orgID, personID string, sh Shift) ([]Warning, error) {
	return s.check(ctx, s.db, orgID, personID, sh)
}

func (s *Service) check(ctx context.Context, q queryRower, orgID, personID string, sh Shift) ([]Warning, error) {
	if personID == "" {
		return nil, nil
	}
	var w []Warning
	add := func(code, msg string) { w = append(w, Warning{Code: code, Message: msg, PersonID: personID}) }
	st, err := s.Settings(ctx, orgID)
	if err != nil {
		return nil, err
	}
	var name, tz string
	if err := q.QueryRow(ctx, `SELECT p.display_name, cs.timezone FROM principals p, company_sites cs
		WHERE p.id = $2 AND p.org_id = $1 AND cs.id = $3`, orgID, personID, sh.SiteID).Scan(&name, &tz); err != nil {
		return nil, fmt.Errorf("schedule: check: %w", err)
	}
	loc := loadLoc(tz)

	// The person's other shifts around this one: the week it falls in, and a day either side for the rest gap.
	ws := WeekStart(sh.StartsAt, st.WeekStarts, loc)
	rows, err := q.Query(ctx, `SELECT starts_at, ends_at, break_minutes FROM shifts
		WHERE org_id = $1 AND principal_id = $2 AND archived_at IS NULL AND template = '' AND status NOT IN ('declined', 'cancelled')
		  AND id::text <> $3 AND ends_at > $4 AND starts_at < $5`,
		orgID, personID, sh.ID, ws.AddDate(0, 0, -1), ws.AddDate(0, 0, 8))
	if err != nil {
		return nil, fmt.Errorf("schedule: check: %w", err)
	}
	var week []Span
	for rows.Next() {
		var sp Span
		if err := rows.Scan(&sp.Start, &sp.End, &sp.Break); err != nil {
			rows.Close()
			return nil, err
		}
		if sp.Start.Before(sh.EndsAt) && sp.End.After(sh.StartsAt) {
			add("conflict", name+" already has a shift that overlaps this one.")
		}
		if sp.End.Before(sh.StartsAt) && sh.StartsAt.Sub(sp.End) < time.Duration(st.ClopeningRestHours)*time.Hour {
			add("rest", fmt.Sprintf("%s would have less than %d hours of rest before this shift.", name, st.ClopeningRestHours))
		}
		if sp.Start.After(sh.EndsAt) && sp.Start.Sub(sh.EndsAt) < time.Duration(st.ClopeningRestHours)*time.Hour {
			add("rest", fmt.Sprintf("%s would have less than %d hours of rest after this shift.", name, st.ClopeningRestHours))
		}
		if !sp.Start.Before(ws) && sp.Start.Before(ws.AddDate(0, 0, 7)) {
			week = append(week, sp)
		}
	}
	rows.Close()
	week = append(week, Span{Start: sh.StartsAt, End: sh.EndsAt, Break: sh.BreakMinutes})
	var cur float64
	for _, sp := range week {
		cur += Hours(sp.Start, sp.End, sp.Break)
	}
	if cur > float64(st.OvertimeHours) {
		add("overtime", fmt.Sprintf("%s would be scheduled %.1f hours this week, %.1f over %d.", name, cur, cur-float64(st.OvertimeHours), st.OvertimeHours))
	}

	// Availability: an approved "not available" that covers any of the shift.
	ls, le := sh.StartsAt.In(loc), sh.EndsAt.In(loc)
	arows, err := q.Query(ctx, `SELECT weekday, starts_on, ends_on, starts_min, ends_min FROM availability
		WHERE principal_id = $1 AND org_id = $2 AND archived_at IS NULL AND status = 'approved' AND NOT available`, personID, orgID)
	if err != nil {
		return nil, fmt.Errorf("schedule: check: %w", err)
	}
	for arows.Next() {
		var wd, sm, em *int
		var so, eo *time.Time
		if err := arows.Scan(&wd, &so, &eo, &sm, &em); err != nil {
			arows.Close()
			return nil, err
		}
		if blocked(ls, le, wd, so, eo, sm, em, loc) {
			add("unavailable", name+" is marked unavailable for part of this shift.")
			break
		}
	}
	arows.Close()

	// Approved time off over any of the shift's local days.
	var off bool
	offs, err := s.ApprovedOff(ctx, orgID, ls, le)
	if err != nil {
		return nil, fmt.Errorf("schedule: check: %w", err)
	}
	for _, o := range offs {
		if o.PersonID == personID {
			off = true
		}
	}
	if off {
		add("time_off", name+" has approved time off on this day.")
	}

	if sh.PositionID != "" {
		var has bool
		var need string
		if err := q.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM principal_positions WHERE principal_id = $1 AND position_id = $2),
			(SELECT requires_document FROM positions WHERE id = $2)`, personID, sh.PositionID).Scan(&has, &need); err != nil {
			return nil, fmt.Errorf("schedule: check: %w", err)
		}
		if !has {
			add("position", name+" is not set up for this position.")
		}
		if need != "" {
			var ok bool
			if err := q.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM principal_documents WHERE principal_id = $1 AND archived_at IS NULL
				AND lower(btrim(name)) = lower(btrim($2)) AND (expires_on IS NULL OR expires_on >= $3::date))`,
				personID, need, ls.Format("2006-01-02")).Scan(&ok); err != nil {
				return nil, fmt.Errorf("schedule: check: %w", err)
			}
			if !ok {
				add("certification", fmt.Sprintf("%s has no current %s, which this position needs.", name, need))
			}
		}
	}
	var siteRows int
	var atSite bool
	if err := q.QueryRow(ctx, `SELECT count(*), COALESCE(bool_or(site_id = $2), false) FROM principal_sites WHERE principal_id = $1`,
		personID, sh.SiteID).Scan(&siteRows, &atSite); err != nil {
		return nil, fmt.Errorf("schedule: check: %w", err)
	}
	if siteRows > 0 && !atSite {
		add("site", name+" is not set up to work at this location.")
	}
	return w, nil
}

// blocked is whether any of [ls, le) (local times) falls in a recurring or one-off unavailable window.
func blocked(ls, le time.Time, wd *int, so, eo *time.Time, sm, em *int, loc *time.Location) bool {
	for d := time.Date(ls.Year(), ls.Month(), ls.Day(), 0, 0, 0, 0, loc); d.Before(le); d = d.AddDate(0, 0, 1) {
		match := false
		switch {
		case wd != nil:
			match = int(d.Weekday()) == *wd
		case so != nil && eo != nil:
			ds := d.Format("2006-01-02")
			match = ds >= so.Format("2006-01-02") && ds <= eo.Format("2006-01-02")
		}
		if !match {
			continue
		}
		from, to := d, d.AddDate(0, 0, 1)
		if sm != nil && em != nil {
			from, to = d.Add(time.Duration(*sm)*time.Minute), d.Add(time.Duration(*em)*time.Minute)
		}
		if ls.Before(to) && le.After(from) {
			return true
		}
	}
	return false
}

func hasCode(w []Warning, code string) bool {
	for _, x := range w {
		if x.Code == code {
			return true
		}
	}
	return false
}

// ---- create ------------------------------------------------------------------

// occurrences expands a shift's repeat into the starts it makes, in the location's clock.
func occurrences(p ShiftParams, loc *time.Location) ([]time.Time, error) {
	first := p.StartsAt
	switch p.Repeat {
	case "":
		return []time.Time{first}, nil
	case "weeks", "weekdays":
	default:
		return nil, fmt.Errorf("%w: repeat is weeks or weekdays", ErrInvalid)
	}
	if p.RepeatUntil.IsZero() || p.RepeatUntil.Before(first) {
		return nil, fmt.Errorf("%w: a repeating shift needs an end date after its first day", ErrInvalid)
	}
	every := p.EveryWeeks
	if p.Repeat == "weeks" && (every < 1 || every > 8) {
		return nil, fmt.Errorf("%w: repeat every 1 to 8 weeks", ErrInvalid)
	}
	lf := first.In(loc)
	until := time.Date(p.RepeatUntil.Year(), p.RepeatUntil.Month(), p.RepeatUntil.Day(), 23, 59, 59, 0, loc)
	var out []time.Time
	for i := 0; ; i++ {
		var t time.Time
		if p.Repeat == "weeks" {
			t = time.Date(lf.Year(), lf.Month(), lf.Day()+7*every*i, lf.Hour(), lf.Minute(), 0, 0, loc)
		} else {
			t = time.Date(lf.Year(), lf.Month(), lf.Day()+i, lf.Hour(), lf.Minute(), 0, 0, loc)
			if t.Weekday() == time.Saturday || t.Weekday() == time.Sunday {
				if t.After(until) {
					break
				}
				continue
			}
		}
		if t.After(until) {
			break
		}
		out = append(out, t)
		if len(out) > 366 {
			return nil, fmt.Errorf("%w: that repeats more than 366 times", ErrInvalid)
		}
	}
	return out, nil
}

func repeatText(p ShiftParams) string {
	switch p.Repeat {
	case "weeks":
		return fmt.Sprintf("weeks:%d:until:%s", p.EveryWeeks, p.RepeatUntil.Format("2006-01-02"))
	case "weekdays":
		return "weekdays:until:" + p.RepeatUntil.Format("2006-01-02")
	}
	return ""
}

// CreateShifts adds a shift (and each repeat of it) for each person named, or one open shift when none is. Warnings come
// back with the shifts; an expired certification refuses the shift until a manager overrides it, and the override is audit logged.
func (s *Service) CreateShifts(ctx context.Context, orgID, actorID string, p ShiftParams) ([]Shift, []Warning, error) {
	if err := s.requireManage(ctx, orgID, actorID); err != nil {
		return nil, nil, err
	}
	if !p.EndsAt.After(p.StartsAt) || p.BreakMinutes < 0 || p.BreakMinutes > 480 || p.SiteID == "" {
		return nil, nil, fmt.Errorf("%w: a shift needs a location and an end after its start, and a break of 0 to 480 minutes", ErrInvalid)
	}
	tx, err := s.db.Begin(ctx)
	if err != nil {
		return nil, nil, err
	}
	defer func() { _ = tx.Rollback(ctx) }()
	site, err := s.site(ctx, tx, orgID, p.SiteID)
	if err != nil {
		return nil, nil, fmt.Errorf("%w: no such location", ErrInvalid)
	}
	loc := loadLoc(site.Timezone)
	if p.PositionID != "" {
		var ok bool
		if err := tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM positions WHERE id = $2 AND org_id = $1 AND archived_at IS NULL)`, orgID, p.PositionID).Scan(&ok); err != nil || !ok {
			return nil, nil, fmt.Errorf("%w: no such position", ErrInvalid)
		}
	}
	starts, err := occurrences(p, loc)
	if err != nil {
		return nil, nil, err
	}
	dur := p.EndsAt.Sub(p.StartsAt)
	people := p.PersonIDs
	if len(people) == 0 {
		people = []string{""}
	}
	series := ""
	if len(starts) > 1 {
		series = uuid.NewString()
	}
	template := strings.TrimSpace(p.Template)
	var made []Shift
	var warns []Warning
	var overridden []Warning
	for _, st := range starts {
		for _, person := range people {
			sh := Shift{ID: uuid.NewString(), SiteID: p.SiteID, PositionID: p.PositionID, PersonID: person, StartsAt: st,
				EndsAt: st.Add(dur), BreakMinutes: p.BreakMinutes, Notes: strings.TrimSpace(p.Notes), Status: "scheduled", Template: template}
			if template == "" {
				ws, err := s.check(ctx, tx, orgID, person, sh)
				if err != nil {
					return nil, nil, err
				}
				if hasCode(ws, "certification") {
					if !p.Override {
						return nil, ws, ErrNeedsOverride
					}
					for _, x := range ws {
						if x.Code == "certification" {
							overridden = append(overridden, x)
						}
					}
				}
				warns = append(warns, ws...)
			}
			var pub *time.Time
			if p.Publish && template == "" {
				now := s.now().UTC()
				pub = &now
			}
			if _, err := tx.Exec(ctx, `INSERT INTO shifts (id, org_id, site_id, position_id, principal_id, starts_at, ends_at, break_minutes,
				repeat_rule, series_id, notes, template, published_at, status, created_by)
				VALUES ($1,$2,$3,NULLIF($4,'')::uuid,NULLIF($5,'')::uuid,$6,$7,$8,$9,NULLIF($10,'')::uuid,$11,$12,$13,'scheduled',$14)`,
				sh.ID, orgID, sh.SiteID, sh.PositionID, sh.PersonID, sh.StartsAt, sh.EndsAt, sh.BreakMinutes,
				repeatText(p), series, sh.Notes, template, pub, actorID); err != nil {
				return nil, nil, fmt.Errorf("schedule: create shift: %w", err)
			}
			if err := s.record(ctx, tx, audit.Entry{OrgID: orgID, ActorID: actorID, Action: ActionShiftCreate, EntityType: "shift", EntityID: sh.ID,
				After: map[string]any{"site": sh.SiteID, "position": sh.PositionID, "person": sh.PersonID, "starts_at": sh.StartsAt, "ends_at": sh.EndsAt, "published": pub != nil}}); err != nil {
				return nil, nil, err
			}
			full, err := s.shift(ctx, tx, orgID, sh.ID)
			if err != nil {
				return nil, nil, err
			}
			made = append(made, *full)
		}
	}
	if len(overridden) > 0 {
		if err := s.record(ctx, tx, audit.Entry{OrgID: orgID, ActorID: actorID, Action: ActionCertOverride, EntityType: "shift", EntityID: made[0].ID,
			After: map[string]any{"warnings": overridden, "note": p.OverrideNote, "shifts": len(made)}}); err != nil {
			return nil, nil, err
		}
	}
	var evErr error
	var pending []string
	if p.Publish && template == "" {
		for i := range made {
			if made[i].PersonID != "" {
				if err := s.syncEvent(ctx, tx, orgID, &made[i]); err != nil {
					evErr = err
				}
			}
		}
		for _, m := range made {
			if m.PersonID != "" {
				pending = append(pending, m.PersonID)
			}
		}
	}
	if evErr != nil {
		return nil, nil, evErr
	}
	if err := tx.Commit(ctx); err != nil {
		return nil, nil, fmt.Errorf("schedule: commit: %w", err)
	}
	for _, m := range made {
		s.mirrorTo(ctx, DocShift, m.ID, ShiftDoc(m))
	}
	if len(pending) > 0 && s.notify != nil {
		s.notify.ShiftsPublished(ctx, orgID, actorID, uniq(pending), len(made))
	}
	return made, dedupe(warns), nil
}

func uniq(in []string) []string {
	seen := map[string]bool{}
	var out []string
	for _, x := range in {
		if !seen[x] {
			seen[x] = true
			out = append(out, x)
		}
	}
	return out
}

func dedupe(w []Warning) []Warning {
	seen := map[Warning]bool{}
	var out []Warning
	for _, x := range w {
		if !seen[x] {
			seen[x] = true
			out = append(out, x)
		}
	}
	return out
}

// ---- change, archive, publish -------------------------------------------------

func (s *Service) ChangeShift(ctx context.Context, orgID, actorID, id string, c ShiftChange) (*Shift, []Warning, error) {
	if err := s.requireManage(ctx, orgID, actorID); err != nil {
		return nil, nil, err
	}
	tx, err := s.db.Begin(ctx)
	if err != nil {
		return nil, nil, err
	}
	defer func() { _ = tx.Rollback(ctx) }()
	before, err := s.shift(ctx, tx, orgID, id)
	if err != nil {
		return nil, nil, err
	}
	n := *before
	if c.SiteID != nil {
		n.SiteID = *c.SiteID
	}
	if c.PositionID != nil {
		n.PositionID = *c.PositionID
	}
	if c.PersonID != nil {
		n.PersonID = *c.PersonID
	}
	if c.StartsAt != nil {
		n.StartsAt = *c.StartsAt
	}
	if c.EndsAt != nil {
		n.EndsAt = *c.EndsAt
	}
	if c.BreakMinutes != nil {
		n.BreakMinutes = *c.BreakMinutes
	}
	if c.Notes != nil {
		n.Notes = strings.TrimSpace(*c.Notes)
	}
	if !n.EndsAt.After(n.StartsAt) || n.BreakMinutes < 0 || n.BreakMinutes > 480 {
		return nil, nil, fmt.Errorf("%w: a shift needs an end after its start, and a break of 0 to 480 minutes", ErrInvalid)
	}
	var warns []Warning
	if n.Template == "" {
		if warns, err = s.check(ctx, tx, orgID, n.PersonID, n); err != nil {
			return nil, nil, err
		}
		if hasCode(warns, "certification") && (n.PersonID != before.PersonID || n.PositionID != before.PositionID) {
			if !c.Override {
				return nil, warns, ErrNeedsOverride
			}
			if err := s.record(ctx, tx, audit.Entry{OrgID: orgID, ActorID: actorID, Action: ActionCertOverride, EntityType: "shift", EntityID: id,
				After: map[string]any{"warnings": warns, "note": c.OverrideNote}}); err != nil {
				return nil, nil, err
			}
		}
	}
	if _, err := tx.Exec(ctx, `UPDATE shifts SET site_id=$3, position_id=NULLIF($4,'')::uuid, principal_id=NULLIF($5,'')::uuid,
		starts_at=$6, ends_at=$7, break_minutes=$8, notes=$9, updated_at=now(), alarmed_at = CASE WHEN starts_at IS DISTINCT FROM $6 OR $5::text IS DISTINCT FROM $10::text THEN NULL ELSE alarmed_at END,
		status = CASE WHEN $5::text IS DISTINCT FROM $10::text THEN 'scheduled' ELSE status END
		WHERE id=$2 AND org_id=$1`, orgID, id, n.SiteID, n.PositionID, n.PersonID, n.StartsAt, n.EndsAt, n.BreakMinutes, n.Notes, before.PersonID); err != nil {
		return nil, nil, fmt.Errorf("schedule: change shift: %w", err)
	}
	if err := s.record(ctx, tx, audit.Entry{OrgID: orgID, ActorID: actorID, Action: ActionShiftChange, EntityType: "shift", EntityID: id,
		Before: before, After: n}); err != nil {
		return nil, nil, err
	}
	out, err := s.shift(ctx, tx, orgID, id)
	if err != nil {
		return nil, nil, err
	}
	if out.PublishedAt != nil {
		if err := s.syncEvent(ctx, tx, orgID, out); err != nil {
			return nil, nil, err
		}
	}
	if err := tx.Commit(ctx); err != nil {
		return nil, nil, err
	}
	s.mirrorTo(ctx, DocShift, out.ID, ShiftDoc(*out))
	if out.PublishedAt != nil && s.notify != nil && out.PersonID != "" && out.PersonID != actorID {
		s.notify.ShiftsPublished(ctx, orgID, actorID, []string{out.PersonID}, 1)
	}
	return out, warns, nil
}

// ArchiveShift takes a shift off the schedule (and its calendar event off the calendar); restoring puts it back.
func (s *Service) ArchiveShift(ctx context.Context, orgID, actorID, id string, archive bool) error {
	_, err := s.ArchiveShifts(ctx, orgID, actorID, id, archive, Removal{Scope: RemoveOne})
	return err
}

// Removal scopes, the way a recurring event is removed in a calendar: this day, this and the days after, the whole shift, or a
// range of dates.
const (
	RemoveOne       = "one"
	RemoveFollowing = "following"
	RemoveAll       = "all"
	RemoveRange     = "range"
)

// Removal says how much of a long shift to take off. From and To are the first and last day of a range, in the shift's
// location's time zone, and only RemoveRange reads them.
type Removal struct {
	Scope string
	From  time.Time
	To    time.Time
}

// ArchiveShifts removes (or restores) shift id and, by scope, the rest of its long-term shift: the other days of the same series
// held by the same person (or the same open shift). Every day is archived, never deleted, exactly as one day is, so each can be
// restored and each leaves its audit entry and its calendar event comes off. It returns how many days it changed.
func (s *Service) ArchiveShifts(ctx context.Context, orgID, actorID, id string, archive bool, r Removal) (int, error) {
	if err := s.requireManage(ctx, orgID, actorID); err != nil {
		return 0, err
	}
	switch r.Scope {
	case "", RemoveOne, RemoveFollowing, RemoveAll, RemoveRange:
	default:
		return 0, fmt.Errorf("%w: remove this day, this and following days, the whole shift, or a date range", ErrInvalid)
	}
	if r.Scope == RemoveRange && (r.From.IsZero() || r.To.IsZero() || r.To.Before(r.From)) {
		return 0, fmt.Errorf("%w: pick a first and last day for the range", ErrInvalid)
	}
	tx, err := s.db.Begin(ctx)
	if err != nil {
		return 0, err
	}
	defer func() { _ = tx.Rollback(ctx) }()
	base, err := s.shift(ctx, tx, orgID, id)
	if err != nil {
		return 0, err
	}
	ids := []string{base.ID}
	if base.SeriesID != "" && r.Scope != "" && r.Scope != RemoveOne {
		site, err := s.site(ctx, tx, orgID, base.SiteID)
		if err != nil {
			return 0, err
		}
		loc := loadLoc(site.Timezone)
		var from, to *time.Time
		switch r.Scope {
		case RemoveFollowing:
			f := base.StartsAt
			from = &f
		case RemoveRange:
			f := time.Date(r.From.Year(), r.From.Month(), r.From.Day(), 0, 0, 0, 0, loc)
			t := time.Date(r.To.Year(), r.To.Month(), r.To.Day()+1, 0, 0, 0, 0, loc)
			from, to = &f, &t
		}
		rows, err := tx.Query(ctx, `SELECT id::text FROM shifts
			WHERE org_id = $1 AND series_id = $2::uuid AND principal_id IS NOT DISTINCT FROM NULLIF($3,'')::uuid AND template = ''
			  AND (archived_at IS NULL) = $4 AND ($5::timestamptz IS NULL OR starts_at >= $5) AND ($6::timestamptz IS NULL OR starts_at < $6)
			ORDER BY starts_at, id`, orgID, base.SeriesID, base.PersonID, archive, from, to)
		if err != nil {
			return 0, fmt.Errorf("schedule: shift series: %w", err)
		}
		ids = nil
		for rows.Next() {
			var x string
			if err := rows.Scan(&x); err != nil {
				rows.Close()
				return 0, err
			}
			ids = append(ids, x)
		}
		rows.Close()
		if err := rows.Err(); err != nil {
			return 0, err
		}
	}
	var done []Shift
	for _, sid := range ids {
		if _, err := tx.Exec(ctx, `UPDATE shifts SET archived_at = CASE WHEN $3 THEN now() END, updated_at = now() WHERE id=$2 AND org_id=$1`, orgID, sid, archive); err != nil {
			return 0, fmt.Errorf("schedule: archive shift: %w", err)
		}
		if err := s.record(ctx, tx, audit.Entry{OrgID: orgID, ActorID: actorID, Action: audit.Archived("shift"), EntityType: "shift", EntityID: sid,
			After: map[string]any{"archived": archive, "scope": r.Scope, "series": base.SeriesID}}); err != nil {
			return 0, err
		}
		out, err := s.shift(ctx, tx, orgID, sid)
		if err != nil {
			return 0, err
		}
		if err := s.syncEvent(ctx, tx, orgID, out); err != nil {
			return 0, err
		}
		done = append(done, *out)
	}
	if err := tx.Commit(ctx); err != nil {
		return 0, err
	}
	for _, d := range done {
		s.mirrorTo(ctx, DocShift, d.ID, ShiftDoc(d))
	}
	return len(done), nil
}

// Publish makes the unpublished shifts in a window (at one location, or all) visible and puts each assigned one on its
// person's calendar. It returns how many it published.
func (s *Service) Publish(ctx context.Context, orgID, actorID string, from, to time.Time, siteID string) (int, error) {
	if err := s.requireManage(ctx, orgID, actorID); err != nil {
		return 0, err
	}
	tx, err := s.db.Begin(ctx)
	if err != nil {
		return 0, err
	}
	defer func() { _ = tx.Rollback(ctx) }()
	rows, err := tx.Query(ctx, `UPDATE shifts SET published_at = now(), updated_at = now()
		WHERE org_id = $1 AND published_at IS NULL AND archived_at IS NULL AND template = '' AND starts_at >= $2 AND starts_at < $3
		  AND ($4 = '' OR site_id::text = $4) RETURNING id::text`, orgID, from, to, siteID)
	if err != nil {
		return 0, fmt.Errorf("schedule: publish: %w", err)
	}
	var ids []string
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			rows.Close()
			return 0, err
		}
		ids = append(ids, id)
	}
	rows.Close()
	var people []string
	var shifts []Shift
	for _, id := range ids {
		sh, err := s.shift(ctx, tx, orgID, id)
		if err != nil {
			return 0, err
		}
		shifts = append(shifts, *sh)
		if sh.PersonID != "" {
			people = append(people, sh.PersonID)
			if err := s.syncEvent(ctx, tx, orgID, sh); err != nil {
				return 0, err
			}
		}
	}
	if len(ids) > 0 {
		if err := s.record(ctx, tx, audit.Entry{OrgID: orgID, ActorID: actorID, Action: ActionShiftPublish, EntityType: "shift", EntityID: ids[0],
			After: map[string]any{"count": len(ids), "from": from, "to": to, "site": siteID}}); err != nil {
			return 0, err
		}
	}
	if err := tx.Commit(ctx); err != nil {
		return 0, err
	}
	for _, sh := range shifts {
		s.mirrorTo(ctx, DocShift, sh.ID, ShiftDoc(sh))
	}
	if len(people) > 0 && s.notify != nil {
		s.notify.ShiftsPublished(ctx, orgID, actorID, uniq(people), len(ids))
	}
	return len(ids), nil
}

// Respond is a person confirming or declining a shift they were given, when the company asks for acceptance.
func (s *Service) Respond(ctx context.Context, orgID, actorID, shiftID string, confirm bool) error {
	sh, err := s.shift(ctx, s.db, orgID, shiftID)
	if err != nil {
		return err
	}
	if sh.PersonID != actorID || sh.PublishedAt == nil || sh.Archived {
		return ErrDenied
	}
	status := "declined"
	if confirm {
		status = "confirmed"
	}
	if _, err := s.db.Exec(ctx, `UPDATE shifts SET status = $3, updated_at = now() WHERE id=$2 AND org_id=$1`, orgID, shiftID, status); err != nil {
		return fmt.Errorf("schedule: respond: %w", err)
	}
	sh.Status = status
	s.mirrorTo(ctx, DocShift, sh.ID, ShiftDoc(*sh))
	return nil
}

// syncEvent keeps the shift's calendar event in step: one event for an assigned, published shift that stands, none otherwise.
func (s *Service) syncEvent(ctx context.Context, tx pgx.Tx, orgID string, sh *Shift) error {
	var existing, owner *string
	if err := tx.QueryRow(ctx, `SELECT calendar_event_id::text, calendar_event_person::text FROM shifts WHERE id = $1`, sh.ID).Scan(&existing, &owner); err != nil {
		return err
	}
	cur, curPerson := "", ""
	if existing != nil {
		cur = *existing
	}
	if owner != nil {
		curPerson = *owner
	}
	want := sh.PersonID != "" && sh.PublishedAt != nil && !sh.Archived && sh.Status != "declined" && sh.Status != "cancelled" && sh.Template == ""
	if !want {
		if cur == "" {
			return nil
		}
		if s.events != nil {
			if err := s.events.Remove(ctx, orgID, curPerson, cur); err != nil {
				return fmt.Errorf("schedule: calendar: %w", err)
			}
		} else if _, err := tx.Exec(ctx, `UPDATE calendar_events SET deleted_at = now(), updated_at = now() WHERE id = $1 AND org_id = $2`, cur, orgID); err != nil {
			return fmt.Errorf("schedule: calendar: %w", err)
		}
		_, err := tx.Exec(ctx, `UPDATE shifts SET calendar_event_id = NULL, calendar_event_person = NULL WHERE id = $1`, sh.ID)
		return err
	}
	title := "Shift"
	if sh.PositionName != "" {
		title = sh.PositionName
	}
	title += " at " + sh.SiteName
	if s.events != nil {
		id, err := s.events.Put(ctx, orgID, *sh, cur, curPerson)
		if err != nil {
			return fmt.Errorf("schedule: calendar: %w", err)
		}
		_, err = tx.Exec(ctx, `UPDATE shifts SET calendar_event_id = $2::uuid, calendar_event_person = $3::uuid WHERE id = $1`, sh.ID, id, sh.PersonID)
		return err
	}
	if cur != "" {
		ct, err := tx.Exec(ctx, `UPDATE calendar_events SET principal_id = $3, title = $4, location = $5, notes = $6, starts_at = $7, ends_at = $8,
			deleted_at = NULL, updated_at = now() WHERE id = $1 AND org_id = $2`, cur, orgID, sh.PersonID, title, sh.SiteName, sh.Notes, sh.StartsAt, sh.EndsAt)
		if err != nil {
			return fmt.Errorf("schedule: calendar: %w", err)
		}
		if ct.RowsAffected() > 0 {
			_, err = tx.Exec(ctx, `UPDATE shifts SET calendar_event_person = $2 WHERE id = $1`, sh.ID, sh.PersonID)
			return err
		}
	}
	id := uuid.NewString()
	if _, err := tx.Exec(ctx, `INSERT INTO calendar_events (id, org_id, principal_id, title, notes, location, starts_at, ends_at, all_day, created_by)
		VALUES ($1,$2,$3,$4,$5,$6,$7,$8,false,$3)`, id, orgID, sh.PersonID, title, sh.Notes, sh.SiteName, sh.StartsAt, sh.EndsAt); err != nil {
		return fmt.Errorf("schedule: calendar: %w", err)
	}
	_, err := tx.Exec(ctx, `UPDATE shifts SET calendar_event_id = $2, calendar_event_person = $3 WHERE id = $1`, sh.ID, id, sh.PersonID)
	return err
}

// ---- templates and copy week ---------------------------------------------------

func (s *Service) Templates(ctx context.Context, orgID, actorID string) ([]string, error) {
	if err := s.requireManage(ctx, orgID, actorID); err != nil {
		return nil, err
	}
	rows, err := s.db.Query(ctx, `SELECT DISTINCT template FROM shifts WHERE org_id = $1 AND template <> '' AND archived_at IS NULL ORDER BY template`, orgID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []string
	for rows.Next() {
		var t string
		if err := rows.Scan(&t); err != nil {
			return nil, err
		}
		out = append(out, t)
	}
	return out, rows.Err()
}

// copyShifts copies the shifts starting in [from, from+7 days) by the whole days between from and to, unpublished.
// template, when set, files the copies as that template's rows; fromTemplate reads template rows (by name) instead of the live week.
func (s *Service) copyShifts(ctx context.Context, orgID, actorID string, from, to time.Time, siteID, fromTemplate, intoTemplate string) (int, error) {
	tx, err := s.db.Begin(ctx)
	if err != nil {
		return 0, err
	}
	defer func() { _ = tx.Rollback(ctx) }()
	shift := to.Sub(from)
	rows, err := tx.Query(ctx, `SELECT id::text FROM shifts WHERE org_id = $1 AND archived_at IS NULL AND starts_at >= $2 AND starts_at < $3
		AND ($4 = '' OR site_id::text = $4) AND template = $5 AND status NOT IN ('cancelled')`,
		orgID, from, from.AddDate(0, 0, 7), siteID, fromTemplate)
	if err != nil {
		return 0, err
	}
	var ids []string
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			rows.Close()
			return 0, err
		}
		ids = append(ids, id)
	}
	rows.Close()
	for _, id := range ids {
		src, err := s.shift(ctx, tx, orgID, id)
		if err != nil {
			return 0, err
		}
		// Whole days, in the location's clock, so a copy across a daylight change keeps its wall-clock hours.
		var tz string
		_ = tx.QueryRow(ctx, `SELECT timezone FROM company_sites WHERE id = $1`, src.SiteID).Scan(&tz)
		loc := loadLoc(tz)
		days := int(math.Round(shift.Hours() / 24))
		ls, le := src.StartsAt.In(loc), src.EndsAt.In(loc)
		ns := time.Date(ls.Year(), ls.Month(), ls.Day()+days, ls.Hour(), ls.Minute(), 0, 0, loc)
		ne := ns.Add(le.Sub(ls))
		nid := uuid.NewString()
		if _, err := tx.Exec(ctx, `INSERT INTO shifts (id, org_id, site_id, position_id, principal_id, starts_at, ends_at, break_minutes, notes, template, status, created_by)
			VALUES ($1,$2,$3,NULLIF($4,'')::uuid,NULLIF($5,'')::uuid,$6,$7,$8,$9,$10,'scheduled',$11)`,
			nid, orgID, src.SiteID, src.PositionID, src.PersonID, ns, ne, src.BreakMinutes, src.Notes, intoTemplate, actorID); err != nil {
			return 0, fmt.Errorf("schedule: copy: %w", err)
		}
	}
	if len(ids) > 0 {
		if err := s.record(ctx, tx, audit.Entry{OrgID: orgID, ActorID: actorID, Action: ActionShiftCreate, EntityType: "shift", EntityID: ids[0],
			After: map[string]any{"copied": len(ids), "from": from, "to": to, "template": intoTemplate}}); err != nil {
			return 0, err
		}
	}
	if err := tx.Commit(ctx); err != nil {
		return 0, err
	}
	return len(ids), nil
}

// CopyWeek copies the week starting at from onto the week starting at to, unpublished, so a manager can adjust and publish it.
func (s *Service) CopyWeek(ctx context.Context, orgID, actorID string, from, to time.Time, siteID string) (int, error) {
	if err := s.requireManage(ctx, orgID, actorID); err != nil {
		return 0, err
	}
	n, err := s.copyShifts(ctx, orgID, actorID, from, to, siteID, "", "")
	if err == nil {
		s.mirrorWindow(ctx, orgID, to, to.AddDate(0, 0, 7))
	}
	return n, err
}

// SaveWeekTemplate saves the week starting at weekStart as a named template.
func (s *Service) SaveWeekTemplate(ctx context.Context, orgID, actorID, name string, weekStart time.Time, siteID string) (int, error) {
	if err := s.requireManage(ctx, orgID, actorID); err != nil {
		return 0, err
	}
	name = strings.TrimSpace(name)
	if name == "" {
		return 0, fmt.Errorf("%w: a template needs a name", ErrInvalid)
	}
	n, err := s.copyShifts(ctx, orgID, actorID, weekStart, weekStart, siteID, "", name)
	if err == nil && n == 0 {
		return 0, fmt.Errorf("%w: there are no shifts that week to save", ErrInvalid)
	}
	return n, err
}

// ApplyTemplate lays a template down on the week starting at weekStart, unpublished. A template's shifts are
// stored on the week they were saved from, so it is moved by the whole weeks between.
func (s *Service) ApplyTemplate(ctx context.Context, orgID, actorID, name string, weekStart time.Time) (int, error) {
	if err := s.requireManage(ctx, orgID, actorID); err != nil {
		return 0, err
	}
	var first time.Time
	if err := s.db.QueryRow(ctx, `SELECT min(starts_at) FROM shifts WHERE org_id = $1 AND template = $2 AND archived_at IS NULL`, orgID, name).Scan(&first); err != nil || first.IsZero() {
		return 0, ErrNotFound
	}
	// The template's own week: seven days from the Monday-or-whatever the week starts on that holds its first shift.
	st, _ := s.Settings(ctx, orgID)
	tmplWeek := WeekStart(first, st.WeekStarts, time.UTC)
	n, err := s.copyShifts(ctx, orgID, actorID, tmplWeek, weekStart, "", name, "")
	if err == nil {
		s.mirrorWindow(ctx, orgID, weekStart, weekStart.AddDate(0, 0, 7))
	}
	return n, err
}

// mirrorWindow copies every shift in a window to EmberOPS, for the bulk writes.
func (s *Service) mirrorWindow(ctx context.Context, orgID string, from, to time.Time) {
	if s.mirror == nil {
		return
	}
	rows, err := s.db.Query(ctx, `SELECT `+shiftColumns+` WHERE sh.org_id = $1 AND sh.starts_at >= $2 AND sh.starts_at < $3`, orgID, from, to)
	if err != nil {
		return
	}
	defer rows.Close()
	for rows.Next() {
		if x, err := scanShift(rows); err == nil {
			s.mirror(ctx, DocShift, x.ID, ShiftDoc(*x))
		}
	}
}
