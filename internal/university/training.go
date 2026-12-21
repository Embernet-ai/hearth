package university

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/Embernet-ai/hearth/internal/core"
	"github.com/Embernet-ai/hearth/internal/notify"
)

// RequiredCourse is the security training every staff member owes (NIST SP 800-171 3.2.1 to 3.2.3), and RequiredTitle is how it reads in
// an Alert. Staff who finish it are never reminded; staff who have not hear from Hearth every day at noon until they do.
const (
	RequiredCourse = "security-awareness-and-cui-handling"
	RequiredTitle  = "Security Awareness and CUI Handling"
)

// RosterHeadline opens the noon roster post, in Patrick's words.
const RosterHeadline = "\"The following are not Hard Targets. Fix yourselves. Complete the CyberSecurity Training it is Mandatory.\"\n- Patrick Ryan, CTO"

// Congratulation is the message that goes out when somebody finishes the required training, word for word.
func Congratulation(fullName string) string {
	return fullName + " is a Hard Target\u2122. Congratulations on completing the training. Red Team approved. Patrick thanks you personally for completing this arduous task."
}

// Alerter writes an Alert (a notification) for a person. The notify service is one.
type Alerter interface {
	Deliver(ctx context.Context, d notify.Delivery) (bool, error)
}

// Training wires the required-training roster: who gets the Alerts, where the public course address is, and how a message reaches The Machine's
// channel. Without it the University still assigns and tracks, and the roster stays quiet.
type Training struct {
	Alerts Alerter
	// CourseURL is the course's address in the browser, or empty when the public address is not set.
	CourseURL string
	// Say posts one message in The Machine's channel as the system.
	Say func(ctx context.Context, orgID, body string) error
}

// SetTraining turns the required-training roster on.
func (s *Service) SetTraining(t Training) { s.training = &t }

// Owing is one staff member and where they stand in the required course.
type Owing struct {
	ID     string `json:"id"`
	Name   string `json:"name"`
	Handle string `json:"handle"`
	Email  string `json:"email"`
}

// state is who counts as staff and which of them have finished.
type state struct {
	staff []Owing
	done  map[string]bool // by principal id
}

// staff lists the people the required course is owed by: active people, not guests or contractors, not automation accounts, with a sign-in
// address the platform can know them by. A suspended account and a service login are never named, so never pinged.
func (s *Service) staff(ctx context.Context, orgID string) ([]Owing, error) {
	rows, err := s.db.Query(ctx, `
		SELECT p.id::text, COALESCE(NULLIF(p.display_name, ''), p.handle::text, ''), COALESCE(p.handle::text, ''), min(i.email)
		  FROM principals p JOIN `+signins+` i ON i.principal_id = p.id
		 WHERE p.org_id = $1 AND p.kind = 'user' AND p.status = 'active' AND NOT p.guest AND NOT p.contractor AND NOT p.automation
		 GROUP BY p.id
		 HAVING bool_and(i.email !~ '^(account|proof)\+') -- proof accounts (account+...@, proof+...@) are never staff: never owed, never pinged
		 ORDER BY 2, 1`, orgID)
	if err != nil {
		return nil, fmt.Errorf("university: staff: %w", err)
	}
	defer rows.Close()
	var out []Owing
	for rows.Next() {
		var o Owing
		if err := rows.Scan(&o.ID, &o.Name, &o.Handle, &o.Email); err != nil {
			return nil, err
		}
		out = append(out, o)
	}
	return out, rows.Err()
}

// evaluate reads the platform for every staff member and says who has finished. Finished is final: what Hearth has already recorded counts as
// well as what the platform says now, so a platform that answers wrongly one day can never put a finished person back on the list.
func (s *Service) evaluate(ctx context.Context, orgID string) (*state, map[string]string, error) {
	staff, err := s.staff(ctx, orgID)
	if err != nil {
		return nil, nil, err
	}
	pairs := make([]Pair, 0, len(staff))
	byEmail := map[string]string{}
	for _, o := range staff {
		pairs = append(pairs, Pair{User: o.Email, Course: RequiredCourse})
		byEmail[strings.ToLower(o.Email)] = o.ID
	}
	st := &state{staff: staff, done: map[string]bool{}}
	on := map[string]string{}
	if len(pairs) > 0 {
		got, err := s.platform.Status(ctx, pairs)
		if err != nil {
			return nil, nil, err
		}
		for _, p := range got {
			if id, ok := byEmail[strings.ToLower(p.User)]; ok && p.Course == RequiredCourse && p.Completed {
				st.done[id] = true
				on[id] = p.CompletedOn
			}
		}
	}
	rows, err := s.db.Query(ctx, `SELECT principal_id::text FROM training_completions WHERE org_id = $1 AND course = $2`, orgID, RequiredCourse)
	if err != nil {
		return nil, nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			return nil, nil, err
		}
		st.done[id] = true
	}
	return st, on, rows.Err()
}

