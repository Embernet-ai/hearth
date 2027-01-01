package calendar

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

// One event with attendees, the way Google Calendar keeps it (https://support.google.com/calendar/answer/37082): the event stays one record
// owned by its organizer and the people invited are rows beside it, each with an answer. A guest reads the organizer's event, so a change of
// time, title or place and a cancel reach them without a copy to keep in step, and the organizer reads the answers.

// Answers a guest can give.
const (
	AnswerNeeds = "needs"
	AnswerYes   = "yes"
	AnswerNo    = "no"
	AnswerMaybe = "maybe"
)

// ParseAnswer reads a form value into an answer a guest can give. "needs" is what an invitation starts as, not something to choose.
func ParseAnswer(v string) (string, bool) {
	switch strings.ToLower(strings.TrimSpace(v)) {
	case AnswerYes:
		return AnswerYes, true
	case AnswerNo:
		return AnswerNo, true
	case AnswerMaybe:
		return AnswerMaybe, true
	}
	return "", false
}

// Attendee is one person invited to an event, and what they answered.
type Attendee struct {
	ID, Name    string
	Response    string
	RespondedAt time.Time
}

// Kinds of note a guest or an organizer is told.
const (
	NoteInvite    = "invite"
	NoteChanged   = "changed"
	NoteCancelled = "cancelled"
	NoteAnswer    = "answer"
)

// Note is something a person is told about an event: an invitation, a change or a cancel (to a guest), an answer (to the organizer).
type Note struct {
	OrgID, To, Actor string
	Kind             string
	EventKey         string
	Title            string
	At               time.Time
	Place            string
	// AllDay says the event has no start time, so a reminder says it is today and not "starts at 00:00".
	AllDay bool
	// In is the zone of the person told: what the note says is their own clock. Nil reads the company's.
	In *time.Location
	// Answer is yes, no or maybe, for NoteAnswer.
	Answer string
	// Detail says what changed, for NoteChanged, and which part was cancelled, for NoteCancelled.
	Detail string
	// Stamp makes the note its own: two changes to one event are two notes.
	Stamp string
}

// Notifier tells people. The page gives it the inbox, push and mail; the calendar only says what happened.
type Notifier interface {
	Tell(ctx context.Context, n Note)
}

// GuestSource is a store that keeps events somewhere of its own (EmberOPS). GuestEvent reads one by id, as its organizer.
type GuestSource interface {
	GuestEvent(ctx context.Context, organizerID, id string) (*Entry, error)
}

// Attendees keeps who is invited to what.
type Attendees struct {
	db   *pgxpool.Pool
	ser  *SeriesService
	src  GuestSource
	note Notifier
}

// NewAttendees is the attendee list over Postgres. ser expands a repeating event for a guest.
func NewAttendees(db *pgxpool.Pool, ser *SeriesService) *Attendees {
	return &Attendees{db: db, ser: ser}
}

// WithNotifier says who tells people.
func (a *Attendees) WithNotifier(n Notifier) *Attendees { a.note = n; return a }

func (a *Attendees) tell(ctx context.Context, n Note) {
	if a.note != nil && n.To != "" && n.To != n.Actor {
		a.note.Tell(ctx, n)
	}
}

// KeyOf is the id attendees are kept under: the series for an occurrence, the event itself otherwise.
func KeyOf(id string) string {
	if s, _, ok := ParseOccurrenceID(id); ok {
		return s
	}
	return id
}

