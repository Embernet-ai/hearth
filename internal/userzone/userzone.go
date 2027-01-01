// Package userzone is where Hearth keeps the time zone each person reads their clock in. The company zone (companyzone) is what a
// person with no zone of their own reads, and what a company-wide rule (a daily report's deadline, a pay week) is counted in; this is
// for everything that is about one person: the time a reminder says, the day their calendar opens on, the hour their digest arrives.
//
// A zone is an IANA name, never a fixed offset, so daylight saving is read from the zone on the day in question (RFC 5545 section
// 3.3.5 and 3.6.5 work the same way: a local time plus a TZID, with the offset looked up for that date). What is stored everywhere else
// stays an instant.
package userzone

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"sync"
	"time"
	_ "time/tzdata"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

// Where a zone came from. A person's own pick is never replaced by a device.
const (
	SourceDevice = "device"
	SourceChosen = "chosen"
)

// Valid reads a zone name from a person or a device. It answers the location and nil, or an error saying what is wrong. "Local" and
// the empty name are refused because they mean the server's zone, and a fixed offset such as "UTC+2" is refused because it has no
// daylight saving to read.
func Valid(name string) (*time.Location, error) {
	name = strings.TrimSpace(name)
	if name == "" || len(name) > 64 {
		return nil, errors.New("pick a time zone from the list, for example America/Mexico_City")
	}
	if strings.EqualFold(name, "Local") {
		return nil, errors.New("pick a time zone by its name, for example America/Mexico_City")
	}
	loc, err := time.LoadLocation(name)
	if err != nil {
		return nil, fmt.Errorf("%q is not a time zone, pick one from the list, for example America/Mexico_City", name)
	}
	return loc, nil
}

// Meaningless is a zone a device reports when nobody has set it, which says nothing about where the person is. A device that says UTC
// is not taken as their zone; the next report, or their own pick, is.
func Meaningless(name string) bool {
	switch strings.TrimSpace(name) {
	case "UTC", "Etc/UTC", "Etc/GMT", "GMT", "Etc/Unknown", "Etc/Zulu", "Zulu", "UCT", "Etc/UCT":
		return true
	}
	return false
}

// Zone is one person's zone as stored.
type Zone struct {
	Name   string
	Source string
	Loc    *time.Location
}

type cached struct {
	z    Zone
	have bool
	at   time.Time
}

// Service reads and writes the zones.
type Service struct {
	db      *pgxpool.Pool
	company func() *time.Location
	mu      sync.Mutex
	cache   map[string]cached
	ttl     time.Duration
}

// New is the service over the database. A nil pool answers the company zone for everyone, which is what a test with no database wants.
func New(db *pgxpool.Pool) *Service {
	return &Service{db: db, company: func() *time.Location { return time.Local }, cache: map[string]cached{}, ttl: 30 * time.Second}
}

// Company is the zone a person with none of their own reads.
func (s *Service) Company() *time.Location {
	if s == nil {
		return time.Local
	}
	return s.company()
}

// Lookup is the stored zone for a person, and false when they have none yet.
func (s *Service) Lookup(ctx context.Context, principalID string) (Zone, bool) {
	if s == nil || s.db == nil || principalID == "" {
		return Zone{}, false
	}
	s.mu.Lock()
	if c, ok := s.cache[principalID]; ok && time.Since(c.at) < s.ttl {
		s.mu.Unlock()
		return c.z, c.have
	}
	s.mu.Unlock()
	var z Zone
	err := s.db.QueryRow(ctx, `SELECT zone, source FROM principal_zones WHERE principal_id = $1`, principalID).Scan(&z.Name, &z.Source)
	have := err == nil
	if err != nil && !errors.Is(err, pgx.ErrNoRows) {
		return Zone{}, false // a database that does not answer is not a reason to cache "none"
	}
	if have {
		loc, lerr := time.LoadLocation(z.Name)
		if lerr != nil {
			have = false
		} else {
			z.Loc = loc
		}
	}
	s.mu.Lock()
	s.cache[principalID] = cached{z: z, have: have, at: time.Now()}
	s.mu.Unlock()
	return z, have
}

// Of is the location a person reads their clock in: their own zone, or the company zone when they have none.
func (s *Service) Of(ctx context.Context, principalID string) *time.Location {
	if z, ok := s.Lookup(ctx, principalID); ok {
		return z.Loc
	}
	return s.Company()
}

