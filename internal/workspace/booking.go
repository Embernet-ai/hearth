package workspace

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"regexp"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
)

// Resource is a room or anything else people book.
type Resource struct {
	ID       string
	Name     string
	Kind     string
	Capacity int
	Location string
	Archived bool
}

// BookingPage is a person's public page that books their time.
type BookingPage struct {
	ID          string
	OwnerID     string
	Owner       string
	Slug        string
	Title       string
	Description string
	Minutes     int
	BufferMin   int
	DaysAhead   int
	Weekdays    []int32
	StartMin    int
	EndMin      int
	TZ          string
	ResourceID  string
	Archived    bool
}

// Booking is a booked slot, on a person's page or on a room.
type Booking struct {
	ID         string
	PageID     string
	ResourceID string
	Resource   string
	HostID     string
	Host       string
	Title      string
	Starts     time.Time
	Ends       time.Time
	GuestName  string
	GuestEmail string
	BookedBy   string
	Cancelled  bool
	// CancelToken is shown to the person who booked, and only to them.
	CancelToken string
}

// Slot is a time a booking page offers.
type Slot struct {
	Starts time.Time
	Ends   time.Time
}

var slugRE = regexp.MustCompile(`^[a-z0-9][a-z0-9-]{1,60}$`)

// ---- resources ----

// Resources lists rooms and equipment. Archived ones come only when asked for.
func (s *Service) Resources(ctx context.Context, orgID string, withArchived bool) ([]Resource, error) {
	q := `SELECT id::text, name, kind, capacity, location, archived_at IS NOT NULL FROM booking_resources WHERE org_id=$1`
	if !withArchived {
		q += ` AND archived_at IS NULL`
	}
	rows, err := s.db.Query(ctx, q+` ORDER BY lower(name)`, orgID)
	if err != nil {
		return nil, fmt.Errorf("workspace: resources: %w", err)
	}
	defer rows.Close()
	var out []Resource
	for rows.Next() {
		var r Resource
		if err := rows.Scan(&r.ID, &r.Name, &r.Kind, &r.Capacity, &r.Location, &r.Archived); err != nil {
			return nil, err
		}
		out = append(out, r)
	}
	return out, rows.Err()
}

// AddResource makes a room. An admin only.
func (s *Service) AddResource(ctx context.Context, orgID, actor string, r Resource) (*Resource, error) {
	if err := s.admin(ctx, orgID, actor); err != nil {
		return nil, err
	}
	r.Name, r.Location = clean(r.Name), clean(r.Location)
	if r.Name == "" {
		return nil, invalid("a room needs a name")
	}
	if r.Kind == "" {
		r.Kind = "room"
	}
	if r.Capacity < 0 {
		return nil, invalid("capacity cannot be negative")
	}
	r.ID = uuid.NewString()
	err := s.tx(ctx, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, `INSERT INTO booking_resources (id, org_id, name, kind, capacity, location, created_by) VALUES ($1,$2,$3,$4,$5,$6,$7)`,
			r.ID, orgID, r.Name, r.Kind, r.Capacity, r.Location, actor); err != nil {
			return conflictOr(err, "a room with that name exists")
		}
		return record(ctx, tx, orgID, actor, "booking.resource.add", "booking_resource", r.ID, map[string]any{"name": r.Name, "kind": r.Kind})
	})
	if err != nil {
		return nil, err
	}
	return &r, nil
}

// SetResourceArchived archives a room (it leaves the list and takes no new bookings) or restores it. An admin only.
func (s *Service) SetResourceArchived(ctx context.Context, orgID, actor, id string, archived bool) error {
	if err := s.admin(ctx, orgID, actor); err != nil {
		return err
	}
	return s.tx(ctx, func(tx pgx.Tx) error {
		q, action := `UPDATE booking_resources SET archived_at=NULL WHERE id=$1 AND org_id=$2 AND archived_at IS NOT NULL`, "booking.resource.restore"
		if archived {
			q, action = `UPDATE booking_resources SET archived_at=now() WHERE id=$1 AND org_id=$2 AND archived_at IS NULL`, "booking.resource.archive"
		}
		tag, err := tx.Exec(ctx, q, id, orgID)
		if err != nil {
			return conflictOr(invalidID(err), "a room with that name exists")
		}
		if tag.RowsAffected() == 0 {
			return ErrNotFound
		}
		return record(ctx, tx, orgID, actor, action, "booking_resource", id, nil)
	})
}