// Info reads what an event is called and when it starts, and whose it is, without regard to whether it was archived: a cancel is told
// about an event that is already gone. ok is false when no store here has it.
func (a *Attendees) Info(ctx context.Context, orgID, key string) (Entry, bool) {
	var e Entry
	var owner *string
	err := a.db.QueryRow(ctx, `SELECT title, location, starts_at, ends_at, all_day, principal_id::text FROM calendar_events WHERE id::text = $1 AND org_id = $2`, key, orgID).
		Scan(&e.Title, &e.Place, &e.StartsAt, &e.EndsAt, &e.AllDay, &owner)
	if err == nil {
		e.ID, e.Kind = key, KindEvent
		if owner != nil {
			e.OwnerID = *owner
		}
		return e, true
	}
	err = a.db.QueryRow(ctx, `SELECT title, location, starts_at, ends_at, all_day, principal_id::text FROM calendar_series WHERE id::text = $1 AND org_id = $2`, key, orgID).
		Scan(&e.Title, &e.Place, &e.StartsAt, &e.EndsAt, &e.AllDay, &owner)
	if err == nil {
		e.ID, e.Kind, e.SeriesID = key, KindEvent, key
		if owner != nil {
			e.OwnerID = *owner
		}
		return e, true
	}
	if a.src != nil {
		var org string
		if a.db.QueryRow(ctx, `SELECT organizer_id::text FROM calendar_attendees WHERE event_id = $1 AND org_id = $2 LIMIT 1`, key, orgID).Scan(&org) == nil {
			if r, err := a.src.GuestEvent(ctx, org, key); err == nil && r != nil {
				r.OwnerID = org
				return *r, true
			}
		}
	}
	return Entry{}, false
}

// OwnerOf is whose event this is, when a store here holds it.
func (a *Attendees) OwnerOf(ctx context.Context, orgID, key string) string {
	e, _ := a.Info(ctx, orgID, key)
	return e.OwnerID
}

// List is the people invited to one event, by name.
func (a *Attendees) List(ctx context.Context, orgID, key string) ([]Attendee, error) {
	m, err := a.ListMany(ctx, orgID, []string{key})
	return m[key], err
}

// ListMany is the people invited to each of the events named.
func (a *Attendees) ListMany(ctx context.Context, orgID string, keys []string) (map[string][]Attendee, error) {
	out := map[string][]Attendee{}
	if len(keys) == 0 {
		return out, nil
	}
	rows, err := a.db.Query(ctx, `SELECT t.event_id, t.principal_id::text, COALESCE(NULLIF(p.display_name,''), 'Unnamed'), t.response, COALESCE(t.responded_at, 'epoch')
		FROM calendar_attendees t JOIN principals p ON p.id = t.principal_id
		WHERE t.org_id = $1 AND t.event_id = ANY($2::text[]) ORDER BY p.display_name`, orgID, keys)
	if err != nil {
		return nil, fmt.Errorf("calendar: attendees: %w", err)
	}
	defer rows.Close()
	for rows.Next() {
		var key string
		var at Attendee
		if err := rows.Scan(&key, &at.ID, &at.Name, &at.Response, &at.RespondedAt); err != nil {
			return nil, err
		}
		out[key] = append(out[key], at)
	}
	return out, rows.Err()
}

// Invite adds guests to an event and tells each new one. Only people in the organisation who are active are added, the organizer never,
// and one already invited keeps their answer. It returns who was newly invited.
func (a *Attendees) Invite(ctx context.Context, orgID, ownerID, actorID, key string, info Entry, guests []string) ([]string, error) {
	if len(guests) == 0 || key == "" {
		return nil, nil
	}
	rows, err := a.db.Query(ctx, `INSERT INTO calendar_attendees (event_id, org_id, principal_id, organizer_id)
		SELECT $1, $2, p.id, $3::uuid FROM principals p
		 WHERE p.org_id = $2 AND p.id::text = ANY($4::text[]) AND p.kind = 'user' AND p.status = 'active' AND p.id <> $3::uuid
		ON CONFLICT (event_id, principal_id) DO NOTHING RETURNING principal_id::text`, key, orgID, ownerID, guests)
	if err != nil {
		return nil, fmt.Errorf("calendar: invite: %w", err)
	}
	var added []string
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			rows.Close()
			return nil, err
		}
		added = append(added, id)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, err
	}
	for _, g := range added {
		a.tell(ctx, Note{OrgID: orgID, To: g, Actor: actorID, Kind: NoteInvite, EventKey: key, Title: info.Title, At: info.StartsAt, AllDay: info.AllDay, Place: info.Place})
	}
	return added, nil
}

// Uninvite takes a guest off an event and tells them it is no longer theirs.
func (a *Attendees) Uninvite(ctx context.Context, orgID, actorID, key, guestID string, info Entry) error {
	tag, err := a.db.Exec(ctx, `DELETE FROM calendar_attendees WHERE org_id = $1 AND event_id = $2 AND principal_id::text = $3`, orgID, key, guestID)
	if err != nil {
		return fmt.Errorf("calendar: uninvite: %w", err)
	}
	if tag.RowsAffected() > 0 {
		a.tell(ctx, Note{OrgID: orgID, To: guestID, Actor: actorID, Kind: NoteCancelled, EventKey: key, Title: info.Title, At: info.StartsAt, AllDay: info.AllDay, Place: info.Place})
	}
	return nil
}

