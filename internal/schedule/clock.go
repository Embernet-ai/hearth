package schedule

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"golang.org/x/crypto/bcrypt"

	"github.com/Embernet-ai/hearth/internal/audit"
	"github.com/Embernet-ai/hearth/internal/core"
	"github.com/Embernet-ai/hearth/internal/timelog"
)

// nullUUID is a value for a nullable uuid column: nil unless id is one.
func nullUUID(id string) any {
	if _, err := uuid.Parse(id); err != nil {
		return nil
	}
	return id
}

// ErrAlreadyRunning is the time log's, so a caller maps one error for both.
var ErrAlreadyRunning = timelog.ErrAlreadyRunning

func subjects(personID string) core.Subjects {
	return core.Subjects{{Kind: core.SubjectPrincipal, ID: personID}}
}

func (s *Service) exempt(ctx context.Context, personID string) bool {
	var ex bool
	_ = s.db.QueryRow(ctx, `SELECT geofence_exempt FROM capacity WHERE principal_id = $1`, personID).Scan(&ex)
	return ex
}

// findShift is the person's published shift this punch belongs to: the one named, or the one at the location that is
// on now or starts within the location's earliest clock-in. Nil is an unscheduled punch.
func (s *Service) findShift(ctx context.Context, orgID, personID string, p PunchParams, now time.Time) (*Shift, error) {
	if p.ShiftID != "" {
		sh, err := s.shift(ctx, s.db, orgID, p.ShiftID)
		if err != nil || sh.PersonID != personID || sh.PublishedAt == nil || sh.Archived || sh.Status == "declined" || sh.Status == "cancelled" {
			return nil, fmt.Errorf("%w: that is not one of your shifts", ErrInvalid)
		}
		return sh, nil
	}
	x, err := scanShift(s.db.QueryRow(ctx, `SELECT `+shiftColumns+`
		WHERE sh.org_id = $1 AND sh.principal_id = $2 AND sh.published_at IS NOT NULL AND sh.archived_at IS NULL AND sh.template = ''
		  AND sh.status NOT IN ('declined', 'cancelled') AND ($3 = '' OR sh.site_id::text = $3)
		  AND sh.ends_at > $4 AND sh.starts_at - (cs.early_minutes * interval '1 minute') <= $4
		ORDER BY sh.starts_at LIMIT 1`, orgID, personID, p.SiteID, now))
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, nil
	}
	return x, err
}

