package schedule

import (
	"context"
	"fmt"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/Embernet-ai/hearth/internal/timelog"
)

// rateFor is the hourly rate (cents) for a person at a position on a day: their wage for that position in effect on the
// day, else their any-position wage, else the default on capacity. Nil when none is set.
func rateFor(wages []Wage, def *int, position string, on time.Time) *int {
	var best *Wage
	for i := range wages {
		w := &wages[i]
		if w.EffectiveFrom.After(on) {
			continue
		}
		if w.PositionID != "" && w.PositionID != position {
			continue
		}
		switch {
		case best == nil:
			best = w
		case (w.PositionID != "") != (best.PositionID != ""):
			if w.PositionID != "" {
				best = w
			}
		case w.EffectiveFrom.After(best.EffectiveFrom):
			best = w
		}
	}
	if best != nil {
		r := best.RateCents
		return &r
	}
	return def
}

// Summary is the KPI strip: scheduled hours, shifts, estimated labor, overtime, open shifts, requests waiting, who is
// clocked in and what is unpublished. Managers only; labor is read from wages, so it is admin-only too.
func (s *Service) Summary(ctx context.Context, orgID, actorID string, from, to time.Time) (*Summary, error) {
	caps, err := s.Caps(ctx, orgID, actorID)
	if err != nil {
		return nil, err
	}
	if !caps.Manage {
		return nil, ErrDenied
	}
	st, err := s.Settings(ctx, orgID)
	if err != nil {
		return nil, err
	}
	rows, err := s.db.Query(ctx, `SELECT `+shiftColumns+` WHERE sh.org_id = $1 AND sh.archived_at IS NULL AND sh.template = '' AND sh.starts_at >= $2 AND sh.starts_at < $3
		AND sh.status NOT IN ('declined', 'cancelled')`, orgID, from, to)
	if err != nil {
		return nil, err
	}
	var shifts []Shift
	for rows.Next() {
		x, err := scanShift(rows)
		if err != nil {
			rows.Close()
			return nil, err
		}
		shifts = append(shifts, *x)
	}
	rows.Close()

	wages := map[string][]Wage{}
	defaults := map[string]*int{}
	wr, err := s.db.Query(ctx, `SELECT principal_id::text, COALESCE(position_id::text, ''), rate_cents, effective_from FROM wages WHERE org_id = $1 AND archived_at IS NULL`, orgID)
	if err != nil {
		return nil, err
	}
	for wr.Next() {
		var w Wage
		if err := wr.Scan(&w.PersonID, &w.PositionID, &w.RateCents, &w.EffectiveFrom); err != nil {
			wr.Close()
			return nil, err
		}
		wages[w.PersonID] = append(wages[w.PersonID], w)
	}
	wr.Close()
	cr, err := s.db.Query(ctx, `SELECT principal_id::text, rate_cents FROM capacity WHERE org_id = $1 AND rate_cents IS NOT NULL`, orgID)
	if err != nil {
		return nil, err
	}
	for cr.Next() {
		var id string
		var r int
		if err := cr.Scan(&id, &r); err != nil {
			cr.Close()
			return nil, err
		}
		defaults[id] = &r
	}
	cr.Close()

	sum := &Summary{}
	spans := map[string][]Span{}
	for _, sh := range shifts {
		sum.Shifts++
		h := sh.Hours()
		sum.ScheduledHours += h
		if sh.PublishedAt == nil {
			sum.Unpublished++
		}
		if sh.Open() {
			sum.OpenShifts++
			continue
		}
		spans[sh.PersonID] = append(spans[sh.PersonID], Span{Start: sh.StartsAt, End: sh.EndsAt, Break: sh.BreakMinutes})
		if !caps.Admin {
			continue
		}
		if r := rateFor(wages[sh.PersonID], defaults[sh.PersonID], sh.PositionID, sh.StartsAt); r != nil {
			sum.LaborCents += int64(h * float64(*r))
		} else {
			sum.LaborUnknown = true
		}
	}
	for _, sp := range spans {
		_, over := Overtime(sp, float64(st.OvertimeHours), st.WeekStarts, time.UTC)
		sum.OvertimeHours += over
	}
	if err := s.db.QueryRow(ctx, `SELECT
		(SELECT count(*) FROM shift_requests r JOIN principals rp ON rp.id = r.requester_id WHERE r.org_id = $1 AND r.status = 'pending' AND r.requester_id <> $2 AND (
			EXISTS (SELECT 1 FROM capability_grants g WHERE g.org_id = $1 AND g.principal_id = $2 AND g.capability IN ('super_admin', 'people'))
			OR rp.approver_id = $2
			OR EXISTS (SELECT 1 FROM principal_departments pd JOIN space_managers m ON m.space_id = pd.space_id WHERE pd.principal_id = rp.id AND m.principal_id = $2))),
		(SELECT count(*) FROM time_punches WHERE org_id = $1 AND punched_out_at IS NULL)`, orgID, actorID).Scan(&sum.PendingReqs, &sum.ClockedIn); err != nil {
		return nil, err
	}
	return sum, nil
}