// SetGuests makes the guest list exactly this one: new people are invited, and people no longer on it are taken off and told.
func (a *Attendees) SetGuests(ctx context.Context, orgID, ownerID, actorID, key string, info Entry, guests []string) error {
	cur, err := a.List(ctx, orgID, key)
	if err != nil {
		return err
	}
	want := map[string]bool{}
	for _, g := range guests {
		want[g] = true
	}
	for _, c := range cur {
		if !want[c.ID] {
			if err := a.Uninvite(ctx, orgID, actorID, key, c.ID, info); err != nil {
				return err
			}
		}
	}
	_, err = a.Invite(ctx, orgID, ownerID, actorID, key, info, guests)
	return err
}

// Respond records a guest's answer and tells the organizer. A person who was not invited gets ErrNotFound.
func (a *Attendees) Respond(ctx context.Context, orgID, who, key, answer string) error {
	if _, ok := ParseAnswer(answer); !ok {
		return errors.New("calendar: answer yes, no or maybe")
	}
	var organizer string
	err := a.db.QueryRow(ctx, `UPDATE calendar_attendees SET response = $4, responded_at = now()
		WHERE org_id = $1 AND principal_id::text = $2 AND event_id = $3 RETURNING organizer_id::text`, orgID, who, key, answer).Scan(&organizer)
	if errors.Is(err, pgx.ErrNoRows) {
		return ErrNotFound
	}
	if err != nil {
		return fmt.Errorf("calendar: respond: %w", err)
	}
	info, _ := a.Info(ctx, orgID, key)
	a.tell(ctx, Note{OrgID: orgID, To: organizer, Actor: who, Kind: NoteAnswer, EventKey: key, Title: info.Title, At: info.StartsAt, AllDay: info.AllDay, Answer: answer})
	return nil
}

// Changed tells every guest that the organizer changed an event. detail says what is now true ("now Tue 6 Jan at 14:00").
func (a *Attendees) Changed(ctx context.Context, orgID, actorID, key string, now Entry, detail string) {
	cur, _ := a.List(ctx, orgID, key)
	stamp := time.Now().UTC().Format(time.RFC3339Nano)
	for _, g := range cur {
		a.tell(ctx, Note{OrgID: orgID, To: g.ID, Actor: actorID, Kind: NoteChanged, EventKey: key, Title: now.Title, At: now.StartsAt, AllDay: now.AllDay, Place: now.Place, Detail: detail, Stamp: stamp})
	}
}

// Cancelled tells every guest that an event, or part of a repeating one, was cancelled. guests are read before the event was removed.
func (a *Attendees) Cancelled(ctx context.Context, orgID, actorID, key string, guests []Attendee, info Entry, detail string) {
	stamp := time.Now().UTC().Format(time.RFC3339Nano)
	for _, g := range guests {
		a.tell(ctx, Note{OrgID: orgID, To: g.ID, Actor: actorID, Kind: NoteCancelled, EventKey: key, Title: info.Title, At: info.StartsAt, AllDay: info.AllDay, Place: info.Place, Detail: detail, Stamp: stamp})
	}
}

// Decorate puts each event's guest list on it, and the viewer's own answer when they are one of the guests.
func (a *Attendees) Decorate(ctx context.Context, orgID, viewerID string, es []Entry) {
	var keys []string
	seen := map[string]bool{}
	for _, e := range es {
		if e.Kind != KindEvent || e.Masked || e.ID == "" {
			continue
		}
		k := e.SeriesID
		if k == "" {
			k = e.ID
		}
		if !seen[k] {
			seen[k] = true
			keys = append(keys, k)
		}
	}
	list, err := a.ListMany(ctx, orgID, keys)
	if err != nil || len(list) == 0 {
		return
	}
	for i := range es {
		k := es[i].SeriesID
		if k == "" {
			k = es[i].ID
		}
		at, ok := list[k]
		if !ok || es[i].Masked || es[i].Kind != KindEvent {
			continue
		}
		es[i].Attendees = at
		for _, g := range at {
			if g.ID == viewerID {
				es[i].MyResponse = g.Response
			}
		}
	}
}

