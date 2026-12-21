// Package machine is The Machine: a channel only the system posts in, and the jobs that make it talk.
//
// Every install gets the channel, the system principal that speaks in it, and one job to start with: each morning it names
// everyone who has not filed the last working day's daily report. More jobs are added later with no code, a message on a
// schedule or a prompt for an MCP client to run, and the same tools that add them post to the channel as the system.
//
// The channel is locked in internal/channels (ErrLocked): people read it and react to it, and only PostAsMachine writes to it.
// That is the whole reason the one writer lives here.
package machine

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"sort"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/Embernet-ai/hearth/internal/audit"
	"github.com/Embernet-ai/hearth/internal/channels"

	// The service image carries no zoneinfo, and a morning is the org's morning.
	_ "time/tzdata"
)

// Name, Slug and Handle are how the channel and its speaker are known on every install.
const (
	Name   = "The Machine"
	Slug   = "the-machine"
	Handle = "the-machine"
	Topic  = "The company's system messages. Only the system posts here."
)

// DefaultZone is the zone an org's mornings are counted in until an admin sets another.
const DefaultZone = "America/New_York"

// The job kinds.
const (
	KindDailyReports = "daily_reports"
	KindPost         = "post"
	KindPrompt       = "prompt"
	// KindTrainingOverdue names who is past due on assigned training (EmberNet University).
	KindTrainingOverdue = "training_overdue"
	// KindTrainingRoster is the noon record of who still owes the required security training, and the noon Alert to each of them.
	KindTrainingRoster = "training_roster"
)

// DailyReportsKey is the job every install starts with.
const DailyReportsKey = "daily-reports"

// TrainingOverdueKey is the job that chases overdue University training, added when the University is on.
const TrainingOverdueKey = "training-overdue"

// TrainingRosterKey is the noon job for the required security training, added when the University is on.
const TrainingRosterKey = "training-roster"

// Trainer does the University's side of the noon job: it Alerts each person who still owes the required course, records the day's
// roster, and answers with the post for the channel (empty when nobody owes it). The University implements it.
type Trainer interface {
	DailyRoster(ctx context.Context, orgID string, day time.Time) (string, error)
}

var (
	ErrInvalid  = errors.New("machine: invalid request")
	ErrNotFound = errors.New("machine: not found")
)

func invalid(format string, a ...any) error {
	return fmt.Errorf("%w: %s", ErrInvalid, fmt.Sprintf(format, a...))
}

// Service runs The Machine.
type Service struct {
	db      *pgxpool.Pool
	chat    *channels.Service
	baseURL string
	log     *slog.Logger
	// now is the clock, replaceable so a test can say what morning it is.
	now func() time.Time
	// posted tells open browsers a message arrived in the channel. Optional.
	posted func(channelID string)
	// trainer runs the noon training roster. Set when the University is on.
	trainer Trainer
}

// SetTrainer says who does the noon training roster.
func (s *Service) SetTrainer(t Trainer) { s.trainer = t }

// Say posts one message in the channel as the system, for the University's congratulations.
func (s *Service) Say(ctx context.Context, orgID, body string) error {
	info, err := s.Ensure(ctx, orgID)
	if err != nil {
		return err
	}
	if _, err := s.chat.PostAsMachine(ctx, orgID, info.PrincipalID, info.ChannelID, body); err != nil {
		return err
	}
	if s.posted != nil {
		s.posted(info.ChannelID)
	}
	return nil
}

// New builds the service. baseURL is the deployment's public address, for the link in a post.
func New(db *pgxpool.Pool, chat *channels.Service, baseURL string, log *slog.Logger) *Service {
	if log == nil {
		log = slog.Default()
	}
	return &Service{db: db, chat: chat, baseURL: strings.TrimSuffix(baseURL, "/"), log: log, now: time.Now}
}

// OnPost registers what to call after the system posts, so open tabs refetch. The web server hands in its hub here.
func (s *Service) OnPost(f func(channelID string)) { s.posted = f }

