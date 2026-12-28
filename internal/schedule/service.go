package schedule

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/Embernet-ai/hearth/internal/audit"
	"github.com/Embernet-ai/hearth/internal/core"
	"github.com/Embernet-ai/hearth/internal/timelog"
)

// Timer is the part of the time log a punch uses. A punch starts or stops a time entry, so the
// entry is in whichever back end holds time: Postgres, or EmberOPS.
type Timer interface {
	Start(ctx context.Context, orgID string, actor core.Subjects, docID, note string) (*timelog.Entry, error)
	Stop(ctx context.Context, orgID, principalID string) (*timelog.Entry, error)
	Running(ctx context.Context, orgID, principalID string) (*timelog.Entry, error)
	TimeReportRows(ctx context.Context, orgID, actorID string, principalIDs []string, from, to time.Time, fn func(timelog.ReportRow) error) error
}

// Service is scheduling in Postgres.
type Service struct {
	db     *pgxpool.Pool
	timer  Timer
	notify Notifier
	now    func() time.Time
	mirror Mirror
	events Events
	off    OffLookup
	// noBackgroundStop is true where a timer can only be stopped by its own person (EmberOPS), so the automatic clock-out
	// flags a punch that ran long and leaves the timer for the person or their approver.
	noBackgroundStop bool
}

func New(db *pgxpool.Pool, t Timer, n Notifier) *Service {
	return &Service{db: db, timer: t, notify: n, now: time.Now}
}

var _ Store = (*Service)(nil)

// Audit actions.
const (
	ActionShiftCreate   = "shift.create"
	ActionShiftChange   = "shift.change"
	ActionShiftPublish  = "shift.publish"
	ActionCertOverride  = "shift.certification_override"
	ActionRequestDecide = "shift_request.decide"
	ActionPunchFlagged  = "time_punch.flagged"
	ActionPunchReview   = "time_punch.review"
	ActionSiteRules     = "site.clock_rules"
	ActionWage          = "wage.add"
	ActionDocument      = "person_document.add"
	ActionSettings      = "schedule.settings"
)

func (s *Service) record(ctx context.Context, tx pgx.Tx, e audit.Entry) error {
	return audit.Record(ctx, tx, e)
}

// Record writes an audit row in Hearth's own database, for a back end that made a change itself.
func (s *Service) Record(ctx context.Context, e audit.Entry) error {
	return audit.Record(ctx, s.db, e)
}

// ---- who may do what --------------------------------------------------------