// Device takes the zone a device reports, the first time only. It answers whether it was taken. A person who already has a zone, their
// own pick or an earlier device, keeps it; a name that says nothing (UTC) is not taken.
func (s *Service) Device(ctx context.Context, principalID, name string) (bool, error) {
	if s == nil || s.db == nil {
		return false, errors.New("userzone: no database")
	}
	name = strings.TrimSpace(name)
	if _, err := Valid(name); err != nil {
		return false, err
	}
	if Meaningless(name) {
		return false, nil
	}
	tag, err := s.db.Exec(ctx, `
		INSERT INTO principal_zones (principal_id, zone, source) VALUES ($1, $2, 'device')
		ON CONFLICT (principal_id) DO NOTHING`, principalID, name)
	if err != nil {
		return false, fmt.Errorf("userzone: device zone: %w", err)
	}
	s.forget(principalID)
	return tag.RowsAffected() == 1, nil
}

// Choose is a person's own pick in Settings. It replaces whatever was there and is never replaced by a device.
func (s *Service) Choose(ctx context.Context, principalID, name string) (Zone, error) {
	if s == nil || s.db == nil {
		return Zone{}, errors.New("userzone: no database")
	}
	name = strings.TrimSpace(name)
	loc, err := Valid(name)
	if err != nil {
		return Zone{}, err
	}
	if _, err := s.db.Exec(ctx, `
		INSERT INTO principal_zones (principal_id, zone, source) VALUES ($1, $2, 'chosen')
		ON CONFLICT (principal_id) DO UPDATE SET zone = EXCLUDED.zone, source = 'chosen', updated_at = now()`, principalID, name); err != nil {
		return Zone{}, fmt.Errorf("userzone: choose: %w", err)
	}
	s.forget(principalID)
	return Zone{Name: name, Source: SourceChosen, Loc: loc}, nil
}

func (s *Service) forget(principalID string) {
	s.mu.Lock()
	delete(s.cache, principalID)
	s.mu.Unlock()
}

type ctxKey struct{}

// With carries a request's zone down to whatever formats a time for that person.
func With(ctx context.Context, loc *time.Location) context.Context {
	return context.WithValue(ctx, ctxKey{}, loc)
}

// From is the request's zone, and the process's local zone (the company's) when none was set.
func From(ctx context.Context) *time.Location {
	if loc, ok := ctx.Value(ctxKey{}).(*time.Location); ok && loc != nil {
		return loc
	}
	return time.Local
}

// Date is the calendar date of an instant as a person in loc reads it, as a midnight in loc. It is how a day is counted for somebody.
func Date(t time.Time, loc *time.Location) time.Time {
	t = t.In(loc)
	return time.Date(t.Year(), t.Month(), t.Day(), 0, 0, 0, 0, loc)
}

// Float is an all-day date that reads the same to everybody: the wall date of t as it was written (in t's own location), made into a
// midnight in loc. An all-day event on 5 January is on 5 January in Cleveland, Mexico City and Buenos Aires, not on the 4th for the
// people west of where it was made.
func Float(t time.Time, loc *time.Location) time.Time {
	return time.Date(t.Year(), t.Month(), t.Day(), 0, 0, 0, 0, loc)
}

// ParseLocal reads a clock a person typed (no zone in the text) on their own clock. Go leaves a time the clocks skip unspecified (time.Date);
// RFC 5545 section 3.3.5 says it is read with the offset from before the gap, so 02:30 on the night the clocks go forward is 03:30 summer
// time, and that is what is done here. A time that is repeated is its first occurrence.
func ParseLocal(layout, v string, loc *time.Location) (time.Time, error) {
	t, err := time.ParseInLocation(layout, v, loc)
	if err != nil {
		return t, err
	}
	u, err := time.Parse(layout, v)
	if err != nil {
		return t, err
	}
	g := t.In(loc)
	if g.Year() == u.Year() && g.Month() == u.Month() && g.Day() == u.Day() && g.Hour() == u.Hour() && g.Minute() == u.Minute() {
		return t, nil
	}
	_, off := time.Date(u.Year(), u.Month(), u.Day()-1, u.Hour(), u.Minute(), 0, 0, loc).Zone()
	return u.Add(-time.Duration(off) * time.Second), nil
}