func (s *Service) punchIn(ctx context.Context, orgID, personID string, p PunchParams) (*Punch, error) {
	// The time clock is the company's people at the company's locations, and a store reviewer account is shown none of them.
	if outside, err := s.reviewer(ctx, personID); err != nil {
		return nil, err
	} else if outside {
		return nil, ErrDenied
	}
	now := s.now()
	if p.Source == "" {
		p.Source = "phone"
	}
	if p.Source != "phone" && p.Source != "kiosk" && p.Source != "web" {
		return nil, fmt.Errorf("%w: a punch comes from the phone, a kiosk or the web", ErrInvalid)
	}
	sh, err := s.findShift(ctx, orgID, personID, p, now)
	if err != nil {
		return nil, err
	}
	siteID := p.SiteID
	if sh != nil {
		siteID = sh.SiteID
	}
	if siteID == "" {
		return nil, fmt.Errorf("%w: choose the location you are clocking in at", ErrInvalid)
	}
	site, err := s.site(ctx, s.db, orgID, siteID)
	if err != nil {
		return nil, fmt.Errorf("%w: no such location", ErrInvalid)
	}
	if sh != nil && now.Before(sh.StartsAt.Add(-time.Duration(site.Rules.EarlyMinutes)*time.Minute)) {
		return nil, ErrTooEarly
	}
	v := Evaluate(site.Rules, p.Fix, s.exempt(ctx, personID), false)
	if site.Rules.Blocked(v) {
		return nil, ErrBlocked
	}
	e, err := s.timer.Start(ctx, orgID, subjects(personID), "", p.Note)
	if err != nil {
		return nil, err
	}
	// The punch has its own id: in EmberOPS the running timer's id is a Frappe name, not a uuid, and the entry it ends as is another.
	out := &Punch{EntryID: uuid.NewString(), PersonID: personID, SiteID: siteID, Site: site.Name, Source: p.Source, In: e.StartedAt,
		DistanceM: v.DistanceM, Pass: v.Pass, Flagged: v.Flagged, FlagReason: v.Reason}
	if sh != nil {
		out.ShiftID = sh.ID
	}
	tx, err := s.db.Begin(ctx)
	if err != nil {
		return nil, err
	}
	defer func() { _ = tx.Rollback(ctx) }()
	if _, err := tx.Exec(ctx, `INSERT INTO time_punches (entry_id, time_entry_id, org_id, principal_id, shift_id, site_id, source, punched_in_at, lat, lng, accuracy_m,
		distance_m, ip, geofence_pass, flagged, flag_reason) VALUES ($1,$16::uuid,$2,$3,NULLIF($4,'')::uuid,$5,$6,$7,$8,$9,$10,$11,$12,$13,$14,$15)`,
		out.EntryID, orgID, personID, out.ShiftID, siteID, p.Source, out.In, p.Fix.Lat, p.Fix.Lng, p.Fix.AccuracyM, v.DistanceM,
		p.Fix.IP, v.Pass, v.Flagged, v.Reason, nullUUID(e.ID)); err != nil {
		// The entry is running and the evidence did not land: stop it, so the person is not left with an
		// open timer and no record of where it began.
		_, _ = s.timer.Stop(ctx, orgID, personID)
		return nil, fmt.Errorf("schedule: punch: %w", err)
	}
	if v.Flagged {
		if err := s.record(ctx, tx, audit.Entry{OrgID: orgID, ActorID: personID, Action: ActionPunchFlagged, EntityType: "time_punch", EntityID: out.EntryID,
			After: map[string]any{"reason": v.Reason, "distance_m": v.DistanceM, "site": siteID, "source": p.Source, "ip": p.Fix.IP}}); err != nil {
			return nil, err
		}
	}
	if err := tx.Commit(ctx); err != nil {
		return nil, err
	}
	s.mirrorTo(ctx, DocPunch, out.EntryID, PunchDoc(*out))
	return out, nil
}

// ClockIn starts a time entry for the caller and keeps the evidence of the punch: device position, accuracy, distance
// from the location's center, network address and whether it passed. A punch outside the geofence is allowed and flagged for
// the person's approver, unless the location is set to refuse it.
func (s *Service) ClockIn(ctx context.Context, orgID, actorID string, p PunchParams) (*Punch, error) {
	if p.Source == "kiosk" {
		return nil, fmt.Errorf("%w: a kiosk punch needs a PIN", ErrInvalid)
	}
	return s.punchIn(ctx, orgID, actorID, p)
}

