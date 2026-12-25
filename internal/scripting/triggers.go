package scripting

import (
	"context"
	"errors"
	"fmt"
	"regexp"
	"sync"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/Embernet-ai/hearth/internal/audit"
	"github.com/Embernet-ai/hearth/internal/core"
)

// Trigger events. Simple triggers need no setup: a function with the reserved name runs. Installable ones are set up by a person, run as that person, and
// use the scopes the person granted.
const (
	EventOpen   = "open"
	EventEdit   = "edit"
	EventChange = "change"
	EventTime   = "time"
)

// Every is how often a time trigger runs.
const (
	EveryMinutes = "minutes"
	EveryHour    = "hour"
	EveryDay     = "day"
	EveryWeek    = "week"
	EveryMonth   = "month"
)

// maxFailures in a row switch an installable trigger off.
const maxFailures = 10

// Trigger is one installable trigger.
type Trigger struct {
	ID        string     `json:"id"`
	ProjectID string     `json:"projectId"`
	Principal string     `json:"principal"`
	Event     string     `json:"event"`
	Function  string     `json:"function"`
	Every     string     `json:"every,omitempty"`
	Interval  int        `json:"interval,omitempty"`
	AtHour    int        `json:"atHour,omitempty"`
	Weekday   int        `json:"weekday,omitempty"`
	Monthday  int        `json:"monthday,omitempty"`
	Zone      string     `json:"zone,omitempty"`
	NextRun   *time.Time `json:"nextRun,omitempty"`
	Failures  int        `json:"failures"`
	Enabled   bool       `json:"enabled"`
	Note      string     `json:"note,omitempty"`
	CreatedAt time.Time  `json:"createdAt"`

	OrgID string `json:"-"`
	DocID string `json:"-"`
}

var minuteSteps = map[int]bool{1: true, 5: true, 10: true, 15: true, 30: true}

// Validate checks a trigger a person asked for.
func (t *Trigger) Validate() error {
	if !funcName.MatchString(t.Function) {
		return fmt.Errorf("%w: name the function to run", ErrBad)
	}
	switch t.Event {
	case EventOpen, EventEdit, EventChange:
		if t.Every != "" {
			return fmt.Errorf("%w: only a time trigger has a schedule", ErrBad)
		}
		return nil
	case EventTime:
	default:
		return fmt.Errorf("%w: the events are open, edit, change and time", ErrBad)
	}
	if t.Zone == "" {
		t.Zone = "America/New_York"
	}
	if _, err := time.LoadLocation(t.Zone); err != nil {
		return fmt.Errorf("%w: that is not a time zone", ErrBad)
	}
	switch t.Every {
	case EveryMinutes:
		if !minuteSteps[t.Interval] {
			return fmt.Errorf("%w: every 1, 5, 10, 15 or 30 minutes", ErrBad)
		}
	case EveryHour:
		if t.Interval < 1 || t.Interval > 12 {
			return fmt.Errorf("%w: every 1 to 12 hours", ErrBad)
		}
	case EveryDay, EveryWeek, EveryMonth:
		if t.AtHour < 0 || t.AtHour > 23 {
			return fmt.Errorf("%w: an hour from 0 to 23", ErrBad)
		}
		if t.Every == EveryWeek && (t.Weekday < 0 || t.Weekday > 6) {
			return fmt.Errorf("%w: a weekday from 0 (Sunday) to 6", ErrBad)
		}
		if t.Every == EveryMonth {
			if t.Monthday < 1 || t.Monthday > 28 {
				return fmt.Errorf("%w: a day of the month from 1 to 28", ErrBad)
			}
		}
	default:
		return fmt.Errorf("%w: every minutes, hour, day, week or month", ErrBad)
	}
	return nil
}

