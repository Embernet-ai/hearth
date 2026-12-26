package schedule

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"golang.org/x/crypto/bcrypt"

	"github.com/Embernet-ai/hearth/internal/audit"
)

// ---- availability --------------------------------------------------------------

const availColumns = `a.id::text, a.principal_id::text, p.display_name, a.weekday, a.starts_on, a.ends_on, a.starts_min, a.ends_min,
	a.available, a.status, COALESCE(dp.display_name, ''), a.decided_at
	FROM availability a JOIN principals p ON p.id = a.principal_id LEFT JOIN principals dp ON dp.id = a.decided_by`

func scanAvail(rows pgx.Rows) ([]Availability, error) {
	defer rows.Close()
	var out []Availability
	for rows.Next() {
		var a Availability
		var wd, sm, em *int16
		if err := rows.Scan(&a.ID, &a.PersonID, &a.Person, &wd, &a.StartsOn, &a.EndsOn, &sm, &em, &a.Available, &a.Status, &a.DeciderName, &a.DecidedAt); err != nil {
			return nil, err
		}
		conv := func(v *int16) *int {
			if v == nil {
				return nil
			}
			n := int(*v)
			return &n
		}
		a.Weekday, a.StartsMin, a.EndsMin = conv(wd), conv(sm), conv(em)
		out = append(out, a)
	}
	return out, rows.Err()
}

// Availabilities lists a person's availability and time unavailable. With personID empty and pendingOnly, it is the
// changes waiting on the caller to decide.
func (s *Service) Availabilities(ctx context.Context, orgID, actorID, personID string, pendingOnly bool) ([]Availability, error) {
	if personID == "" {
		rows, err := s.db.Query(ctx, `SELECT `+availColumns+` WHERE a.org_id = $1 AND a.archived_at IS NULL AND a.status = 'pending' AND a.principal_id <> $2 AND (
			EXISTS (SELECT 1 FROM capability_grants g WHERE g.org_id = $1 AND g.principal_id = $2 AND g.capability IN ('super_admin', 'people'))
			OR p.approver_id = $2
			OR EXISTS (SELECT 1 FROM principal_departments pd JOIN space_managers m ON m.space_id = pd.space_id WHERE pd.principal_id = p.id AND m.principal_id = $2))
			ORDER BY a.created_at`, orgID, actorID)
		if err != nil {
			return nil, err
		}
		return scanAvail(rows)
	}
	if personID != actorID {
		if ok, err := s.canSee(ctx, orgID, actorID, personID); err != nil || !ok {
			if err != nil {
				return nil, err
			}
			return nil, ErrDenied
		}
	}
	rows, err := s.db.Query(ctx, `SELECT `+availColumns+` WHERE a.org_id = $1 AND a.principal_id = $2 AND a.archived_at IS NULL
		AND (NOT $3 OR a.status = 'pending') ORDER BY a.weekday NULLS LAST, a.starts_on`, orgID, personID, pendingOnly)
	if err != nil {
		return nil, err
	}
	return scanAvail(rows)
}

// canSee is whether the actor may read a person's scheduling profile: themselves, or anybody who may decide for them,
// or a manager who builds the schedule.
func (s *Service) canSee(ctx context.Context, orgID, actorID, personID string) (bool, error) {
	if actorID == personID {
		return true, nil
	}
	c, err := s.Caps(ctx, orgID, actorID)
	if err != nil {
		return false, err
	}
	if c.Manage {
		return true, nil
	}
	return s.mayDecide(ctx, s.db, orgID, actorID, personID)
}

