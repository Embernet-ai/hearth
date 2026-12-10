package stores_test

import (
	"context"
	"log/slog"
	"os"
	"testing"
	"time"

	"github.com/Embernet-ai/hearth/internal/emberops/stores"
	"github.com/Embernet-ai/hearth/internal/platform/pg"
	"github.com/Embernet-ai/hearth/internal/platform/pg/pgtest"
	"github.com/Embernet-ai/hearth/internal/schedule"
)

// A punch in the EmberOPS back end: the time entry is the time store's (Hearth Timer, then a Timesheet Detail) and the
// evidence is Hearth's. The running timer and the finished entry have different ids there, so the punch is found by the
// person and keeps both ids, and the automatic clock-out flags a long punch instead of stopping somebody else's timer.
func TestPunchInEmberOPSKeepsItsEvidenceAcrossTheTimerAndTheEntry(t *testing.T) {
	dsn := pgtest.Database(t, "hearth_schedule_ops_test")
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
	exec := func(q string, args ...any) {
		t.Helper()
		if _, err := db.Exec(ctx, q, args...); err != nil {
			t.Fatalf("%s: %v", q, err)
		}
	}
	const site, company, shift = "66666666-6666-6666-6666-666666666666", "77777777-7777-7777-7777-777777777777", "88888888-8888-8888-8888-888888888888"
	start := time.Now().UTC().Add(-time.Hour)
	exec(`INSERT INTO orgs (id, slug, name) VALUES ($1, 'ops-sched', 'Ops Sched')`, org)
	exec(`INSERT INTO principals (id, org_id, kind, display_name) VALUES ($1, $2, 'user', 'Ann'), ($3, $2, 'user', 'Bob')`, ann, org, bob)
	exec(`INSERT INTO companies (id, org_id, name, created_by) VALUES ($1, $2, 'Steel Co', $3)`, company, org, ann)
	exec(`INSERT INTO company_sites (id, org_id, company_id, name, created_by, schedulable, geofence_on, lat, lng) VALUES ($1, $2, $3, 'Plant One', $4, true, true, 41.0, -81.0)`, site, org, company, ann)
	exec(`INSERT INTO shifts (id, org_id, site_id, principal_id, starts_at, ends_at, published_at, created_by) VALUES ($1, $2, $3, $4, $5, $6, now(), $4)`,
		shift, org, site, ann, start, start.Add(8*time.Hour))

	e := newTimeEnv(t)
	svc := schedule.New(db, e.s, nil).WithoutBackgroundStop()
	far, lng := 41.05, -81.0

	in, err := svc.ClockIn(e.as("ann-tok"), org, ann, schedule.PunchParams{SiteID: site, Fix: schedule.Fix{Lat: &far, Lng: &lng}})
	if err != nil {
		t.Fatal(err)
	}
	if !in.Flagged || in.ShiftID == "" || in.DistanceM == nil {
		t.Fatalf("a punch outside the fence in EmberOPS: %+v", in)
	}
	if len(e.f.All("Hearth Timer")) != 1 {
		t.Fatalf("clock in started %d timers in EmberOPS", len(e.f.All("Hearth Timer")))
	}
	if _, err := svc.ClockIn(e.as("ann-tok"), org, ann, schedule.PunchParams{SiteID: site}); err == nil {
		t.Fatal("a second clock-in while a timer runs")
	}

	// Somebody else's timer is not stopped by the background job: it flags the punch once.
	if n, err := svc.AutoClockOut(e.as("svc-tok"), start.Add(10*time.Hour)); err != nil || n != 0 {
		// already flagged by the geofence, so there is nothing new to tell the approver
		t.Fatalf("auto clock-out on an already flagged punch: %d %v", n, err)
	}
	if len(e.f.All("Hearth Timer")) != 1 {
		t.Fatal("the background job stopped a person's timer")
	}

	out, err := svc.ClockOut(e.as("ann-tok"), org, ann, schedule.PunchParams{})
	if err != nil || out.Out == nil {
		t.Fatalf("clock out: %+v %v", out, err)
	}
	if out.EntryID != in.EntryID {
		t.Fatalf("the punch changed its key from %s to %s between clock in and clock out", in.EntryID, out.EntryID)
	}
	if len(e.f.All("Hearth Timer")) != 0 {
		t.Fatal("the timer is still running in EmberOPS")
	}
	if len(e.f.All("Timesheet Detail")) != 1 && len(e.f.All("Timesheet")) == 0 {
		t.Fatalf("clock out booked no time in EmberOPS: %v %v", e.f.All("Timesheet"), e.f.All("Timesheet Detail"))
	}
	var closed bool
	var entry *string
	if err := db.QueryRow(ctx, `SELECT punched_out_at IS NOT NULL, time_entry_id::text FROM time_punches WHERE entry_id = $1`, in.EntryID).Scan(&closed, &entry); err != nil || !closed || entry == nil || *entry == in.EntryID {
		t.Fatalf("the punch is not closed against the finished entry: %v %v %v", closed, entry, err)
	}
	if now, err := svc.ClockNow(e.as("ann-tok"), org, ann); err != nil || len(now.ClockedIn) != 0 {
		t.Fatalf("still clocked in after clock out: %+v %v", now, err)
	}
}

