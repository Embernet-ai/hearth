package machine

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/Embernet-ai/hearth/internal/audit"
	"github.com/Embernet-ai/hearth/internal/calendar"
)

// catchUp is how long after its time a job may still fire. A replica that was down at 08:00 and is back at 08:40 still says
// its piece; one that comes back at 15:00 lets the day go rather than name people in the afternoon for a morning post.
const catchUp = 6 * time.Hour

// retryAfter is how long a claimed run that never finished waits before the next tick takes it over.
const retryAfter = 5 * time.Minute

// Tick runs every job that is due at now, in every org, and says how many it ran. Each job runs at most once a day: the run
// row is claimed first, so a second replica, a restart or the next minute's tick finds it taken.
func (s *Service) Tick(ctx context.Context, now time.Time) (int, error) {
	orgs, err := s.orgs(ctx)
	if err != nil {
		return 0, err
	}
	ran := 0
	var first error
	for _, o := range orgs {
		n, err := s.TickOrg(ctx, o, now)
		ran += n
		if err != nil && first == nil {
			first = err
		}
	}
	return ran, first
}

// TickOrg is Tick for one org.
func (s *Service) TickOrg(ctx context.Context, orgID string, now time.Time) (int, error) {
	st, err := s.GetSettings(ctx, orgID)
	if err != nil {
		return 0, err
	}
	if !st.Enabled {
		return 0, nil
	}
	loc, err := time.LoadLocation(st.Timezone)
	if err != nil {
		loc = mustZone(DefaultZone)
	}
	jobs, err := s.Jobs(ctx, orgID, false)
	if err != nil {
		return 0, err
	}
	local := now.In(loc)
	today := dayOf(local)
	ran := 0
	for _, j := range jobs {
		if !j.Enabled || !fires(j.Days, today) {
			continue
		}
		at, err := time.ParseInLocation("15:04", j.RunAt, loc)
		if err != nil {
			continue
		}
		due := time.Date(today.Year(), today.Month(), today.Day(), at.Hour(), at.Minute(), 0, 0, loc)
		if local.Before(due) || local.After(due.Add(catchUp)) {
			continue
		}
		did, err := s.runJob(ctx, orgID, j, today, loc)
		if err != nil {
			s.log.WarnContext(ctx, "machine: job failed", "job", j.Name, "day", today.Format("2006-01-02"), "error", err)
			continue
		}
		if did {
			ran++
		}
	}
	return ran, nil
}

// dayOf is the calendar date of t as a UTC midnight, so dates compare and format without a zone in the way.
func dayOf(t time.Time) time.Time {
	return time.Date(t.Year(), t.Month(), t.Day(), 0, 0, 0, 0, time.UTC)
}

func mustZone(name string) *time.Location {
	loc, err := time.LoadLocation(name)
	if err != nil {
		return time.UTC
	}
	return loc
}

func fires(days []int, day time.Time) bool {
	for _, d := range days {
		if d == int(day.Weekday()) {
			return true
		}
	}
	return false
}

// CoveredDays are the days a morning's check looks back over: from the last morning the job fired to the day before this one.
// A job firing Monday to Friday covers one day on Tuesday to Friday, and on Monday covers Friday, Saturday and Sunday. Which
// of those anybody is chased for is decided per person by Missing.
func CoveredDays(days []int, fireDay time.Time) []time.Time {
	fireDay = dayOf(fireDay)
	prev := fireDay.AddDate(0, 0, -1)
	for i := 1; i <= 7; i++ {
		if fires(days, fireDay.AddDate(0, 0, -i)) {
			prev = fireDay.AddDate(0, 0, -i)
			break
		}
	}
	var out []time.Time
	for d := prev; d.Before(fireDay); d = d.AddDate(0, 0, 1) {
		out = append(out, d)
	}
	return out
}

