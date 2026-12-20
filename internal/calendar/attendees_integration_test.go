package calendar_test

import (
	"context"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/Embernet-ai/hearth/internal/calendar"
	"github.com/Embernet-ai/hearth/internal/platform/pg"
	"github.com/Embernet-ai/hearth/internal/platform/pg/pgtest"
	"github.com/Embernet-ai/hearth/migrations"
)

type noteLog struct {
	mu    sync.Mutex
	notes []calendar.Note
}

func (n *noteLog) Tell(_ context.Context, x calendar.Note) {
	n.mu.Lock()
	n.notes = append(n.notes, x)
	n.mu.Unlock()
}
func (n *noteLog) kinds(to string) (out []string) {
	n.mu.Lock()
	defer n.mu.Unlock()
	for _, x := range n.notes {
		if x.To == to {
			out = append(out, x.Kind)
		}
	}
	return out
}

type guestFx struct {
	pools                   *pg.Pools
	org, ann, bob, cat, dee string
	store                   calendar.Store
	att                     *calendar.Attendees
	notes                   *noteLog
}

func newGuestFx(t *testing.T) *guestFx {
	t.Helper()
	dsn := pgtest.Database(t, "hearth_test_calguests")
	ctx := context.Background()
	pools, err := pg.Open(ctx, pg.DefaultOptions(dsn))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(pools.Close)
	f := &guestFx{pools: pools, org: uuid.NewString(), ann: uuid.NewString(), bob: uuid.NewString(), cat: uuid.NewString(), dee: uuid.NewString(), notes: &noteLog{}}
	exec := func(sql string, args ...any) {
		t.Helper()
		if _, err := pools.Web.Exec(ctx, sql, args...); err != nil {
			t.Fatalf("setup: %v", err)
		}
	}
	exec(`INSERT INTO orgs (id, slug, name) VALUES ($1,$2,'Cal Guests Test')`, f.org, "cg-"+f.org[:8])
	for id, n := range map[string]string{f.ann: "Ann", f.bob: "Bob", f.cat: "Cat", f.dee: "Dee"} {
		exec(`INSERT INTO principals (id, org_id, kind, display_name) VALUES ($1,$2,'user',$3)`, id, f.org, n)
	}
	t.Cleanup(func() {
		for _, q := range []string{`DELETE FROM calendar_attendees WHERE org_id=$1`, `DELETE FROM calendar_series WHERE org_id=$1`, `DELETE FROM calendar_events WHERE org_id=$1`} {
			_, _ = pools.Web.Exec(context.Background(), q, f.org)
		}
	})
	ser := calendar.NewSeries(pools.Web, nil)
	f.att = calendar.NewAttendees(pools.Web, ser).WithNotifier(f.notes)
	f.store = calendar.WithGuests(calendar.WithSeries(calendar.New(pools.Web), ser), f.att)
	return f
}

func (f *guestFx) read(t *testing.T, who string, from, to time.Time) map[string]calendar.Entry {
	t.Helper()
	es, err := f.store.Between(context.Background(), f.org, who, from, to)
	if err != nil {
		t.Fatal(err)
	}
	out := map[string]calendar.Entry{}
	for _, e := range es {
		out[e.Title] = e
	}
	return out
}

