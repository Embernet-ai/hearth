// Package deptmetrics is the part of a department's landing page numbers that no document query can give: hours, time off,
// training, and the daily reports waiting for approval. Task, work order and report counts come from the document queries the
// lists use (so a tile is the list it links to); this package holds the rest, each one a single read over a department and
// everything beneath it, and the people filed in them (principal_departments).
//
// Every method here only reads. Who may ask is decided by the caller (the web layer shows these numbers to a department's
// managers and to admins), and the daily reports waiting count is narrowed to the approver unless the caller is an admin.
package deptmetrics

import (
	"context"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
)

// Service reads department numbers.
type Service struct{ db *pgxpool.Pool }

// New builds the reader over the web pool.
func New(db *pgxpool.Pool) *Service { return &Service{db: db} }

// Numbers is what one department's people hold. A field the caller did not ask for is zero.
type Numbers struct {
	// People is how many people are filed in the department or beneath it.
	People int
	// HoursWeekMinutes is finished, not removed time logged in [WeekFrom, WeekTo) by those people.
	HoursWeekMinutes int
	// OutToday is people with approved time off covering the day asked about.
	OutToday int
	// TimeOffPending is requests from those people waiting for a decision.
	TimeOffPending int
	// TrainingPastDue is open course assignments whose due date has passed.
	TrainingPastDue int
	// CoursesCompleted is completed assignments.
	CoursesCompleted int
	// ReportsWaiting is the daily reports filed in the department waiting for approval, that the caller may approve.
	ReportsWaiting int
}

// Ask is one read.
type Ask struct {
	OrgID, SpaceID string
	// ViewerID and Admin decide which waiting reports count: the viewer's own to approve, or all of them for an admin.
	ViewerID string
	Admin    bool
	// Today is the day Out today is about; WeekFrom and WeekTo bound the hours (WeekTo is exclusive).
	Today            time.Time
	WeekFrom, WeekTo time.Time
}

const treeCTE = `WITH RECURSIVE tree AS (
	SELECT id FROM spaces WHERE id = $2::uuid AND org_id = $1
	UNION ALL
	SELECT c.id FROM spaces c JOIN tree t ON c.parent_id = t.id),
people AS (
	SELECT DISTINCT pd.principal_id FROM principal_departments pd
	 WHERE pd.org_id = $1 AND pd.space_id IN (SELECT id FROM tree)) `

// Read reads every number for one department.
func (s *Service) Read(ctx context.Context, a Ask) (*Numbers, error) {
	n := &Numbers{}
	day := a.Today.Format("2006-01-02")
	if err := s.db.QueryRow(ctx, treeCTE+`
		SELECT (SELECT count(*) FROM people)::int,
		       COALESCE((SELECT SUM(te.minutes) FROM time_entries te
		                  WHERE te.org_id = $1 AND te.principal_id IN (SELECT principal_id FROM people)
		                    AND te.ended_at IS NOT NULL AND te.minutes IS NOT NULL AND te.deleted_at IS NULL
		                    AND te.started_at >= $3 AND te.started_at < $4), 0)::int,
		       (SELECT count(DISTINCT r.requester_id) FROM time_off_requests r
		         WHERE r.org_id = $1 AND r.requester_id IN (SELECT principal_id FROM people)
		           AND r.status = 'approved' AND r.starts_on <= $5::date AND r.ends_on >= $5::date)::int,
		       (SELECT count(*) FROM time_off_requests r
		         WHERE r.org_id = $1 AND r.requester_id IN (SELECT principal_id FROM people)
		           AND r.status = 'pending')::int,
		       (SELECT count(*) FROM university_assignments u
		         WHERE u.org_id = $1 AND u.principal_id IN (SELECT principal_id FROM people)
		           AND u.status <> 'completed' AND u.due_at IS NOT NULL AND u.due_at < now())::int,
		       (SELECT count(*) FROM university_assignments u
		         WHERE u.org_id = $1 AND u.principal_id IN (SELECT principal_id FROM people)
		           AND u.status = 'completed')::int,
		       (SELECT count(*) FROM report_approvals ra JOIN documents d ON d.id = ra.doc_id AND d.deleted_at IS NULL
		         WHERE ra.org_id = $1 AND ra.status = 'submitted' AND d.space_id IN (SELECT id FROM tree)
		           AND ($6 OR ra.approver_id = $7::uuid))::int`,
		a.OrgID, a.SpaceID, a.WeekFrom, a.WeekTo, day, a.Admin, a.ViewerID,
	).Scan(&n.People, &n.HoursWeekMinutes, &n.OutToday, &n.TimeOffPending,
		&n.TrainingPastDue, &n.CoursesCompleted, &n.ReportsWaiting); err != nil {
		return nil, fmt.Errorf("deptmetrics: read: %w", err)
	}
	return n, nil
}

// Manages reports whether the person manages the department or any department above it. A manager of Executive manages
// the departments inside it.
func (s *Service) Manages(ctx context.Context, orgID, spaceID, principalID string) (bool, error) {
	var ok bool
	err := s.db.QueryRow(ctx, `
		WITH RECURSIVE up AS (
			SELECT id, parent_id FROM spaces WHERE id = $2::uuid AND org_id = $1
			UNION ALL
			SELECT p.id, p.parent_id FROM spaces p JOIN up ON p.id = up.parent_id)
		SELECT EXISTS (SELECT 1 FROM space_managers m WHERE m.principal_id = $3::uuid AND m.space_id IN (SELECT id FROM up))`,
		orgID, spaceID, principalID).Scan(&ok)
	if err != nil {
		return false, fmt.Errorf("deptmetrics: manages: %w", err)
	}
	return ok, nil
}

// Names is the department's name and its parent's, which decide which tiles it gets. A person who belongs to Finance and not
// to Executive still reads Finance as a child of Executive: the parent's name is never shown to them, only used to pick the tiles.
func (s *Service) Names(ctx context.Context, orgID, spaceID string) (name, parent string, err error) {
	err = s.db.QueryRow(ctx, `
		SELECT sp.name, COALESCE((SELECT p.name FROM spaces p WHERE p.id = sp.parent_id), '')
		  FROM spaces sp WHERE sp.id = $2::uuid AND sp.org_id = $1`, orgID, spaceID).Scan(&name, &parent)
	if err != nil {
		return "", "", fmt.Errorf("deptmetrics: names: %w", err)
	}
	return name, parent, nil
}