// runJob claims today's run of a job and does it. It says whether this call did the work.
func (s *Service) runJob(ctx context.Context, orgID string, j *Job, today time.Time, loc *time.Location) (bool, error) {
	day := today.Format("2006-01-02")
	var claimed string
	err := s.db.QueryRow(ctx, `
		INSERT INTO machine_runs (job_id, run_day, org_id) VALUES ($1, $2::date, $3)
		ON CONFLICT (job_id, run_day) DO UPDATE SET claimed_at = now()
		 WHERE machine_runs.status = 'started' AND machine_runs.claimed_at < now() - make_interval(secs => $4::double precision)
		RETURNING status`, j.ID, day, orgID, retryAfter.Seconds()).Scan(&claimed)
	if err != nil {
		// Nothing returned: it ran today already, or another replica holds it.
		return false, nil
	}

	switch j.Kind {
	case KindPrompt:
		if _, err := s.db.Exec(ctx, `
			UPDATE machine_runs SET status = 'pending', prompt = $3 WHERE job_id = $1 AND run_day = $2::date`, j.ID, day, j.Body); err != nil {
			return false, fmt.Errorf("machine: hand over the prompt: %w", err)
		}
		return true, audit.Record(ctx, s.db, audit.Entry{OrgID: orgID, Action: audit.ActionMachineScheduledPost,
			EntityType: "machine_job", EntityID: j.ID, After: map[string]any{"job": j.Name, "day": day, "pending_prompt": true}})

	case KindPost, KindDailyReports, KindTrainingOverdue, KindTrainingRoster:
		body := j.Body
		switch j.Kind {
		case KindDailyReports:
			var err error
			if body, err = s.dailyReportsPost(ctx, orgID, j, today, loc); err != nil {
				return false, err
			}
		case KindTrainingOverdue:
			var err error
			if body, err = s.trainingOverduePost(ctx, orgID, today); err != nil {
				return false, err
			}
		}
		if j.Kind == KindTrainingRoster {
			if s.trainer == nil {
				body = ""
			} else {
				var err error
				if body, err = s.trainer.DailyRoster(ctx, orgID, today); err != nil {
					return false, err
				}
			}
		}
		if (j.Kind == KindTrainingOverdue || j.Kind == KindTrainingRoster) && body == "" {
			// Nobody is late (or owes the course), so there is nothing to say: the day's run is recorded and the channel stays quiet.
			_, err := s.db.Exec(ctx, `UPDATE machine_runs SET status = 'done', finished_at = now() WHERE job_id = $1 AND run_day = $2::date`, j.ID, day)
			return err == nil, err
		}
		info, err := s.Ensure(ctx, orgID)
		if err != nil {
			return false, err
		}
		m, err := s.chat.PostAsMachine(ctx, orgID, info.PrincipalID, info.ChannelID, body)
		if err != nil {
			return false, err
		}
		if s.posted != nil {
			s.posted(info.ChannelID)
		}
		if _, err := s.db.Exec(ctx, `
			UPDATE machine_runs SET status = 'posted', message_id = $3, finished_at = now() WHERE job_id = $1 AND run_day = $2::date`,
			j.ID, day, m.ID); err != nil {
			return false, fmt.Errorf("machine: record the post: %w", err)
		}
		return true, audit.Record(ctx, s.db, audit.Entry{OrgID: orgID, Action: audit.ActionMachineScheduledPost,
			EntityType: "channel", EntityID: info.ChannelID, After: map[string]any{"job": j.Name, "day": day, "message_id": m.ID}})
	}
	return false, nil
}

// Person is somebody a daily report is missing from.
type Person struct {
	ID     string
	Name   string
	Handle string
	// Scheduled is set for a weekend day: they were on the schedule that day, which is why they are asked.
	Scheduled bool
}

// DayMissing is one day's list.
type DayMissing struct {
	Day     time.Time
	Missing []Person
	// Closed is a company holiday: nobody is asked.
	Closed bool
}