// A published shift is a Private Event in EmberOPS that only the person's own calendar calls can change, so dropping or swapping a
// shift has to take the event off through them. Approving a drop returned a 500 on the live site when it went through the service
// account's own upsert.
func TestDroppingAPublishedShiftInEmberOPSTakesItsEventOffThePersonsCalendar(t *testing.T) {
	dsn := pgtest.Database(t, "hearth_schedule_ops_drop_test")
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
	exec := func(q string, args ...any) {
		t.Helper()
		if _, err := db.Exec(ctx, q, args...); err != nil {
			t.Fatalf("%s: %v", q, err)
		}
	}
	const site, company = "66666666-6666-6666-6666-666666666666", "77777777-7777-7777-7777-777777777777"
	exec(`INSERT INTO orgs (id, slug, name) VALUES ($1, 'ops-drop', 'Ops Drop')`, org)
	exec(`INSERT INTO principals (id, org_id, kind, display_name) VALUES ($1, $2, 'user', 'Ann'), ($3, $2, 'user', 'Bob')`, ann, org, bob)
	exec(`UPDATE principals SET approver_id = $2 WHERE id = $1`, ann, bob)
	exec(`INSERT INTO capability_grants (org_id, principal_id, capability, granted_by) VALUES ($1, $2, 'people', $2)`, org, bob)
	exec(`INSERT INTO companies (id, org_id, name, created_by) VALUES ($1, $2, 'Steel Co', $3)`, company, org, bob)
	exec(`INSERT INTO company_sites (id, org_id, company_id, name, created_by, schedulable, geofence_on) VALUES ($1, $2, $3, 'Plant One', $4, true, false)`, site, org, company, bob)

	e := newTimeEnv(t)
	sync := &stores.ScheduleSync{Base: e.base, Dir: e.dir}
	svc := schedule.New(db, e.s, nil).WithEvents(sync).WithMirror(sync.Write).WithoutBackgroundStop()
	start := time.Now().UTC().Add(48 * time.Hour)
	made, _, err := svc.CreateShifts(e.as("svc-tok"), org, bob, schedule.ShiftParams{SiteID: site, PersonIDs: []string{ann}, StartsAt: start, EndsAt: start.Add(8 * time.Hour), Publish: true})
	if err != nil || len(made) != 1 {
		t.Fatalf("create: %v", err)
	}
	live := func() int {
		n := 0
		for _, ev := range e.f.All("Event") {
			if ev["hearth_deleted_at"] == nil || ev["hearth_deleted_at"] == "" {
				n++
			}
		}
		return n
	}
	if live() != 1 {
		t.Fatalf("publishing made %d live events, want 1: %v", live(), e.f.All("Event"))
	}
	req, err := svc.Ask(e.as("svc-tok"), org, ann, schedule.RequestParams{Kind: "drop", ShiftID: made[0].ID})
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err := svc.Decide(e.as("svc-tok"), org, bob, req.ID, true, ""); err != nil {
		t.Fatalf("approving a drop failed: %v", err)
	}
	if live() != 0 {
		t.Fatalf("the dropped shift left %d live events: %v", live(), e.f.All("Event"))
	}
	var person *string
	if err := db.QueryRow(ctx, `SELECT calendar_event_person::text FROM shifts WHERE id = $1`, made[0].ID).Scan(&person); err != nil || person != nil {
		t.Fatalf("an open shift still names an event owner: %v %v", person, err)
	}
}