// SetAvailability records weekly availability or a one-off unavailability. A change by the person waits for their
// manager (the same rule as time off); a manager entering it for somebody else approves it as they enter it.
func (s *Service) SetAvailability(ctx context.Context, orgID, actorID, personID string, p AvailabilityParams) (*Availability, error) {
	if personID == "" {
		personID = actorID
	}
	weekly := p.Weekday != nil
	if weekly == (p.StartsOn != nil) || (p.StartsOn != nil) != (p.EndsOn != nil) || (p.StartsMin == nil) != (p.EndsMin == nil) {
		return nil, fmt.Errorf("%w: give a weekday, or a first and last date, and a start and end together", ErrInvalid)
	}
	approved := false
	if personID != actorID {
		ok, err := s.mayDecide(ctx, s.db, orgID, actorID, personID)
		if err != nil {
			return nil, err
		}
		if !ok {
			return nil, ErrDenied
		}
		approved = true
	}
	id := uuid.NewString()
	status := "pending"
	if approved {
		status = "approved"
	}
	_, err := s.db.Exec(ctx, `INSERT INTO availability (id, org_id, principal_id, weekday, starts_on, ends_on, starts_min, ends_min, available, status, decided_by, decided_at)
		SELECT $1,$2,p.id,$4,$5,$6,$7,$8,$9,$10, CASE WHEN $11 THEN $12::uuid END, CASE WHEN $11 THEN now() END FROM principals p WHERE p.id = $3 AND p.org_id = $2`,
		id, orgID, personID, p.Weekday, p.StartsOn, p.EndsOn, p.StartsMin, p.EndsMin, p.Available, status, approved, actorID)
	if err != nil {
		if strings.Contains(err.Error(), "availability_") {
			return nil, fmt.Errorf("%w: those days or times do not fit together", ErrInvalid)
		}
		return nil, fmt.Errorf("schedule: set availability: %w", err)
	}
	rows, err := s.db.Query(ctx, `SELECT `+availColumns+` WHERE a.id = $1`, id)
	if err != nil {
		return nil, err
	}
	list, err := scanAvail(rows)
	if err != nil || len(list) == 0 {
		return nil, ErrNotFound
	}
	s.mirrorTo(ctx, DocAvailability, id, AvailabilityDoc(list[0]))
	return &list[0], nil
}

// DecideAvailability approves or denies a change: the people who may decide the person's time off.
func (s *Service) DecideAvailability(ctx context.Context, orgID, actorID, id string, approve bool) error {
	var person string
	if err := s.db.QueryRow(ctx, `SELECT principal_id::text FROM availability WHERE id = $2 AND org_id = $1 AND status = 'pending' AND archived_at IS NULL`, orgID, id).Scan(&person); err != nil {
		return ErrNotFound
	}
	ok, err := s.mayDecide(ctx, s.db, orgID, actorID, person)
	if err != nil {
		return err
	}
	if !ok {
		return ErrDenied
	}
	status := "denied"
	if approve {
		status = "approved"
	}
	if _, err := s.db.Exec(ctx, `UPDATE availability SET status = $3, decided_by = $4, decided_at = now() WHERE id = $2 AND org_id = $1`, orgID, id, status, actorID); err != nil {
		return err
	}
	if rows, err := s.db.Query(ctx, `SELECT `+availColumns+` WHERE a.id = $1`, id); err == nil {
		if l, err := scanAvail(rows); err == nil && len(l) > 0 {
			s.mirrorTo(ctx, DocAvailability, id, AvailabilityDoc(l[0]))
		}
	}
	return nil
}

// ArchiveAvailability removes an entry: the person's own, or one a decider may manage.
func (s *Service) ArchiveAvailability(ctx context.Context, orgID, actorID, id string) error {
	var person string
	if err := s.db.QueryRow(ctx, `SELECT principal_id::text FROM availability WHERE id = $2 AND org_id = $1 AND archived_at IS NULL`, orgID, id).Scan(&person); err != nil {
		return ErrNotFound
	}
	if person != actorID {
		if ok, err := s.mayDecide(ctx, s.db, orgID, actorID, person); err != nil || !ok {
			if err != nil {
				return err
			}
			return ErrDenied
		}
	}
	if _, err := s.db.Exec(ctx, `UPDATE availability SET archived_at = now() WHERE id = $2 AND org_id = $1`, orgID, id); err != nil {
		return err
	}
	if rows, err := s.db.Query(ctx, `SELECT `+availColumns+` WHERE a.id = $1`, id); err == nil {
		if l, err := scanAvail(rows); err == nil && len(l) > 0 {
			m := AvailabilityDoc(l[0])
			m["archived"] = 1
			s.mirrorTo(ctx, DocAvailability, id, m)
		}
	}
	return nil
}

// ---- profile -------------------------------------------------------------------