// A guest does not get a copy: the guest reads the organizer's event, so a change of time, title or place and a cancel reach them, and
// the organizer reads the answers (Google Calendar, https://support.google.com/calendar/answer/37082).
func TestAGuestReadsTheOrganizersEventAndSeesItsChanges(t *testing.T) {
	f := newGuestFx(t)
	ctx := context.Background()
	start := time.Now().Add(48 * time.Hour).Truncate(time.Hour)
	win := func() (time.Time, time.Time) { return start.Add(-time.Hour), start.Add(8 * time.Hour) }

	made, err := f.store.Create(ctx, f.org, f.ann, calendar.Params{Title: "Kickoff", Place: "Room 1", StartsAt: start, EndsAt: start.Add(time.Hour)})
	if err != nil {
		t.Fatal(err)
	}
	info := calendar.Entry{Title: "Kickoff", StartsAt: start, Place: "Room 1"}
	added, err := f.att.Invite(ctx, f.org, f.ann, f.ann, made.ID, info, []string{f.bob, f.cat, f.ann, uuid.NewString(), f.bob})
	if err != nil || len(added) != 2 {
		t.Fatalf("invited %v, %v; want Bob and Cat only (not the organizer, not a stranger, not twice)", added, err)
	}
	from, to := win()
	if got := f.read(t, f.bob, from, to)["Kickoff"]; !got.GuestOf || got.Organizer != "Ann" || got.MyResponse != "needs" || got.Place != "Room 1" {
		t.Fatalf("Bob's view of the invitation: %+v", got)
	}
	if got := f.read(t, f.ann, from, to)["Kickoff"]; got.GuestOf || len(got.Attendees) != 2 {
		t.Fatalf("the organizer's view: %+v", got)
	}
	if len(f.read(t, f.dee, from, to)) != 0 {
		t.Error("an event reached somebody who was not invited")
	}
	// no copy was made anywhere
	var n int
	_ = f.pools.Web.QueryRow(ctx, `SELECT count(*) FROM calendar_events WHERE org_id=$1`, f.org).Scan(&n)
	if n != 1 {
		t.Errorf("%d events stored, want the one", n)
	}
	if k := f.notes.kinds(f.bob); len(k) != 1 || k[0] != calendar.NoteInvite {
		t.Errorf("Bob was told %v on invitation", k)
	}
	if k := f.notes.kinds(f.ann); len(k) != 0 {
		t.Errorf("the organizer was told about their own invitation: %v", k)
	}

	// the organizer moves it, renames it and changes the place: the guest sees every change with no step of their own
	up, ok := f.store.(calendar.Updater)
	if !ok {
		t.Fatal("the store cannot change a single event")
	}
	later := start.Add(3 * time.Hour)
	if err := up.Update(ctx, f.org, f.ann, made.ID, calendar.Params{Title: "Kickoff (moved)", Place: "Room 9", StartsAt: later, EndsAt: later.Add(time.Hour)}); err != nil {
		t.Fatal(err)
	}
	got := f.read(t, f.bob, from, to)["Kickoff (moved)"]
	if !got.StartsAt.Equal(later) || got.Place != "Room 9" {
		t.Fatalf("Bob sees %+v after the organizer's change", got)
	}
	if k := f.notes.kinds(f.cat); len(k) != 2 || k[1] != calendar.NoteChanged {
		t.Errorf("Cat was told %v", k)
	}
	// somebody who is not the organizer cannot change it
	if err := up.Update(ctx, f.org, f.bob, made.ID, calendar.Params{Title: "Hijack", StartsAt: later}); err == nil {
		t.Error("a guest changed the organizer's event")
	}

	// answers: only a guest may answer, the organizer is told, and reads them
	if err := f.att.Respond(ctx, f.org, f.dee, made.ID, "yes"); err == nil {
		t.Error("somebody not invited answered")
	}
	if err := f.att.Respond(ctx, f.org, f.bob, made.ID, "perhaps"); err == nil {
		t.Error("an answer outside yes, no and maybe was taken")
	}
	if err := f.att.Respond(ctx, f.org, f.bob, made.ID, "yes"); err != nil {
		t.Fatal(err)
	}
	if err := f.att.Respond(ctx, f.org, f.cat, made.ID, "maybe"); err != nil {
		t.Fatal(err)
	}
	ann := f.read(t, f.ann, from, to)["Kickoff (moved)"]
	ans := map[string]string{}
	for _, a := range ann.Attendees {
		ans[a.Name] = a.Response
	}
	if ans["Bob"] != "yes" || ans["Cat"] != "maybe" {
		t.Errorf("the organizer reads %v", ans)
	}
	if k := f.notes.kinds(f.ann); len(k) != 2 || k[0] != calendar.NoteAnswer {
		t.Errorf("the organizer was told %v of two answers", k)
	}
	if f.read(t, f.bob, from, to)["Kickoff (moved)"].MyResponse != "yes" {
		t.Error("Bob does not read his own answer back")
	}

	// the organizer takes Cat off: Cat is told, and the event leaves Cat's calendar
	if err := f.att.SetGuests(ctx, f.org, f.ann, f.ann, made.ID, calendar.Entry{Title: "Kickoff (moved)", StartsAt: later}, []string{f.bob}); err != nil {
		t.Fatal(err)
	}
	if len(f.read(t, f.cat, from, to)) != 0 {
		t.Error("a guest who was taken off still has the event")
	}
	if k := f.notes.kinds(f.cat); k[len(k)-1] != calendar.NoteCancelled {
		t.Errorf("Cat was told %v on removal", k)
	}

	// cancel: the event leaves the guest's calendar, and the guest is told
	if err := f.store.Delete(ctx, f.org, f.ann, made.ID); err != nil {
		t.Fatal(err)
	}
	if len(f.read(t, f.bob, from, to)) != 0 {
		t.Error("a cancelled event is still on a guest's calendar")
	}
	if k := f.notes.kinds(f.bob); k[len(k)-1] != calendar.NoteCancelled {
		t.Errorf("Bob was told %v on cancel", k)
	}
}