// SweepTraining records who has finished the required course and congratulates each person once. The first time Hearth looks at the course for an
// org, everyone who has already finished is the baseline and is never congratulated, so shipping this says nothing about the people who were done
// before. After that, a person is congratulated the first time they are seen finished, and the record makes it once: a second sweep, a second
// replica or a restart finds the row and does nothing. Safe from every replica.
func (s *Service) SweepTraining(ctx context.Context, orgID string) error {
	if !s.Available() || s.training == nil {
		return nil
	}
	st, on, err := s.evaluate(ctx, orgID)
	if err != nil {
		return err
	}
	tx, err := s.db.Begin(ctx)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback(ctx) }()
	tag, err := tx.Exec(ctx, `INSERT INTO training_watch (org_id, course) VALUES ($1, $2) ON CONFLICT DO NOTHING`, orgID, RequiredCourse)
	if err != nil {
		return err
	}
	baseline := tag.RowsAffected() == 1
	for _, o := range st.staff {
		if !st.done[o.ID] {
			continue
		}
		var when any
		if t, err := time.Parse("2006-01-02", on[o.ID]); err == nil {
			when = t
		}
		if _, err := tx.Exec(ctx, `
			INSERT INTO training_completions (org_id, principal_id, course, completed_on, baseline) VALUES ($1, $2, $3, $4, $5)
			ON CONFLICT DO NOTHING`, orgID, o.ID, RequiredCourse, when, baseline); err != nil {
			return err
		}
	}
	if err := tx.Commit(ctx); err != nil {
		return err
	}

	// Everyone recorded as finished after the baseline and not yet congratulated, which also retries a sweep that stopped half way.
	rows, err := s.db.Query(ctx, `
		SELECT c.principal_id::text, COALESCE(NULLIF(p.display_name, ''), p.handle::text, '')
		  FROM training_completions c JOIN principals p ON p.id = c.principal_id
		 WHERE c.org_id = $1 AND c.course = $2 AND NOT c.baseline AND c.announced_at IS NULL ORDER BY c.seen_at`, orgID, RequiredCourse)
	if err != nil {
		return err
	}
	var todo []Owing
	for rows.Next() {
		var o Owing
		if err := rows.Scan(&o.ID, &o.Name); err != nil {
			rows.Close()
			return err
		}
		todo = append(todo, o)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return err
	}
	var first error
	for _, o := range todo {
		if err := s.congratulate(ctx, orgID, o); err != nil && first == nil {
			first = err
		}
	}
	return first
}

// congratulate tells the person in their Alerts and the company in The Machine's channel, once.
func (s *Service) congratulate(ctx context.Context, orgID string, o Owing) error {
	msg := Congratulation(o.Name)
	// The Alert is idempotent on its own key, so it is safe to retry; the claim below makes the channel post happen once.
	if _, err := s.training.Alerts.Deliver(ctx, notify.Delivery{
		OrgID: orgID, PrincipalID: o.ID, Reason: notify.ReasonTraining, Ref: core.Ref{Type: core.EntityTraining, ID: o.ID},
		Title: msg, DedupeKey: "training-done:" + RequiredCourse + ":" + o.ID,
	}); err != nil {
		return err
	}
	tag, err := s.db.Exec(ctx, `UPDATE training_completions SET announced_at = now() WHERE org_id = $1 AND principal_id = $2 AND course = $3 AND announced_at IS NULL`,
		orgID, o.ID, RequiredCourse)
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 || s.training.Say == nil {
		return nil
	}
	return s.training.Say(ctx, orgID, msg)
}

// SweepAllTraining is SweepTraining for every real org.
func (s *Service) SweepAllTraining(ctx context.Context) error {
	orgs, err := s.Orgs(ctx)
	if err != nil {
		return err
	}
	var first error
	for _, o := range orgs {
		if err := s.SweepTraining(ctx, o); err != nil {
			s.log.WarnContext(ctx, "university: training sweep", "org", o, "error", err)
			if first == nil {
				first = err
			}
		}
	}
	return first
}