// Profile is a person's "Scheduling & time" tab. The person reads their own (never their private notes); managers and
// the people who decide for them read it too; wages are read by the person and by admins only.
func (s *Service) Profile(ctx context.Context, orgID, actorID, personID string) (*Profile, error) {
	if personID == "" {
		personID = actorID
	}
	ok, err := s.canSee(ctx, orgID, actorID, personID)
	if err != nil {
		return nil, err
	}
	if !ok {
		return nil, ErrDenied
	}
	caps, err := s.Caps(ctx, orgID, actorID)
	if err != nil {
		return nil, err
	}
	pr := &Profile{PersonID: personID, PayType: "hourly", MinutesPerWeek: 2400, ShiftAlarmMinutes: 60, ShiftAlarmChannel: "email"}
	if err := s.db.QueryRow(ctx, `SELECT display_name FROM principals WHERE id = $1 AND org_id = $2`, personID, orgID).Scan(&pr.PersonName); err != nil {
		return nil, ErrNotFound
	}
	err = s.db.QueryRow(ctx, `SELECT pay_type, minutes_per_week, rate_cents, hire_date, employee_number, hidden_from_schedule, geofence_exempt,
		kiosk_pin_hash <> '' FROM capacity WHERE principal_id = $1`, personID).Scan(&pr.PayType, &pr.MinutesPerWeek, &pr.RateCents,
		&pr.HireDate, &pr.EmployeeNumber, &pr.HiddenFromSchedule, &pr.GeofenceExempt, &pr.HasKioskPIN)
	if err != nil && !errors.Is(err, pgx.ErrNoRows) {
		return nil, err
	}
	_ = s.db.QueryRow(ctx, `SELECT shift_alarm_minutes, shift_alarm_channel FROM notification_prefs WHERE principal_id = $1`, personID).
		Scan(&pr.ShiftAlarmMinutes, &pr.ShiftAlarmChannel)
	ids := func(q string) []string {
		rows, err := s.db.Query(ctx, q, personID)
		if err != nil {
			return nil
		}
		defer rows.Close()
		var out []string
		for rows.Next() {
			var id string
			if rows.Scan(&id) == nil {
				out = append(out, id)
			}
		}
		return out
	}
	pr.PositionIDs = ids(`SELECT position_id::text FROM principal_positions WHERE principal_id = $1`)
	pr.SiteIDs = ids(`SELECT site_id::text FROM principal_sites WHERE principal_id = $1`)
	pr.NotifyIDs = ids(`SELECT manager_id::text FROM schedule_notify WHERE principal_id = $1`)

	if caps.Admin || personID == actorID {
		rows, err := s.db.Query(ctx, `SELECT w.id::text, w.position_id::text, COALESCE(po.name, ''), w.rate_cents, w.effective_from
			FROM wages w LEFT JOIN positions po ON po.id = w.position_id WHERE w.principal_id = $1 AND w.archived_at IS NULL ORDER BY w.effective_from DESC`, personID)
		if err != nil {
			return nil, err
		}
		for rows.Next() {
			w := Wage{PersonID: personID}
			var pos *string
			if err := rows.Scan(&w.ID, &pos, &w.PositionName, &w.RateCents, &w.EffectiveFrom); err != nil {
				rows.Close()
				return nil, err
			}
			if pos != nil {
				w.PositionID = *pos
			}
			pr.Wages = append(pr.Wages, w)
		}
		rows.Close()
	} else {
		pr.RateCents = nil
	}
	drows, err := s.db.Query(ctx, `SELECT id::text, name, description, file_key, expires_on FROM principal_documents WHERE principal_id = $1 AND archived_at IS NULL ORDER BY name`, personID)
	if err != nil {
		return nil, err
	}
	for drows.Next() {
		d := Document{PersonID: personID}
		if err := drows.Scan(&d.ID, &d.Name, &d.Description, &d.FileKey, &d.ExpiresOn); err != nil {
			drows.Close()
			return nil, err
		}
		pr.Documents = append(pr.Documents, d)
	}
	drows.Close()
	if pr.Availability, err = s.Availabilities(ctx, orgID, actorID, personID, false); err != nil {
		return nil, err
	}
	if personID != actorID {
		_ = s.db.QueryRow(ctx, `SELECT body FROM schedule_notes WHERE principal_id = $1`, personID).Scan(&pr.Notes)
	}
	_ = s.db.QueryRow(ctx, `SELECT
		(SELECT count(*) FROM time_punches tp JOIN shifts sh ON sh.id = tp.shift_id WHERE tp.principal_id = $1 AND tp.punched_in_at > now() - interval '90 days'
		   AND tp.punched_in_at > sh.starts_at + interval '5 minutes'),
		(SELECT count(*) FROM shifts sh WHERE sh.principal_id = $1 AND sh.published_at IS NOT NULL AND sh.archived_at IS NULL AND sh.template = ''
		   AND sh.status IN ('scheduled', 'confirmed') AND sh.ends_at < now() AND sh.ends_at > now() - interval '90 days'
		   AND NOT EXISTS (SELECT 1 FROM time_punches tp WHERE tp.principal_id = $1 AND tp.shift_id = sh.id)
		   AND EXISTS (SELECT 1 FROM time_punches tp2 WHERE tp2.principal_id = $1)),
		(SELECT count(*) FROM time_off_requests r WHERE r.requester_id = $1 AND r.kind = 'sick' AND r.status = 'approved' AND r.starts_on > current_date - 90),
		(SELECT count(*) FROM time_punches tp WHERE tp.principal_id = $1 AND tp.flagged AND tp.punched_in_at > now() - interval '90 days')`, personID).
		Scan(&pr.Attendance.Late, &pr.Attendance.NoShow, &pr.Attendance.SickCallouts, &pr.Attendance.Flagged)
	return pr, nil
}

