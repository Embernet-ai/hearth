package stores_test

import (
	"context"
	"errors"
	"log/slog"
	"os"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/Embernet-ai/hearth/internal/calendar"
	"github.com/Embernet-ai/hearth/internal/emberops/stores"
	"github.com/Embernet-ai/hearth/internal/platform/pg"
	"github.com/Embernet-ai/hearth/internal/platform/pg/pgtest"
)

type toldLog struct {
	mu sync.Mutex
	by map[string][]string
}

func (t *toldLog) Tell(_ context.Context, n calendar.Note) {
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.by == nil {
		t.by = map[string][]string{}
	}
	t.by[n.To] = append(t.by[n.To], n.Title)
}
func (t *toldLog) count(who string) int { t.mu.Lock(); defer t.mu.Unlock(); return len(t.by[who]) }

// With EmberOPS behind Hearth the events are not in Postgres, so the reminders job reads them from the EmberOPS store: a person's own event rings
// its owner, and the people invited ring with their own choice and not when they said no. Someone else's private event rings nobody else, a
// department's event rings no one, and an event that is in both stores rings once. With the source taken away none of it rings, which is what
// live Hearth did until now.
func TestRemindersReadEmberOpsEvents(t *testing.T) {
	dsn := pgtest.Database(t, "hearth_emberops_reminders_test")
	ctx := context.Background()
	pools, err := pg.Open(ctx, pg.DefaultOptions(dsn))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(pools.Close)
	if err := pg.Migrate(ctx, pools, slog.New(slog.NewTextHandler(os.Stderr, &slog.HandlerOptions{Level: slog.LevelError}))); err != nil {
		t.Fatal(err)
	}
	db := pools.Web
	exec := func(q string, a ...any) {
		t.Helper()
		if _, err := db.Exec(ctx, q, a...); err != nil {
			t.Fatalf("%s: %v", q, err)
		}
	}
	orgID := uuid.NewString()
	cat := uuid.NewString() // a guest who says no
	exec(`INSERT INTO orgs (id, slug, name) VALUES ($1, $2, 'Reminder Co')`, orgID, "rm-"+orgID[:8])
	for id, n := range map[string]string{ann: "Ann", bob: "Bob", cat: "Cat"} {
		exec(`INSERT INTO principals (id, org_id, kind, display_name) VALUES ($1, $2, 'user', $3)`, id, orgID, n)
	}
	t.Cleanup(func() {
		for _, q := range []string{`DELETE FROM calendar_attendees WHERE org_id=$1`, `DELETE FROM calendar_events WHERE org_id=$1`, `DELETE FROM calendar_reminders WHERE org_id=$1`} {
			_, _ = db.Exec(context.Background(), q, orgID)
		}
	})

	e := newEnv(t)
	at := time.Now().UTC().Add(8 * time.Minute).Truncate(time.Second)
	ts := func(t time.Time) string { return t.Format("2006-01-02 15:04:05") }
	crew, bobs, dept, both := uuid.NewString(), uuid.NewString(), uuid.NewString(), uuid.NewString()
	ev := func(name, id, subject, owner, typ, space string) {
		m := map[string]any{"name": name, "hearth_id": id, "subject": subject, "owner": owner, "event_type": typ, "starts_on": ts(at), "ends_on": ts(at.Add(time.Hour))}
		if space != "" {
			m["hearth_space"] = space
		}
		e.f.Put("Event", m)
	}
	ev("EV-1", crew, "Crew meeting", "ann@example.com", "Private", "")
	ev("EV-2", bobs, "Bob's dentist", "bob@example.com", "Private", "")
	e.f.Put("Hearth Space", map[string]any{"name": "HSP-1", "hearth_id": uuid.NewString(), "space_name": "Maintenance"})
	ev("EV-3", dept, "Shutdown", "ann@example.com", "Public", "HSP-1")
	ev("EV-4", both, "In both stores", "ann@example.com", "Private", "")
	// the same event is also in Postgres, from before the move
	made, err := calendar.New(db).Create(ctx, orgID, ann, calendar.Params{Title: "In both stores", StartsAt: at, EndsAt: at.Add(time.Hour)})
	if err != nil || made.ID == "" {
		t.Fatalf("pg event: %v", err)
	}
	// Bob and Cat are invited to the crew meeting; Cat answered no
	exec(`INSERT INTO calendar_attendees (event_id, org_id, principal_id, organizer_id, response) VALUES ($1,$2,$3,$4,'needs'), ($1,$2,$5,$4,'no')`, crew, orgID, bob, ann, cat)

	cal := &stores.Calendar{Base: e.base, Dir: e.dir, PG: calPeople{}}
	run := func(src calendar.ReminderSource) *toldLog {
		told := &toldLog{}
		rs := calendar.NewReminders(db, nil).WithNotifier(told)
		if src != nil {
			rs.WithSource(src)
		}
		if _, err := rs.Run(ctx, time.Now().UTC()); err != nil {
			t.Fatalf("run: %v", err)
		}
		return told
	}

	without := run(nil)
	if without.count(ann) != 1 || without.count(bob) != 0 {
		t.Fatalf("with no source only Postgres rings (Ann's one event there): ann %d bob %d", without.count(ann), without.count(bob))
	}

	got := run(cal)
	// Ann: the crew meeting and the event in both stores (once). Bob: his own dentist and the crew meeting he is invited to. Cat said no. Nobody for the department.
	if got.count(ann) != 2 {
		t.Fatalf("Ann is reminded of her crew meeting and the event in both stores, once each: %v", got.by[ann])
	}
	if got.count(bob) != 2 {
		t.Fatalf("Bob is reminded of his own event and the one he is invited to: %v", got.by[bob])
	}
	if got.count(cat) != 0 {
		t.Fatalf("Cat answered no and is not reminded: %v", got.by[cat])
	}
	for _, who := range []string{ann, bob} {
		for _, title := range got.by[who] {
			if title == "Shutdown" {
				t.Fatalf("a department's event rings no one: %v", got.by[who])
			}
		}
	}
	for _, title := range got.by[ann] {
		if title == "Bob's dentist" {
			t.Fatalf("Bob's private event rang Ann")
		}
	}
	// a guest who chose no reminder gets none
	if err := calendar.NewReminders(db, nil).Set(ctx, orgID, bob, crew, []int{}); err != nil {
		t.Fatal(err)
	}
	if again := run(cal); again.count(bob) != 1 {
		t.Fatalf("Bob chose no reminder for the crew meeting, his own event still rings: %v", again.by[bob])
	}

	// somebody new: signed in after the first read, with an event of their own, rings on the very next read
	dee := uuid.NewString()
	exec(`INSERT INTO principals (id, org_id, kind, display_name) VALUES ($1, $2, 'user', 'Dee')`, dee, orgID)
	e.f.Put("User", map[string]any{"name": "dee@example.com", "hearth_id": dee, "full_name": "Dee"})
	e.f.Put("Event", map[string]any{"name": "EV-9", "hearth_id": uuid.NewString(), "subject": "Dee's first day", "owner": "dee@example.com", "event_type": "Private",
		"starts_on": ts(at), "ends_on": ts(at.Add(time.Hour))})
	if fresh := run(cal); fresh.count(dee) != 1 {
		t.Fatalf("Dee is new and her event rings on the next read: %v", fresh.by[dee])
	}

	// one failed read of the people costs nobody their reminder: the last list that worked is used, and the tick says so
	fail := false
	flaky := &stores.Calendar{Base: e.base, Dir: e.dir, PG: calPeople{}, ListPeople: func(c context.Context) ([]stores.Person, error) {
		if fail {
			return nil, errors.New("the people read failed")
		}
		return e.dir.People(c)
	}}
	if _, err := flaky.Upcoming(ctx, time.Now().UTC().Add(-5*time.Minute), time.Now().UTC().Add(25*time.Hour)); err != nil {
		t.Fatalf("a first read that works: %v", err)
	}
	fail = true
	got2, err := flaky.Upcoming(ctx, time.Now().UTC().Add(-5*time.Minute), time.Now().UTC().Add(25*time.Hour))
	if err == nil || len(got2) == 0 {
		t.Fatalf("after a failed people read the last list is used and the error says so: %d events, %v", len(got2), err)
	}
	if cold := (&stores.Calendar{Base: e.base, Dir: e.dir, PG: calPeople{}, ListPeople: func(context.Context) ([]stores.Person, error) { return nil, errors.New("down") }}); true {
		if ev, err := cold.Upcoming(ctx, time.Now().UTC(), time.Now().UTC().Add(time.Hour)); err == nil || len(ev) != 0 {
			t.Fatalf("with no list ever read there is nothing to fall back on: %d events, %v", len(ev), err)
		}
	}
}