func (s *Service) punchOut(ctx context.Context, orgID, personID string, p PunchParams) (*Punch, error) {
	run, err := s.timer.Running(ctx, orgID, personID)
	if err != nil {
		return nil, err
	}
	if run == nil {
		return nil, fmt.Errorf("%w: you are not clocked in", ErrInvalid)
	}
	// The punch is found by the person, not by the timer's id: in EmberOPS the running timer and the finished entry have
	// different ids.
	var punchID, siteID, source string
	var shiftID *string
	var inAt time.Time
	havePunch := true
	err = s.db.QueryRow(ctx, `SELECT entry_id::text, COALESCE(site_id::text, ''), shift_id::text, source, punched_in_at FROM time_punches
		WHERE principal_id = $1 AND org_id = $2 AND punched_out_at IS NULL ORDER BY punched_in_at DESC LIMIT 1`, personID, orgID).
		Scan(&punchID, &siteID, &shiftID, &source, &inAt)
	if errors.Is(err, pgx.ErrNoRows) {
		havePunch = false
	} else if err != nil {
		return nil, err
	}
	var v Verdict
	var rules Rules
	if havePunch && siteID != "" {
		site, err := s.site(ctx, s.db, orgID, siteID)
		if err == nil {
			rules = site.Rules
			v = Evaluate(rules, p.Fix, s.exempt(ctx, personID), true)
			if rules.Blocked(v) {
				return nil, ErrBlocked
			}
		}
	}
	stopped, err := s.timer.Stop(ctx, orgID, personID)
	if err != nil {
		return nil, err
	}
	out := &Punch{EntryID: run.ID, PersonID: personID, SiteID: siteID, Source: source, In: run.StartedAt}
	if havePunch {
		out.EntryID = punchID
	}
	if shiftID != nil {
		out.ShiftID = *shiftID
	}
	now := s.now().UTC()
	out.Out = &now
	if havePunch {
		if _, err := s.db.Exec(ctx, `UPDATE time_punches SET punched_out_at = $3, out_lat = $4, out_lng = $5, out_distance_m = $6, out_geofence_pass = $7,
			flagged = flagged OR $8, flag_reason = CASE WHEN $8 AND flag_reason = '' THEN $9 ELSE flag_reason END, time_entry_id = $10::uuid
			WHERE entry_id = $1 AND org_id = $2`, punchID, orgID, now, p.Fix.Lat, p.Fix.Lng, v.DistanceM, v.Pass, v.Flagged, v.Reason, nullUUID(stopped.ID)); err != nil {
			return nil, fmt.Errorf("schedule: punch out: %w", err)
		}
		if v.Flagged {
			_ = s.Record(ctx, audit.Entry{OrgID: orgID, ActorID: personID, Action: ActionPunchFlagged, EntityType: "time_punch", EntityID: punchID,
				After: map[string]any{"reason": v.Reason, "distance_m": v.DistanceM, "clock_out": true}})
		}
		if full, err := s.punchByEntry(ctx, orgID, punchID); err == nil {
			s.mirrorTo(ctx, DocPunch, punchID, PunchDoc(*full))
			return full, nil
		}
	}
	return out, nil
}

// ClockOut stops the caller's running entry. Under a location whose rules apply to clock-out too, the punch is judged the
// same way a clock-in is.
func (s *Service) ClockOut(ctx context.Context, orgID, actorID string, p PunchParams) (*Punch, error) {
	return s.punchOut(ctx, orgID, actorID, p)
}

var (
	pinMu    sync.Mutex
	pinFails = map[string][]time.Time{}
)

func pinLocked(person string, now time.Time) bool {
	pinMu.Lock()
	defer pinMu.Unlock()
	recent := pinFails[person][:0]
	for _, t := range pinFails[person] {
		if now.Sub(t) < 5*time.Minute {
			recent = append(recent, t)
		}
	}
	pinFails[person] = recent
	return len(recent) >= 5
}

func pinFailed(person string, now time.Time) {
	pinMu.Lock()
	defer pinMu.Unlock()
	pinFails[person] = append(pinFails[person], now)
}