// Missing is who owes a daily report for one day, and it is the whole rule in one query:
//
//   - A Monday to Friday is owed by every active person in the company who was here that day.
//   - A Saturday or Sunday is owed only by people on the schedule that day (a shift that was not cancelled or declined).
//   - Anybody out of office that day owes none (hearth_out_until: approved time off, a Google Calendar out-of-office event, or a Gmail vacation responder), and a company holiday excuses everybody. A person based in a country (principals.holiday_country: US, MX or AR) owes none on that country's federal holidays (internal/calendar/holidays.go).
//   - Somebody marked exempt from daily reports (principals.reports_exempt) is never asked, until the day their exemption ends (reports_exempt_until, the first day they owe again). Service and automation principals are not
//     people (kind agent, bot or system) and never appear.
//   - Filed means a daily report document, not removed, dated that day, that the person wrote.
func (s *Service) Missing(ctx context.Context, orgID string, day time.Time, loc *time.Location) (*DayMissing, error) {
	d := day.Format("2006-01-02")
	out := &DayMissing{Day: day}
	if err := s.db.QueryRow(ctx, `
		SELECT EXISTS (SELECT 1 FROM machine_holidays WHERE org_id = $1 AND day = $2::date AND archived_at IS NULL)`,
		orgID, d).Scan(&out.Closed); err != nil {
		return nil, fmt.Errorf("machine: holiday check: %w", err)
	}
	if out.Closed {
		return out, nil
	}
	weekend := day.Weekday() == time.Saturday || day.Weekday() == time.Sunday
	rows, err := s.db.Query(ctx, `
		SELECT p.id::text, COALESCE(NULLIF(p.display_name, ''), p.handle::text, ''), COALESCE(p.handle::text, ''), $3::boolean
		  FROM principals p
		 WHERE p.org_id = $1 AND p.kind = 'user' AND p.status = 'active' AND NOT p.guest AND NOT p.contractor AND NOT (p.reports_exempt AND (p.reports_exempt_until IS NULL OR $2::date < p.reports_exempt_until))
		   AND (p.created_at AT TIME ZONE $4)::date <= $2::date
		   AND (NOT $3::boolean OR EXISTS (
		         SELECT 1 FROM shifts sh
		          WHERE sh.org_id = $1 AND sh.principal_id = p.id AND sh.template = '' AND sh.archived_at IS NULL
		            AND sh.status NOT IN ('cancelled', 'declined')
		            AND (sh.starts_at AT TIME ZONE $4)::date = $2::date))
		   AND hearth_out_until(p.id, $2::date, $4) IS NULL
		   AND NOT (p.holiday_country = ANY($5::text[]))
		   AND NOT EXISTS (
		         SELECT 1 FROM documents d
		          WHERE d.org_id = $1 AND d.kind = 'daily_report' AND d.deleted_at IS NULL
		            AND d.created_by = p.id AND d.report_date = $2::date)
		 ORDER BY 2`, orgID, d, weekend, loc.String(), calendar.CountriesOff(day))
	if err != nil {
		return nil, fmt.Errorf("machine: who is missing: %w", err)
	}
	defer rows.Close()
	for rows.Next() {
		var p Person
		if err := rows.Scan(&p.ID, &p.Name, &p.Handle, &p.Scheduled); err != nil {
			return nil, err
		}
		out.Missing = append(out.Missing, p)
	}
	return out, rows.Err()
}

// dailyReportsPost works out the morning's message for a daily reports job.
func (s *Service) dailyReportsPost(ctx context.Context, orgID string, j *Job, today time.Time, loc *time.Location) (string, error) {
	covered := CoveredDays(j.Days, today)
	var days []DayMissing
	for _, d := range covered {
		m, err := s.Missing(ctx, orgID, d, loc)
		if err != nil {
			return "", err
		}
		days = append(days, *m)
	}
	return ComposeDailyReports(s.baseURL, days), nil
}

