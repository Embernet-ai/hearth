// Package university is EmberNet University's side of Hearth: who may assign training, what each person was assigned, and the
// link to the learning platform that teaches it.
//
// The platform (Frappe LMS inside EmberOps) owns the courses, lessons, video, quizzes and certificates. Hearth owns the
// assignment: a task in the person's list with a due date, so the bell, the due sweeps and The Machine work from what Hearth
// already has. Assigning enrolls the person in the course; finishing the course closes the task. Two paths carry a finish back, a
// signed message from the platform the moment it happens and a poll every few minutes that catches whatever the message missed, so a
// lost message costs minutes and never a completion.
package university

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

// signins is every address a person signs in with: from the identity provider, or a local login.
const signins = `(SELECT principal_id, lower(email::text) AS email FROM user_identities WHERE email IS NOT NULL
	UNION SELECT principal_id, lower(email::text) FROM local_credentials WHERE email IS NOT NULL)`

var (
	ErrNotAssigner = errors.New("university: only people named as assigners can assign training")
	ErrInvalid     = errors.New("university: invalid request")
)

// Status of an assignment.
const (
	StatusAssigned  = "assigned"  // the task exists; the platform has not confirmed the enrollment yet
	StatusEnrolled  = "enrolled"  // the person is enrolled and has not finished
	StatusCompleted = "completed" // finished; the task is closed
)

// Course is one course in the catalogue.
type Course struct {
	ID          string `json:"name"`
	Title       string `json:"title"`
	Description string `json:"short_introduction"`
	Lessons     int    `json:"lessons"`
}

// Progress is where one person stands in one course on the platform.
type Progress struct {
	User        string  `json:"user"`
	Course      string  `json:"course"`
	Enrolled    bool    `json:"enrolled"`
	Progress    float64 `json:"progress"`
	Completed   bool    `json:"completed"`
	Certificate string  `json:"certificate"`
	CompletedOn string  `json:"completed_on"`
}

// Platform is the learning platform.
type Platform interface {
	Courses(ctx context.Context) ([]Course, error)
	Enroll(ctx context.Context, user, course string) error
	// Unenroll takes the enrollment back when the person has done nothing in it. A non-empty reason says why it stayed.
	Unenroll(ctx context.Context, user, course string) (reason string, err error)
	Status(ctx context.Context, pairs []Pair) ([]Progress, error)
}

// Pair names a person (by the email they sign in with) and a course.
type Pair struct {
	User   string `json:"user"`
	Course string `json:"course"`
}

// CloseTask marks a person's training task done, as the one who assigned it.
type CloseTask func(ctx context.Context, orgID, assignerID, documentID string) error

// Assignment is one person's training.
type Assignment struct {
	ID          string
	OrgID       string
	PrincipalID string
	Person      string
	DocumentID  string
	Course      string
	CourseTitle string
	AssignedBy  string
	AssignedByN string
	DueAt       *time.Time
	Status      string
	EnrollError string
	EnrolledAt  *time.Time
	CompletedAt *time.Time
	Certificate string
	// Progress is the percent of the course the platform last reported, 0 to 100, and ProgressAt is when.
	Progress   float64
	ProgressAt *time.Time
	CreatedAt  time.Time
}

// Overdue is true when it is past due and not finished.
func (a Assignment) Overdue(now time.Time) bool {
	return a.Status != StatusCompleted && a.DueAt != nil && a.DueAt.Before(now)
}

// Service is the University.
type Service struct {
	db       *pgxpool.Pool
	platform Platform
	close    CloseTask
	secret   string
	log      *slog.Logger
	keep     map[string]bool
	now      func() time.Time
	// training is the required-training roster; nil until SetTraining.
	training *Training
	// filer files a finished course's certificate on the person's profile; nil until SetCertificateFiler.
	filer CertificateFiler
}

// Config builds a Service. Platform may be nil on a deployment with no learning platform; the pages then say so.
type Config struct {
	DB            *pgxpool.Pool
	Platform      Platform
	CloseTask     CloseTask
	WebhookSecret string
	// Keep are emails whose Training admin is never taken back (Patrick and Eric).
	Keep []string
	Log  *slog.Logger
}

