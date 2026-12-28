package meetings

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"strings"
	"sync"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/Embernet-ai/hearth/internal/audit"
)

var (
	// ErrOff is a deployment with no video meetings app: the Store app is not installed or Hearth was not given its key.
	ErrOff = errors.New("video meetings are not set up: install the Video meetings app beside Hearth")
	// ErrNotFound is a meeting that is not there, ended, or not this person's to see.
	ErrNotFound = errors.New("meetings: no such meeting")
	// ErrInvalid is input that cannot be used.
	ErrInvalid = errors.New("meetings: that is not valid")
	// ErrNoRecorder is a recording asked for on a server with no recorder set up.
	ErrNoRecorder = errors.New("recording is not set up on the meetings server")
)

// ChannelCheck says whether somebody may see a chat room, so a meeting started in a room is only joined by the room's people.
type ChannelCheck func(ctx context.Context, orgID, principalID, channelID string) error

// Meeting is one call.
type Meeting struct {
	ID            string
	Title         string
	Room          string
	StartedBy     string
	StartedByName string
	EventID       string
	ChannelID     string
	Pin           string
	Recording     bool
	RecordingFile string
	StartedAt     time.Time
	EndedAt       *time.Time
}

// Join is what a browser needs to enter a meeting.
type Join struct {
	ID        string
	Recording bool
	URL       string
	Token     string
	Room      string
	Title     string
	Host      bool
	DialIn    string
	Pin       string
}

// Service is meetings on Postgres plus the LiveKit server.
type Service struct {
	db    *pgxpool.Pool
	cfg   Config
	lk    *client
	check ChannelCheck
	now   func() time.Time
	// emptySince is when a sweep first found each open meeting's room empty; a room with someone in it is dropped from the map.
	mu         sync.Mutex
	emptySince map[string]time.Time
}

// New builds the service. check may be nil when chat rooms are not in use.
func New(db *pgxpool.Pool, cfg Config, check ChannelCheck) *Service {
	return &Service{db: db, cfg: cfg, lk: newClient(cfg), check: check, now: time.Now, emptySince: map[string]time.Time{}}
}

// On reports whether meetings are set up.
func (s *Service) On() bool { return s != nil && s.cfg.On() }

// DialInNumber is the number people call, or empty.
func (s *Service) DialInNumber() string { return s.cfg.DialIn }

// StartParams is a new meeting. EventID and ChannelID are optional and at most one is set.
type StartParams struct {
	Title     string
	EventID   string
	ChannelID string
}

func newRoom() string {
	b := make([]byte, 9)
	_, _ = rand.Read(b)
	return "hearth-" + hex.EncodeToString(b)
}

func newPin() string {
	b := make([]byte, 4)
	_, _ = rand.Read(b)
	n := (uint32(b[0])<<24 | uint32(b[1])<<16 | uint32(b[2])<<8 | uint32(b[3])) % 1000000
	return fmt.Sprintf("%06d", n)
}