// DailyRoster is the noon run. It brings the finishes up to date, tells every person who still owes the course so in their Alerts (with the course
// link), records the day's roster for good, and answers with the message for The Machine's channel, empty when nobody owes it. People who have
// finished are never in it, so they are never pinged. Running it twice in a day alerts nobody twice and keeps one snapshot.
func (s *Service) DailyRoster(ctx context.Context, orgID string, day time.Time) (string, error) {
	if !s.Available() || s.training == nil {
		return "", nil
	}
	if err := s.SweepTraining(ctx, orgID); err != nil {
		return "", err
	}
	st, _, err := s.evaluate(ctx, orgID)
	if err != nil {
		return "", err
	}
	var owing []Owing
	for _, o := range st.staff {
		if !st.done[o.ID] {
			owing = append(owing, o)
		}
	}
	d := day.Format("2006-01-02")
	link := ""
	if s.training.CourseURL != "" {
		link = "Open the course: " + s.training.CourseURL
	}
	for _, o := range owing {
		if _, err := s.training.Alerts.Deliver(ctx, notify.Delivery{
			OrgID: orgID, PrincipalID: o.ID, Reason: notify.ReasonTraining, Ref: core.Ref{Type: core.EntityTraining, ID: o.ID},
			Title:     "Your cybersecurity training is still open. Please finish " + RequiredTitle + " today.",
			Excerpt:   link,
			DedupeKey: "training-nag:" + RequiredCourse + ":" + d,
		}); err != nil {
			return "", err
		}
	}
	people := owing
	if people == nil {
		people = []Owing{}
	}
	b, err := json.Marshal(people)
	if err != nil {
		return "", err
	}
	if _, err := s.db.Exec(ctx, `
		INSERT INTO training_snapshots (org_id, course, day, total, completed, owed, people) VALUES ($1, $2, $3::date, $4, $5, $6, $7)
		ON CONFLICT (org_id, course, day) DO UPDATE SET total = $4, completed = $5, owed = $6, people = $7, taken_at = now()`,
		orgID, RequiredCourse, d, len(st.staff), len(st.staff)-len(owing), len(owing), b); err != nil {
		return "", fmt.Errorf("university: roster snapshot: %w", err)
	}
	return ComposeRoster(day, len(st.staff), owing, s.training.CourseURL), nil
}

// ComposeRoster is the noon record in the channel: the day, the counts, and a line per person who still owes the course. It is empty when nobody does.
func ComposeRoster(day time.Time, total int, owing []Owing, courseURL string) string {
	if len(owing) == 0 {
		return ""
	}
	var b strings.Builder
	b.WriteString(RosterHeadline + "\n\n")
	b.WriteString("Security training roster, " + day.Format("Monday 2 Jan") + ". " + strconv.Itoa(len(owing)) + " of " + strconv.Itoa(total) +
		" staff still owe " + RequiredTitle + ".")
	for _, o := range owing {
		b.WriteString("\n" + o.Name)
	}
	if courseURL != "" {
		b.WriteString("\nOpen the course: " + courseURL)
	}
	return b.String()
}

// Roster is one noon record.
type Roster struct {
	Day       string  `json:"day"`
	Total     int     `json:"total"`
	Completed int     `json:"completed"`
	Owed      int     `json:"owed"`
	People    []Owing `json:"people"`
}

// RosterHistory lists the noon records, newest first.
func (s *Service) RosterHistory(ctx context.Context, orgID string, limit int) ([]Roster, error) {
	if limit <= 0 || limit > 400 {
		limit = 90
	}
	rows, err := s.db.Query(ctx, `
		SELECT day::text, total, completed, owed, people FROM training_snapshots WHERE org_id = $1 AND course = $2 ORDER BY day DESC LIMIT $3`,
		orgID, RequiredCourse, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Roster
	for rows.Next() {
		var r Roster
		var raw []byte
		if err := rows.Scan(&r.Day, &r.Total, &r.Completed, &r.Owed, &raw); err != nil {
			return nil, err
		}
		if err := json.Unmarshal(raw, &r.People); err != nil {
			return nil, errors.New("university: roster people unreadable")
		}
		out = append(out, r)
	}
	return out, rows.Err()
}
