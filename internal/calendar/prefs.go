package calendar

import (
	"context"
	"errors"
	"fmt"
	"hash/fnv"
	"regexp"
	"strings"
)

// Palette is the colours a calendar is given until its owner picks another. Each is dark enough to read as a border and a swatch on both
// the light and the dark page, and the event chip draws its words in the page's own text colour over a tint of it, so the words keep
// their contrast whichever one a person gets.
var Palette = []string{"#1a73e8", "#0b8043", "#8e24aa", "#d81b60", "#00838f", "#c77700", "#ef6c00", "#558b2f", "#d93025", "#00897b", "#5c6bc0", "#b5179e"}

// DefaultColor is the colour a calendar has before anybody changes it: the same one every session and on every machine, because it is
// worked out from the calendar's own key. The person's own calendar is always the first colour.
func DefaultColor(key string) string {
	switch key {
	case "me":
		return Palette[0]
	case HolidaysUS:
		return "#0b8043"
	case HolidaysMX:
		return "#d93025"
	}
	h := fnv.New32a()
	_, _ = h.Write([]byte(key))
	return Palette[1+int(h.Sum32())%(len(Palette)-1)]
}

// ListSaved is the row that says the person has saved which calendars are ticked.
const ListSaved = "_list"

// Pref is what one person chose for one calendar.
type Pref struct {
	Color string
	Shown bool
}

// Prefs is the list of calendars a person ticked and the colours they chose, kept per person.
type Prefs interface {
	CalendarPrefs(ctx context.Context, principalID string) (map[string]Pref, error)
	// SetShown replaces the calendars ticked with exactly these.
	SetShown(ctx context.Context, orgID, principalID string, targets []string) error
	// SetColor gives one calendar a colour, or "" to go back to its own.
	SetColor(ctx context.Context, orgID, principalID, target, color string) error
}

var _ Prefs = (*Service)(nil)

var hexColor = regexp.MustCompile(`^#[0-9a-fA-F]{6}$`)

// ErrBadPref is returned for a colour that is not #rrggbb or a calendar name that is not one.
var ErrBadPref = errors.New("calendar: that colour or calendar is not valid")

func goodTarget(t string) bool { return strings.TrimSpace(t) != "" && len(t) <= 64 }

// CalendarPrefs reads everything the person chose.
func (s *Service) CalendarPrefs(ctx context.Context, principalID string) (map[string]Pref, error) {
	rows, err := s.db.Query(ctx, `SELECT target, color, shown FROM calendar_prefs WHERE principal_id = $1`, principalID)
	if err != nil {
		return nil, fmt.Errorf("calendar: read prefs: %w", err)
	}
	defer rows.Close()
	out := map[string]Pref{}
	for rows.Next() {
		var t string
		var p Pref
		if err := rows.Scan(&t, &p.Color, &p.Shown); err != nil {
			return nil, err
		}
		out[t] = p
	}
	return out, rows.Err()
}

// SetShown ticks exactly these calendars and unticks every other the person has touched.
func (s *Service) SetShown(ctx context.Context, orgID, principalID string, targets []string) error {
	tx, err := s.db.Begin(ctx)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback(ctx) }()
	if _, err := tx.Exec(ctx, `UPDATE calendar_prefs SET shown = false WHERE principal_id = $1`, principalID); err != nil {
		return err
	}
	// "_list" marks that the person has saved their list, so a row made only for a colour is not read as "ticked nothing".
	targets = append([]string{ListSaved}, targets...)
	for _, t := range targets {
		if !goodTarget(t) {
			return ErrBadPref
		}
		if _, err := tx.Exec(ctx, `INSERT INTO calendar_prefs (org_id, principal_id, target, shown) VALUES ($1,$2,$3,true)
			ON CONFLICT (principal_id, target) DO UPDATE SET shown = true`, orgID, principalID, t); err != nil {
			return err
		}
	}
	return tx.Commit(ctx)
}

// SetColor keeps one colour. It leaves what is ticked alone.
func (s *Service) SetColor(ctx context.Context, orgID, principalID, target, color string) error {
	if !goodTarget(target) || (color != "" && !hexColor.MatchString(color)) {
		return ErrBadPref
	}
	_, err := s.db.Exec(ctx, `INSERT INTO calendar_prefs (org_id, principal_id, target, color) VALUES ($1,$2,$3,$4)
		ON CONFLICT (principal_id, target) DO UPDATE SET color = EXCLUDED.color`, orgID, principalID, target, strings.ToLower(color))
	if err != nil {
		return fmt.Errorf("calendar: set colour: %w", err)
	}
	return nil
}
