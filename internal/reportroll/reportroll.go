// Package reportroll is the daily report roll call: for one day, who has filed and who has not, by department. It follows the same rule
// as The Machine's morning post (machine.Missing): a Monday to Friday is owed by every active person, a weekend day only by people on
// the schedule, approved time off and company holidays excuse, and somebody exempt from daily reports owes none until their exemption
// ends. A person belongs to the department their reports file into (hearth_report_home). What a reader sees is narrowed here, not in
// the page: an admin sees every department, a manager sees the departments they manage, an approver sees the people they approve for,
// and everybody sees themselves.
package reportroll

import (
	"context"
	"fmt"
	"sort"
	"strings"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/Embernet-ai/hearth/internal/auth"
	"github.com/Embernet-ai/hearth/internal/calendar"
)

type Service struct {
	db   *pgxpool.Pool
	auth *auth.Service
}

func New(db *pgxpool.Pool, a *auth.Service) *Service { return &Service{db: db, auth: a} }

// Person is one person in a department's roll call.
type Person struct {
	ID, Name string
	// DocID is their report for the day when they filed one, and Status is "submitted" or "approved".
	DocID, Status string
	// ExemptUntil is the first day an exempt person owes reports again; empty means the exemption has no end.
	ExemptUntil string
	// OutUntil is the last day somebody is out of office when they are out on the day: approved time off, a Google Calendar out-of-office
	// event or a Gmail vacation responder.
	OutUntil string
}

// Department is one department's day: who filed, who owes one and has not, and who is not asked.
type Department struct {
	SpaceID, Path string
	Filed         []Person
	Missing       []Person
	// Exempt is the people who owe nothing today and have not filed; somebody exempt who did file is under Filed.
	Exempt []Person
	// Away is the people excused for the day: out of office (see Person.OutUntil), a weekend they are not scheduled, or a first day not yet reached.
	Away []Person
}

// Owed is how many people in the department owe a report today.
func (d Department) Owed() int { return len(d.Filed) + len(d.Missing) }

// Roll is one day's roll call.
type Roll struct {
	Day         string
	Holiday     bool
	Departments []Department
}