// KioskPunch is a shared tablet: a person is picked, types their PIN, and it clocks them in, or out if they are in. A kiosk
// punch skips GPS and relies on the location's IP list, so the tablet must be on an allowed network. Five wrong PINs lock the
// person's kiosk for five minutes.
func (s *Service) KioskPunch(ctx context.Context, orgID, actorID, personID, pin string, p PunchParams) (*Punch, error) {
	p.Source = "kiosk"
	if p.SiteID == "" {
		return nil, fmt.Errorf("%w: choose the location", ErrInvalid)
	}
	site, err := s.site(ctx, s.db, orgID, p.SiteID)
	if err != nil {
		return nil, fmt.Errorf("%w: no such location", ErrInvalid)
	}
	if !IPAllowed(p.Fix.IP, site.Rules.AllowedIPs) {
		return nil, ErrBlocked
	}
	now := s.now()
	if pinLocked(personID, now) {
		return nil, fmt.Errorf("%w: too many wrong PINs, try again in a few minutes", ErrBadPIN)
	}
	var hash string
	var atSite bool
	err = s.db.QueryRow(ctx, `SELECT c.kiosk_pin_hash,
		(NOT EXISTS (SELECT 1 FROM principal_sites WHERE principal_id = p.id) OR EXISTS (SELECT 1 FROM principal_sites WHERE principal_id = p.id AND site_id::text = $3))
		FROM principals p JOIN capacity c ON c.principal_id = p.id WHERE p.id = $2 AND p.org_id = $1 AND p.status = 'active'`, orgID, personID, p.SiteID).Scan(&hash, &atSite)
	if err != nil || hash == "" || !atSite {
		pinFailed(personID, now)
		return nil, ErrBadPIN
	}
	if bcrypt.CompareHashAndPassword([]byte(hash), []byte(pin)) != nil {
		pinFailed(personID, now)
		return nil, ErrBadPIN
	}
	if run, err := s.timer.Running(ctx, orgID, personID); err == nil && run != nil {
		return s.punchOut(ctx, orgID, personID, p)
	}
	return s.punchIn(ctx, orgID, personID, p)
}

const punchColumns = `tp.entry_id::text, tp.principal_id::text, p.display_name, COALESCE(tp.shift_id::text, ''), COALESCE(tp.site_id::text, ''),
	COALESCE(cs.name, ''), tp.source, tp.punched_in_at, tp.punched_out_at, tp.distance_m, tp.geofence_pass, tp.flagged, tp.flag_reason, tp.reviewed_at IS NOT NULL
	FROM time_punches tp JOIN principals p ON p.id = tp.principal_id LEFT JOIN company_sites cs ON cs.id = tp.site_id`

func scanPunches(rows pgx.Rows) ([]Punch, error) {
	defer rows.Close()
	var out []Punch
	for rows.Next() {
		var x Punch
		if err := rows.Scan(&x.EntryID, &x.PersonID, &x.Person, &x.ShiftID, &x.SiteID, &x.Site, &x.Source, &x.In, &x.Out, &x.DistanceM, &x.Pass, &x.Flagged, &x.FlagReason, &x.Reviewed); err != nil {
			return nil, err
		}
		out = append(out, x)
	}
	return out, rows.Err()
}

func (s *Service) punchByEntry(ctx context.Context, orgID, entryID string) (*Punch, error) {
	rows, err := s.db.Query(ctx, `SELECT `+punchColumns+` WHERE tp.org_id = $1 AND tp.entry_id = $2`, orgID, entryID)
	if err != nil {
		return nil, err
	}
	l, err := scanPunches(rows)
	if err != nil || len(l) == 0 {
		return nil, ErrNotFound
	}
	return &l[0], nil
}

// decideClause is mayDecide over a punch's person p, for $1 org and $2 actor.
const decideClause = `(EXISTS (SELECT 1 FROM capability_grants g WHERE g.org_id = $1 AND g.principal_id = $2 AND g.capability IN ('super_admin', 'people', 'time_all'))
	OR p.approver_id = $2
	OR EXISTS (SELECT 1 FROM principal_departments pd JOIN space_managers m ON m.space_id = pd.space_id WHERE pd.principal_id = p.id AND m.principal_id = $2))`

// queueClause is decideClause without the capability line: who a punch is queued
// for. A flagged punch sits in the queue of the person's approver and of a manager
// of their department, not of every super admin, People or time-all holder.
// Reviewing one by id keeps decideClause (Patrick 2026-12-22).
const queueClause = `(p.approver_id = $2
	OR EXISTS (SELECT 1 FROM principal_departments pd JOIN space_managers m ON m.space_id = pd.space_id WHERE pd.principal_id = p.id AND m.principal_id = $2))`