// New builds the service.
func New(c Config) *Service {
	l := c.Log
	if l == nil {
		l = slog.Default()
	}
	keep := map[string]bool{}
	for _, e := range c.Keep {
		keep[strings.ToLower(strings.TrimSpace(e))] = true
	}
	return &Service{db: c.DB, platform: c.Platform, close: c.CloseTask, secret: c.WebhookSecret, log: l, keep: keep, now: time.Now}
}

// SetClock replaces the clock. For tests.
func (s *Service) SetClock(f func() time.Time) { s.now = f }

// Available reports whether a learning platform is connected.
func (s *Service) Available() bool { return s != nil && s.platform != nil }

// Courses lists what can be assigned.
func (s *Service) Courses(ctx context.Context) ([]Course, error) {
	if !s.Available() {
		return nil, errors.New("university: no learning platform is connected")
	}
	return s.platform.Courses(ctx)
}

// Orgs lists the real organisations (the ones with people in them, not a playground's made-up company).
func (s *Service) Orgs(ctx context.Context) ([]string, error) {
	rows, err := s.db.Query(ctx, `
		SELECT o.id::text FROM orgs o
		 WHERE o.playground_of IS NULL AND EXISTS (SELECT 1 FROM principals p WHERE p.org_id = o.id AND p.kind = 'user')
		 ORDER BY o.created_at`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []string
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			return nil, err
		}
		out = append(out, id)
	}
	return out, rows.Err()
}