// Start makes a meeting. A meeting started on an event or in a room that already has one open returns that one, so two people
// pressing Start meeting do not end up in two rooms.
func (s *Service) Start(ctx context.Context, orgID, actorID string, p StartParams) (*Meeting, error) {
	if !s.On() {
		return nil, ErrOff
	}
	p.Title = strings.TrimSpace(p.Title)
	if p.EventID != "" && p.ChannelID != "" {
		return nil, fmt.Errorf("%w: a meeting belongs to an event or a room, not both", ErrInvalid)
	}
	if p.ChannelID != "" {
		if s.check == nil {
			return nil, ErrNotFound
		}
		if err := s.check(ctx, orgID, actorID, p.ChannelID); err != nil {
			return nil, ErrNotFound
		}
	}
	if p.EventID != "" {
		var title string
		err := s.db.QueryRow(ctx, `SELECT title FROM calendar_events WHERE id=$1 AND org_id=$2 AND (principal_id=$3 OR space_id IS NOT NULL)`,
			p.EventID, orgID, actorID).Scan(&title)
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, ErrNotFound
		}
		if err != nil {
			return nil, err
		}
		if p.Title == "" {
			p.Title = title
		}
	}
	if existing := s.openFor(ctx, orgID, p); existing != nil {
		return existing, nil
	}
	if p.Title == "" {
		p.Title = "Meeting"
	}
	m := &Meeting{ID: uuid.NewString(), Title: p.Title, Room: newRoom(), StartedBy: actorID, EventID: p.EventID, ChannelID: p.ChannelID, StartedAt: s.now()}
	if s.cfg.DialIn != "" {
		m.Pin = newPin()
	}
	tx, err := s.db.Begin(ctx)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback(ctx) //nolint:errcheck
	if _, err := tx.Exec(ctx, `INSERT INTO meetings (id, org_id, title, room, started_by, event_id, channel_id, pin)
		VALUES ($1,$2,$3,$4,$5,NULLIF($6,'')::uuid,NULLIF($7,'')::uuid,$8)`,
		m.ID, orgID, m.Title, m.Room, actorID, p.EventID, p.ChannelID, m.Pin); err != nil {
		return nil, err
	}
	if err := audit.Record(ctx, tx, audit.Entry{OrgID: orgID, ActorID: actorID, Action: "meeting.start", EntityType: "meeting", EntityID: m.ID, After: map[string]any{"title": m.Title, "event": p.EventID, "channel": p.ChannelID}}); err != nil {
		return nil, err
	}
	if err := tx.Commit(ctx); err != nil {
		return nil, err
	}
	if m.Pin != "" {
		// A dial-in rule sends a caller who keys the PIN into this room. A server with no phone bridge answers an error, and the
		// meeting works without the phone line.
		if err := s.lk.dialInRule(ctx, m.Room, m.Pin, s.now()); err != nil {
			m.Pin = ""
			_, _ = s.db.Exec(ctx, `UPDATE meetings SET pin='' WHERE id=$1`, m.ID)
		}
	}
	return m, nil
}

func (s *Service) openFor(ctx context.Context, orgID string, p StartParams) *Meeting {
	var q string
	var arg string
	switch {
	case p.EventID != "":
		q, arg = `event_id=$2`, p.EventID
	case p.ChannelID != "":
		q, arg = `channel_id=$2`, p.ChannelID
	default:
		return nil
	}
	ms, err := s.list(ctx, `m.org_id=$1 AND m.ended_at IS NULL AND m.`+q, orgID, arg)
	if err != nil || len(ms) == 0 {
		return nil
	}
	return ms[0]
}