// SetClock replaces the clock. For tests.
func (s *Service) SetClock(f func() time.Time) { s.now = f }

// Info is where The Machine lives in one org.
type Info struct {
	ChannelID   string
	PrincipalID string
}

// Ensure makes The Machine for an org if it is not there: the system principal, the locked channel, everybody in it, the
// settings row and the first job. Safe to call again and again; it is what keeps a new hire in the channel too.
func (s *Service) Ensure(ctx context.Context, orgID string) (*Info, error) {
	tx, err := s.db.Begin(ctx)
	if err != nil {
		return nil, fmt.Errorf("machine: begin: %w", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()

	// Two replicas starting together both reach here; the lock makes the second wait for the first's rows.
	if _, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock(hashtextextended('machine:' || $1::text, 0))`, orgID); err != nil {
		return nil, fmt.Errorf("machine: lock: %w", err)
	}

	info := &Info{}
	err = tx.QueryRow(ctx, `
		SELECT id::text FROM principals WHERE org_id = $1 AND kind = 'system' AND handle = $2`, orgID, Handle).Scan(&info.PrincipalID)
	if errors.Is(err, pgx.ErrNoRows) {
		info.PrincipalID = uuid.NewString()
		_, err = tx.Exec(ctx, `
			INSERT INTO principals (id, org_id, kind, display_name, handle) VALUES ($1, $2, 'system', $3, $4)`,
			info.PrincipalID, orgID, Name, Handle)
	}
	if err != nil {
		return nil, fmt.Errorf("machine: system principal: %w", err)
	}

	err = tx.QueryRow(ctx, `SELECT id::text FROM channels WHERE org_id = $1 AND system`, orgID).Scan(&info.ChannelID)
	if errors.Is(err, pgx.ErrNoRows) {
		// A channel somebody already made with this name becomes The Machine rather than blocking it.
		err = tx.QueryRow(ctx, `
			UPDATE channels SET system = true, kind = 'system', visibility = 'public', name = $2, topic = $3, archived_at = NULL, updated_at = now()
			 WHERE org_id = $1 AND slug = $4 RETURNING id::text`, orgID, Name, Topic, Slug).Scan(&info.ChannelID)
		if errors.Is(err, pgx.ErrNoRows) {
			info.ChannelID = uuid.NewString()
			_, err = tx.Exec(ctx, `
				INSERT INTO channels (id, org_id, slug, name, topic, visibility, created_by, system, kind)
				VALUES ($1, $2, $3, $4, $5, 'public', $6, true, 'system')`,
				info.ChannelID, orgID, Slug, Name, Topic, info.PrincipalID)
		}
	}
	if err != nil {
		return nil, fmt.Errorf("machine: channel: %w", err)
	}

	// Everybody in the company, not guests or contractors, and the system itself. A person who joins later is added by the
	// next call. Nobody is ever removed here: Leave is refused on this channel, so a row only goes if the person does.
	if _, err := tx.Exec(ctx, `
		INSERT INTO channel_members (channel_id, principal_id, role, last_read_at)
		SELECT $2::uuid, p.id, CASE WHEN p.id = $3::uuid THEN 'admin' ELSE 'member' END, now()
		  FROM principals p
		 WHERE p.org_id = $1 AND p.status = 'active'
		   AND (p.id = $3::uuid OR (p.kind = 'user' AND NOT p.guest AND NOT p.contractor))
		ON CONFLICT (channel_id, principal_id) DO NOTHING`, orgID, info.ChannelID, info.PrincipalID); err != nil {
		return nil, fmt.Errorf("machine: members: %w", err)
	}

	if _, err := tx.Exec(ctx, `INSERT INTO machine_settings (org_id) VALUES ($1) ON CONFLICT (org_id) DO NOTHING`, orgID); err != nil {
		return nil, fmt.Errorf("machine: settings: %w", err)
	}
	// The first job. Archived on purpose by an admin means it stays archived: the key check ignores archived rows, so look for
	// any row with the key before adding one.
	if _, err := tx.Exec(ctx, `
		INSERT INTO machine_jobs (id, org_id, key, name, kind, run_at, days, body)
		SELECT $2, $1, $3, 'Daily reports', 'daily_reports', '08:00', '{1,2,3,4,5}', ''
		 WHERE NOT EXISTS (SELECT 1 FROM machine_jobs WHERE org_id = $1 AND key = $3)`,
		orgID, uuid.NewString(), DailyReportsKey); err != nil {
		return nil, fmt.Errorf("machine: first job: %w", err)
	}
	if err := tx.Commit(ctx); err != nil {
		return nil, fmt.Errorf("machine: commit: %w", err)
	}
	return info, nil
}

// EnsureTrainingJob adds the job that names who is past due on assigned training, once, when the University is on. An archived row
// stays archived: the key check looks at every row. A morning when nobody is late posts nothing.
func (s *Service) EnsureTrainingJob(ctx context.Context, orgID string) error {
	if _, err := s.Ensure(ctx, orgID); err != nil {
		return err
	}
	_, err := s.db.Exec(ctx, `
		INSERT INTO machine_jobs (id, org_id, key, name, kind, run_at, days, body)
		SELECT $2, $1, $3, 'Overdue training', 'training_overdue', '08:05', '{1,2,3,4,5}', ''
		 WHERE NOT EXISTS (SELECT 1 FROM machine_jobs WHERE org_id = $1 AND key = $3)`,
		orgID, uuid.NewString(), TrainingOverdueKey)
	if err != nil {
		return fmt.Errorf("machine: training job: %w", err)
	}
	// Every day of the week at 12:00 in the org's zone, so the clock follows daylight saving.
	_, err = s.db.Exec(ctx, `
		INSERT INTO machine_jobs (id, org_id, key, name, kind, run_at, days, body)
		SELECT $2, $1, $3, 'Security training roster', 'training_roster', '12:00', '{0,1,2,3,4,5,6}', ''
		 WHERE NOT EXISTS (SELECT 1 FROM machine_jobs WHERE org_id = $1 AND key = $3)`,
		orgID, uuid.NewString(), TrainingRosterKey)
	if err != nil {
		return fmt.Errorf("machine: training roster job: %w", err)
	}
	return nil
}

// EnsureAll makes The Machine in every real org: the ones with people in them, not the made-up companies of a playground.
func (s *Service) EnsureAll(ctx context.Context) error {
	orgs, err := s.orgs(ctx)
	if err != nil {
		return err
	}
	var first error
	for _, o := range orgs {
		if _, err := s.Ensure(ctx, o); err != nil && first == nil {
			first = err
		}
	}
	return first
}

func (s *Service) orgs(ctx context.Context) ([]string, error) {
	rows, err := s.db.Query(ctx, `
		SELECT o.id::text FROM orgs o
		 WHERE o.playground_of IS NULL AND EXISTS (SELECT 1 FROM principals p WHERE p.org_id = o.id AND p.kind = 'user')
		 ORDER BY o.created_at`)
	if err != nil {
		return nil, fmt.Errorf("machine: orgs: %w", err)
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

// Run keeps The Machine going: every minute it makes sure each org has its channel and runs whatever is due. Idempotent, so
// every replica may run it, and a restart never posts a morning twice.
func (s *Service) Run(ctx context.Context) {
	t := time.NewTicker(time.Minute)
	defer t.Stop()
	for {
		c, cancel := context.WithTimeout(ctx, 50*time.Second)
		if err := s.EnsureAll(c); err != nil {
			s.log.WarnContext(ctx, "machine: ensure", "error", err)
		}
		if n, err := s.Tick(c, s.now()); err != nil {
			s.log.WarnContext(ctx, "machine: tick", "ran", n, "error", err)
		}
		cancel()
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		}
	}
}

// Settings are the org-wide knobs.
type Settings struct {
	Enabled  bool   `json:"enabled"`
	Timezone string `json:"timezone"`
}

// GetSettings reads an org's settings, the defaults when it has none yet.
func (s *Service) GetSettings(ctx context.Context, orgID string) (Settings, error) {
	st := Settings{Enabled: true, Timezone: DefaultZone}
	err := s.db.QueryRow(ctx, `SELECT enabled, timezone FROM machine_settings WHERE org_id = $1`, orgID).Scan(&st.Enabled, &st.Timezone)
	if err != nil && !errors.Is(err, pgx.ErrNoRows) {
		return st, fmt.Errorf("machine: settings: %w", err)
	}
	return st, nil
}

// SetSettings changes them. A nil field is left alone.
func (s *Service) SetSettings(ctx context.Context, orgID, actorID string, enabled *bool, timezone *string) (Settings, error) {
	st, err := s.GetSettings(ctx, orgID)
	if err != nil {
		return st, err
	}
	before := st
	if enabled != nil {
		st.Enabled = *enabled
	}
	if timezone != nil {
		tz := strings.TrimSpace(*timezone)
		if _, err := time.LoadLocation(tz); err != nil || tz == "" {
			return st, invalid("%q is not a time zone, use a name like America/New_York", tz)
		}
		st.Timezone = tz
	}
	if _, err := s.db.Exec(ctx, `
		INSERT INTO machine_settings (org_id, enabled, timezone, updated_by) VALUES ($1, $2, $3, $4)
		ON CONFLICT (org_id) DO UPDATE SET enabled = $2, timezone = $3, updated_by = $4, updated_at = now()`,
		orgID, st.Enabled, st.Timezone, actorID); err != nil {
		return st, fmt.Errorf("machine: save settings: %w", err)
	}
	if err := audit.Record(ctx, s.db, audit.Entry{OrgID: orgID, ActorID: actorID, Action: audit.ActionMachineSettings,
		EntityType: "machine", Before: before, After: st}); err != nil {
		return st, err
	}
	return st, nil
}

// Holiday is a day the company is closed.
type Holiday struct {
	Day  string `json:"day"`
	Name string `json:"name"`
}

// Holidays lists the days the company is closed, soonest first.
func (s *Service) Holidays(ctx context.Context, orgID string) ([]Holiday, error) {
	rows, err := s.db.Query(ctx, `
		SELECT day::text, name FROM machine_holidays WHERE org_id = $1 AND archived_at IS NULL ORDER BY day`, orgID)
	if err != nil {
		return nil, fmt.Errorf("machine: holidays: %w", err)
	}
	defer rows.Close()
	out := []Holiday{}
	for rows.Next() {
		var h Holiday
		if err := rows.Scan(&h.Day, &h.Name); err != nil {
			return nil, err
		}
		out = append(out, h)
	}
	return out, rows.Err()
}

// SetHoliday adds a closed day, or with remove takes it off again (archived, so an admin can put it back by adding it).
func (s *Service) SetHoliday(ctx context.Context, orgID, actorID, day, name string, remove bool) error {
	d, err := time.Parse("2006-01-02", strings.TrimSpace(day))
	if err != nil {
		return invalid("day is YYYY-MM-DD")
	}
	if remove {
		tag, err := s.db.Exec(ctx, `UPDATE machine_holidays SET archived_at = now() WHERE org_id = $1 AND day = $2 AND archived_at IS NULL`, orgID, d)
		if err != nil {
			return fmt.Errorf("machine: remove holiday: %w", err)
		}
		if tag.RowsAffected() == 0 {
			return ErrNotFound
		}
	} else if _, err := s.db.Exec(ctx, `
		INSERT INTO machine_holidays (org_id, day, name, created_by) VALUES ($1, $2, $3, $4)
		ON CONFLICT (org_id, day) DO UPDATE SET name = $3, archived_at = NULL`, orgID, d, strings.TrimSpace(name), actorID); err != nil {
		return fmt.Errorf("machine: add holiday: %w", err)
	}
	return audit.Record(ctx, s.db, audit.Entry{OrgID: orgID, ActorID: actorID, Action: audit.ActionMachineHoliday,
		EntityType: "machine_holiday", After: map[string]any{"day": d.Format("2006-01-02"), "name": name, "removed": remove}})
}

// Job is one thing The Machine does on a schedule.
type Job struct {
	ID         string     `json:"id"`
	Key        string     `json:"key,omitempty"`
	Name       string     `json:"name"`
	Kind       string     `json:"kind"`
	RunAt      string     `json:"run_at"`
	Days       []int      `json:"days"`
	Body       string     `json:"body,omitempty"`
	Enabled    bool       `json:"enabled"`
	LastDay    string     `json:"last_day,omitempty"`
	ArchivedAt *time.Time `json:"archived_at,omitempty"`
}

const jobCols = `j.id::text, j.key, j.name, j.kind, j.run_at, j.days, j.body, j.enabled, j.archived_at,
	COALESCE((SELECT max(r.run_day)::text FROM machine_runs r WHERE r.job_id = j.id), '')`

func scanJob(row pgx.Row) (*Job, error) {
	j := &Job{}
	var days []int16
	if err := row.Scan(&j.ID, &j.Key, &j.Name, &j.Kind, &j.RunAt, &days, &j.Body, &j.Enabled, &j.ArchivedAt, &j.LastDay); err != nil {
		return nil, err
	}
	for _, d := range days {
		j.Days = append(j.Days, int(d))
	}
	sort.Ints(j.Days)
	return j, nil
}

// Jobs lists an org's jobs, the archived ones too when asked.
func (s *Service) Jobs(ctx context.Context, orgID string, archived bool) ([]*Job, error) {
	rows, err := s.db.Query(ctx, `
		SELECT `+jobCols+` FROM machine_jobs j
		 WHERE j.org_id = $1 AND ($2 OR j.archived_at IS NULL) ORDER BY j.created_at, j.name`, orgID, archived)
	if err != nil {
		return nil, fmt.Errorf("machine: jobs: %w", err)
	}
	defer rows.Close()
	out := []*Job{}
	for rows.Next() {
		j, err := scanJob(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, j)
	}
	return out, rows.Err()
}

func (s *Service) job(ctx context.Context, q interface {
	QueryRow(context.Context, string, ...any) pgx.Row
}, orgID, id string) (*Job, error) {
	if _, err := uuid.Parse(id); err != nil {
		return nil, ErrNotFound
	}
	j, err := scanJob(q.QueryRow(ctx, `SELECT `+jobCols+` FROM machine_jobs j WHERE j.id = $1 AND j.org_id = $2`, id, orgID))
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, ErrNotFound
	}
	return j, err
}

// JobParams is what somebody gives to add a job.
type JobParams struct {
	Name  string
	Kind  string
	RunAt string
	Days  []int
	Body  string
}

func checkSchedule(runAt string, days []int) error {
	if _, err := time.Parse("15:04", runAt); err != nil || len(runAt) != 5 {
		return invalid("run_at is a 24-hour time like 08:00")
	}
	if len(days) == 0 || len(days) > 7 {
		return invalid("days is one to seven weekdays, 0 for Sunday to 6 for Saturday")
	}
	seen := map[int]bool{}
	for _, d := range days {
		if d < 0 || d > 6 || seen[d] {
			return invalid("days is one to seven different weekdays, 0 for Sunday to 6 for Saturday")
		}
		seen[d] = true
	}
	return nil
}

func smallints(days []int) []int16 {
	out := make([]int16, 0, len(days))
	for _, d := range days {
		out = append(out, int16(d))
	}
	return out
}

// AddJob adds a job: a message said on a schedule, a prompt an MCP client runs on a schedule, or the daily report check again.
func (s *Service) AddJob(ctx context.Context, orgID, actorID string, p JobParams) (*Job, error) {
	p.Name = strings.TrimSpace(p.Name)
	p.Body = strings.TrimSpace(p.Body)
	if p.Name == "" {
		return nil, invalid("a job needs a name")
	}
	switch p.Kind {
	case KindPost, KindPrompt:
		if p.Body == "" {
			return nil, invalid("a %s job needs its text", p.Kind)
		}
	case KindDailyReports, KindTrainingOverdue, KindTrainingRoster:
	default:
		return nil, invalid("kind is post, prompt, daily_reports, training_overdue or training_roster")
	}
	if p.RunAt == "" {
		p.RunAt = "08:00"
	}
	if len(p.Days) == 0 {
		p.Days = []int{1, 2, 3, 4, 5}
	}
	if err := checkSchedule(p.RunAt, p.Days); err != nil {
		return nil, err
	}
	id := uuid.NewString()
	if _, err := s.db.Exec(ctx, `
		INSERT INTO machine_jobs (id, org_id, name, kind, run_at, days, body, created_by)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8)`,
		id, orgID, p.Name, p.Kind, p.RunAt, smallints(p.Days), p.Body, actorID); err != nil {
		return nil, fmt.Errorf("machine: add job: %w", err)
	}
	j, err := s.job(ctx, s.db, orgID, id)
	if err != nil {
		return nil, err
	}
	if err := audit.Record(ctx, s.db, audit.Entry{OrgID: orgID, ActorID: actorID, Action: audit.ActionMachineJobAdd,
		EntityType: "machine_job", EntityID: id, After: j}); err != nil {
		return nil, err
	}
	return j, nil
}

// JobPatch changes a job. A nil field is left alone. Archived takes a job out of the schedule without losing it, and false
// puts it back.
type JobPatch struct {
	Name     *string
	RunAt    *string
	Days     *[]int
	Body     *string
	Enabled  *bool
	Archived *bool
}

// ChangeJob applies a patch.
func (s *Service) ChangeJob(ctx context.Context, orgID, actorID, id string, p JobPatch) (*Job, error) {
	j, err := s.job(ctx, s.db, orgID, id)
	if err != nil {
		return nil, err
	}
	before := *j
	if p.Name != nil {
		if j.Name = strings.TrimSpace(*p.Name); j.Name == "" {
			return nil, invalid("a job needs a name")
		}
	}
	if p.RunAt != nil {
		j.RunAt = strings.TrimSpace(*p.RunAt)
	}
	if p.Days != nil {
		j.Days = *p.Days
	}
	if err := checkSchedule(j.RunAt, j.Days); err != nil {
		return nil, err
	}
	if p.Body != nil {
		j.Body = strings.TrimSpace(*p.Body)
	}
	if j.Kind != KindDailyReports && j.Kind != KindTrainingOverdue && j.Kind != KindTrainingRoster && j.Body == "" {
		return nil, invalid("a %s job needs its text", j.Kind)
	}
	if p.Enabled != nil {
		j.Enabled = *p.Enabled
	}
	action := audit.ActionMachineJobChange
	archive := j.ArchivedAt != nil
	if p.Archived != nil {
		archive = *p.Archived
		if archive {
			action = audit.ActionMachineJobArchive
		}
	}
	if _, err := s.db.Exec(ctx, `
		UPDATE machine_jobs SET name = $3, run_at = $4, days = $5, body = $6, enabled = $7,
		       archived_at = CASE WHEN $8 THEN COALESCE(archived_at, now()) ELSE NULL END, updated_at = now()
		 WHERE id = $1 AND org_id = $2`,
		id, orgID, j.Name, j.RunAt, smallints(j.Days), j.Body, j.Enabled, archive); err != nil {
		return nil, fmt.Errorf("machine: change job: %w", err)
	}
	after, err := s.job(ctx, s.db, orgID, id)
	if err != nil {
		return nil, err
	}
	if err := audit.Record(ctx, s.db, audit.Entry{OrgID: orgID, ActorID: actorID, Action: action,
		EntityType: "machine_job", EntityID: id, Before: before, After: after}); err != nil {
		return nil, err
	}
	return after, nil
}

// PostAs says something in The Machine's channel as the system, on behalf of an admin or an MCP client. The channel is locked
// against everybody else; this is the one door, and every use of it is on the audit log with who asked.
func (s *Service) PostAs(ctx context.Context, orgID, actorID, body string) (*channels.Message, error) {
	body = strings.TrimSpace(body)
	if body == "" {
		return nil, invalid("a post needs something in it")
	}
	info, err := s.Ensure(ctx, orgID)
	if err != nil {
		return nil, err
	}
	m, err := s.chat.PostAsMachine(ctx, orgID, info.PrincipalID, info.ChannelID, body)
	if err != nil {
		return nil, err
	}
	if s.posted != nil {
		s.posted(info.ChannelID)
	}
	if err := audit.Record(ctx, s.db, audit.Entry{OrgID: orgID, ActorID: actorID, Action: audit.ActionMachinePost,
		EntityType: "channel", EntityID: info.ChannelID, After: map[string]any{"message_id": m.ID, "body": body}}); err != nil {
		return nil, err
	}
	return m, nil
}

// RunRow is one job on one day, as the MCP tools show it.
type RunRow struct {
	JobID  string `json:"job_id"`
	Job    string `json:"job"`
	Day    string `json:"day"`
	Status string `json:"status"`
	Prompt string `json:"prompt,omitempty"`
	Result string `json:"result,omitempty"`
}

// Pending is the prompts waiting for an MCP client: each is a job that came due and handed its text over to be run.
func (s *Service) Pending(ctx context.Context, orgID string) ([]RunRow, error) {
	rows, err := s.db.Query(ctx, `
		SELECT r.job_id::text, j.name, r.run_day::text, r.status, r.prompt, r.result
		  FROM machine_runs r JOIN machine_jobs j ON j.id = r.job_id
		 WHERE r.org_id = $1 AND r.status = 'pending' ORDER BY r.run_day, j.name`, orgID)
	if err != nil {
		return nil, fmt.Errorf("machine: pending: %w", err)
	}
	defer rows.Close()
	out := []RunRow{}
	for rows.Next() {
		var r RunRow
		if err := rows.Scan(&r.JobID, &r.Job, &r.Day, &r.Status, &r.Prompt, &r.Result); err != nil {
			return nil, err
		}
		out = append(out, r)
	}
	return out, rows.Err()
}

// CompleteRun is an MCP client saying it ran a pending prompt, with what came of it.
func (s *Service) CompleteRun(ctx context.Context, orgID, actorID, jobID, day, result string) (*RunRow, error) {
	if _, err := uuid.Parse(jobID); err != nil {
		return nil, ErrNotFound
	}
	var d any
	if strings.TrimSpace(day) != "" {
		t, err := time.Parse("2006-01-02", strings.TrimSpace(day))
		if err != nil {
			return nil, invalid("day is YYYY-MM-DD")
		}
		d = t
	}
	var r RunRow
	err := s.db.QueryRow(ctx, `
		UPDATE machine_runs r SET status = 'done', result = $4, finished_at = now()
		  FROM machine_jobs j
		 WHERE j.id = r.job_id AND r.job_id = $1 AND r.org_id = $2 AND r.status = 'pending'
		   AND r.run_day = COALESCE($3::date, (SELECT max(run_day) FROM machine_runs WHERE job_id = $1 AND status = 'pending'))
		RETURNING r.job_id::text, j.name, r.run_day::text, r.status, r.prompt, r.result`,
		jobID, orgID, d, strings.TrimSpace(result)).Scan(&r.JobID, &r.Job, &r.Day, &r.Status, &r.Prompt, &r.Result)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, fmt.Errorf("machine: complete run: %w", err)
	}
	if err := audit.Record(ctx, s.db, audit.Entry{OrgID: orgID, ActorID: actorID, Action: audit.ActionMachineRunDone,
		EntityType: "machine_job", EntityID: jobID, After: r}); err != nil {
		return nil, err
	}
	return &r, nil
}
