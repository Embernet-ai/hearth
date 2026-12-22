package docs

// Daily reports: one per person per day, filed under a department, readable by
// the people who can reach that department.
//
// A report is still a document (kind daily_report), so versioning, photos,
// comments, search and permissions all come with it. What this file adds is
// the day it is for, the rule that there is one a day, and the roll-up that
// reads many of them at once.

import (
	"context"
	"errors"
	"fmt"
	"sort"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"

	"github.com/Embernet-ai/hearth/internal/core"

	// The service image is distroless and carries no zoneinfo. A report's day
	// is the office's day, so the zone data travels inside the binary.
	_ "time/tzdata"
)

// ErrReportExists is returned when somebody files a second report for a day.
var ErrReportExists = errors.New("you already filed a daily report for that day")

// reportZoneName is the office's time zone. A report filed at 9pm Eastern is
// that day's report, not tomorrow's, whatever the server's clock says.
const reportZoneName = "America/New_York"

func reportZone() *time.Location {
	loc, err := time.LoadLocation(reportZoneName)
	if err != nil {
		return time.UTC
	}
	return loc
}

// OfficeZone is the office's time zone: the zone a day, a week and a month are
// counted in, whatever zone the server's own clock runs in.
func OfficeZone() *time.Location { return reportZone() }

// ReportDay is the calendar date, as YYYY-MM-DD, that t falls on in the office.
func ReportDay(t time.Time) string {
	return t.In(reportZone()).Format("2006-01-02")
}

// isReportDayTaken reports whether err is the one-report-a-day index firing.
func isReportDayTaken(err error) bool {
	var pg *pgconn.PgError
	return errors.As(err, &pg) && pg.Code == "23505" &&
		pg.ConstraintName == "documents_one_report_per_person_per_day"
}

// DefaultReportSpace is where a person's report is filed unless they choose
// otherwise: their own department, by the one rule in the database
// (hearth_report_home, migration 00151). Their chosen home comes first, then
// the department they already file into most, then the first department they
// belong to. There is no shared Daily reports workspace any more (Patrick
// 2026-12-21). A person in no department gets "": the report is filed with no
// department, theirs alone, and still counts as filed.
func (s *Service) DefaultReportSpace(ctx context.Context, orgID, principalID string) (string, error) {
	var id *string
	err := s.db.QueryRow(ctx, `
		SELECT hearth_report_home(p.id)::text FROM principals p
		 WHERE p.org_id = $1 AND p.id = $2`, orgID, principalID).Scan(&id)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return "", nil
		}
		return "", fmt.Errorf("docs: default report space: %w", err)
	}
	if id == nil {
		return "", nil
	}
	return *id, nil
}

// ReportOn returns the id of the caller's own report for a day, or "".
func (s *Service) ReportOn(ctx context.Context, orgID, principalID, day string) (string, error) {
	var id string
	err := s.db.QueryRow(ctx, `
		SELECT id::text FROM documents
		 WHERE org_id = $1 AND kind = 'daily_report' AND deleted_at IS NULL
		   AND created_by = $2 AND report_date = $3::date`,
		orgID, principalID, day).Scan(&id)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return "", nil
		}
		return "", fmt.Errorf("docs: find today's report: %w", err)
	}
	return id, nil
}

// ReportFilter narrows a roll-up. All fields are optional.
type ReportFilter struct {
	// SpaceID is a department; reports filed anywhere beneath it count too.
	SpaceID string
	// From and To are inclusive YYYY-MM-DD days.
	From, To string
	// PersonID limits the roll-up to one author.
	PersonID string
	// DocID narrows to one report, for the single-report PDF.
	DocID string
	// Status narrows to reports waiting for approval ("submitted") or already approved ("approved"); empty is both. A report with no
	// approval row is an old one, and counts as approved.
	Status string
	// DaysOnly leaves the report text out: a count of the days filed (the dashboard's tile) reads one row per day, not every body.
	DaysOnly bool
}

// ReportEntry is one report as the roll-up and the PDF read it.
type ReportEntry struct {
	ID         string
	Title      string
	Body       string
	BodyFormat string
	Day        string
	AuthorID   string
	Author     string
	SpaceID    string
	SpacePath  string
	UpdatedAt  time.Time
	// Status is "submitted" while the report waits for its approver and "approved" once it is; Approver is who it waits for.
	Status   string
	Approver string
}

// maxReports bounds one roll-up, so a wide date range cannot become a request
// that holds the database for a minute.
const maxReports = 500