// GustoHeaders are the columns of the payroll file. Gusto's own help says hours are entered as decimals in "Regular hours",
// with overtime in "Overtime hours" or "Double overtime hours" (https://support.gusto.com/article/999754831000000/run-a-regular-payroll-for-admins),
// and that Smart Import matches the columns of the uploaded sheet to its fields, so the file names its people by
// first name, last name, email and employee ID beside the three hour columns.
var GustoHeaders = []string{"First name", "Last name", "Email", "Employee ID", "Regular hours", "Overtime hours", "Double overtime hours"}

// GustoCSV writes the approved time in a pay period, one row per hourly person: their hours, with the week's hours over the
// overtime limit (40 by default, per week) as overtime. Only approved entries count; running timers, entries nobody has decided
// and rejected ones stay out. Salaried people are left out, as Gusto pays them by salary. The reader needs the time report's own
// permission (finance), so the file is as private as that report.
func (s *Service) GustoCSV(ctx context.Context, orgID, actorID string, from, to time.Time, w func(row []string) error) error {
	st, err := s.Settings(ctx, orgID)
	if err != nil {
		return err
	}
	loc := s.orgLocation(ctx, orgID)
	type key struct {
		person string
		week   time.Time
	}
	minutes := map[key]int{}
	people := map[string]bool{}
	err = s.timer.TimeReportRows(ctx, orgID, actorID, nil, from, to, func(r timelog.ReportRow) error {
		if r.Approval != timelog.ApprovalApproved {
			return nil
		}
		k := key{r.PrincipalID, WeekStart(r.StartedAt, st.WeekStarts, loc)}
		minutes[k] += r.Minutes
		people[r.PrincipalID] = true
		return nil
	})
	if err != nil {
		return err
	}
	ids := make([]string, 0, len(people))
	for id := range people {
		ids = append(ids, id)
	}
	type who struct{ name, email, number, pay string }
	info := map[string]who{}
	rows, err := s.db.Query(ctx, `SELECT p.id::text, p.display_name, COALESCE(u.email, ''), COALESCE(c.employee_number, ''), COALESCE(c.pay_type, 'hourly')
		FROM principals p LEFT JOIN capacity c ON c.principal_id = p.id
		LEFT JOIN LATERAL (SELECT email::text AS email FROM user_identities WHERE principal_id = p.id AND email IS NOT NULL ORDER BY created_at LIMIT 1) u ON true
		WHERE p.org_id = $1 AND p.id::text = ANY($2::text[])`, orgID, ids)
	if err != nil {
		return fmt.Errorf("schedule: gusto: %w", err)
	}
	for rows.Next() {
		var id string
		var x who
		if err := rows.Scan(&id, &x.name, &x.email, &x.number, &x.pay); err != nil {
			rows.Close()
			return err
		}
		info[id] = x
	}
	rows.Close()
	type tot struct{ reg, ot float64 }
	byPerson := map[string]*tot{}
	for k, m := range minutes {
		if info[k.person].pay == "salary" {
			continue
		}
		h := float64(m) / 60
		t := byPerson[k.person]
		if t == nil {
			t = &tot{}
			byPerson[k.person] = t
		}
		if h > float64(st.OvertimeHours) {
			t.reg += float64(st.OvertimeHours)
			t.ot += h - float64(st.OvertimeHours)
		} else {
			t.reg += h
		}
	}
	names := make([]string, 0, len(byPerson))
	for id := range byPerson {
		names = append(names, id)
	}
	sort.Slice(names, func(i, j int) bool {
		a, b := strings.ToLower(info[names[i]].name), strings.ToLower(info[names[j]].name)
		if a != b {
			return a < b
		}
		return names[i] < names[j]
	})
	if err := w(GustoHeaders); err != nil {
		return err
	}
	f := func(v float64) string { return strconv.FormatFloat(roundTo(v, 2), 'f', 2, 64) }
	for _, id := range names {
		x, t := info[id], byPerson[id]
		first, last, _ := strings.Cut(strings.TrimSpace(x.name), " ")
		if last == "" {
			first, last = x.name, ""
		} else if i := strings.LastIndex(strings.TrimSpace(x.name), " "); i > 0 {
			first, last = strings.TrimSpace(x.name)[:i], strings.TrimSpace(x.name)[i+1:]
		}
		if err := w([]string{first, last, x.email, x.number, f(t.reg), f(t.ot), "0.00"}); err != nil {
			return err
		}
	}
	return nil
}

func roundTo(v float64, places int) float64 {
	p := 1.0
	for i := 0; i < places; i++ {
		p *= 10
	}
	if v < 0 {
		return -float64(int64(-v*p+0.5)) / p
	}
	return float64(int64(v*p+0.5)) / p
}

// orgLocation is the clock pay weeks are counted in: the first scheduled location's timezone, UTC when none is set.
func (s *Service) orgLocation(ctx context.Context, orgID string) *time.Location {
	var tz string
	_ = s.db.QueryRow(ctx, `SELECT timezone FROM company_sites WHERE org_id = $1 AND schedulable AND timezone <> '' AND deleted_at IS NULL ORDER BY created_at LIMIT 1`, orgID).Scan(&tz)
	return loadLoc(tz)
}