// SetProfile changes the fields the spec gives each role. Admins and managers set positions and locations; admins set pay,
// the system fields and the hire date; the person sets their shift alarm. The change is audit logged.
func (s *Service) SetProfile(ctx context.Context, orgID, actorID, personID string, u ProfileUpdate) error {
	caps, err := s.Caps(ctx, orgID, actorID)
	if err != nil {
		return err
	}
	self := actorID == personID
	// The person's own approver, or a manager of their department, is their manager for this: it is the same rule that lets
	// them read the profile and decide the person's time off. Caps alone is only people who manage some department or hold
	// a capability, so a manager named by the reporting line was refused with "you cannot do that".
	manage := caps.Manage
	if !self && !manage {
		if manage, err = s.mayDecide(ctx, s.db, orgID, actorID, personID); err != nil {
			return err
		}
	}
	workFields := u.PositionIDs != nil || u.SiteIDs != nil
	payFields := u.PayType != nil || u.RateCents != nil || u.HireDate != nil || u.EmployeeNumber != nil || u.HiddenFromSchedule != nil || u.GeofenceExempt != nil
	prefFields := u.MinutesPerWeek != nil || u.ShiftAlarmMinutes != nil || u.ShiftAlarmChannel != nil
	switch {
	case payFields && !caps.Admin:
		return ErrDenied
	case workFields && !manage:
		return ErrDenied
	case prefFields && !self && !caps.Admin:
		return ErrDenied
	case !self && !manage:
		return ErrDenied
	}
	if u.PayType != nil && *u.PayType != "hourly" && *u.PayType != "salary" {
		return fmt.Errorf("%w: pay type is hourly or salary", ErrInvalid)
	}
	if u.MinutesPerWeek != nil && (*u.MinutesPerWeek < 0 || *u.MinutesPerWeek > 10080) {
		return fmt.Errorf("%w: preferred hours are out of range", ErrInvalid)
	}
	if u.ShiftAlarmChannel != nil && !map[string]bool{"email": true, "push": true, "both": true, "off": true}[*u.ShiftAlarmChannel] {
		return fmt.Errorf("%w: alarm channel is email, push, both or off", ErrInvalid)
	}
	if u.ShiftAlarmMinutes != nil && (*u.ShiftAlarmMinutes < 0 || *u.ShiftAlarmMinutes > 1440) {
		return fmt.Errorf("%w: alarm lead time is 0 to 1440 minutes", ErrInvalid)
	}
	before, err := s.Profile(ctx, orgID, actorID, personID)
	if err != nil {
		return err
	}
	tx, err := s.db.Begin(ctx)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback(ctx) }()
	if _, err := tx.Exec(ctx, `INSERT INTO capacity (principal_id, org_id) SELECT id, org_id FROM principals WHERE id = $1 AND org_id = $2 ON CONFLICT DO NOTHING`, personID, orgID); err != nil {
		return err
	}
	if _, err := tx.Exec(ctx, `UPDATE capacity SET
		pay_type = COALESCE($2, pay_type), minutes_per_week = COALESCE($3, minutes_per_week), rate_cents = COALESCE($4, rate_cents),
		hire_date = COALESCE($5, hire_date), employee_number = COALESCE($6, employee_number),
		hidden_from_schedule = COALESCE($7, hidden_from_schedule), geofence_exempt = COALESCE($8, geofence_exempt), updated_at = now()
		WHERE principal_id = $1`, personID, u.PayType, u.MinutesPerWeek, u.RateCents, u.HireDate, u.EmployeeNumber, u.HiddenFromSchedule, u.GeofenceExempt); err != nil {
		return fmt.Errorf("schedule: profile: %w", err)
	}
	if u.ShiftAlarmMinutes != nil || u.ShiftAlarmChannel != nil {
		if _, err := tx.Exec(ctx, `INSERT INTO notification_prefs (principal_id) VALUES ($1) ON CONFLICT DO NOTHING`, personID); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `UPDATE notification_prefs SET shift_alarm_minutes = COALESCE($2, shift_alarm_minutes),
			shift_alarm_channel = COALESCE($3, shift_alarm_channel), updated_at = now() WHERE principal_id = $1`, personID, u.ShiftAlarmMinutes, u.ShiftAlarmChannel); err != nil {
			return err
		}
	}
	link := func(table, col string, ids *[]string) error {
		if ids == nil {
			return nil
		}
		if _, err := tx.Exec(ctx, `DELETE FROM `+table+` WHERE principal_id = $1`, personID); err != nil {
			return err
		}
		for _, id := range uniq(*ids) {
			if _, err := tx.Exec(ctx, `INSERT INTO `+table+` (principal_id, `+col+`, org_id) SELECT $1, x.id, x.org_id FROM `+
				map[string]string{"principal_positions": "positions", "principal_sites": "company_sites"}[table]+` x WHERE x.id = $2 AND x.org_id = $3`,
				personID, id, orgID); err != nil {
				return err
			}
		}
		return nil
	}
	if err := link("principal_positions", "position_id", u.PositionIDs); err != nil {
		return fmt.Errorf("schedule: profile: %w", err)
	}
	if err := link("principal_sites", "site_id", u.SiteIDs); err != nil {
		return fmt.Errorf("schedule: profile: %w", err)
	}
	after := before
	if err := s.record(ctx, tx, audit.Entry{OrgID: orgID, ActorID: actorID, Action: "schedule_profile.change", EntityType: "principal", EntityID: personID,
		Before: map[string]any{"positions": before.PositionIDs, "sites": before.SiteIDs, "pay_type": before.PayType, "hidden": before.HiddenFromSchedule, "exempt": before.GeofenceExempt},
		After:  map[string]any{"update": u, "was": after.PersonID}}); err != nil {
		return err
	}
	return tx.Commit(ctx)
}