// Schedule is the first moment after from that the schedule is due. It reads the clock in the trigger's own zone, so a daily 09:00 stays 09:00 across
// a change of clocks.
func (t *Trigger) Schedule(from time.Time) time.Time {
	loc, err := time.LoadLocation(t.Zone)
	if err != nil {
		loc = time.UTC
	}
	f := from.In(loc)
	switch t.Every {
	case EveryMinutes:
		step := time.Duration(t.Interval) * time.Minute
		return f.Truncate(step).Add(step).UTC()
	case EveryHour:
		return f.Truncate(time.Hour).Add(time.Duration(t.Interval) * time.Hour).UTC()
	case EveryDay:
		n := time.Date(f.Year(), f.Month(), f.Day(), t.AtHour, 0, 0, 0, loc)
		for !n.After(f) {
			n = time.Date(n.Year(), n.Month(), n.Day()+1, t.AtHour, 0, 0, 0, loc)
		}
		return n.UTC()
	case EveryWeek:
		n := time.Date(f.Year(), f.Month(), f.Day(), t.AtHour, 0, 0, 0, loc)
		for int(n.Weekday()) != t.Weekday || !n.After(f) {
			n = time.Date(n.Year(), n.Month(), n.Day()+1, t.AtHour, 0, 0, 0, loc)
		}
		return n.UTC()
	case EveryMonth:
		n := time.Date(f.Year(), f.Month(), t.Monthday, t.AtHour, 0, 0, 0, loc)
		for !n.After(f) {
			n = time.Date(n.Year(), n.Month()+1, t.Monthday, t.AtHour, 0, 0, 0, loc)
		}
		return n.UTC()
	}
	return from.Add(24 * time.Hour)
}

// AddTrigger sets up an installable trigger for a person. At most 20 per project and person.
func (s *Store) AddTrigger(ctx context.Context, orgID, projectID, principal string, t Trigger) (*Trigger, error) {
	if err := t.Validate(); err != nil {
		return nil, err
	}
	var n int
	if err := s.db.QueryRow(ctx, `SELECT count(*) FROM script_triggers WHERE project_id=$1 AND principal_id=$2`, projectID, principal).Scan(&n); err != nil {
		return nil, err
	}
	if n >= 20 {
		return nil, fmt.Errorf("%w: at most 20 triggers each", ErrBad)
	}
	var next *time.Time
	if t.Event == EventTime {
		nx := t.Schedule(time.Now())
		next = &nx
	}
	t.ProjectID, t.Principal, t.OrgID = projectID, principal, orgID
	err := s.db.QueryRow(ctx, `INSERT INTO script_triggers (org_id, project_id, principal_id, event, function, every, interval_n, at_hour, weekday, monthday, zone, next_run)
		VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12) RETURNING id, created_at, enabled`,
		orgID, projectID, principal, t.Event, t.Function, t.Every, t.Interval, t.AtHour, t.Weekday, max(t.Monthday, 1), nz(t.Zone), next).Scan(&t.ID, &t.CreatedAt, &t.Enabled)
	t.NextRun = next
	return &t, err
}

func nz(z string) string {
	if z == "" {
		return "America/New_York"
	}
	return z
}

const triggerCols = `t.id, t.project_id, t.principal_id, t.event, t.function, t.every, t.interval_n, t.at_hour, t.weekday, t.monthday, t.zone, t.next_run, t.failures, t.enabled, t.note, t.created_at, t.org_id, p.document_id`

func scanTrigger(row pgx.Row) (*Trigger, error) {
	var t Trigger
	err := row.Scan(&t.ID, &t.ProjectID, &t.Principal, &t.Event, &t.Function, &t.Every, &t.Interval, &t.AtHour, &t.Weekday, &t.Monthday, &t.Zone, &t.NextRun, &t.Failures, &t.Enabled, &t.Note, &t.CreatedAt, &t.OrgID, &t.DocID)
	return &t, err
}

// Triggers lists a project's triggers. With a principal it lists only theirs.
func (s *Store) Triggers(ctx context.Context, projectID, principal string) ([]*Trigger, error) {
	rows, err := s.db.Query(ctx, `SELECT `+triggerCols+` FROM script_triggers t JOIN script_projects p ON p.id=t.project_id WHERE t.project_id=$1 AND ($2='' OR t.principal_id::text=$2) ORDER BY t.created_at`, projectID, principal)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []*Trigger
	for rows.Next() {
		t, err := scanTrigger(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, t)
	}
	return out, rows.Err()
}