// FlaggedPunches are the punches outside the geofence or otherwise flagged and not yet reviewed, for the people the caller
// approves hours for. They sit in the approval queue beside the time entry they belong to.
func (s *Service) FlaggedPunches(ctx context.Context, orgID, actorID string) ([]Punch, error) {
	rows, err := s.db.Query(ctx, `SELECT `+punchColumns+` WHERE tp.org_id = $1 AND tp.flagged AND tp.reviewed_at IS NULL AND `+queueClause+`
		ORDER BY tp.punched_in_at DESC LIMIT 200`, orgID, actorID)
	if err != nil {
		return nil, fmt.Errorf("schedule: flagged: %w", err)
	}
	return scanPunches(rows)
}

// ReviewPunch marks a flagged punch looked at, by somebody who approves that person's hours. The punch keeps its evidence.
func (s *Service) ReviewPunch(ctx context.Context, orgID, actorID, entryID string) error {
	var person string
	if err := s.db.QueryRow(ctx, `SELECT principal_id::text FROM time_punches WHERE entry_id = $2 AND org_id = $1`, orgID, entryID).Scan(&person); err != nil {
		return ErrNotFound
	}
	var ok bool
	if err := s.db.QueryRow(ctx, `SELECT `+decideClause+` FROM principals p WHERE p.id = $3 AND p.org_id = $1`, orgID, actorID, person).Scan(&ok); err != nil || !ok {
		return ErrDenied
	}
	if _, err := s.db.Exec(ctx, `UPDATE time_punches SET reviewed_by = $3, reviewed_at = now() WHERE entry_id = $2 AND org_id = $1`, orgID, entryID, actorID); err != nil {
		return err
	}
	_ = s.Record(ctx, audit.Entry{OrgID: orgID, ActorID: actorID, Action: ActionPunchReview, EntityType: "time_punch", EntityID: entryID})
	if p, err := s.punchByEntry(ctx, orgID, entryID); err == nil {
		s.mirrorTo(ctx, DocPunch, entryID, PunchDoc(*p))
	}
	return nil
}

// ClockNow is the time clock for the moment: managers see everybody clocked in, who is late, and what is flagged; anybody
// else sees their own.
func (s *Service) ClockNow(ctx context.Context, orgID, actorID string) (*Now, error) {
	caps, err := s.Caps(ctx, orgID, actorID)
	if err != nil {
		return nil, err
	}
	out := &Now{}
	rows, err := s.db.Query(ctx, `SELECT `+punchColumns+` WHERE tp.org_id = $1 AND tp.punched_out_at IS NULL AND ($3 OR tp.principal_id = $2) ORDER BY tp.punched_in_at`, orgID, actorID, caps.Manage)
	if err != nil {
		return nil, err
	}
	if out.ClockedIn, err = scanPunches(rows); err != nil {
		return nil, err
	}
	if caps.Manage {
		now := s.now()
		lrows, err := s.db.Query(ctx, `SELECT `+shiftColumns+`
			WHERE sh.org_id = $1 AND sh.principal_id IS NOT NULL AND sh.published_at IS NOT NULL AND sh.archived_at IS NULL AND sh.template = ''
			  AND sh.status NOT IN ('declined', 'cancelled') AND sh.starts_at <= $2 AND sh.starts_at > $2 - interval '12 hours' AND sh.ends_at > $2
			  AND NOT EXISTS (SELECT 1 FROM time_punches tp WHERE tp.principal_id = sh.principal_id AND tp.punched_in_at >= sh.starts_at - interval '2 hours' AND tp.punched_in_at < sh.ends_at)
			ORDER BY sh.starts_at`, orgID, now.Add(-5*time.Minute))
		if err != nil {
			return nil, err
		}
		for lrows.Next() {
			x, err := scanShift(lrows)
			if err != nil {
				lrows.Close()
				return nil, err
			}
			out.Late = append(out.Late, *x)
		}
		lrows.Close()
	}
	if out.Flagged, err = s.FlaggedPunches(ctx, orgID, actorID); err != nil {
		return nil, err
	}
	return out, nil
}