// SetNotify sets the managers told about this person's requests. Empty goes back to the default.
func (s *Service) SetNotify(ctx context.Context, orgID, actorID, personID string, notifyIDs []string) error {
	if err := s.requireAdmin(ctx, orgID, actorID); err != nil {
		return err
	}
	tx, err := s.db.Begin(ctx)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback(ctx) }()
	if _, err := tx.Exec(ctx, `DELETE FROM schedule_notify WHERE principal_id = $1 AND org_id = $2`, personID, orgID); err != nil {
		return err
	}
	for _, m := range uniq(notifyIDs) {
		if _, err := tx.Exec(ctx, `INSERT INTO schedule_notify (principal_id, manager_id, org_id)
			SELECT $1, p.id, p.org_id FROM principals p WHERE p.id = $2 AND p.org_id = $3`, personID, m, orgID); err != nil {
			return err
		}
	}
	return tx.Commit(ctx)
}

// SetNotes writes the private note on a person: admins, and the managers who decide for them.
func (s *Service) SetNotes(ctx context.Context, orgID, actorID, personID, body string) error {
	caps, err := s.Caps(ctx, orgID, actorID)
	if err != nil {
		return err
	}
	if !caps.Admin {
		ok, err := s.mayDecide(ctx, s.db, orgID, actorID, personID)
		if err != nil {
			return err
		}
		if !ok {
			return ErrDenied
		}
	}
	_, err = s.db.Exec(ctx, `INSERT INTO schedule_notes (principal_id, org_id, body, updated_by) SELECT id, org_id, $3, $4 FROM principals WHERE id = $1 AND org_id = $2
		ON CONFLICT (principal_id) DO UPDATE SET body = $3, updated_by = $4, updated_at = now()`, personID, orgID, strings.TrimSpace(body), actorID)
	return err
}