// EventTriggers are the enabled installable triggers of a project for an event.
func (s *Store) EventTriggers(ctx context.Context, projectID, event string) ([]*Trigger, error) {
	rows, err := s.db.Query(ctx, `SELECT `+triggerCols+` FROM script_triggers t JOIN script_projects p ON p.id=t.project_id WHERE t.project_id=$1 AND t.event=$2 AND t.enabled`, projectID, event)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []*Trigger
	for rows.Next() {
		t, err := scanTrigger(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, t)
	}
	return out, rows.Err()
}

// RemoveTrigger removes one of a person's triggers (an admin, by the project editor rule, may remove anyone's: pass principal "").
func (s *Store) RemoveTrigger(ctx context.Context, projectID, id, principal string) error {
	tag, err := s.db.Exec(ctx, `DELETE FROM script_triggers WHERE id=$1 AND project_id=$2 AND ($3='' OR principal_id::text=$3)`, id, projectID, principal)
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		return ErrNotFound
	}
	return nil
}

// claimDue takes the time triggers that are due, moves each one's next run on, and returns them. SKIP LOCKED lets every pod ask at once without
// running one trigger twice.
func (s *Store) claimDue(ctx context.Context, limit int) ([]*Trigger, error) {
	tx, err := s.db.Begin(ctx)
	if err != nil {
		return nil, err
	}
	defer func() { _ = tx.Rollback(ctx) }()
	rows, err := tx.Query(ctx, `SELECT `+triggerCols+` FROM script_triggers t JOIN script_projects p ON p.id=t.project_id
		WHERE t.event='time' AND t.enabled AND t.next_run <= now() ORDER BY t.next_run LIMIT $1 FOR UPDATE OF t SKIP LOCKED`, limit)
	if err != nil {
		return nil, err
	}
	var due []*Trigger
	for rows.Next() {
		t, err := scanTrigger(rows)
		if err != nil {
			rows.Close()
			return nil, err
		}
		due = append(due, t)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, err
	}
	for _, t := range due {
		next := t.Schedule(time.Now())
		if _, err := tx.Exec(ctx, `UPDATE script_triggers SET next_run=$2 WHERE id=$1`, t.ID, next); err != nil {
			return nil, err
		}
	}
	return due, tx.Commit(ctx)
}

func (s *Store) triggerResult(ctx context.Context, id string, ok bool) (disabled bool, err error) {
	if ok {
		_, err = s.db.Exec(ctx, `UPDATE script_triggers SET failures=0 WHERE id=$1`, id)
		return false, err
	}
	err = s.db.QueryRow(ctx, `UPDATE script_triggers SET failures=failures+1, enabled = (failures+1 < $2) WHERE id=$1 RETURNING NOT enabled`, id, maxFailures).Scan(&disabled)
	return disabled, err
}

var errNoSubjects = errors.New("scripting: no way to read a person's access")

// SubjectsFunc reads a person's access, which a trigger needs to run as them when they are not at the keyboard.
type SubjectsFunc func(ctx context.Context, orgID, principal string) (core.Subjects, error)

// SetSubjects gives the service a way to read a person's access.
func (s *Service) SetSubjects(f SubjectsFunc) { s.subjects = f }

// RunTrigger runs one installable trigger as the person who set it.
func (s *Service) RunTrigger(ctx context.Context, t *Trigger, source string, args []any, actor core.Subjects, name string) (*Outcome, error) {
	out, err := s.Run(ctx, RunInput{
		Doc:      DocContext{OrgID: t.OrgID, DocID: t.DocID, Principal: t.Principal, Actor: actor},
		UserName: name, Function: t.Function, Args: args, Source: source,
	})
	if err != nil {
		return nil, err
	}
	disabled, _ := s.Store.triggerResult(ctx, t.ID, out.Err == nil)
	if disabled {
		_ = audit.Record(ctx, s.db, audit.Entry{OrgID: t.OrgID, ActorID: t.Principal, Action: "script.trigger.off", EntityType: "document", EntityID: t.DocID,
			After: map[string]any{"trigger": t.ID, "function": t.Function, "failures": maxFailures}})
	}
	return out, nil
}