// AutoClockOut stops the timers of people still clocked in once their shift's auto clock-out has passed (the location's
// "minutes after shift end"). The punch is flagged so the person's approver looks at the hours. It returns how many it stopped.
func (s *Service) AutoClockOut(ctx context.Context, now time.Time) (int, error) {
	rows, err := s.db.Query(ctx, `SELECT tp.entry_id::text, tp.org_id::text, tp.principal_id::text, tp.flagged
		FROM time_punches tp JOIN shifts sh ON sh.id = tp.shift_id JOIN company_sites cs ON cs.id = tp.site_id
		WHERE tp.punched_out_at IS NULL AND cs.auto_out_minutes > 0 AND sh.ends_at + (cs.auto_out_minutes * interval '1 minute') <= $1`, now)
	if err != nil {
		return 0, err
	}
	type row struct {
		entry, org, person string
		told               bool
	}
	var todo []row
	for rows.Next() {
		var r row
		if err := rows.Scan(&r.entry, &r.org, &r.person, &r.told); err != nil {
			rows.Close()
			return 0, err
		}
		todo = append(todo, r)
	}
	rows.Close()
	n := 0
	var firstErr error
	for _, r := range todo {
		run, err := s.timer.Running(ctx, r.org, r.person)
		switch {
		case err != nil:
		case run == nil:
			// The timer was stopped some other way; close the punch to match.
			_, err = s.db.Exec(ctx, `UPDATE time_punches SET punched_out_at = $2 WHERE entry_id = $1 AND punched_out_at IS NULL`, r.entry, now)
		case s.noBackgroundStop:
			// Only the person can stop their timer here. Flag the punch once so the approver sees it ran long.
			if !r.told {
				_, err = s.db.Exec(ctx, `UPDATE time_punches SET flagged = true, flag_reason = $2 WHERE entry_id = $1`, r.entry, ranLong)
			}
		default:
			var stopped *timelog.Entry
			if stopped, err = s.timer.Stop(ctx, r.org, r.person); err == nil {
				_, err = s.db.Exec(ctx, `UPDATE time_punches SET punched_out_at = $2, flagged = true, time_entry_id = $3::uuid,
					flag_reason = CASE WHEN flag_reason = '' THEN $4 ELSE flag_reason END WHERE entry_id = $1`, r.entry, now, nullUUID(stopped.ID), autoOut)
			}
		}
		if err != nil {
			if firstErr == nil {
				firstErr = err
			}
			continue
		}
		if !(s.noBackgroundStop && run != nil && r.told) {
			n++
		}
		if p, err := s.punchByEntry(ctx, r.org, r.entry); err == nil {
			s.mirrorTo(ctx, DocPunch, r.entry, PunchDoc(*p))
		}
	}
	return n, firstErr
}

const (
	autoOut = "clocked out automatically after the shift"
	ranLong = "still clocked in after the shift ended"
)