// ForDay builds the roll call for a day (YYYY-MM-DD, an office day) as the viewer may see it. spaceID narrows it to one department
// and everything beneath it; empty is every department the viewer may see.
func (s *Service) ForDay(ctx context.Context, orgID, viewerID, day, spaceID string, loc *time.Location) (*Roll, error) {
	d, err := time.ParseInLocation("2006-01-02", day, loc)
	if err != nil {
		return nil, fmt.Errorf("reportroll: day: %w", err)
	}
	admin, err := s.auth.IsAdmin(ctx, orgID, viewerID)
	if err != nil {
		return nil, err
	}
	out := &Roll{Day: day}
	if err := s.db.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM machine_holidays WHERE org_id = $1 AND day = $2::date AND archived_at IS NULL)`,
		orgID, day).Scan(&out.Holiday); err != nil {
		return nil, fmt.Errorf("reportroll: holiday: %w", err)
	}
	weekend := d.Weekday() == time.Saturday || d.Weekday() == time.Sunday
	rows, err := s.db.Query(ctx, `
		WITH RECURSIVE paths AS (
			SELECT id, parent_id, name::text AS path FROM spaces WHERE org_id = $1 AND parent_id IS NULL AND deleted_at IS NULL
			UNION ALL
			SELECT c.id, c.parent_id, paths.path || ' / ' || c.name FROM spaces c JOIN paths ON c.parent_id = paths.id WHERE c.deleted_at IS NULL
		), people AS (
			SELECT p.id, COALESCE(NULLIF(p.display_name, ''), p.handle::text, '') AS name, hearth_report_home(p.id) AS home,
			       (p.reports_exempt AND (p.reports_exempt_until IS NULL OR $2::date < p.reports_exempt_until)) AS exempt,
			       COALESCE(to_char(p.reports_exempt_until, 'YYYY-MM-DD'), '') AS until,
			       p.report_approver_id AS approver,
			       ((p.created_at AT TIME ZONE $4)::date > $2::date
			        OR ($3::boolean AND NOT EXISTS (
			              SELECT 1 FROM shifts sh WHERE sh.org_id = $1 AND sh.principal_id = p.id AND sh.template = '' AND sh.archived_at IS NULL
			                 AND sh.status NOT IN ('cancelled', 'declined') AND (sh.starts_at AT TIME ZONE $4)::date = $2::date))
			        OR hearth_out_until(p.id, $2::date, $4) IS NOT NULL
			        OR p.holiday_country = ANY($8::text[])) AS away,
			       COALESCE(to_char(hearth_out_until(p.id, $2::date, $4), 'YYYY-MM-DD'), '') AS out_until
			  FROM principals p
			 WHERE p.org_id = $1 AND p.kind = 'user' AND p.status = 'active' AND NOT p.guest AND NOT p.contractor
		)
		SELECT pe.id::text, pe.name, COALESCE(pe.home::text, ''), COALESCE(pa.path, 'No department'), pe.exempt, pe.until, pe.away, pe.out_until,
		       COALESCE(r.doc_id, ''), COALESCE(r.status, '')
		  FROM people pe
		  LEFT JOIN paths pa ON pa.id = pe.home
		  LEFT JOIN LATERAL (
		        SELECT d.id::text AS doc_id, COALESCE(ra.status, 'approved') AS status
		          FROM documents d LEFT JOIN report_approvals ra ON ra.doc_id = d.id
		         WHERE d.org_id = $1 AND d.kind = 'daily_report' AND d.deleted_at IS NULL AND d.created_by = pe.id AND d.report_date = $2::date
		         ORDER BY d.created_at LIMIT 1) r ON true
		 WHERE ($5::text = '' OR pe.home IN (
		        WITH RECURSIVE sub AS (SELECT id FROM spaces WHERE id = NULLIF($5, '')::uuid AND org_id = $1
		                               UNION ALL SELECT c.id FROM spaces c JOIN sub ON c.parent_id = sub.id) SELECT id FROM sub))
		   AND ($6::boolean OR pe.id = $7::uuid OR pe.approver = $7::uuid OR EXISTS (
		        WITH RECURSIVE up AS (SELECT pe.home AS id UNION ALL SELECT sp.parent_id FROM spaces sp JOIN up ON sp.id = up.id WHERE sp.parent_id IS NOT NULL)
		        SELECT 1 FROM space_managers m WHERE m.principal_id = $7::uuid AND m.space_id IN (SELECT id FROM up WHERE id IS NOT NULL)))
		 ORDER BY 4, 2`, orgID, day, weekend, loc.String(), spaceID, admin, viewerID, calendar.CountriesOff(d))
	if err != nil {
		return nil, fmt.Errorf("reportroll: roll: %w", err)
	}
	defer rows.Close()
	byPath := map[string]*Department{}
	for rows.Next() {
		var p Person
		var home, path string
		var exempt, away bool
		if err := rows.Scan(&p.ID, &p.Name, &home, &path, &exempt, &p.ExemptUntil, &away, &p.OutUntil, &p.DocID, &p.Status); err != nil {
			return nil, err
		}
		dep := byPath[path]
		if dep == nil {
			dep = &Department{SpaceID: home, Path: path}
			byPath[path] = dep
		}
		switch {
		case p.DocID != "":
			dep.Filed = append(dep.Filed, p)
		case exempt:
			dep.Exempt = append(dep.Exempt, p)
		case out.Holiday || away:
			dep.Away = append(dep.Away, p)
		default:
			dep.Missing = append(dep.Missing, p)
		}
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	for _, dep := range byPath {
		out.Departments = append(out.Departments, *dep)
	}
	// A department with people missing comes first, so the page opens on what needs chasing; then by name, "No department" last.
	sort.SliceStable(out.Departments, func(i, j int) bool {
		a, b := out.Departments[i], out.Departments[j]
		if (a.SpaceID == "") != (b.SpaceID == "") {
			return b.SpaceID == ""
		}
		if (len(a.Missing) > 0) != (len(b.Missing) > 0) {
			return len(a.Missing) > 0
		}
		return strings.ToLower(a.Path) < strings.ToLower(b.Path)
	})
	return out, nil
}
