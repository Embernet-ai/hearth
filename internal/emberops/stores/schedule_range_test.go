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

// Removing a long-term shift in one step, in the EmberOPS back end: every day's Private Event comes off the person's calendar
// through their own archive call, and every day's copy in EmberOPS is marked archived and not deleted, so it can be restored.
func TestRemovingALongTermShiftInEmberOPSArchivesEveryDayAndItsEvent(t *testing.T) {
	dsn := pgtest.Database(t, "hearth_schedule_ops_range_test")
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
	exec(`INSERT INTO orgs (id, slug, name) VALUES ($1, 'ops-range', 'Ops Range')`, org)
	exec(`INSERT INTO principals (id, org_id, kind, display_name) VALUES ($1, $2, 'user', 'Ann'), ($3, $2, 'user', 'Bob')`, ann, org, bob)
	exec(`INSERT INTO capability_grants (org_id, principal_id, capability, granted_by) VALUES ($1, $2, 'people', $2)`, org, bob)
	exec(`INSERT INTO companies (id, org_id, name, created_by) VALUES ($1, $2, 'Steel Co', $3)`, company, org, bob)
	exec(`INSERT INTO company_sites (id, org_id, company_id, name, created_by, schedulable, geofence_on) VALUES ($1, $2, $3, 'Plant One', $4, true, false)`, site, org, company, bob)

	e := newTimeEnv(t)
	sync := &stores.ScheduleSync{Base: e.base, Dir: e.dir}
	svc := schedule.New(db, e.s, nil).WithEvents(sync).WithMirror(sync.Write).WithoutBackgroundStop()
	// Monday to Friday, two weeks out: ten weekdays for Ann.
	start := time.Date(2030, 3, 4, 13, 0, 0, 0, time.UTC)
	made, _, err := svc.CreateShifts(e.as("svc-tok"), org, bob, schedule.ShiftParams{SiteID: site, PersonIDs: []string{ann}, StartsAt: start, EndsAt: start.Add(8 * time.Hour),
		Repeat: "weekdays", RepeatUntil: time.Date(2030, 3, 15, 0, 0, 0, 0, time.UTC), Publish: true})
	if err != nil || len(made) != 10 {
		t.Fatalf("create: %d %v", len(made), err)
	}
	liveEvents := func() int {
		n := 0
		for _, ev := range e.f.All("Event") {
			if ev["hearth_deleted_at"] == nil || ev["hearth_deleted_at"] == "" {
				n++
			}
		}
		return n
	}
	archivedCopies := func() int {
		n := 0
		for _, r := range e.f.All(schedule.DocShift) {
			if v, _ := r["archived"].(float64); v == 1 {
				n++
			}
		}
		return n
	}
	if liveEvents() != 10 || len(e.f.All(schedule.DocShift)) != 10 || archivedCopies() != 0 {
		t.Fatalf("start: %d live events, %d copies, %d archived", liveEvents(), len(e.f.All(schedule.DocShift)), archivedCopies())
	}
	n, err := svc.ArchiveShifts(e.as("svc-tok"), org, bob, made[3].ID, true, schedule.Removal{Scope: schedule.RemoveFollowing})
	if err != nil || n != 7 {
		t.Fatalf("this and following removed %d: %v", n, err)
	}
	if liveEvents() != 3 || archivedCopies() != 7 || len(e.f.All(schedule.DocShift)) != 10 {
		t.Fatalf("after: %d live events, %d archived copies of %d", liveEvents(), archivedCopies(), len(e.f.All(schedule.DocShift)))
	}
	if n, err := svc.ArchiveShifts(e.as("svc-tok"), org, bob, made[0].ID, true, schedule.Removal{Scope: schedule.RemoveAll}); err != nil || n != 3 || liveEvents() != 0 || archivedCopies() != 10 {
		t.Fatalf("the whole shift: %d %v, %d live events, %d archived", n, err, liveEvents(), archivedCopies())
	}
	if n, err := svc.ArchiveShifts(e.as("svc-tok"), org, bob, made[0].ID, false, schedule.Removal{Scope: schedule.RemoveAll}); err != nil || n != 10 || liveEvents() != 10 || archivedCopies() != 0 {
		t.Fatalf("restore: %d %v, %d live events, %d archived", n, err, liveEvents(), archivedCopies())
	}
}