// Caps: the people with super admin or People are admins; those and Time admins and
// anybody who manages a department can build the schedule.
func (s *Service) Caps(ctx context.Context, orgID, actorID string) (Capabilities, error) {
	var admin, manage bool
	err := s.db.QueryRow(ctx, `
		SELECT COALESCE(bool_or(capability IN ('super_admin', 'people')), false),
		       COALESCE(bool_or(capability IN ('super_admin', 'people', 'time_all')), false)
		  FROM capability_grants WHERE org_id = $1 AND principal_id = $2`, orgID, actorID).Scan(&admin, &manage)
	if err != nil {
		return Capabilities{}, fmt.Errorf("schedule: caps: %w", err)
	}
	if !manage {
		if err := s.db.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM space_managers m JOIN spaces sp ON sp.id = m.space_id
			WHERE m.principal_id = $2 AND sp.org_id = $1)`, orgID, actorID).Scan(&manage); err != nil {
			return Capabilities{}, fmt.Errorf("schedule: caps: %w", err)
		}
	}
	return Capabilities{Manage: manage || admin, Admin: admin}, nil
}

func (s *Service) requireManage(ctx context.Context, orgID, actorID string) error {
	c, err := s.Caps(ctx, orgID, actorID)
	if err != nil {
		return err
	}
	if !c.Manage {
		return ErrDenied
	}
	return nil
}

func (s *Service) requireAdmin(ctx context.Context, orgID, actorID string) error {
	c, err := s.Caps(ctx, orgID, actorID)
	if err != nil {
		return err
	}
	if !c.Admin {
		return ErrDenied
	}
	return nil
}

// mayDecide is the rule that decides a person's time off, applied to scheduling: the named
// approver, a manager of their department, a super admin or People. Never the person themselves.
func (s *Service) mayDecide(ctx context.Context, q interface {
	QueryRow(context.Context, string, ...any) pgx.Row
}, orgID, actorID, personID string) (bool, error) {
	if actorID == personID {
		return false, nil
	}
	var ok bool
	err := q.QueryRow(ctx, `
		SELECT (EXISTS (SELECT 1 FROM capability_grants g WHERE g.org_id = $1 AND g.principal_id = $2
		                 AND g.capability IN ('super_admin', 'people'))
		        OR COALESCE(p.approver_id = $2, false)
		        OR EXISTS (SELECT 1 FROM principal_departments pd JOIN space_managers m ON m.space_id = pd.space_id
		                    WHERE pd.principal_id = p.id AND m.principal_id = $2))
		  FROM principals p WHERE p.id = $3 AND p.org_id = $1`, orgID, actorID, personID).Scan(&ok)
	if errors.Is(err, pgx.ErrNoRows) {
		return false, nil
	}
	return ok, err
}

// Deciders is who hears about a request from a person: their approver and their department managers.
func (s *Service) Deciders(ctx context.Context, orgID, personID string) ([]string, error) {
	rows, err := s.db.Query(ctx, `
		SELECT approver_id::text FROM principals WHERE id = $2 AND org_id = $1 AND approver_id IS NOT NULL
		UNION
		SELECT m.principal_id::text FROM principal_departments pd JOIN space_managers m ON m.space_id = pd.space_id
		 WHERE pd.principal_id = $2 AND pd.org_id = $1`, orgID, personID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var ids []string
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			return nil, err
		}
		if id != personID {
			ids = append(ids, id)
		}
	}
	return ids, rows.Err()
}

// ---- settings ---------------------------------------------------------------

func (s *Service) Settings(ctx context.Context, orgID string) (Settings, error) {
	st := Settings{WeekStarts: 1, OvertimeHours: 40, ClopeningRestHours: 8, EmployeesSeeAll: true, AllowDrops: true, AllowSwaps: true, RestrictToMatch: true}
	err := s.db.QueryRow(ctx, `SELECT week_starts, overtime_hours, clopening_rest_hours, employees_see_all, shift_acceptance,
		allow_drops, allow_swaps, restrict_to_match FROM schedule_settings WHERE org_id = $1`, orgID).
		Scan(&st.WeekStarts, &st.OvertimeHours, &st.ClopeningRestHours, &st.EmployeesSeeAll, &st.ShiftAcceptance,
			&st.AllowDrops, &st.AllowSwaps, &st.RestrictToMatch)
	if errors.Is(err, pgx.ErrNoRows) {
		return st, nil
	}
	return st, err
}

func (s *Service) SetSettings(ctx context.Context, orgID, actorID string, st Settings) error {
	if err := s.requireAdmin(ctx, orgID, actorID); err != nil {
		return err
	}
	if st.WeekStarts < 0 || st.WeekStarts > 6 || st.OvertimeHours < 1 || st.OvertimeHours > 168 ||
		st.ClopeningRestHours < 0 || st.ClopeningRestHours > 48 {
		return fmt.Errorf("%w: a setting is out of range", ErrInvalid)
	}
	before, _ := s.Settings(ctx, orgID)
	tx, err := s.db.Begin(ctx)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback(ctx) }()
	if _, err := tx.Exec(ctx, `
		INSERT INTO schedule_settings (org_id, week_starts, overtime_hours, clopening_rest_hours, employees_see_all, shift_acceptance,
		                               allow_drops, allow_swaps, restrict_to_match)
		VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9)
		ON CONFLICT (org_id) DO UPDATE SET week_starts = $2, overtime_hours = $3, clopening_rest_hours = $4, employees_see_all = $5,
		    shift_acceptance = $6, allow_drops = $7, allow_swaps = $8, restrict_to_match = $9, updated_at = now()`,
		orgID, st.WeekStarts, st.OvertimeHours, st.ClopeningRestHours, st.EmployeesSeeAll, st.ShiftAcceptance,
		st.AllowDrops, st.AllowSwaps, st.RestrictToMatch); err != nil {
		return fmt.Errorf("schedule: settings: %w", err)
	}
	if err := s.record(ctx, tx, audit.Entry{OrgID: orgID, ActorID: actorID, Action: ActionSettings, EntityType: "schedule_settings",
		EntityID: orgID, Before: before, After: st}); err != nil {
		return err
	}
	return tx.Commit(ctx)
}

// ---- locations --------------------------------------------------------------

const siteColumns = `cs.id::text, cs.company_id::text, co.name, cs.name, cs.location, cs.timezone, cs.schedulable,
	cs.lat, cs.lng, cs.geofence_on, cs.radius_m, cs.pass_rule, cs.applies_to, cs.outside_action, cs.early_minutes,
	cs.auto_out_minutes, cs.allowed_ips
	FROM company_sites cs JOIN companies co ON co.id = cs.company_id`

func scanSite(row pgx.Row) (*Site, error) {
	x := &Site{}
	r := &x.Rules
	if err := row.Scan(&x.ID, &x.CompanyID, &x.Company, &x.Name, &x.Location, &x.Timezone, &x.Schedulable,
		&r.Lat, &r.Lng, &r.GeofenceOn, &r.RadiusM, &r.PassRule, &r.AppliesTo, &r.OutsideAction, &r.EarlyMinutes,
		&r.AutoOutMins, &r.AllowedIPs); err != nil {
		return nil, err
	}
	return x, nil
}

// contractor says the account is a contractor's (or a guest's): somebody outside the company, who is shown no customer location.
func (s *Service) contractor(ctx context.Context, actorID string) (bool, error) {
	var outside bool
	if err := s.db.QueryRow(ctx, `SELECT COALESCE(bool_or(contractor), false) FROM principals WHERE id = $1::uuid`, actorID).Scan(&outside); err != nil {
		return false, fmt.Errorf("schedule: contractor: %w", err)
	}
	return outside, nil
}

// Sites are the locations that can be scheduled, or all of them for a manager who asks. A contractor account is shown none: every
// location is a customer's or the company's own place, and the account was given a folder, not the company's map.
func (s *Service) Sites(ctx context.Context, orgID, actorID string) ([]Site, error) {
	if outside, err := s.contractor(ctx, actorID); err != nil {
		return nil, err
	} else if outside {
		return []Site{}, nil
	}
	caps, err := s.Caps(ctx, orgID, actorID)
	if err != nil {
		return nil, err
	}
	rows, err := s.db.Query(ctx, `SELECT `+siteColumns+`
		WHERE cs.org_id = $1 AND cs.deleted_at IS NULL AND ($2 OR cs.schedulable)
		ORDER BY lower(cs.name)`, orgID, caps.Manage)
	if err != nil {
		return nil, fmt.Errorf("schedule: sites: %w", err)
	}
	defer rows.Close()
	var out []Site
	for rows.Next() {
		x, err := scanSite(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, *x)
	}
	return out, rows.Err()
}

func (s *Service) site(ctx context.Context, q interface {
	QueryRow(context.Context, string, ...any) pgx.Row
}, orgID, id string) (*Site, error) {
	x, err := scanSite(q.QueryRow(ctx, `SELECT `+siteColumns+` WHERE cs.org_id = $1 AND cs.id = $2 AND cs.deleted_at IS NULL`, orgID, id))
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, ErrNotFound
	}
	return x, err
}

// SetSite sets a location's coordinates and clock-in rules. The geofence needs a center, so turning it on
// for a location with no coordinates is refused.
func (s *Service) SetSite(ctx context.Context, orgID, actorID, siteID string, u SiteUpdate) (*Site, error) {
	if err := s.requireManage(ctx, orgID, actorID); err != nil {
		return nil, err
	}
	tx, err := s.db.Begin(ctx)
	if err != nil {
		return nil, err
	}
	defer func() { _ = tx.Rollback(ctx) }()
	before, err := s.site(ctx, tx, orgID, siteID)
	if err != nil {
		return nil, err
	}
	n := *before
	if u.Name != nil {
		n.Name = strings.TrimSpace(*u.Name)
	}
	if u.Location != nil {
		n.Location = strings.TrimSpace(*u.Location)
	}
	if u.ClearPin {
		n.Rules.Lat, n.Rules.Lng = nil, nil
	}
	if u.Lat != nil {
		n.Rules.Lat = u.Lat
	}
	if u.Lng != nil {
		n.Rules.Lng = u.Lng
	}
	if u.Timezone != nil {
		n.Timezone = strings.TrimSpace(*u.Timezone)
	}
	set := func(dst *bool, v *bool) {
		if v != nil {
			*dst = *v
		}
	}
	set(&n.Schedulable, u.Schedulable)
	set(&n.Rules.GeofenceOn, u.GeofenceOn)
	if u.RadiusM != nil {
		n.Rules.RadiusM = *u.RadiusM
	}
	if u.PassRule != nil {
		n.Rules.PassRule = *u.PassRule
	}
	if u.AppliesTo != nil {
		n.Rules.AppliesTo = *u.AppliesTo
	}
	if u.OutsideAction != nil {
		n.Rules.OutsideAction = *u.OutsideAction
	}
	if u.EarlyMinutes != nil {
		n.Rules.EarlyMinutes = *u.EarlyMinutes
	}
	if u.AutoOutMins != nil {
		n.Rules.AutoOutMins = *u.AutoOutMins
	}
	if u.AllowedIPs != nil {
		var ips []string
		for _, ip := range *u.AllowedIPs {
			if ip = strings.TrimSpace(ip); ip != "" {
				ips = append(ips, ip)
			}
		}
		n.Rules.AllowedIPs = ips
	}
	if fe := validateSite(&n); len(fe) > 0 {
		return nil, fe
	}
	if _, err := tx.Exec(ctx, `UPDATE company_sites SET lat=$3, lng=$4, timezone=$5, schedulable=$6, geofence_on=$7, radius_m=$8,
		pass_rule=$9, applies_to=$10, outside_action=$11, early_minutes=$12, auto_out_minutes=$13, allowed_ips=$14,
		name=$15, location=$16, updated_at=now()
		WHERE id=$2 AND org_id=$1`, orgID, siteID, n.Rules.Lat, n.Rules.Lng, n.Timezone, n.Schedulable, n.Rules.GeofenceOn,
		n.Rules.RadiusM, n.Rules.PassRule, n.Rules.AppliesTo, n.Rules.OutsideAction, n.Rules.EarlyMinutes, n.Rules.AutoOutMins,
		append([]string{}, n.Rules.AllowedIPs...), n.Name, n.Location); err != nil {
		if strings.Contains(err.Error(), "company_sites_name_idx") {
			return nil, FieldErrors{"name": "This company already has a location with that name. Pick another name."}
		}
		if strings.Contains(err.Error(), "company_sites_") {
			return nil, fmt.Errorf("%w: a rule is out of range", ErrInvalid)
		}
		return nil, fmt.Errorf("schedule: set site: %w", err)
	}
	if err := s.record(ctx, tx, audit.Entry{OrgID: orgID, ActorID: actorID, Action: ActionSiteRules, EntityType: "company_site",
		EntityID: siteID, Before: before, After: n}); err != nil {
		return nil, err
	}
	if err := tx.Commit(ctx); err != nil {
		return nil, err
	}
	return &n, nil
}

// ---- positions --------------------------------------------------------------

func (s *Service) Positions(ctx context.Context, orgID string, archived bool) ([]Position, error) {
	rows, err := s.db.Query(ctx, `SELECT id::text, name, color, requires_document, archived_at IS NOT NULL FROM positions
		WHERE org_id = $1 AND (archived_at IS NULL OR $2) ORDER BY lower(name)`, orgID, archived)
	if err != nil {
		return nil, fmt.Errorf("schedule: positions: %w", err)
	}
	defer rows.Close()
	var out []Position
	for rows.Next() {
		var p Position
		if err := rows.Scan(&p.ID, &p.Name, &p.Color, &p.RequiresDocument, &p.Archived); err != nil {
			return nil, err
		}
		out = append(out, p)
	}
	return out, rows.Err()
}

// SavePosition creates a position, or changes one when p.ID is set.
func (s *Service) SavePosition(ctx context.Context, orgID, actorID string, p Position) (*Position, error) {
	if err := s.requireManage(ctx, orgID, actorID); err != nil {
		return nil, err
	}
	p.Name = strings.TrimSpace(p.Name)
	if p.Name == "" {
		return nil, fmt.Errorf("%w: a position needs a name", ErrInvalid)
	}
	if p.Color == "" {
		p.Color = "#6b7280"
	}
	var err error
	if p.ID == "" {
		p.ID = uuid.NewString()
		_, err = s.db.Exec(ctx, `INSERT INTO positions (id, org_id, name, color, requires_document) VALUES ($1,$2,$3,$4,$5)`,
			p.ID, orgID, p.Name, p.Color, strings.TrimSpace(p.RequiresDocument))
	} else {
		var tag int64
		ct, e := s.db.Exec(ctx, `UPDATE positions SET name=$3, color=$4, requires_document=$5 WHERE id=$2 AND org_id=$1`,
			orgID, p.ID, p.Name, p.Color, strings.TrimSpace(p.RequiresDocument))
		err, tag = e, ct.RowsAffected()
		if err == nil && tag == 0 {
			return nil, ErrNotFound
		}
	}
	if err != nil {
		if strings.Contains(err.Error(), "positions_") {
			return nil, fmt.Errorf("%w: that position already exists or its color is not a hex color", ErrInvalid)
		}
		return nil, fmt.Errorf("schedule: save position: %w", err)
	}
	p.Archived = false
	return &p, nil
}

func (s *Service) ArchivePosition(ctx context.Context, orgID, actorID, id string, archive bool) error {
	if err := s.requireManage(ctx, orgID, actorID); err != nil {
		return err
	}
	ct, err := s.db.Exec(ctx, `UPDATE positions SET archived_at = CASE WHEN $3 THEN now() END WHERE id = $2 AND org_id = $1`, orgID, id, archive)
	if err != nil {
		if strings.Contains(err.Error(), "positions_name_idx") {
			return fmt.Errorf("%w: a position with that name already exists", ErrInvalid)
		}
		return fmt.Errorf("schedule: archive position: %w", err)
	}
	if ct.RowsAffected() == 0 {
		return ErrNotFound
	}
	return nil
}

// loadLoc is a timezone, UTC when empty or unknown.
func loadLoc(name string) *time.Location {
	if name == "" {
		return time.UTC
	}
	if l, err := time.LoadLocation(name); err == nil {
		return l
	}
	return time.UTC
}