func (s *Service) list(ctx context.Context, where string, args ...any) ([]*Meeting, error) {
	rows, err := s.db.Query(ctx, `SELECT m.id, m.title, m.room, m.started_by, p.chat_name, COALESCE(m.event_id::text,''), COALESCE(m.channel_id::text,''),
		m.pin, m.recording_id <> '', m.recording_file, m.started_at, m.ended_at
		FROM meetings m JOIN principals p ON p.id = m.started_by WHERE `+where+` ORDER BY m.started_at DESC LIMIT 100`, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []*Meeting
	for rows.Next() {
		m := &Meeting{}
		if err := rows.Scan(&m.ID, &m.Title, &m.Room, &m.StartedBy, &m.StartedByName, &m.EventID, &m.ChannelID, &m.Pin, &m.Recording, &m.RecordingFile, &m.StartedAt, &m.EndedAt); err != nil {
			return nil, err
		}
		out = append(out, m)
	}
	return out, rows.Err()
}

// visible filters out meetings in a room the person is not in. A contractor account is outside the company, so it sees the meetings
// it started and the ones in a room it is in, and none of the company's open huddles and calls. A guest is invited by name to what it
// attends and is left as it was.
func (s *Service) visible(ctx context.Context, orgID, principalID string, ms []*Meeting) []*Meeting {
	var outside bool
	_ = s.db.QueryRow(ctx, `SELECT COALESCE(bool_or(contractor AND NOT guest), false) FROM principals WHERE id::text = $1`, principalID).Scan(&outside)
	var out []*Meeting
	for _, m := range ms {
		if outside && m.StartedBy != principalID && m.ChannelID == "" {
			continue
		}
		if m.ChannelID != "" && (s.check == nil || s.check(ctx, orgID, principalID, m.ChannelID) != nil) {
			continue
		}
		out = append(out, m)
	}
	return out
}

// Open lists the meetings going on now that the person may join, newest first.
func (s *Service) Open(ctx context.Context, orgID, principalID string) ([]*Meeting, error) {
	ms, err := s.list(ctx, `m.org_id=$1 AND m.ended_at IS NULL`, orgID)
	if err != nil {
		return nil, err
	}
	return s.visible(ctx, orgID, principalID, ms), nil
}

// Recent lists the meetings that have ended, so a recording can be found.
func (s *Service) Recent(ctx context.Context, orgID, principalID string) ([]*Meeting, error) {
	ms, err := s.list(ctx, `m.org_id=$1 AND m.ended_at IS NOT NULL`, orgID)
	if err != nil {
		return nil, err
	}
	return s.visible(ctx, orgID, principalID, ms), nil
}

// ForEvent is the open meeting on an event, if there is one.
func (s *Service) ForEvent(ctx context.Context, orgID, eventID string) *Meeting {
	return s.openFor(ctx, orgID, StartParams{EventID: eventID})
}

// ForChannel is the open meeting in a chat room, if there is one.
func (s *Service) ForChannel(ctx context.Context, orgID, channelID string) *Meeting {
	return s.openFor(ctx, orgID, StartParams{ChannelID: channelID})
}

func (s *Service) get(ctx context.Context, orgID, principalID, id string) (*Meeting, error) {
	if _, err := uuid.Parse(id); err != nil {
		return nil, ErrNotFound
	}
	ms, err := s.list(ctx, `m.org_id=$1 AND m.id=$2`, orgID, id)
	if err != nil {
		return nil, err
	}
	ms = s.visible(ctx, orgID, principalID, ms)
	if len(ms) == 0 {
		return nil, ErrNotFound
	}
	return ms[0], nil
}

// Join returns what the person's browser needs. The starter is the host.
func (s *Service) Join(ctx context.Context, orgID, principalID, name, id string) (*Join, error) {
	if !s.On() {
		return nil, ErrOff
	}
	m, err := s.get(ctx, orgID, principalID, id)
	if err != nil {
		return nil, err
	}
	if m.EndedAt != nil {
		return nil, ErrNotFound
	}
	host := m.StartedBy == principalID
	tok, err := s.cfg.JoinTokenReal(m.Room, principalID, name, s.realName(ctx, principalID), host, s.now(), 4*time.Hour)
	if err != nil {
		return nil, err
	}
	return &Join{ID: m.ID, Recording: m.Recording, URL: s.cfg.URL, Token: tok, Room: m.Room, Title: m.Title, Host: host, DialIn: s.cfg.DialIn, Pin: m.Pin}, nil
}

// MaxBreakouts is the most breakout rooms one meeting makes.
const MaxBreakouts = 20

// Member says the person may be in this meeting, which is open, and whether they started it.
func (s *Service) Member(ctx context.Context, orgID, principalID, id string) (host bool, err error) {
	m, err := s.get(ctx, orgID, principalID, id)
	if err != nil {
		return false, err
	}
	if m.EndedAt != nil {
		return false, ErrNotFound
	}
	return m.StartedBy == principalID, nil
}

// CloseBreakouts closes every breakout room of a meeting the person started. Whoever is in one is put back by their browser.
func (s *Service) CloseBreakouts(ctx context.Context, orgID, principalID, id string) error {
	host, err := s.Member(ctx, orgID, principalID, id)
	if err != nil {
		return err
	}
	if !host {
		return fmt.Errorf("%w: only the person who started it closes the rooms", ErrInvalid)
	}
	m, err := s.get(ctx, orgID, principalID, id)
	if err != nil {
		return err
	}
	for n := 1; n <= MaxBreakouts; n++ {
		_ = s.lk.deleteRoom(ctx, BreakoutRoom(m.Room, n), s.now())
	}
	return nil
}

// BreakoutRoom is the name of breakout room n of a meeting's room.
func BreakoutRoom(room string, n int) string { return fmt.Sprintf("%s-b%d", room, n) }

// BreakoutJoin is Join for breakout room n (1 to MaxBreakouts) of a meeting the person is in. The room is made by the server the first time somebody joins;
// the host of the meeting is the host of its breakout rooms.
func (s *Service) BreakoutJoin(ctx context.Context, orgID, principalID, name, id string, n int) (*Join, error) {
	if !s.On() {
		return nil, ErrOff
	}
	if n < 1 || n > MaxBreakouts {
		return nil, ErrNotFound
	}
	m, err := s.get(ctx, orgID, principalID, id)
	if err != nil {
		return nil, err
	}
	if m.EndedAt != nil {
		return nil, ErrNotFound
	}
	host := m.StartedBy == principalID
	room := BreakoutRoom(m.Room, n)
	tok, err := s.cfg.JoinTokenReal(room, principalID, name, s.realName(ctx, principalID), host, s.now(), 4*time.Hour)
	if err != nil {
		return nil, err
	}
	return &Join{ID: m.ID, URL: s.cfg.URL, Token: tok, Room: room, Title: m.Title, Host: host}, nil
}

// End closes the meeting for everybody. The person who started it ends it.
func (s *Service) End(ctx context.Context, orgID, principalID, id string) error {
	return s.end(ctx, orgID, principalID, id, false)
}

// EndAsAdmin is End for an admin or super admin, who may end any meeting, including one in a room they are not in and one whose
// starter has left or been suspended.
func (s *Service) EndAsAdmin(ctx context.Context, orgID, principalID, id string) error {
	return s.end(ctx, orgID, principalID, id, true)
}

func (s *Service) end(ctx context.Context, orgID, principalID, id string, admin bool) error {
	var m *Meeting
	if admin {
		if _, err := uuid.Parse(id); err != nil {
			return ErrNotFound
		}
		ms, err := s.list(ctx, `m.org_id=$1 AND m.id=$2`, orgID, id)
		if err != nil {
			return err
		}
		if len(ms) == 0 {
			return ErrNotFound
		}
		m = ms[0]
	} else {
		var err error
		if m, err = s.get(ctx, orgID, principalID, id); err != nil {
			return err
		}
		if m.StartedBy != principalID {
			return fmt.Errorf("%w: only the person who started it ends it", ErrInvalid)
		}
	}
	action := "meeting.end"
	if admin && m.StartedBy != principalID {
		action = "meeting.end.admin"
	}
	return s.finish(ctx, orgID, principalID, m, action)
}

// finish stops a recording, marks the meeting ended, closes its room and leaves an audit row.
func (s *Service) finish(ctx context.Context, orgID, actorID string, m *Meeting, action string) error {
	if m.Recording {
		var egress string
		if err := s.db.QueryRow(ctx, `SELECT recording_id FROM meetings WHERE id=$1 AND org_id=$2`, m.ID, orgID).Scan(&egress); err == nil && egress != "" {
			_ = s.lk.stopRecording(ctx, egress, s.now())
			_, _ = s.db.Exec(ctx, `UPDATE meetings SET recording_id='' WHERE id=$1 AND org_id=$2`, m.ID, orgID)
		}
	}
	tx, err := s.db.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx) //nolint:errcheck
	tag, err := tx.Exec(ctx, `UPDATE meetings SET ended_at=now() WHERE id=$1 AND org_id=$2 AND ended_at IS NULL`, m.ID, orgID)
	if err != nil {
		return err
	}
	if tag.RowsAffected() > 0 {
		if err := audit.Record(ctx, tx, audit.Entry{OrgID: orgID, ActorID: actorID, Action: action, EntityType: "meeting", EntityID: m.ID, After: map[string]any{"title": m.Title}}); err != nil {
			return err
		}
	}
	if err := tx.Commit(ctx); err != nil {
		return err
	}
	_ = s.lk.deleteRoom(ctx, m.Room, s.now())
	// the breakout rooms close with the meeting, so nobody is left in one with nobody to come back to; the whole sweep is held to a few seconds
	bg, stop := context.WithTimeout(ctx, 8*time.Second)
	for n := 1; n <= MaxBreakouts; n++ {
		_ = s.lk.deleteRoom(bg, BreakoutRoom(m.Room, n), s.now())
	}
	stop()
	s.mu.Lock()
	delete(s.emptySince, m.ID)
	s.mu.Unlock()
	return nil
}

