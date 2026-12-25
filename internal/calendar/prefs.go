package calendar

import (
	"context"
	"errors"
	"fmt"
	"hash/fnv"
	"regexp"
	"sort"
	"strings"
)

// Palette is the colours a calendar is given until its owner picks another. Each is dark enough to read as a border and a swatch on both
// the light and the dark page, and the event chip draws its words in the page's own text colour over a tint of it, so the words keep
// their contrast whichever one a person gets.
var Palette = []string{"#8e24aa", "#0b8043", "#00897b", "#c77700", "#ef6c00", "#558b2f", "#b5179e", "#6d4c41", "#7cb342", "#9e9d24", "#2e7d32", "#6a1b9a", "#00796b", "#00acc1"}

// The colours that belong to three people and nobody else: the palette holds no red, no blue and no white, so nobody else looks like them.
// Which person has which is a setting on the person (principals.calendar_color), not a name in code.

// DistinctColors gives each key its own colour from the palette, so two people on one page never share one. A key starts at the colour its
// own name always has and takes the next free one if another key on the page already holds that, which Google Calendar does too. Keys that
// run past the palette repeat from the start. The result depends only on the keys, in sorted order, so every session sees the same colours.
func DistinctColors(keys []string) map[string]string {
	sorted := append([]string(nil), keys...)
	rank := func(k string) int {
		switch k {
		case "me":
			return 0
		case HolidaysUS, HolidaysMX, HolidaysAR, HolidaysCL, HolidaysBO:
			return 1
		}
		return 2
	}
	sort.Slice(sorted, func(i, j int) bool {
		if ri, rj := rank(sorted[i]), rank(sorted[j]); ri != rj {
			return ri < rj
		}
		return sorted[i] < sorted[j]
	})
	out := map[string]string{}
	used := map[string]bool{}
	for _, k := range sorted {
		c := DefaultColor(k)
		for i := 0; used[c] && i < len(Palette); i++ {
			c = Palette[(paletteIndex(c)+1)%len(Palette)]
		}
		if used[c] && len(used) >= len(Palette) {
			used = map[string]bool{}
		}
		used[c] = true
		out[k] = c
	}
	return out
}

func paletteIndex(c string) int {
	for i, p := range Palette {
		if p == c {
			return i
		}
	}
	return 0
}

// DefaultColor is the colour a calendar has before anybody changes it: the same one every session and on every machine, because it is
// worked out from the calendar's own key. The person's own calendar is always the first colour.
func DefaultColor(key string) string {
	switch key {
	case "me":
		return Palette[0]
	case HolidaysUS:
		return "#0b8043"
	case HolidaysMX:
		return "#e65100"
	case HolidaysAR:
		return "#00acc1"
	case HolidaysCL:
		return "#b5179e"
	case HolidaysBO:
		return "#9e9d24"
	}
	h := fnv.New32a()
	_, _ = h.Write([]byte(key))
	return Palette[1+int(h.Sum32())%(len(Palette)-1)]
}

// Pins reads the colour each person is pinned to, by person id. A pin wins over the palette.
func (s *Service) Pins(ctx context.Context, orgID string) (map[string]string, error) {
	rows, err := s.db.Query(ctx, `SELECT id, calendar_color FROM principals WHERE org_id = $1 AND calendar_color IS NOT NULL`, orgID)
	if err != nil {
		return nil, fmt.Errorf("calendar: read pins: %w", err)
	}
	defer rows.Close()
	out := map[string]string{}
	for rows.Next() {
		var id, c string
		if err := rows.Scan(&id, &c); err != nil {
			return nil, err
		}
		out[id] = strings.ToLower(c)
	}
	return out, rows.Err()
}

// SetPin pins a person to a colour, or "" to let the palette colour them again.
func (s *Service) SetPin(ctx context.Context, orgID, personID, color string) error {
	if color != "" && !hexColor.MatchString(color) {
		return ErrBadPref
	}
	var c any
	if color != "" {
		c = strings.ToLower(color)
	}
	tag, err := s.db.Exec(ctx, `UPDATE principals SET calendar_color = $3 WHERE org_id = $1 AND id = $2 AND kind = 'user'`, orgID, personID, c)
	if err != nil {
		return fmt.Errorf("calendar: set pin: %w", err)
	}
	if tag.RowsAffected() == 0 {
		return ErrBadPref
	}
	return nil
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