// Reports returns the reports the caller may read that match the filter,
// newest day first and then by author.
func (s *Service) Reports(ctx context.Context, orgID string, actor core.Subjects, f ReportFilter) ([]*ReportEntry, error) {
	args := []any{orgID}
	arg := func(v any) string {
		args = append(args, v)
		return fmt.Sprintf("$%d", len(args))
	}
	// The same access test every other document list uses, so a super admin
	// and an ordinary reader get exactly the answers they get everywhere else.
	vis := actor.GrantsExists(core.EntityDocument, "d.id", arg)

	where := []string{"d.org_id = $1", "d.kind = 'daily_report'", "d.deleted_at IS NULL", vis}
	with := ""
	if f.SpaceID != "" {
		args = append(args, f.SpaceID)
		with = fmt.Sprintf(`WITH RECURSIVE tree AS (
			SELECT id FROM spaces WHERE id = $%d::uuid AND org_id = $1
			UNION ALL
			SELECT c.id FROM spaces c JOIN tree t ON c.parent_id = t.id) `, len(args))
		where = append(where, "d.space_id IN (SELECT id FROM tree)")
	}
	if f.From != "" {
		args = append(args, f.From)
		where = append(where, fmt.Sprintf("d.report_date >= $%d::date", len(args)))
	}
	if f.To != "" {
		args = append(args, f.To)
		where = append(where, fmt.Sprintf("d.report_date <= $%d::date", len(args)))
	}
	if f.DocID != "" {
		args = append(args, f.DocID)
		where = append(where, fmt.Sprintf("d.id = $%d::uuid", len(args)))
	}
	if f.PersonID != "" {
		args = append(args, f.PersonID)
		where = append(where, fmt.Sprintf("d.created_by = $%d::uuid", len(args)))
	}
	if f.Status == "submitted" || f.Status == "approved" {
		args = append(args, f.Status)
		where = append(where, fmt.Sprintf("COALESCE(ra.status, 'approved') = $%d", len(args)))
	}

	bodyCol := "d.body"
	if f.DaysOnly {
		bodyCol = "''"
	}
	rows, err := s.db.Query(ctx, with+`
		SELECT d.id::text, d.title, `+bodyCol+`, d.body_format, COALESCE(d.space_id::text, ''),
		       COALESCE(d.report_date::text, ''), d.updated_at, d.created_by::text,
		       COALESCE(NULLIF(p.display_name, ''), d.created_by::text),
		       COALESCE(ra.status, 'approved'), CASE WHEN ra.status = 'submitted' THEN COALESCE(ap.display_name, '') ELSE '' END
		  FROM documents d
		  JOIN principals p ON p.id = d.created_by
		  LEFT JOIN report_approvals ra ON ra.doc_id = d.id
		  LEFT JOIN principals ap ON ap.id = ra.approver_id
		 WHERE `+strings.Join(where, " AND ")+`
		 ORDER BY d.report_date DESC NULLS LAST, 9, d.created_at
		 LIMIT `+fmt.Sprint(maxReports), args...)
	if err != nil {
		return nil, fmt.Errorf("docs: reports: %w", err)
	}
	defer rows.Close()

	var out []*ReportEntry
	for rows.Next() {
		r := &ReportEntry{}
		if err := rows.Scan(&r.ID, &r.Title, &r.Body, &r.BodyFormat, &r.SpaceID,
			&r.Day, &r.UpdatedAt, &r.AuthorID, &r.Author, &r.Status, &r.Approver); err != nil {
			return nil, fmt.Errorf("docs: scan report: %w", err)
		}
		out = append(out, r)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}

	paths, err := s.spacePaths(ctx, orgID, actor)
	if err != nil {
		return nil, err
	}
	for _, r := range out {
		if r.SpaceID == "" {
			r.SpacePath = "No department"
		} else if p, ok := paths[r.SpaceID]; ok {
			r.SpacePath = p
		} else {
			r.SpacePath = "Elsewhere"
		}
	}
	sort.SliceStable(out, func(i, j int) bool {
		if out[i].Day != out[j].Day {
			return out[i].Day > out[j].Day
		}
		return out[i].Author < out[j].Author
	})
	return out, nil
}

// spacePaths maps every space id in the org to its slash-separated path, as the
// actor may see it: the path starts at the highest folder they may open, so a
// person given one subfolder is never told what the folders above it are
// called.
func (s *Service) spacePaths(ctx context.Context, orgID string, actor core.Subjects) (map[string]string, error) {
	rows, err := s.db.Query(ctx,
		`SELECT id::text, COALESCE(parent_id::text, ''), name FROM spaces WHERE org_id = $1 AND deleted_at IS NULL`, orgID)
	if err != nil {
		return nil, fmt.Errorf("docs: space paths: %w", err)
	}
	defer rows.Close()
	type node struct{ parent, name string }
	nodes := map[string]node{}
	for rows.Next() {
		var id string
		var n node
		if err := rows.Scan(&id, &n.parent, &n.name); err != nil {
			return nil, err
		}
		nodes[id] = n
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	var open map[string]bool
	if !actor.Super() {
		open = map[string]bool{}
		vr, err := s.db.Query(ctx, `
			WITH RECURSIVE `+core.MemberSpaces("$3")+`
			SELECT entity_id::text FROM grants
			 WHERE entity_type = 'space' AND org_id = $1 AND subject_key = ANY($2)
			   AND (expires_at IS NULL OR expires_at > now())
			UNION SELECT id::text FROM member_spaces`, orgID, actor.Keys(), actor.Principal())
		if err != nil {
			return nil, fmt.Errorf("docs: space paths visibility: %w", err)
		}
		for vr.Next() {
			var id string
			if err := vr.Scan(&id); err != nil {
				vr.Close()
				return nil, err
			}
			open[id] = true
		}
		vr.Close()
		if err := vr.Err(); err != nil {
			return nil, err
		}
	}
	paths := make(map[string]string, len(nodes))
	for id := range nodes {
		var parts []string
		for cur, hops := id, 0; cur != "" && hops < 12; hops++ {
			n, ok := nodes[cur]
			if !ok {
				break
			}
			if open != nil && cur != id && !open[cur] {
				break
			}
			parts = append([]string{n.name}, parts...)
			cur = n.parent
		}
		paths[id] = strings.Join(parts, " / ")
	}
	return paths, nil
}