// SendAlarms tells people about the published shifts that start within their shift alarm lead time (60 minutes unless they set
// another), on the channel they chose, once each. A person who set the alarm off is never told. It returns how many it sent.
func (s *Service) SendAlarms(ctx context.Context, now time.Time) (int, error) {
	rows, err := s.db.Query(ctx, `SELECT sh.id::text, sh.org_id::text, COALESCE(np.shift_alarm_channel, 'email')
		FROM shifts sh LEFT JOIN notification_prefs np ON np.principal_id = sh.principal_id
		WHERE sh.principal_id IS NOT NULL AND sh.published_at IS NOT NULL AND sh.archived_at IS NULL AND sh.template = ''
		  AND sh.status NOT IN ('declined', 'cancelled') AND sh.alarmed_at IS NULL AND sh.starts_at > $1
		  AND sh.starts_at - (COALESCE(np.shift_alarm_minutes, 60) * interval '1 minute') <= $1`, now)
	if err != nil {
		return 0, err
	}
	type due struct{ id, org, channel string }
	var todo []due
	for rows.Next() {
		var d due
		if err := rows.Scan(&d.id, &d.org, &d.channel); err != nil {
			rows.Close()
			return 0, err
		}
		todo = append(todo, d)
	}
	rows.Close()
	n := 0
	for _, d := range todo {
		// Marked first, so a slow notifier or a second replica never sends it twice.
		ct, err := s.db.Exec(ctx, `UPDATE shifts SET alarmed_at = $2 WHERE id = $1 AND alarmed_at IS NULL`, d.id, now)
		if err != nil {
			return n, err
		}
		if ct.RowsAffected() == 0 {
			continue
		}
		sh, err := s.shift(ctx, s.db, d.org, d.id)
		if err != nil {
			continue
		}
		if d.channel != "off" && s.notify != nil {
			s.notify.ShiftAlarm(ctx, d.org, sh.PersonID, *sh, d.channel)
			n++
		}
	}
	return n, nil
}

// Coverage is the day's schedule against its punches, per location: the daily report's section. Managers only. A day is the
// organisation's own (the first scheduled location's time zone).
func (s *Service) Coverage(ctx context.Context, orgID, actorID string, day time.Time) ([]CoverageRow, error) {
	if err := s.requireManage(ctx, orgID, actorID); err != nil {
		return nil, err
	}
	loc := s.orgLocation(ctx, orgID)
	start := time.Date(day.Year(), day.Month(), day.Day(), 0, 0, 0, 0, loc)
	now := s.now()
	rows, err := s.db.Query(ctx, `SELECT cs.name,
		count(*) FILTER (WHERE sh.principal_id IS NOT NULL),
		count(*) FILTER (WHERE sh.principal_id IS NULL),
		count(*) FILTER (WHERE sh.principal_id IS NOT NULL AND EXISTS (SELECT 1 FROM time_punches tp WHERE tp.shift_id = sh.id)),
		count(*) FILTER (WHERE sh.principal_id IS NOT NULL AND (
			EXISTS (SELECT 1 FROM time_punches tp WHERE tp.shift_id = sh.id AND tp.punched_in_at > sh.starts_at + interval '5 minutes')
			OR (sh.starts_at < $4::timestamptz - interval '5 minutes' AND NOT EXISTS (SELECT 1 FROM time_punches tp WHERE tp.shift_id = sh.id)))),
		count(*) FILTER (WHERE EXISTS (SELECT 1 FROM time_punches tp WHERE tp.shift_id = sh.id AND tp.flagged)),
		COALESCE(sum(extract(epoch FROM (sh.ends_at - sh.starts_at)) / 3600 - sh.break_minutes / 60.0) FILTER (WHERE sh.principal_id IS NOT NULL), 0)
		FROM shifts sh JOIN company_sites cs ON cs.id = sh.site_id
		WHERE sh.org_id = $1 AND sh.archived_at IS NULL AND sh.template = '' AND sh.published_at IS NOT NULL AND sh.status NOT IN ('declined', 'cancelled')
		  AND sh.starts_at >= $2 AND sh.starts_at < $3
		GROUP BY cs.name ORDER BY cs.name`, orgID, start, start.AddDate(0, 0, 1), now)
	if err != nil {
		return nil, fmt.Errorf("schedule: coverage: %w", err)
	}
	defer rows.Close()
	var out []CoverageRow
	for rows.Next() {
		var c CoverageRow
		if err := rows.Scan(&c.Site, &c.Scheduled, &c.Open, &c.ClockedIn, &c.Late, &c.Flagged, &c.Hours); err != nil {
			return nil, err
		}
		out = append(out, c)
	}
	return out, rows.Err()
}