// RunDue runs the time triggers that are due, at most batch at once. Every pod may call it every minute.
func (s *Service) RunDue(ctx context.Context, batch int) (int, error) {
	if s.subjects == nil {
		return 0, errNoSubjects
	}
	due, err := s.Store.claimDue(ctx, batch)
	if err != nil {
		return 0, err
	}
	var wg sync.WaitGroup
	sem := make(chan struct{}, 4)
	for _, t := range due {
		wg.Add(1)
		sem <- struct{}{}
		go func(t *Trigger) {
			defer wg.Done()
			defer func() { <-sem }()
			actor, err := s.subjects(ctx, t.OrgID, t.Principal)
			if err != nil {
				_, _ = s.Store.triggerResult(ctx, t.ID, false)
				return
			}
			_, _ = s.RunTrigger(ctx, t, SrcTime, []any{map[string]any{"triggerUid": t.ID, "time": time.Now().UTC().Format(time.RFC3339)}}, actor, "")
		}(t)
	}
	wg.Wait()
	return len(due), nil
}

// Loop runs RunDue every half minute until the context ends.
func (s *Service) Loop(ctx context.Context) {
	tk := time.NewTicker(30 * time.Second)
	defer tk.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-tk.C:
			_, _ = s.RunDue(ctx, 20)
		}
	}
}

// ---- events from the page ----

var funcName = regexp.MustCompile(`^[A-Za-z_$][A-Za-z0-9_$]{0,79}$`)

// rate keeps a flood of edit events from becoming a flood of runs: 30 a minute for one person in one project.
type rate struct {
	mu sync.Mutex
	at map[string][]time.Time
}

func (r *rate) allow(key string) bool {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.at == nil {
		r.at = map[string][]time.Time{}
	}
	now := time.Now()
	keep := r.at[key][:0]
	for _, t := range r.at[key] {
		if now.Sub(t) < time.Minute {
			keep = append(keep, t)
		}
	}
	if len(keep) >= 30 {
		r.at[key] = keep
		return false
	}
	r.at[key] = append(keep, now)
	return true
}

// Event handles what the page tells the server: the person opened the file, or edited a cell. It runs the reserved simple function (onOpen, onEdit) as
// the person with the simple limits, and every installable trigger for the event as the person who set it up. A run from a script's own edit never
// comes here, so an onEdit that writes cells does not call itself.
func (s *Service) Event(ctx context.Context, in RunInput, event string, data map[string]any) ([]*Outcome, error) {
	proj, err := s.Store.Project(ctx, in.Doc.OrgID, in.Doc.DocID)
	if errors.Is(err, ErrNotFound) {
		return nil, nil // the document has no script of its own; installed add-ons are asked for separately
	}
	if err != nil {
		return nil, err
	}
	if !s.limit.allow(proj.ID + "|" + in.Doc.Principal + "|" + event) {
		return nil, nil
	}
	have := map[string]bool{}
	for _, f := range Functions(proj.Files) {
		have[f] = true
	}
	// a simple function has any name only when a person set it up; the reserved ones need none
	reserved := map[string]string{EventOpen: "onOpen", EventEdit: "onEdit"}[event]
	var outs []*Outcome
	arg := map[string]any{"user": map[string]string{"name": in.UserName, "id": in.Doc.Principal}}
	for k, v := range data {
		arg[k] = v
	}
	if reserved != "" && have[reserved] {
		ri := in
		ri.Function, ri.Args, ri.Source, ri.Simple = reserved, []any{arg}, event, true
		o, err := s.Run(ctx, ri)
		if err != nil {
			return outs, err
		}
		outs = append(outs, o)
	}
	trs, err := s.Store.EventTriggers(ctx, proj.ID, event)
	if err != nil {
		return outs, err
	}
	for _, t := range trs {
		if !have[t.Function] {
			continue
		}
		actor := in.Doc.Actor
		name := in.UserName
		if t.Principal != in.Doc.Principal {
			if s.subjects == nil {
				continue
			}
			a, err := s.subjects(ctx, t.OrgID, t.Principal)
			if err != nil {
				continue
			}
			actor, name = a, ""
		}
		o, err := s.RunTrigger(ctx, t, event, []any{arg}, actor, name)
		if err != nil {
			return outs, err
		}
		outs = append(outs, o)
	}
	return outs, nil
}