// ---- wages and documents ---------------------------------------------------------

func (s *Service) AddWage(ctx context.Context, orgID, actorID, personID string, w Wage) (*Wage, error) {
	if err := s.requireAdmin(ctx, orgID, actorID); err != nil {
		return nil, err
	}
	if w.RateCents < 0 || w.EffectiveFrom.IsZero() {
		return nil, fmt.Errorf("%w: a wage needs a rate and the date it starts", ErrInvalid)
	}
	w.ID, w.PersonID = uuid.NewString(), personID
	tx, err := s.db.Begin(ctx)
	if err != nil {
		return nil, err
	}
	defer func() { _ = tx.Rollback(ctx) }()
	if _, err := tx.Exec(ctx, `INSERT INTO wages (id, org_id, principal_id, position_id, rate_cents, effective_from)
		SELECT $1, p.org_id, p.id, NULLIF($4,'')::uuid, $5, $6 FROM principals p WHERE p.id = $2 AND p.org_id = $3`,
		w.ID, personID, orgID, w.PositionID, w.RateCents, w.EffectiveFrom); err != nil {
		return nil, fmt.Errorf("schedule: wage: %w", err)
	}
	if err := s.record(ctx, tx, audit.Entry{OrgID: orgID, ActorID: actorID, Action: ActionWage, EntityType: "wage", EntityID: w.ID,
		After: map[string]any{"person": personID, "position": w.PositionID, "rate_cents": w.RateCents, "effective_from": w.EffectiveFrom}}); err != nil {
		return nil, err
	}
	if err := tx.Commit(ctx); err != nil {
		return nil, err
	}
	s.mirrorTo(ctx, DocWage, w.ID, WageDoc(w))
	return &w, nil
}

func (s *Service) ArchiveWage(ctx context.Context, orgID, actorID, id string) error {
	if err := s.requireAdmin(ctx, orgID, actorID); err != nil {
		return err
	}
	var w Wage
	err := s.db.QueryRow(ctx, `UPDATE wages SET archived_at = now() WHERE id = $2 AND org_id = $1 AND archived_at IS NULL
		RETURNING id::text, principal_id::text, COALESCE(position_id::text, ''), rate_cents, effective_from`, orgID, id).
		Scan(&w.ID, &w.PersonID, &w.PositionID, &w.RateCents, &w.EffectiveFrom)
	if errors.Is(err, pgx.ErrNoRows) {
		return ErrNotFound
	}
	if err != nil {
		return err
	}
	_ = s.Record(ctx, audit.Entry{OrgID: orgID, ActorID: actorID, Action: audit.Archived("wage"), EntityType: "wage", EntityID: id})
	m := WageDoc(w)
	m["archived"] = 1
	s.mirrorTo(ctx, DocWage, id, m)
	return nil
}

// AddDocument files a document (a certification such as CPR) on a person: admins and managers.
func (s *Service) AddDocument(ctx context.Context, orgID, actorID, personID string, d Document) (*Document, error) {
	if err := s.requireManage(ctx, orgID, actorID); err != nil {
		return nil, err
	}
	d.Name = strings.TrimSpace(d.Name)
	if d.Name == "" {
		return nil, fmt.Errorf("%w: a document needs a name", ErrInvalid)
	}
	d.ID, d.PersonID = uuid.NewString(), personID
	ct, err := s.db.Exec(ctx, `INSERT INTO principal_documents (id, org_id, principal_id, name, description, file_key, expires_on, created_by)
		SELECT $1, p.org_id, p.id, $4, $5, $6, $7, $8 FROM principals p WHERE p.id = $2 AND p.org_id = $3`,
		d.ID, personID, orgID, d.Name, strings.TrimSpace(d.Description), d.FileKey, d.ExpiresOn, actorID)
	if err != nil {
		return nil, fmt.Errorf("schedule: document: %w", err)
	}
	if ct.RowsAffected() == 0 {
		return nil, ErrNotFound
	}
	_ = s.Record(ctx, audit.Entry{OrgID: orgID, ActorID: actorID, Action: ActionDocument, EntityType: "principal_document", EntityID: d.ID,
		After: map[string]any{"person": personID, "name": d.Name, "file_key": d.FileKey, "expires_on": d.ExpiresOn}})
	s.mirrorTo(ctx, DocPersonDoc, d.ID, DocumentDoc(d))
	return &d, nil
}