func TestARepeatingEventIsOneSeriesForItsGuests(t *testing.T) {
	f := newGuestFx(t)
	ctx := context.Background()
	start := time.Now().Add(24 * time.Hour).Truncate(time.Hour)
	made, err := f.store.Create(ctx, f.org, f.ann, calendar.Params{Title: "Standup", StartsAt: start, EndsAt: start.Add(30 * time.Minute), Rule: "FREQ=DAILY;COUNT=5", TZ: "UTC"})
	if err != nil {
		t.Fatal(err)
	}
	key := calendar.KeyOf(made.ID)
	if key == made.ID {
		t.Fatalf("a series entry id %q has no series", made.ID)
	}
	if _, err := f.att.Invite(ctx, f.org, f.ann, f.ann, key, calendar.Entry{Title: "Standup", StartsAt: start}, []string{f.bob}); err != nil {
		t.Fatal(err)
	}
	count := func(who string, title string) (n int) {
		es, _ := f.store.Between(ctx, f.org, who, start.Add(-time.Hour), start.AddDate(0, 0, 10))
		for _, e := range es {
			if e.Title == title {
				n++
			}
		}
		return n
	}
	if count(f.bob, "Standup") != 5 {
		t.Fatalf("Bob sees %d of 5 standups", count(f.bob, "Standup"))
	}
	// the organizer renames every one: the guest sees the new name on all five
	rep := f.store.(calendar.Repeater)
	if err := rep.ChangeScoped(ctx, f.org, f.ann, made.ID, calendar.ScopeAll, calendar.Params{Title: "Daily sync", StartsAt: start, EndsAt: start.Add(30 * time.Minute)}); err != nil {
		t.Fatal(err)
	}
	if count(f.bob, "Daily sync") != 5 || count(f.bob, "Standup") != 0 {
		t.Errorf("Bob sees %d renamed and %d old", count(f.bob, "Daily sync"), count(f.bob, "Standup"))
	}
	// the organizer drops one day: it leaves the guest's calendar for that day alone, and the guest is told
	es, _ := f.store.Between(ctx, f.org, f.ann, start.Add(-time.Hour), start.AddDate(0, 0, 10))
	var third string
	for _, e := range es {
		if e.StartsAt.Equal(start.AddDate(0, 0, 2)) {
			third = e.ID
		}
	}
	if err := rep.RemoveScoped(ctx, f.org, f.ann, third, calendar.ScopeThis); err != nil {
		t.Fatal(err)
	}
	if count(f.bob, "Daily sync") != 4 {
		t.Errorf("Bob sees %d after one day was cancelled, want 4", count(f.bob, "Daily sync"))
	}
	if k := f.notes.kinds(f.bob); k[len(k)-1] != calendar.NoteCancelled {
		t.Errorf("Bob was told %v", k)
	}
	// this and the following: the new part of the series keeps its guests
	es, _ = f.store.Between(ctx, f.org, f.ann, start.Add(-time.Hour), start.AddDate(0, 0, 10))
	var second string
	for _, e := range es {
		if e.StartsAt.Equal(start.AddDate(0, 0, 1)) {
			second = e.ID
		}
	}
	if err := rep.ChangeScoped(ctx, f.org, f.ann, second, calendar.ScopeFollowing, calendar.Params{Title: "Daily sync, new room", Place: "B", StartsAt: start.AddDate(0, 0, 1), EndsAt: start.AddDate(0, 0, 1).Add(30 * time.Minute)}); err != nil {
		t.Fatal(err)
	}
	if count(f.bob, "Daily sync, new room") != 3 || count(f.bob, "Daily sync") != 1 {
		t.Errorf("after a split Bob sees %d new and %d old", count(f.bob, "Daily sync, new room"), count(f.bob, "Daily sync"))
	}
}