func conflictOr(err error, msg string) error {
	if err != nil && strings.Contains(err.Error(), "23505") || err != nil && strings.Contains(err.Error(), "duplicate key") {
		return fmt.Errorf("%w: %s", ErrConflict, msg)
	}
	return err
}

// ---- conflicts ----

// busy reports whether the target (a person, a room, or both) has something overlapping the window. It runs in the booking's
// transaction after taking a lock on each target, so two people cannot both take the last slot.
func busy(ctx context.Context, tx pgx.Tx, orgID, hostID, resourceID string, from, to time.Time) (bool, error) {
	var n int
	err := tx.QueryRow(ctx, `SELECT
		(SELECT count(*) FROM bookings b WHERE b.org_id=$1 AND b.cancelled_at IS NULL AND b.starts_at < $5 AND b.ends_at > $4
		   AND (($2 <> '' AND b.host_id = nullif($2,'')::uuid) OR ($3 <> '' AND b.resource_id = nullif($3,'')::uuid)))
		+ (SELECT count(*) FROM calendar_events e WHERE $2 <> '' AND e.principal_id = nullif($2,'')::uuid AND e.starts_at < $5 AND e.ends_at > $4 AND e.all_day = false)`,
		orgID, hostID, resourceID, from, to).Scan(&n)
	return n > 0, err
}