// ComposeDailyReports is the morning message: a line per person under each day with somebody missing, and a link to file it,
// or a short all-clear when nobody is.
func ComposeDailyReports(baseURL string, days []DayMissing) string {
	label := func(d time.Time) string { return d.Format("Monday 2 Jan") }
	var b strings.Builder
	some := false
	for _, d := range days {
		if len(d.Missing) > 0 {
			some = true
		}
	}
	if !some {
		switch {
		case len(days) == 0:
			return "Good morning. No daily reports were due, so there is nothing to chase."
		case len(days) == 1:
			if days[0].Closed {
				return "Good morning. " + label(days[0].Day) + " was a company holiday, so no daily reports were due."
			}
			return "Good morning. Every daily report for " + label(days[0].Day) + " is in. Nothing to chase."
		default:
			return "Good morning. Every daily report from " + label(days[0].Day) + " to " + label(days[len(days)-1].Day) + " is in. Nothing to chase."
		}
	}
	b.WriteString("Good morning. These daily reports have not been filed yet.")
	for _, d := range days {
		if len(d.Missing) == 0 {
			continue
		}
		b.WriteString("\n\n**" + label(d.Day))
		if d.Day.Weekday() == time.Saturday || d.Day.Weekday() == time.Sunday {
			b.WriteString(", for the people who were scheduled to work")
		}
		b.WriteString("**")
		for _, p := range d.Missing {
			if p.Handle != "" {
				b.WriteString("\n@" + p.Handle)
			} else {
				b.WriteString("\n" + p.Name)
			}
		}
		b.WriteString("\nFile it: " + baseURL + "/reports/daily/new?day=" + d.Day.Format("2006-01-02"))
	}
	return b.String()
}

// Overdue is one person's late course.
type Overdue struct {
	Name, Handle, Course string
	Due                  time.Time
}

// OverdueTraining lists assigned training that is past due and not finished, the latest-due last.
func (s *Service) OverdueTraining(ctx context.Context, orgID string, now time.Time) ([]Overdue, error) {
	rows, err := s.db.Query(ctx, `
		SELECT p.display_name, COALESCE(p.handle::text, ''), a.course_title, a.due_at
		  FROM university_assignments a JOIN principals p ON p.id = a.principal_id
		 WHERE a.org_id = $1 AND a.status <> 'completed' AND a.due_at IS NOT NULL AND a.due_at < $2 AND p.status = 'active'
		 ORDER BY a.due_at, p.display_name LIMIT 200`, orgID, now)
	if err != nil {
		return nil, fmt.Errorf("machine: overdue training: %w", err)
	}
	defer rows.Close()
	var out []Overdue
	for rows.Next() {
		var o Overdue
		if err := rows.Scan(&o.Name, &o.Handle, &o.Course, &o.Due); err != nil {
			return nil, err
		}
		out = append(out, o)
	}
	return out, rows.Err()
}

func (s *Service) trainingOverduePost(ctx context.Context, orgID string, now time.Time) (string, error) {
	list, err := s.OverdueTraining(ctx, orgID, now)
	if err != nil {
		return "", err
	}
	return ComposeTrainingOverdue(s.baseURL, list), nil
}

// ComposeTrainingOverdue is the morning message about late training: a line per person and course. It is empty when nobody is late, and then The Machine says nothing.
func ComposeTrainingOverdue(baseURL string, list []Overdue) string {
	if len(list) == 0 {
		return ""
	}
	var b strings.Builder
	b.WriteString("Good morning. This training is past due.")
	for _, o := range list {
		who := o.Name
		if o.Handle != "" {
			who = "@" + o.Handle
		}
		b.WriteString("\n" + who + ": " + o.Course + ", due " + o.Due.Format("Mon 2 Jan"))
	}
	b.WriteString("\nOpen it: " + baseURL + "/university")
	return b.String()
}