// Sweep ends every open meeting whose room has been empty for idle or longer and which is itself at least idle old, whoever started
// it and whatever has become of them. A room the server no longer has counts as empty. When the meetings server cannot be asked, nothing
// ends. It returns how many meetings it ended.
func (s *Service) Sweep(ctx context.Context, idle time.Duration) (int, error) {
	if !s.On() {
		return 0, nil
	}
	rows, err := s.db.Query(ctx, `SELECT m.id, m.org_id, m.title, m.room, m.started_by, m.recording_id <> '', m.started_at FROM meetings m WHERE m.ended_at IS NULL`)
	if err != nil {
		return 0, err
	}
	type open struct {
		m   Meeting
		org string
	}
	var all []open
	for rows.Next() {
		var o open
		if err := rows.Scan(&o.m.ID, &o.org, &o.m.Title, &o.m.Room, &o.m.StartedBy, &o.m.Recording, &o.m.StartedAt); err != nil {
			rows.Close()
			return 0, err
		}
		all = append(all, o)
	}
	rows.Close()
	ended := 0
	now := s.now()
	for _, o := range all {
		n, err := s.lk.participantCount(ctx, o.m.Room, now)
		if err != nil {
			continue
		}
		s.mu.Lock()
		if n > 0 {
			delete(s.emptySince, o.m.ID)
			s.mu.Unlock()
			continue
		}
		since, seen := s.emptySince[o.m.ID]
		if !seen {
			since = now
			s.emptySince[o.m.ID] = since
		}
		s.mu.Unlock()
		if now.Sub(since) < idle || now.Sub(o.m.StartedAt) < idle {
			continue
		}
		mm := o.m
		if err := s.finish(ctx, o.org, mm.StartedBy, &mm, "meeting.end.idle"); err == nil {
			ended++
		}
	}
	return ended, nil
}