func lock(ctx context.Context, tx pgx.Tx, ids ...string) error {
	for _, id := range ids {
		if id == "" {
			continue
		}
		if _, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock(hashtext($1))`, "booking:"+id); err != nil {
			return err
		}
	}
	return nil
}

func newToken() string {
	b := make([]byte, 24)
	_, _ = rand.Read(b)
	return hex.EncodeToString(b)
}

// ---- rooms ----

// BookResource books a room for the person. It refuses a time the room, or the person, is already taken.
func (s *Service) BookResource(ctx context.Context, orgID, actor, resourceID, title string, from, to time.Time) (*Booking, error) {
	title = clean(title)
	if title == "" {
		return nil, invalid("say what the booking is for")
	}
	if !to.After(from) {
		return nil, invalid("it must end after it starts")
	}
	if to.Sub(from) > 24*time.Hour {
		return nil, invalid("a booking is at most a day")
	}
	b := Booking{ID: uuid.NewString(), ResourceID: resourceID, Title: title, Starts: from, Ends: to, BookedBy: actor, HostID: actor, CancelToken: newToken()}
	err := s.tx(ctx, func(tx pgx.Tx) error {
		var archived *time.Time
		if err := tx.QueryRow(ctx, `SELECT name, archived_at FROM booking_resources WHERE id=$1::uuid AND org_id=$2`, resourceID, orgID).Scan(&b.Resource, &archived); err != nil {
			return ErrNotFound
		}
		if archived != nil {
			return invalid("that room is archived")
		}
		if err := lock(ctx, tx, resourceID); err != nil {
			return err
		}
		if taken, err := busy(ctx, tx, orgID, "", resourceID, from, to); err != nil {
			return err
		} else if taken {
			return fmt.Errorf("%w: %s is already booked then", ErrConflict, b.Resource)
		}
		ev, err := s.putEvent(ctx, tx, orgID, actor, title, b.Resource, from, to)
		if err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `INSERT INTO bookings (id, org_id, resource_id, host_id, title, starts_at, ends_at, booked_by, event_id, cancel_token)
			VALUES ($1,$2,$3::uuid,$4::uuid,$5,$6,$7,$4::uuid,$8,$9)`, b.ID, orgID, resourceID, actor, title, from, to, ev, b.CancelToken); err != nil {
			return err
		}
		return record(ctx, tx, orgID, actor, "booking.room", "booking", b.ID, map[string]any{"room": b.Resource, "starts": from, "ends": to})
	})
	if err != nil {
		return nil, err
	}
	return &b, nil
}

// putEvent puts the booking on a person's own calendar and returns the event id.
func (s *Service) putEvent(ctx context.Context, tx pgx.Tx, orgID, person, title, where string, from, to time.Time) (string, error) {
	id := uuid.NewString()
	_, err := tx.Exec(ctx, `INSERT INTO calendar_events (id, org_id, principal_id, title, location, starts_at, ends_at, created_by)
		VALUES ($1,$2,$3::uuid,$4,$5,$6,$7,$3::uuid)`, id, orgID, person, title, where, from, to)
	return id, err
}

const selectBooking = `SELECT b.id::text, coalesce(b.page_id::text,''), coalesce(b.resource_id::text,''), coalesce(r.name,''), coalesce(b.host_id::text,''),
	coalesce(h.display_name,''), b.title, b.starts_at, b.ends_at, b.guest_name, b.guest_email, coalesce(b.booked_by::text,''), b.cancelled_at IS NOT NULL
	FROM bookings b LEFT JOIN booking_resources r ON r.id=b.resource_id LEFT JOIN principals h ON h.id=b.host_id`

func scanBookings(rows pgx.Rows) ([]Booking, error) {
	defer rows.Close()
	var out []Booking
	for rows.Next() {
		var b Booking
		if err := rows.Scan(&b.ID, &b.PageID, &b.ResourceID, &b.Resource, &b.HostID, &b.Host, &b.Title, &b.Starts, &b.Ends, &b.GuestName, &b.GuestEmail, &b.BookedBy, &b.Cancelled); err != nil {
			return nil, err
		}
		out = append(out, b)
	}
	return out, rows.Err()
}

// Bookings lists bookings in a window, for one room or for everybody's. Cancelled ones come only when asked for.
func (s *Service) Bookings(ctx context.Context, orgID, resourceID string, from, to time.Time, withCancelled bool) ([]Booking, error) {
	q := selectBooking + ` WHERE b.org_id=$1 AND b.starts_at < $3 AND b.ends_at > $2 AND ($4 = '' OR b.resource_id = nullif($4,'')::uuid)`
	if !withCancelled {
		q += ` AND b.cancelled_at IS NULL`
	}
	rows, err := s.db.Query(ctx, q+` ORDER BY b.starts_at`, orgID, from, to, resourceID)
	if err != nil {
		return nil, fmt.Errorf("workspace: bookings: %w", err)
	}
	return scanBookings(rows)
}

// CancelBooking cancels a booking. The booker, the host or an admin may. The row stays, marked cancelled.
func (s *Service) CancelBooking(ctx context.Context, orgID, actor, id string) error {
	isAdmin := s.admin(ctx, orgID, actor) == nil
	return s.tx(ctx, func(tx pgx.Tx) error {
		return s.cancel(ctx, tx, orgID, actor, `b.id = $1::uuid AND ($3 OR b.booked_by = $4::uuid OR b.host_id = $4::uuid)`, id, isAdmin)
	})
}

// CancelByToken cancels the booking whose token it is: the link a guest was shown.
func (s *Service) CancelByToken(ctx context.Context, token string) error {
	return s.tx(ctx, func(tx pgx.Tx) error {
		return s.cancel(ctx, tx, "", "", `b.cancel_token = $1`, token, false)
	})
}

func (s *Service) cancel(ctx context.Context, tx pgx.Tx, orgID, actor, where, key string, isAdmin bool) error {
	args := []any{key}
	if strings.Contains(where, "$3") {
		args = []any{key, orgID, isAdmin, actor}
		where = strings.Replace(where, "b.id = $1::uuid", "b.id = $1::uuid AND b.org_id = $2::uuid", 1)
	}
	var id, org, ev string
	err := tx.QueryRow(ctx, `UPDATE bookings b SET cancelled_at=now() WHERE `+where+` AND b.cancelled_at IS NULL
		RETURNING b.id::text, b.org_id::text, coalesce(b.event_id::text,'')`, args...).Scan(&id, &org, &ev)
	if err != nil {
		if err == pgx.ErrNoRows || strings.Contains(err.Error(), "invalid input syntax") {
			return ErrNotFound
		}
		return err
	}
	if ev != "" {
		if _, err := tx.Exec(ctx, `DELETE FROM calendar_events WHERE id=$1::uuid`, ev); err != nil {
			return err
		}
	}
	return record(ctx, tx, org, actor, "booking.cancel", "booking", id, nil)
}

// ---- pages ----

func validPage(p *BookingPage) error {
	p.Slug, p.Title, p.Description = strings.ToLower(clean(p.Slug)), clean(p.Title), clean(p.Description)
	if !slugRE.MatchString(p.Slug) {
		return invalid("the address is 2 to 61 letters, numbers and dashes")
	}
	if p.Title == "" {
		return invalid("a booking page needs a title")
	}
	if p.Minutes == 0 {
		p.Minutes = 30
	}
	if p.Minutes < 5 || p.Minutes > 480 {
		return invalid("a meeting is 5 to 480 minutes")
	}
	if p.BufferMin < 0 || p.BufferMin > 240 {
		return invalid("the gap between meetings is 0 to 240 minutes")
	}
	if p.DaysAhead == 0 {
		p.DaysAhead = 30
	}
	if p.DaysAhead < 1 || p.DaysAhead > 365 {
		return invalid("people can book 1 to 365 days ahead")
	}
	if len(p.Weekdays) == 0 {
		p.Weekdays = []int32{1, 2, 3, 4, 5}
	}
	for _, d := range p.Weekdays {
		if d < 0 || d > 6 {
			return invalid("weekdays are 0 (Sunday) to 6 (Saturday)")
		}
	}
	if p.StartMin == 0 && p.EndMin == 0 {
		p.StartMin, p.EndMin = 540, 1020
	}
	if p.StartMin < 0 || p.EndMin > 1440 || p.StartMin >= p.EndMin {
		return invalid("the day must start before it ends")
	}
	if p.TZ == "" {
		p.TZ = "UTC"
	}
	if _, err := time.LoadLocation(p.TZ); err != nil {
		return invalid("%q is not a time zone", p.TZ)
	}
	return nil
}

// CreatePage makes a booking page for the person.
func (s *Service) CreatePage(ctx context.Context, orgID, actor string, p BookingPage) (*BookingPage, error) {
	if err := validPage(&p); err != nil {
		return nil, err
	}
	p.ID, p.OwnerID = uuid.NewString(), actor
	err := s.tx(ctx, func(tx pgx.Tx) error {
		if p.ResourceID != "" {
			var n int
			if err := tx.QueryRow(ctx, `SELECT count(*) FROM booking_resources WHERE id=$1::uuid AND org_id=$2 AND archived_at IS NULL`, p.ResourceID, orgID).Scan(&n); err != nil || n == 0 {
				return invalid("that room does not exist")
			}
		}
		if _, err := tx.Exec(ctx, `INSERT INTO booking_pages (id, org_id, owner_id, slug, title, description, minutes, buffer_min, days_ahead, weekdays, start_min, end_min, tz, resource_id)
			VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13,nullif($14,'')::uuid)`,
			p.ID, orgID, actor, p.Slug, p.Title, p.Description, p.Minutes, p.BufferMin, p.DaysAhead, p.Weekdays, p.StartMin, p.EndMin, p.TZ, p.ResourceID); err != nil {
			return conflictOr(err, "that address is taken")
		}
		return record(ctx, tx, orgID, actor, "booking.page.create", "booking_page", p.ID, map[string]any{"slug": p.Slug})
	})
	if err != nil {
		return nil, err
	}
	return &p, nil
}

const selectPage = `SELECT p.id::text, p.owner_id::text, o.display_name, p.slug, p.title, p.description, p.minutes, p.buffer_min, p.days_ahead, p.weekdays,
	p.start_min, p.end_min, p.tz, coalesce(p.resource_id::text,''), p.archived_at IS NOT NULL
	FROM booking_pages p JOIN principals o ON o.id=p.owner_id`

func scanPages(rows pgx.Rows) ([]BookingPage, error) {
	defer rows.Close()
	var out []BookingPage
	for rows.Next() {
		var p BookingPage
		if err := rows.Scan(&p.ID, &p.OwnerID, &p.Owner, &p.Slug, &p.Title, &p.Description, &p.Minutes, &p.BufferMin, &p.DaysAhead, &p.Weekdays,
			&p.StartMin, &p.EndMin, &p.TZ, &p.ResourceID, &p.Archived); err != nil {
			return nil, err
		}
		out = append(out, p)
	}
	return out, rows.Err()
}

// Pages lists the person's booking pages, or everybody's for an admin who asks for all. Archived ones come only when asked for.
func (s *Service) Pages(ctx context.Context, orgID, actor string, all, withArchived bool) ([]BookingPage, error) {
	if all && s.admin(ctx, orgID, actor) != nil {
		all = false
	}
	q := selectPage + ` WHERE p.org_id=$1 AND ($3 OR p.owner_id=$2::uuid)`
	if !withArchived {
		q += ` AND p.archived_at IS NULL`
	}
	rows, err := s.db.Query(ctx, q+` ORDER BY p.created_at`, orgID, actor, all)
	if err != nil {
		return nil, fmt.Errorf("workspace: pages: %w", err)
	}
	return scanPages(rows)
}

// SetPageArchived archives or restores a page. Its owner or an admin may.
func (s *Service) SetPageArchived(ctx context.Context, orgID, actor, id string, archived bool) error {
	isAdmin := s.admin(ctx, orgID, actor) == nil
	return s.tx(ctx, func(tx pgx.Tx) error {
		q, action := `UPDATE booking_pages SET archived_at=NULL WHERE id=$1::uuid AND org_id=$2 AND archived_at IS NOT NULL AND ($3 OR owner_id=$4::uuid)`, "booking.page.restore"
		if archived {
			q, action = `UPDATE booking_pages SET archived_at=now() WHERE id=$1::uuid AND org_id=$2 AND archived_at IS NULL AND ($3 OR owner_id=$4::uuid)`, "booking.page.archive"
		}
		tag, err := tx.Exec(ctx, q, id, orgID, isAdmin, actor)
		if err != nil {
			return conflictOr(invalidID(err), "that address is taken")
		}
		if tag.RowsAffected() == 0 {
			return ErrNotFound
		}
		return record(ctx, tx, orgID, actor, action, "booking_page", id, nil)
	})
}

// PublicPage is the page behind a public address, or ErrNotFound.
func (s *Service) PublicPage(ctx context.Context, slug string) (*BookingPage, string, error) {
	var org string
	rows, err := s.db.Query(ctx, selectPage+` WHERE p.slug=$1 AND p.archived_at IS NULL`, strings.ToLower(slug))
	if err != nil {
		return nil, "", err
	}
	ps, err := scanPages(rows)
	if err != nil {
		return nil, "", err
	}
	if len(ps) == 0 {
		return nil, "", ErrNotFound
	}
	if err := s.db.QueryRow(ctx, `SELECT org_id::text FROM booking_pages WHERE id=$1::uuid`, ps[0].ID).Scan(&org); err != nil {
		return nil, "", err
	}
	return &ps[0], org, nil
}

const minNotice = time.Hour

// Slots lists the times a page offers from now, minus what its owner or room already has. now is passed in so a test can pin it.
func (s *Service) Slots(ctx context.Context, p *BookingPage, orgID string, now time.Time) ([]Slot, error) {
	loc, err := time.LoadLocation(p.TZ)
	if err != nil {
		return nil, invalid("%q is not a time zone", p.TZ)
	}
	days := map[time.Weekday]bool{}
	for _, d := range p.Weekdays {
		days[time.Weekday(d)] = true
	}
	last := now.AddDate(0, 0, p.DaysAhead)
	rows, err := s.db.Query(ctx, `SELECT starts_at, ends_at FROM (
		SELECT b.starts_at, b.ends_at FROM bookings b WHERE b.org_id=$1 AND b.cancelled_at IS NULL AND b.ends_at > $4 AND b.starts_at < $5
		   AND (b.host_id=$2::uuid OR ($3 <> '' AND b.resource_id=nullif($3,'')::uuid))
		UNION ALL
		SELECT e.starts_at, e.ends_at FROM calendar_events e WHERE e.principal_id=$2::uuid AND e.all_day=false AND e.ends_at > $4 AND e.starts_at < $5) x`,
		orgID, p.OwnerID, p.ResourceID, now, last)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var taken []Slot
	for rows.Next() {
		var t Slot
		if err := rows.Scan(&t.Starts, &t.Ends); err != nil {
			return nil, err
		}
		taken = append(taken, t)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	step := time.Duration(p.Minutes+p.BufferMin) * time.Minute
	var out []Slot
	day := time.Date(now.In(loc).Year(), now.In(loc).Month(), now.In(loc).Day(), 0, 0, 0, 0, loc)
	for d := 0; d <= p.DaysAhead; d++ {
		date := day.AddDate(0, 0, d)
		if !days[date.Weekday()] {
			continue
		}
		open := date.Add(time.Duration(p.StartMin) * time.Minute)
		closeAt := date.Add(time.Duration(p.EndMin) * time.Minute)
		for st := open; !st.Add(time.Duration(p.Minutes) * time.Minute).After(closeAt); st = st.Add(step) {
			en := st.Add(time.Duration(p.Minutes) * time.Minute)
			if st.Before(now.Add(minNotice)) || st.After(last) {
				continue
			}
			clash := false
			for _, t := range taken {
				if t.Starts.Before(en) && t.Ends.After(st) {
					clash = true
					break
				}
			}
			if !clash {
				out = append(out, Slot{Starts: st.UTC(), Ends: en.UTC()})
			}
		}
	}
	return out, nil
}

// BookSlot books a guest into a slot a public page offers. The guest is checked against the block list, the slot must be one the page
// offers, and the owner's calendar and the room are checked again inside the transaction so the last slot goes to one person.
func (s *Service) BookSlot(ctx context.Context, slug string, start time.Time, name, email string, now time.Time) (*Booking, error) {
	name, email = clean(name), strings.ToLower(clean(email))
	if name == "" || !strings.Contains(email, "@") || len(email) > 254 || len(name) > 200 {
		return nil, invalid("give your name and an email address")
	}
	p, org, err := s.PublicPage(ctx, slug)
	if err != nil {
		return nil, err
	}
	if s.blocks != nil {
		if err := s.blocks.CheckEmails(ctx, org, email); err != nil {
			return nil, err
		}
	}
	slots, err := s.Slots(ctx, p, org, now)
	if err != nil {
		return nil, err
	}
	var want *Slot
	for i := range slots {
		if slots[i].Starts.Equal(start) {
			want = &slots[i]
			break
		}
	}
	if want == nil {
		return nil, fmt.Errorf("%w: that time is not available", ErrConflict)
	}
	b := Booking{ID: uuid.NewString(), PageID: p.ID, ResourceID: p.ResourceID, HostID: p.OwnerID, Host: p.Owner, Title: p.Title + ": " + name,
		Starts: want.Starts, Ends: want.Ends, GuestName: name, GuestEmail: email, CancelToken: newToken()}
	err = s.tx(ctx, func(tx pgx.Tx) error {
		if err := lock(ctx, tx, p.OwnerID, p.ResourceID); err != nil {
			return err
		}
		if taken, err := busy(ctx, tx, org, p.OwnerID, p.ResourceID, want.Starts, want.Ends); err != nil {
			return err
		} else if taken {
			return fmt.Errorf("%w: that time was just taken", ErrConflict)
		}
		ev, err := s.putEvent(ctx, tx, org, p.OwnerID, b.Title, "", want.Starts, want.Ends)
		if err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `INSERT INTO bookings (id, org_id, page_id, resource_id, host_id, title, starts_at, ends_at, guest_name, guest_email, event_id, cancel_token)
			VALUES ($1,$2,$3,nullif($4,'')::uuid,$5,$6,$7,$8,$9,$10,$11,$12)`, b.ID, org, p.ID, p.ResourceID, p.OwnerID, b.Title, want.Starts, want.Ends, name, email, ev, b.CancelToken); err != nil {
			return err
		}
		return record(ctx, tx, org, "", "booking.guest", "booking", b.ID, map[string]any{"page": p.Slug, "starts": want.Starts, "guest": email})
	})
	if err != nil {
		return nil, err
	}
	return &b, nil
}