// EnsureTrainingAdmins keeps Executive > HR > Training administered by Executive leadership, both ways: whoever holds a grant on the Executive area or on
// one of its sub-areas (Finance, Operations, HR) is an admin of Training, and somebody who leaves loses the admin this gave them.
//
// It only ever takes back what it gave. A grant the sync created or raised is recorded with the level the person held before; when they are no longer
// in Executive that grant goes back to that level (or goes, if they held none), and only if it is still admin. An admin somebody gave by hand is never
// recorded, so it is never touched, and nobody on the keep list (Patrick and Eric) ever loses anything. Idempotent, safe from every replica.
// It returns how many grants it changed.
func (s *Service) EnsureTrainingAdmins(ctx context.Context, orgID string) (int, error) {
	tx, err := s.db.Begin(ctx)
	if err != nil {
		return 0, err
	}
	defer func() { _ = tx.Rollback(ctx) }()

	var training string
	err = tx.QueryRow(ctx, `
		SELECT t.id::text FROM spaces t
		  JOIN spaces hr ON hr.id = t.parent_id AND lower(hr.name) = 'hr' AND hr.deleted_at IS NULL
		  JOIN spaces ex ON ex.id = hr.parent_id AND lower(ex.name) = 'executive' AND ex.deleted_at IS NULL
		 WHERE t.org_id = $1 AND lower(t.name) = 'training' AND t.deleted_at IS NULL LIMIT 1`, orgID).Scan(&training)
	if errors.Is(err, pgx.ErrNoRows) {
		return 0, nil
	}
	if err != nil {
		return 0, fmt.Errorf("university: training space: %w", err)
	}

	// Executive leadership now: a grant on the Executive area or one of its direct sub-areas, by a person who is still active.
	rows, err := tx.Query(ctx, `
		SELECT DISTINCT substring(g.subject_key from 11)::uuid::text
		  FROM spaces ex
		  JOIN spaces area ON (area.id = ex.id OR area.parent_id = ex.id) AND area.deleted_at IS NULL
		  JOIN grants g ON g.entity_type = 'space' AND g.entity_id = area.id AND g.subject_key LIKE 'principal:%'
		  JOIN principals p ON p.id = substring(g.subject_key from 11)::uuid AND p.status = 'active'
		 WHERE ex.org_id = $1 AND lower(ex.name) = 'executive' AND ex.parent_id IS NULL AND ex.deleted_at IS NULL
		   AND (g.expires_at IS NULL OR g.expires_at > now())`, orgID)
	if err != nil {
		return 0, fmt.Errorf("university: executive: %w", err)
	}
	exec := map[string]bool{}
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			rows.Close()
			return 0, err
		}
		exec[id] = true
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return 0, err
	}
	if len(exec) == 0 {
		// A read that found nobody is not a decision to take everybody's admin away.
		return 0, nil
	}
	keep, err := s.keepIDs(ctx, tx, orgID)
	if err != nil {
		return 0, err
	}

	changed := 0
	for id := range exec {
		var level *string
		err := tx.QueryRow(ctx, `SELECT level::text FROM grants WHERE entity_type = 'space' AND entity_id = $1 AND subject_key = $2`, training, "principal:"+id).Scan(&level)
		if err != nil && !errors.Is(err, pgx.ErrNoRows) {
			return 0, err
		}
		switch {
		case errors.Is(err, pgx.ErrNoRows):
			if _, err := tx.Exec(ctx, `INSERT INTO grants (id, org_id, entity_type, entity_id, subject_key, level, granted_by) VALUES (gen_random_uuid(), $1, 'space', $2, $3, 'admin', $4::uuid)`,
				orgID, training, "principal:"+id, id); err != nil {
				return 0, err
			}
			if err := s.record(ctx, tx, orgID, id, training, nil); err != nil {
				return 0, err
			}
			changed++
		case level != nil && *level != "admin":
			prev := *level
			if _, err := tx.Exec(ctx, `UPDATE grants SET level = 'admin', expires_at = NULL, via_space_id = NULL WHERE entity_type = 'space' AND entity_id = $1 AND subject_key = $2`, training, "principal:"+id); err != nil {
				return 0, err
			}
			if err := s.record(ctx, tx, orgID, id, training, &prev); err != nil {
				return 0, err
			}
			changed++
		}
		// already admin: given by hand or by an earlier pass; either way nothing to do now.
	}

	// Take back what was given to people who are no longer in Executive.
	rows, err = tx.Query(ctx, `SELECT principal_id::text, previous_level::text FROM university_training_admins WHERE org_id = $1 AND space_id = $2`, orgID, training)
	if err != nil {
		return 0, err
	}
	type given struct {
		id   string
		prev *string
	}
	var all []given
	for rows.Next() {
		var g given
		if err := rows.Scan(&g.id, &g.prev); err != nil {
			rows.Close()
			return 0, err
		}
		all = append(all, g)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return 0, err
	}
	for _, g := range all {
		if exec[g.id] {
			continue
		}
		if !keep[g.id] {
			var level string
			err := tx.QueryRow(ctx, `SELECT level::text FROM grants WHERE entity_type = 'space' AND entity_id = $1 AND subject_key = $2`, training, "principal:"+g.id).Scan(&level)
			if err == nil && level == "admin" {
				if g.prev == nil {
					_, err = tx.Exec(ctx, `DELETE FROM grants WHERE entity_type = 'space' AND entity_id = $1 AND subject_key = $2`, training, "principal:"+g.id)
				} else {
					_, err = tx.Exec(ctx, `UPDATE grants SET level = $3::access_level WHERE entity_type = 'space' AND entity_id = $1 AND subject_key = $2`, training, "principal:"+g.id, *g.prev)
				}
				if err != nil {
					return 0, err
				}
				changed++
			} else if err != nil && !errors.Is(err, pgx.ErrNoRows) {
				return 0, err
			}
		}
		// Somebody who is kept keeps the admin; somebody whose grant was changed since is left as they are. Either way the record is done with.
		if _, err := tx.Exec(ctx, `DELETE FROM university_training_admins WHERE org_id = $1 AND principal_id = $2::uuid AND space_id = $3::uuid`, orgID, g.id, training); err != nil {
			return 0, err
		}
	}
	if err := tx.Commit(ctx); err != nil {
		return 0, err
	}
	return changed, nil
}

func (s *Service) record(ctx context.Context, tx pgx.Tx, orgID, principal, space string, prev *string) error {
	_, err := tx.Exec(ctx, `INSERT INTO university_training_admins (org_id, principal_id, space_id, previous_level) VALUES ($1, $2::uuid, $3::uuid, $4::access_level) ON CONFLICT DO NOTHING`,
		orgID, principal, space, prev)
	return err
}

// keepIDs resolves the keep list (emails) to people.
func (s *Service) keepIDs(ctx context.Context, tx pgx.Tx, orgID string) (map[string]bool, error) {
	out := map[string]bool{}
	for e := range s.keep {
		rows, err := tx.Query(ctx, `SELECT DISTINCT principal_id::text FROM `+signins+` x JOIN principals p ON p.id = x.principal_id WHERE p.org_id = $1 AND x.email = $2`, orgID, e)
		if err != nil {
			return nil, err
		}
		for rows.Next() {
			var id string
			if err := rows.Scan(&id); err != nil {
				rows.Close()
				return nil, err
			}
			out[id] = true
		}
		rows.Close()
	}
	return out, nil
}