// RunSweeper calls Sweep every interval until ctx ends.
func (s *Service) RunSweeper(ctx context.Context, every, idle time.Duration) {
	t := time.NewTicker(every)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
			sc, cancel := context.WithTimeout(ctx, every)
			_, _ = s.Sweep(sc, idle)
			cancel()
		}
	}
}

// StartRecording records the room to the meetings server's storage (Garage). Only the starter records.
func (s *Service) StartRecording(ctx context.Context, orgID, principalID, id string) error {
	m, err := s.get(ctx, orgID, principalID, id)
	if err != nil {
		return err
	}
	if m.StartedBy != principalID {
		return fmt.Errorf("%w: only the person who started it records it", ErrInvalid)
	}
	if m.Recording {
		return nil
	}
	file := fmt.Sprintf("hearth/%s/%s.mp4", orgID, m.Room)
	egress, err := s.lk.startRecording(ctx, m.Room, file, s.now())
	if err != nil {
		return err
	}
	tx, err := s.db.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx) //nolint:errcheck
	if _, err := tx.Exec(ctx, `UPDATE meetings SET recording_id=$3, recording_file=$4 WHERE id=$1 AND org_id=$2`, id, orgID, egress, file); err != nil {
		return err
	}
	if err := audit.Record(ctx, tx, audit.Entry{OrgID: orgID, ActorID: principalID, Action: "meeting.record", EntityType: "meeting", EntityID: id, After: map[string]any{"file": file}}); err != nil {
		return err
	}
	return tx.Commit(ctx)
}

// StopRecording ends the recording; the file stays where it was written.
func (s *Service) StopRecording(ctx context.Context, orgID, principalID, id string) error {
	m, err := s.get(ctx, orgID, principalID, id)
	if err != nil {
		return err
	}
	if m.StartedBy != principalID {
		return fmt.Errorf("%w: only the person who started it stops the recording", ErrInvalid)
	}
	var egress string
	if err := s.db.QueryRow(ctx, `SELECT recording_id FROM meetings WHERE id=$1 AND org_id=$2`, id, orgID).Scan(&egress); err != nil || egress == "" {
		return nil
	}
	if err := s.lk.stopRecording(ctx, egress, s.now()); err != nil {
		return err
	}
	_, err = s.db.Exec(ctx, `UPDATE meetings SET recording_id='' WHERE id=$1 AND org_id=$2`, id, orgID)
	return err
}

// realName is the person's own name, for the tile that shows their nickname. Empty when it cannot be read: the tile then shows no hover.
func (s *Service) realName(ctx context.Context, principalID string) string {
	var n string
	_ = s.db.QueryRow(ctx, `SELECT display_name FROM principals WHERE id = $1`, principalID).Scan(&n)
	return n
}