// Before this, a guest got a copy of the event marked "Invited by <organizer>" and the organizer's notes listed "Guests: <names>". The
// migration turns each such pair into an attendee row and archives the copy, once: running it again changes nothing.
func TestTheMigrationTurnsGuestCopiesIntoAttendees(t *testing.T) {
	f := newGuestFx(t)
	ctx := context.Background()
	exec := func(sql string, args ...any) {
		t.Helper()
		if _, err := f.pools.Web.Exec(ctx, sql, args...); err != nil {
			t.Fatalf("setup: %v", err)
		}
	}
	start := time.Now().Add(72 * time.Hour).Truncate(time.Hour)
	end := start.Add(time.Hour)
	organizer, copyB, copyC, lone, series, seriesCopy := uuid.NewString(), uuid.NewString(), uuid.NewString(), uuid.NewString(), uuid.NewString(), uuid.NewString()
	ev := func(id, owner, notes string) {
		exec(`INSERT INTO calendar_events (id, org_id, principal_id, title, notes, starts_at, ends_at, created_by) VALUES ($1,$2,$3,'Kickoff',$4,$5,$6,$3)`, id, f.org, owner, notes, start, end)
	}
	ev(organizer, f.ann, "agenda\nGuests: Bob, Cat")
	ev(copyB, f.bob, "agenda\nGuests: Bob, Cat\nInvited by Ann")
	ev(copyC, f.cat, "agenda\nGuests: Bob, Cat\nInvited by Ann")
	// a note that only looks like an invitation: no organizer event matches, so it stays as it is
	exec(`INSERT INTO calendar_events (id, org_id, principal_id, title, notes, starts_at, ends_at, created_by) VALUES ($1,$2,$3,'Dentist','Invited by Ann',$4,$5,$3)`, lone, f.org, f.dee, start, end)
	ser := func(id, owner, notes string) {
		exec(`INSERT INTO calendar_series (id, org_id, principal_id, title, notes, starts_at, ends_at, tzid, rrule, created_by) VALUES ($1,$2,$3,'Standup',$4,$5,$6,'UTC','FREQ=DAILY;COUNT=3',$3)`, id, f.org, owner, notes, start, end)
	}
	ser(series, f.ann, "Guests: Bob")
	ser(seriesCopy, f.bob, "Guests: Bob\nInvited by Ann")

	run := func() {
		t.Helper()
		b, err := migrations.FS.ReadFile("00137_calendar_attendees.sql")
		if err != nil {
			t.Fatal(err)
		}
		up := string(b)
		up = up[strings.Index(up, "-- +goose Up")+len("-- +goose Up") : strings.Index(up, "-- +goose Down")]
		conn, err := f.pools.Web.Acquire(ctx)
		if err != nil {
			t.Fatal(err)
		}
		defer conn.Release()
		if _, err := conn.Conn().PgConn().Exec(ctx, up).ReadAll(); err != nil {
			t.Fatalf("migration: %v", err)
		}
	}
	count := func(q string, args ...any) (n int) {
		_ = f.pools.Web.QueryRow(ctx, q, args...).Scan(&n)
		return n
	}
	if count(`SELECT count(*) FROM calendar_events WHERE org_id=$1 AND deleted_at IS NULL`, f.org) != 4 {
		t.Fatal("setup")
	}
	run()
	if n := count(`SELECT count(*) FROM calendar_attendees WHERE org_id=$1`, f.org); n != 3 {
		t.Fatalf("%d attendee rows, want 3 (Bob and Cat on the event, Bob on the series)", n)
	}
	if n := count(`SELECT count(*) FROM calendar_attendees WHERE event_id=$1 AND principal_id=$2 AND organizer_id=$3`, organizer, f.bob, f.ann); n != 1 {
		t.Error("Bob is not a guest of Ann's event")
	}
	if n := count(`SELECT count(*) FROM calendar_events WHERE org_id=$1 AND deleted_at IS NULL`, f.org); n != 2 {
		t.Errorf("%d events left live, want the organizer's and the lone note", n)
	}
	if n := count(`SELECT count(*) FROM calendar_events WHERE id=$1 AND deleted_at IS NULL`, lone); n != 1 {
		t.Error("an event that was not a guest copy was archived")
	}
	if n := count(`SELECT count(*) FROM calendar_events WHERE id = ANY($1::uuid[]) AND deleted_at IS NOT NULL`, []string{copyB, copyC}); n != 2 {
		t.Error("the copies were not archived (kept, restorable)")
	}
	if n := count(`SELECT count(*) FROM calendar_events WHERE id=$1 AND notes='agenda'`, organizer); n != 1 {
		t.Error("the organizer's notes still carry the guest list")
	}
	// what the guest sees now is the organizer's event
	from, to := start.Add(-time.Hour), start.Add(4*time.Hour)
	got := f.read(t, f.bob, from, to)
	if !got["Kickoff"].GuestOf || got["Kickoff"].Organizer != "Ann" || len(got["Kickoff"].Attendees) != 2 {
		t.Errorf("Bob after the migration: %+v", got["Kickoff"])
	}
	if !got["Standup"].GuestOf {
		t.Errorf("Bob's series after the migration: %+v", got)
	}
	// twice is the same as once
	before := count(`SELECT count(*) FROM calendar_attendees`)
	run()
	if after := count(`SELECT count(*) FROM calendar_attendees`); after != before || count(`SELECT count(*) FROM calendar_events WHERE org_id=$1 AND deleted_at IS NULL`, f.org) != 2 {
		t.Errorf("a second run changed things: %d attendee rows before, %d after", before, after)
	}
}