// ForGuest is the events somebody else organized that this person was invited to, in a window, read from the organizer's event so every
// change shows. A repeating event is expanded; a cancelled one is not there.
func (a *Attendees) ForGuest(ctx context.Context, orgID, viewerID string, from, to time.Time) ([]Entry, error) {
	rows, err := a.db.Query(ctx, `SELECT t.event_id, t.organizer_id::text, COALESCE(NULLIF(op.display_name,''), ''), t.response
		FROM calendar_attendees t JOIN principals op ON op.id = t.organizer_id
		WHERE t.org_id = $1 AND t.principal_id::text = $2`, orgID, viewerID)
	if err != nil {
		return nil, fmt.Errorf("calendar: invitations: %w", err)
	}
	type inv struct{ organizer, name, resp string }
	mine := map[string]inv{}
	var ids []string
	for rows.Next() {
		var id string
		var v inv
		if err := rows.Scan(&id, &v.organizer, &v.name, &v.resp); err != nil {
			rows.Close()
			return nil, err
		}
		mine[id] = v
		ids = append(ids, id)
	}
	rows.Close()
	if err := rows.Err(); err != nil || len(ids) == 0 {
		return nil, err
	}
	found := map[string]bool{}
	var out []Entry
	mark := func(e *Entry, v inv) {
		e.Kind, e.OwnerID, e.Organizer, e.GuestOf, e.MyResponse, e.Key, e.Private, e.Masked = KindEvent, v.organizer, v.name, true, v.resp, "me", false, false
	}

	ev, err := a.db.Query(ctx, `SELECT e.id::text, e.title, e.notes, e.location, e.starts_at, e.ends_at, e.all_day, e.deleted_at IS NOT NULL
		FROM calendar_events e WHERE e.org_id = $1 AND e.id::text = ANY($2::text[])`, orgID, ids)
	if err != nil {
		return nil, fmt.Errorf("calendar: invited events: %w", err)
	}
	for ev.Next() {
		var e Entry
		var gone bool
		if err := ev.Scan(&e.ID, &e.Title, &e.Notes, &e.Place, &e.StartsAt, &e.EndsAt, &e.AllDay, &gone); err != nil {
			ev.Close()
			return nil, err
		}
		found[e.ID] = true
		if gone || !e.StartsAt.Before(to) || e.EndsAt.Before(from) {
			continue
		}
		mark(&e, mine[e.ID])
		out = append(out, e)
	}
	ev.Close()
	if err := ev.Err(); err != nil {
		return nil, err
	}

	if a.ser != nil {
		sr, err := a.db.Query(ctx, `SELECT `+seriesCols+` FROM calendar_series s WHERE s.org_id = $1 AND s.id::text = ANY($2::text[])`, orgID, ids)
		if err != nil {
			return nil, fmt.Errorf("calendar: invited series: %w", err)
		}
		var list []*Series
		for sr.Next() {
			x, err := scanSeries(sr)
			if err != nil {
				sr.Close()
				return nil, err
			}
			found[x.ID] = true
			if !x.Archived {
				list = append(list, x)
			}
		}
		sr.Close()
		if err := sr.Err(); err != nil {
			return nil, err
		}
		if err := a.ser.loadExceptions(ctx, list); err != nil {
			return nil, err
		}
		for _, x := range list {
			es, err := x.Expand(from, to)
			if err != nil {
				continue
			}
			for i := range es {
				mark(&es[i], mine[x.ID])
				es[i].OwnerID = mine[x.ID].organizer
				es[i].SpaceID = ""
				out = append(out, es[i])
			}
		}
	}

	if a.src != nil {
		for _, id := range ids {
			if found[id] {
				continue
			}
			e, err := a.src.GuestEvent(ctx, mine[id].organizer, id)
			if err != nil || e == nil || !e.StartsAt.Before(to) || e.EndsAt.Before(from) {
				continue
			}
			mark(e, mine[id])
			out = append(out, *e)
		}
	}
	return out, nil
}