func (s *Service) ArchiveDocument(ctx context.Context, orgID, actorID, id string) error {
	if err := s.requireManage(ctx, orgID, actorID); err != nil {
		return err
	}
	var d Document
	err := s.db.QueryRow(ctx, `UPDATE principal_documents SET archived_at = now() WHERE id = $2 AND org_id = $1 AND archived_at IS NULL
		RETURNING id::text, principal_id::text, name, description, file_key, expires_on`, orgID, id).Scan(&d.ID, &d.PersonID, &d.Name, &d.Description, &d.FileKey, &d.ExpiresOn)
	if errors.Is(err, pgx.ErrNoRows) {
		return ErrNotFound
	}
	if err != nil {
		return err
	}
	m := DocumentDoc(d)
	m["archived"] = 1
	s.mirrorTo(ctx, DocPersonDoc, id, m)
	return nil
}

// SetKioskPIN sets a person's kiosk PIN, stored hashed. The person sets their own; an admin sets anybody's. Four to eight digits.
func (s *Service) SetKioskPIN(ctx context.Context, orgID, actorID, personID, pin string) error {
	if personID != actorID {
		if err := s.requireAdmin(ctx, orgID, actorID); err != nil {
			return err
		}
	}
	if len(pin) < 4 || len(pin) > 8 || strings.Trim(pin, "0123456789") != "" {
		return fmt.Errorf("%w: a PIN is four to eight digits", ErrInvalid)
	}
	h, err := bcrypt.GenerateFromPassword([]byte(pin), bcrypt.DefaultCost)
	if err != nil {
		return err
	}
	if _, err := s.db.Exec(ctx, `INSERT INTO capacity (principal_id, org_id) SELECT id, org_id FROM principals WHERE id = $1 AND org_id = $2 ON CONFLICT DO NOTHING`, personID, orgID); err != nil {
		return err
	}
	if _, err := s.db.Exec(ctx, `UPDATE capacity SET kiosk_pin_hash = $2, updated_at = now() WHERE principal_id = $1`, personID, string(h)); err != nil {
		return err
	}
	return s.Record(ctx, audit.Entry{OrgID: orgID, ActorID: actorID, Action: "kiosk_pin.set", EntityType: "principal", EntityID: personID})
}

var _ = time.Now

// People are the people who can be put on the schedule, for the shift form and the grid's rows: active, not hidden from the
// schedule, with the positions and locations they are set up for. Managers see everybody; anybody else only sees who is on
// the published schedule they may see, so this is for managers and answers ErrDenied for others.
func (s *Service) People(ctx context.Context, orgID, actorID string) ([]PersonRef, error) {
	if err := s.requireManage(ctx, orgID, actorID); err != nil {
		return nil, err
	}
	rows, err := s.db.Query(ctx, `SELECT p.id::text, p.display_name,
		COALESCE((SELECT array_agg(position_id::text) FROM principal_positions WHERE principal_id = p.id), '{}'),
		COALESCE((SELECT array_agg(site_id::text) FROM principal_sites WHERE principal_id = p.id), '{}')
		FROM principals p LEFT JOIN capacity c ON c.principal_id = p.id
		WHERE p.org_id = $1 AND p.kind = 'user' AND p.status = 'active' AND COALESCE(c.hidden_from_schedule, false) = false
		ORDER BY lower(p.display_name), p.id`, orgID)
	if err != nil {
		return nil, fmt.Errorf("schedule: people: %w", err)
	}
	defer rows.Close()
	var out []PersonRef
	for rows.Next() {
		var x PersonRef
		if err := rows.Scan(&x.ID, &x.Name, &x.PositionIDs, &x.SiteIDs); err != nil {
			return nil, err
		}
		out = append(out, x)
	}
	return out, rows.Err()
}