// ---- who may assign ----

// SeedAssigners makes sure the people with these emails are assigners. Run at start so Patrick, Eric and Yessid always are.
// An email nobody signed in with yet is skipped, and added next start.
func (s *Service) SeedAssigners(ctx context.Context, orgID string, emails []string) error {
	for _, e := range emails {
		e = strings.ToLower(strings.TrimSpace(e))
		if e == "" {
			continue
		}
		if _, err := s.db.Exec(ctx, `
			INSERT INTO university_assigners (org_id, principal_id)
			SELECT DISTINCT p.org_id, p.id FROM principals p
			  JOIN `+signins+` i ON i.principal_id = p.id
			 WHERE p.org_id = $1 AND p.status = 'active' AND i.email = $2
			ON CONFLICT (org_id, principal_id) DO UPDATE SET scope = 'all'`, orgID, e); err != nil {
			return fmt.Errorf("university: seed assigner %s: %w", e, err)
		}
	}
	return nil
}

// IsAssigner reports whether a person may assign training.
func (s *Service) IsAssigner(ctx context.Context, orgID, principalID string) (bool, error) {
	var ok bool
	err := s.db.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM university_assigners WHERE org_id = $1 AND principal_id = $2)`,
		orgID, principalID).Scan(&ok)
	return ok, err
}

// Person is somebody who may be assigned training or named an assigner.
type Person struct {
	ID    string
	Name  string
	Email string
}

// Assigners lists them.
func (s *Service) Assigners(ctx context.Context, orgID string) ([]Person, error) {
	return s.people(ctx, `
		SELECT p.id::text, p.display_name, COALESCE((SELECT min(i.email) FROM `+signins+` i WHERE i.principal_id = p.id), '')
		  FROM university_assigners a JOIN principals p ON p.id = a.principal_id AND p.status = 'active'
		 WHERE a.org_id = $1 ORDER BY p.display_name`, orgID)
}

// People lists everybody who can be assigned training.
func (s *Service) People(ctx context.Context, orgID string) ([]Person, error) {
	return s.people(ctx, `
		SELECT p.id::text, p.display_name, e.email
		  FROM principals p
		  JOIN LATERAL (SELECT min(i.email) AS email FROM `+signins+` i WHERE i.principal_id = p.id) e ON e.email IS NOT NULL
		 WHERE p.org_id = $1 AND p.kind = 'user' AND p.status = 'active' ORDER BY p.display_name`, orgID)
}

func (s *Service) people(ctx context.Context, q, orgID string) ([]Person, error) {
	rows, err := s.db.Query(ctx, q, orgID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Person
	for rows.Next() {
		var p Person
		if err := rows.Scan(&p.ID, &p.Name, &p.Email); err != nil {
			return nil, err
		}
		out = append(out, p)
	}
	return out, rows.Err()
}

// AddAssigner names another assigner. Only an assigner may.
func (s *Service) AddAssigner(ctx context.Context, orgID, actorID, principalID string) error {
	return s.AddAssignerScoped(ctx, orgID, actorID, principalID, ScopeAll)
}

// RemoveAssigner takes one off. Only an assigner may, and the last one stays.
func (s *Service) RemoveAssigner(ctx context.Context, orgID, actorID, principalID string) error {
	if acc, err := s.AccessOf(ctx, orgID, actorID); err != nil {
		return err
	} else if !acc.Global {
		return ErrNotAssigner
	}
	var n int
	if err := s.db.QueryRow(ctx, `SELECT count(*) FROM university_assigners WHERE org_id = $1`, orgID).Scan(&n); err != nil {
		return err
	}
	if n <= 1 {
		return fmt.Errorf("%w: the last assigner stays", ErrInvalid)
	}
	_, err := s.db.Exec(ctx, `DELETE FROM university_assigners WHERE org_id = $1 AND principal_id = $2`, orgID, principalID)
	return err
}

// ---- assigning ----

// MakeTask creates the task a person sees and returns its document id.
type MakeTask func(ctx context.Context, assigneeID string, title, body string, due *time.Time) (string, error)

// AssignInput is one assignment of one course to one or more people.
type AssignInput struct {
	OrgID       string
	AssignerID  string
	People      []string
	Course      string
	CourseTitle string
	DueAt       *time.Time
}

// Result is what happened to one person.
type Result struct {
	PersonID string
	Existing bool
	Err      error
}

// Assign gives each person the course: a task with the due date, then the enrollment. A person already holding the course open is
// left alone and reported. The enrollment is retried by Poll, so a platform that is down for a minute does not lose the assignment.
func (s *Service) Assign(ctx context.Context, in AssignInput, task MakeTask) ([]Result, error) {
	if !s.Available() {
		return nil, errors.New("university: no learning platform is connected")
	}
	acc, err := s.AccessOf(ctx, in.OrgID, in.AssignerID)
	if err != nil {
		return nil, err
	}
	if !acc.Assign {
		return nil, ErrNotAssigner
	}
	in.Course = strings.TrimSpace(in.Course)
	if in.Course == "" || len(in.People) == 0 {
		return nil, fmt.Errorf("%w: choose a course and at least one person", ErrInvalid)
	}
	if in.CourseTitle == "" {
		in.CourseTitle = in.Course
	}
	var out []Result
	for _, pid := range in.People {
		if !acc.Covers(in.AssignerID, pid) {
			out = append(out, Result{PersonID: pid, Err: ErrOutOfScope})
			continue
		}
		out = append(out, s.assignOne(ctx, in, pid, task))
	}
	return out, nil
}

func (s *Service) assignOne(ctx context.Context, in AssignInput, personID string, task MakeTask) Result {
	r := Result{PersonID: personID}
	var open string
	err := s.db.QueryRow(ctx, `SELECT id::text FROM university_assignments WHERE org_id = $1 AND principal_id = $2 AND course = $3 AND status <> 'completed'`,
		in.OrgID, personID, in.Course).Scan(&open)
	if err == nil {
		r.Existing = true
		return r
	}
	if !errors.Is(err, pgx.ErrNoRows) {
		r.Err = err
		return r
	}
	title := "Training: " + in.CourseTitle
	body := "You have been assigned the course **" + in.CourseTitle + "** in EmberNet University. Open it from the University page and work through the lessons; this task closes itself when you finish."
	docID, err := task(ctx, personID, title, body, in.DueAt)
	if err != nil {
		r.Err = fmt.Errorf("make the task: %w", err)
		return r
	}
	id := uuid.NewString()
	if _, err := s.db.Exec(ctx, `
		INSERT INTO university_assignments (id, org_id, principal_id, document_id, course, course_title, assigned_by, due_at)
		VALUES ($1,$2,$3,NULLIF($4,'')::uuid,$5,$6,$7,$8)`,
		id, in.OrgID, personID, docID, in.Course, in.CourseTitle, in.AssignerID, in.DueAt); err != nil {
		r.Err = err
		return r
	}
	if err := s.enroll(ctx, in.OrgID, id, personID, in.Course); err != nil {
		s.log.WarnContext(ctx, "university: enrollment waits for the next poll", "assignment", id, "error", err)
	}
	return r
}

// Reschedule moves the due date of a person's open assignment of a course. Only an assigner may. It changes the assignment's due_at, then calls move
// to change the Training task's due date as that assigner (the task's own history names who moved it), then calls note so the person is told in their
// Alerts. A person with no open assignment of the course, or a date already set, is reported and left alone. due must be set.
func (s *Service) Reschedule(ctx context.Context, orgID, assignerID, personID, course string, due *time.Time,
	move func(ctx context.Context, documentID string, due *time.Time) error,
	note func(ctx context.Context, assignmentID, courseTitle string, due *time.Time) error) (changed bool, err error) {
	if ok, err := s.IsAssigner(ctx, orgID, assignerID); err != nil {
		return false, err
	} else if !ok {
		return false, ErrNotAssigner
	}
	if due == nil || strings.TrimSpace(course) == "" {
		return false, fmt.Errorf("%w: a course and a due date are required", ErrInvalid)
	}
	var id, doc, title string
	var cur *time.Time
	err = s.db.QueryRow(ctx, `SELECT id::text, COALESCE(document_id::text, ''), course_title, due_at FROM university_assignments
		WHERE org_id = $1 AND principal_id = $2 AND course = $3 AND status <> 'completed' ORDER BY created_at DESC LIMIT 1`,
		orgID, personID, course).Scan(&id, &doc, &title, &cur)
	if errors.Is(err, pgx.ErrNoRows) {
		return false, fmt.Errorf("%w: that person has no open assignment of %s", ErrInvalid, course)
	}
	if err != nil {
		return false, err
	}
	if cur != nil && cur.Equal(*due) {
		return false, nil
	}
	if _, err := s.db.Exec(ctx, `UPDATE university_assignments SET due_at = $2 WHERE id = $1`, id, due); err != nil {
		return false, err
	}
	if doc != "" && move != nil {
		if err := move(ctx, doc, due); err != nil {
			return true, fmt.Errorf("the assignment moved but its task did not: %w", err)
		}
	}
	if note != nil {
		if err := note(ctx, id, title, due); err != nil {
			return true, fmt.Errorf("the assignment and task moved but the person was not told: %w", err)
		}
	}
	return true, nil
}

// Unassign takes back a person's open assignment of a course: the assignment row goes, and the id of its Training task is returned so the caller
// can archive it. Only an assigner may. A person with no open assignment of the course is reported and left alone. A finished course is never
// touched. The learning platform's enrollment is taken back first, and only when the person has done nothing in it: work already done keeps the assignment too.
func (s *Service) Unassign(ctx context.Context, orgID, assignerID, personID, course string) (document string, err error) {
	if ok, err := s.IsAssigner(ctx, orgID, assignerID); err != nil {
		return "", err
	} else if !ok {
		return "", ErrNotAssigner
	}
	if s.platform != nil {
		var email, reason string
		if err := s.db.QueryRow(ctx, `SELECT 1 FROM university_assignments WHERE org_id = $1 AND principal_id = $2 AND course = $3 AND status <> 'completed'`, orgID, personID, course).Scan(new(int)); err != nil {
			if errors.Is(err, pgx.ErrNoRows) {
				return "", fmt.Errorf("%w: that person has no open assignment of %s", ErrInvalid, course)
			}
			return "", err
		}
		if email, err = s.emailOf(ctx, personID); err != nil {
			return "", err
		}
		if reason, err = s.platform.Unenroll(ctx, email, course); err != nil {
			return "", err
		}
		if reason != "" && reason != "not enrolled" {
			return "", fmt.Errorf("%w: %s", ErrInvalid, reason)
		}
	}
	err = s.db.QueryRow(ctx, `DELETE FROM university_assignments WHERE org_id = $1 AND principal_id = $2 AND course = $3 AND status <> 'completed'
		RETURNING COALESCE(document_id::text, '')`, orgID, personID, course).Scan(&document)
	if errors.Is(err, pgx.ErrNoRows) {
		return "", fmt.Errorf("%w: that person has no open assignment of %s", ErrInvalid, course)
	}
	return document, err
}

// enroll enrolls the person on the platform and records the result either way.
func (s *Service) enroll(ctx context.Context, orgID, assignmentID, personID, course string) error {
	email, err := s.emailOf(ctx, personID)
	if err == nil {
		err = s.platform.Enroll(ctx, email, course)
	}
	if err != nil {
		_, _ = s.db.Exec(ctx, `UPDATE university_assignments SET enroll_error = $2 WHERE id = $1`, assignmentID, trunc(err.Error(), 300))
		return err
	}
	_, err = s.db.Exec(ctx, `UPDATE university_assignments SET status = 'enrolled', enrolled_at = now(), enroll_error = '' WHERE id = $1 AND status = 'assigned'`, assignmentID)
	return err
}

func (s *Service) emailOf(ctx context.Context, personID string) (string, error) {
	var e string
	err := s.db.QueryRow(ctx, `SELECT COALESCE(min(email), '') FROM `+signins+` x WHERE principal_id = $1`, personID).Scan(&e)
	if err == nil && e == "" {
		err = errors.New("this person has no sign-in email, so the platform cannot know them")
	}
	return e, err
}

func trunc(s string, n int) string {
	if len(s) > n {
		return s[:n]
	}
	return s
}

// ---- finishing ----

// Complete records that a person finished a course and closes their task. Called by the signed message and by Poll; finishing twice
// is harmless. email is what the person signs in with.
func (s *Service) Complete(ctx context.Context, email, course, certificate string, completedOn time.Time) (int, error) {
	if certificate != "" {
		// A person finished first and the certificate came after: it is recorded on the finished assignment and filed.
		late, err := s.db.Query(ctx, `
			UPDATE university_assignments a SET certificate = $3
			 WHERE a.course = $1 AND a.status = 'completed' AND a.certificate = ''
			   AND EXISTS (SELECT 1 FROM `+signins+` i WHERE i.principal_id = a.principal_id AND i.email = lower($2))
			RETURNING a.id::text`, course, email, certificate)
		if err != nil {
			return 0, err
		}
		var ids []string
		for late.Next() {
			var id string
			if err := late.Scan(&id); err != nil {
				late.Close()
				return 0, err
			}
			ids = append(ids, id)
		}
		late.Close()
		for _, id := range ids {
			if err := s.fileCertificate(ctx, id); err != nil {
				s.log.WarnContext(ctx, "university: could not file the certificate", "assignment", id, "error", err)
			}
		}
	}
	rows, err := s.db.Query(ctx, `
		SELECT a.id::text, a.org_id::text, a.assigned_by::text, COALESCE(a.document_id::text, '')
		  FROM university_assignments a
		 WHERE a.course = $1 AND a.status <> 'completed'
		   AND EXISTS (SELECT 1 FROM `+signins+` i WHERE i.principal_id = a.principal_id AND i.email = lower($2))`, course, email)
	if err != nil {
		return 0, err
	}
	type open struct{ id, org, by, doc string }
	var list []open
	for rows.Next() {
		var o open
		if err := rows.Scan(&o.id, &o.org, &o.by, &o.doc); err != nil {
			rows.Close()
			return 0, err
		}
		list = append(list, o)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return 0, err
	}
	n := 0
	for _, o := range list {
		if _, err := s.db.Exec(ctx, `UPDATE university_assignments SET status = 'completed', completed_at = $2, certificate = $3, progress = 100, progress_at = now() WHERE id = $1 AND status <> 'completed'`,
			o.id, completedOn, certificate); err != nil {
			return n, err
		}
		if o.doc != "" && s.close != nil {
			if err := s.close(ctx, o.org, o.by, o.doc); err != nil {
				// The finish is recorded; the task close is retried by the next poll through Reconcile.
				s.log.WarnContext(ctx, "university: could not close the task", "assignment", o.id, "error", err)
			}
		}
		if certificate != "" {
			if err := s.fileCertificate(ctx, o.id); err != nil {
				// The finish is recorded; the next poll files the certificate through fileCertificates.
				s.log.WarnContext(ctx, "university: could not file the certificate", "assignment", o.id, "error", err)
			}
		}
		n++
	}
	return n, nil
}

// Poll is the sweep. It retries enrollments that did not go through, then asks the platform about everybody still working and
// completes whoever has finished. Safe to run from every replica.
func (s *Service) Poll(ctx context.Context) error {
	if !s.Available() {
		return nil
	}
	defer s.fileCertificates(ctx) // retries any finished course whose certificate is not on the profile yet
	rows, err := s.db.Query(ctx, `
		SELECT a.id::text, a.org_id::text, a.principal_id::text, a.course, a.status,
		       COALESCE((SELECT min(i.email) FROM `+signins+` i WHERE i.principal_id = a.principal_id), '')
		  FROM university_assignments a WHERE a.status <> 'completed' ORDER BY a.created_at LIMIT 2000`)
	if err != nil {
		return err
	}
	type row struct{ id, org, person, course, status, email string }
	var list []row
	for rows.Next() {
		var r row
		if err := rows.Scan(&r.id, &r.org, &r.person, &r.course, &r.status, &r.email); err != nil {
			rows.Close()
			return err
		}
		list = append(list, r)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return err
	}
	var pairs []Pair
	for _, r := range list {
		if r.email == "" {
			continue
		}
		if r.status == StatusAssigned {
			if err := s.enroll(ctx, r.org, r.id, r.person, r.course); err != nil {
				continue
			}
		}
		pairs = append(pairs, Pair{User: r.email, Course: r.course})
	}
	if len(pairs) == 0 {
		return nil
	}
	got, err := s.platform.Status(ctx, pairs)
	if err != nil {
		return err
	}
	s.recordProgress(ctx, got)
	for _, p := range got {
		if !p.Completed {
			continue
		}
		on := s.now()
		if t, err := time.Parse("2006-01-02", p.CompletedOn); err == nil {
			on = t
		}
		if _, err := s.Complete(ctx, p.User, p.Course, p.Certificate, on); err != nil {
			s.log.WarnContext(ctx, "university: complete", "user", p.User, "course", p.Course, "error", err)
		}
	}
	return nil
}

// ---- reading ----

// ForPerson lists one person's assignments, newest first.
func (s *Service) ForPerson(ctx context.Context, orgID, personID string) ([]Assignment, error) {
	return s.list(ctx, `WHERE a.org_id = $1 AND a.principal_id = $2`, orgID, personID)
}

// Everyone lists every assignment, for the people who assign.
func (s *Service) Everyone(ctx context.Context, orgID string) ([]Assignment, error) {
	return s.list(ctx, `WHERE a.org_id = $1`, orgID)
}

func (s *Service) list(ctx context.Context, where string, args ...any) ([]Assignment, error) {
	rows, err := s.db.Query(ctx, `
		SELECT a.id::text, a.org_id::text, a.principal_id::text, p.display_name, COALESCE(a.document_id::text,''), a.course, a.course_title,
		       a.assigned_by::text, b.display_name, a.due_at, a.status, a.enroll_error, a.enrolled_at, a.completed_at, a.certificate, a.progress, a.progress_at, a.created_at
		  FROM university_assignments a
		  JOIN principals p ON p.id = a.principal_id JOIN principals b ON b.id = a.assigned_by `+where+`
		 ORDER BY (a.status = 'completed'), a.due_at NULLS LAST, a.created_at DESC LIMIT 1000`, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Assignment
	for rows.Next() {
		var a Assignment
		if err := rows.Scan(&a.ID, &a.OrgID, &a.PrincipalID, &a.Person, &a.DocumentID, &a.Course, &a.CourseTitle, &a.AssignedBy, &a.AssignedByN,
			&a.DueAt, &a.Status, &a.EnrollError, &a.EnrolledAt, &a.CompletedAt, &a.Certificate, &a.Progress, &a.ProgressAt, &a.CreatedAt); err != nil {
			return nil, err
		}
		out = append(out, a)
	}
	return out, rows.Err()
}

// recordProgress writes the percent the platform reported onto each open assignment it was about.
func (s *Service) recordProgress(ctx context.Context, got []Progress) {
	for _, p := range got {
		if p.Completed {
			continue
		}
		pct := min(max(p.Progress, 0), 100)
		if _, err := s.db.Exec(ctx, `
			UPDATE university_assignments a SET progress = $3, progress_at = now()
			 WHERE a.course = $2 AND a.status <> 'completed'
			   AND EXISTS (SELECT 1 FROM `+signins+` i WHERE i.principal_id = a.principal_id AND i.email = lower($1))`, p.User, p.Course, pct); err != nil {
			s.log.WarnContext(ctx, "university: record progress", "user", p.User, "course", p.Course, "error", err)
		}
	}
}

// RefreshPerson asks the platform where one person stands on what they still have open and records it, so the screen they are looking at is
// current to the minute and not to the last poll. It never fails the page: a platform that is slow or down leaves what Poll last wrote.
func (s *Service) RefreshPerson(ctx context.Context, orgID, personID string) {
	if !s.Available() {
		return
	}
	email, err := s.emailOf(ctx, personID)
	if err != nil {
		return
	}
	rows, err := s.db.Query(ctx, `SELECT course FROM university_assignments WHERE org_id = $1 AND principal_id = $2 AND status = 'enrolled'`, orgID, personID)
	if err != nil {
		return
	}
	var pairs []Pair
	for rows.Next() {
		var c string
		if rows.Scan(&c) == nil {
			pairs = append(pairs, Pair{User: email, Course: c})
		}
	}
	rows.Close()
	if len(pairs) == 0 {
		return
	}
	got, err := s.platform.Status(ctx, pairs)
	if err != nil {
		return
	}
	s.recordProgress(ctx, got)
	for _, p := range got {
		if !p.Completed {
			continue
		}
		on := s.now()
		if t, err := time.Parse("2006-01-02", p.CompletedOn); err == nil {
			on = t
		}
		if _, err := s.Complete(ctx, p.User, p.Course, p.Certificate, on); err != nil {
			s.log.WarnContext(ctx, "university: complete", "user", p.User, "course", p.Course, "error", err)
		}
	}
}
