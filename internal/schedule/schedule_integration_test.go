package schedule

// Scheduling and the time clock against a real Postgres. The checks that matter are about who may decide, what is refused and
// what is only warned, and that a punch keeps its evidence: every refusal is tested beside its permission, because a check that
// always says yes passes every happy-path test.

import (
	"context"
	"errors"
	"log/slog"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/Embernet-ai/hearth/internal/audit"
	"github.com/Embernet-ai/hearth/internal/authz"
	"github.com/Embernet-ai/hearth/internal/platform/pg"
	"github.com/Embernet-ai/hearth/internal/platform/pg/pgtest"
	"github.com/Embernet-ai/hearth/internal/timelog"
)

type fixture struct {
	svc                                          *Service
	db                                           *pgxpool.Pool
	org, ana, boss, hr, colleague, mgr, outsider string
	site, pos                                    string
	exec                                         func(q string, args ...any)
	ctx                                          context.Context
	t                                            *testing.T
}

func setup(t *testing.T) *fixture {
	t.Helper()
	dsn := pgtest.Database(t, "hearth_schedule_test")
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
	f := &fixture{db: db, ctx: ctx, t: t, org: uuid.NewString(), ana: uuid.NewString(), boss: uuid.NewString(), hr: uuid.NewString(),
		colleague: uuid.NewString(), mgr: uuid.NewString(), outsider: uuid.NewString(), site: uuid.NewString(), pos: uuid.NewString()}
	f.exec = func(q string, args ...any) {
		t.Helper()
		if _, err := db.Exec(ctx, q, args...); err != nil {
			t.Fatalf("%s: %v", q, err)
		}
	}
	f.exec(`INSERT INTO orgs (id, slug, name) VALUES ($1, $2, 'Schedule Co')`, f.org, "sc-"+f.org[:8])
	for id, name := range map[string]string{f.ana: "Ana Alvarez", f.boss: "Boss Bell", f.hr: "Hilda Reyes", f.colleague: "Colin Cole", f.mgr: "Mara Moss", f.outsider: "Otto Out"} {
		f.exec(`INSERT INTO principals (id, org_id, kind, display_name) VALUES ($1, $2, 'user', $3)`, id, f.org, name)
	}
	f.exec(`UPDATE principals SET approver_id = $2 WHERE id IN ($1, $3)`, f.ana, f.boss, f.colleague)
	f.exec(`INSERT INTO capability_grants (org_id, principal_id, capability, granted_by) VALUES ($1, $2, 'people', $2), ($1, $2, 'finance', $2)`, f.org, f.hr)
	dept := uuid.NewString()
	f.exec(`INSERT INTO spaces (id, org_id, kind, name, created_by) VALUES ($1, $2, 'folder', 'Plant', $3)`, dept, f.org, f.boss)
	f.exec(`INSERT INTO space_managers (org_id, space_id, principal_id) VALUES ($1, $2, $3)`, f.org, dept, f.mgr)
	f.exec(`INSERT INTO principal_departments (org_id, principal_id, space_id) VALUES ($1, $2, $3)`, f.org, f.colleague, dept)
	company := uuid.NewString()
	f.exec(`INSERT INTO companies (id, org_id, name, created_by) VALUES ($1, $2, 'Steel Co', $3)`, company, f.org, f.hr)
	f.exec(`INSERT INTO company_sites (id, org_id, company_id, name, created_by) VALUES ($1, $2, $3, 'Plant One', $4)`, f.site, f.org, company, f.hr)
	f.exec(`INSERT INTO positions (id, org_id, name) VALUES ($1, $2, 'Operator')`, f.pos, f.org)

	az := authz.New(db)
	f.svc = New(db, timelog.New(db, az), nil)
	return f
}

func at(s string) time.Time {
	t, err := time.Parse("2006-01-02 15:04", s)
	if err != nil {
		panic(err)
	}
	return t
}

func TestLocationRulesAreForManagersAndGeofenceNeedsACenter(t *testing.T) {
	f := setup(t)
	lat, lng := 41.0, -81.0
	if _, err := f.svc.SetSite(f.ctx, f.org, f.ana, f.site, SiteUpdate{Lat: &lat, Lng: &lng}); !errors.Is(err, ErrDenied) {
		t.Fatalf("an employee changed a location's rules: %v", err)
	}
	on := true
	if _, err := f.svc.SetSite(f.ctx, f.org, f.hr, f.site, SiteUpdate{Schedulable: &on}); !errors.Is(err, ErrInvalid) {
		t.Fatalf("the geofence was turned on for a location with no center: %v", err)
	}
	x, err := f.svc.SetSite(f.ctx, f.org, f.hr, f.site, SiteUpdate{Lat: &lat, Lng: &lng, Schedulable: &on, Timezone: ptr("America/New_York")})
	if err != nil || x.Rules.RadiusM != 150 || x.Rules.PassRule != "or" || x.Rules.OutsideAction != "flag" {
		t.Fatalf("defaults are not the spec's: %+v %v", x, err)
	}
	var n int
	if err := f.db.QueryRow(f.ctx, `SELECT count(*) FROM audit_log WHERE org_id = $1 AND action = $2`, f.org, ActionSiteRules).Scan(&n); err != nil || n != 1 {
		t.Fatalf("the rule change was not audit logged: %d %v", n, err)
	}
}

func ptr[T any](v T) *T { return &v }

// A store reviewer account is shown no location and cannot punch in at one, whatever it was given; everybody else lists the schedulable
// locations as before.
func TestAReviewerSeesNoLocationsAndCannotPunchIn(t *testing.T) {
	f := setup(t)
	on := true
	if _, err := f.svc.SetSite(f.ctx, f.org, f.hr, f.site, SiteUpdate{Schedulable: &on, GeofenceOn: ptr(false)}); err != nil {
		t.Fatal(err)
	}
	if l, err := f.svc.Sites(f.ctx, f.org, f.ana); err != nil || len(l) != 1 {
		t.Fatalf("an employee lists %d locations, %v, want 1", len(l), err)
	}
	f.exec(`UPDATE principals SET reviewer = true WHERE id = $1`, f.ana)
	if l, err := f.svc.Sites(f.ctx, f.org, f.ana); err != nil || len(l) != 0 {
		t.Fatalf("a reviewer lists %d locations, %v, want none", len(l), err)
	}
	if _, err := f.svc.ClockIn(f.ctx, f.org, f.ana, PunchParams{SiteID: f.site}); !errors.Is(err, ErrDenied) {
		t.Fatalf("a reviewer punched in: %v", err)
	}
	// A contractor is not a reviewer: it keeps its locations as before.
	f.exec(`UPDATE principals SET contractor = true WHERE id = $1`, f.colleague)
	if l, err := f.svc.Sites(f.ctx, f.org, f.colleague); err != nil || len(l) != 1 {
		t.Fatalf("a contractor lists %d locations, %v, want 1 as before", len(l), err)
	}
	f.exec(`UPDATE principals SET reviewer = false WHERE id = $1`, f.ana)
	if l, err := f.svc.Sites(f.ctx, f.org, f.ana); err != nil || len(l) != 1 {
		t.Fatalf("clearing the flag did not give the locations back: %d, %v", len(l), err)
	}
}

func TestShiftsWarnOnOvertimeAndBlockExpiredCertificationUntilOverridden(t *testing.T) {
	f := setup(t)
	on := true
	if _, err := f.svc.SetSite(f.ctx, f.org, f.hr, f.site, SiteUpdate{Schedulable: &on, GeofenceOn: ptr(false)}); err != nil {
		t.Fatal(err)
	}
	if _, _, err := f.svc.CreateShifts(f.ctx, f.org, f.ana, ShiftParams{SiteID: f.site, StartsAt: at("2030-03-04 08:00"), EndsAt: at("2030-03-04 16:00")}); !errors.Is(err, ErrDenied) {
		t.Fatalf("an employee built the schedule: %v", err)
	}
	// Five 9-hour shifts with an hour break are 40 hours; a sixth over 40.
	made, warns, err := f.svc.CreateShifts(f.ctx, f.org, f.hr, ShiftParams{SiteID: f.site, PositionID: f.pos, PersonIDs: []string{f.ana},
		StartsAt: at("2030-03-04 08:00"), EndsAt: at("2030-03-04 17:00"), BreakMinutes: 60, Repeat: "weekdays", RepeatUntil: at("2030-03-08 00:00")})
	if err != nil || len(made) != 5 {
		t.Fatalf("made %d shifts: %v", len(made), err)
	}
	if hasCode(warns, "overtime") {
		t.Fatalf("40 hours warned of overtime: %v", warns)
	}
	_, warns, err = f.svc.CreateShifts(f.ctx, f.org, f.hr, ShiftParams{SiteID: f.site, PersonIDs: []string{f.ana}, StartsAt: at("2030-03-09 08:00"), EndsAt: at("2030-03-09 12:00")})
	if err != nil || !hasCode(warns, "overtime") {
		t.Fatalf("a sixth day did not warn of weekly overtime: %v %v", warns, err)
	}
	// Overlap is a conflict.
	_, warns, _ = f.svc.CreateShifts(f.ctx, f.org, f.hr, ShiftParams{SiteID: f.site, PersonIDs: []string{f.ana}, StartsAt: at("2030-03-04 10:00"), EndsAt: at("2030-03-04 12:00")})
	if !hasCode(warns, "conflict") {
		t.Fatalf("an overlapping shift did not warn: %v", warns)
	}

	// A position that needs CPR, and a person whose CPR ran out.
	f.exec(`UPDATE positions SET requires_document = 'CPR' WHERE id = $1`, f.pos)
	exp := at("2030-02-01 00:00")
	if _, err := f.svc.AddDocument(f.ctx, f.org, f.hr, f.colleague, Document{Name: "CPR", ExpiresOn: &exp}); err != nil {
		t.Fatal(err)
	}
	p := ShiftParams{SiteID: f.site, PositionID: f.pos, PersonIDs: []string{f.colleague}, StartsAt: at("2030-03-12 08:00"), EndsAt: at("2030-03-12 16:00")}
	if _, ws, err := f.svc.CreateShifts(f.ctx, f.org, f.hr, p); !errors.Is(err, ErrNeedsOverride) || !hasCode(ws, "certification") {
		t.Fatalf("an expired certification did not stop the shift: %v %v", ws, err)
	}
	p.Override, p.OverrideNote = true, "covering a call-out"
	made, _, err = f.svc.CreateShifts(f.ctx, f.org, f.hr, p)
	if err != nil || len(made) != 1 {
		t.Fatalf("the override did not schedule it: %v", err)
	}
	var n int
	if err := f.db.QueryRow(f.ctx, `SELECT count(*) FROM audit_log WHERE org_id = $1 AND action = $2 AND actor_id = $3`, f.org, ActionCertOverride, f.hr).Scan(&n); err != nil || n != 1 {
		t.Fatalf("the override was not audit logged: %d %v", n, err)
	}
}

func TestPublishPutsShiftsOnCalendarsAndSwapsNeedAManager(t *testing.T) {
	f := setup(t)
	on := true
	if _, err := f.svc.SetSite(f.ctx, f.org, f.hr, f.site, SiteUpdate{Schedulable: &on, GeofenceOn: ptr(false)}); err != nil {
		t.Fatal(err)
	}
	a, _, err := f.svc.CreateShifts(f.ctx, f.org, f.hr, ShiftParams{SiteID: f.site, PersonIDs: []string{f.ana}, StartsAt: at("2030-03-05 08:00"), EndsAt: at("2030-03-05 16:00")})
	if err != nil {
		t.Fatal(err)
	}
	c, _, err := f.svc.CreateShifts(f.ctx, f.org, f.hr, ShiftParams{SiteID: f.site, PersonIDs: []string{f.colleague}, StartsAt: at("2030-03-06 08:00"), EndsAt: at("2030-03-06 16:00")})
	if err != nil {
		t.Fatal(err)
	}
	open, _, err := f.svc.CreateShifts(f.ctx, f.org, f.hr, ShiftParams{SiteID: f.site, StartsAt: at("2030-03-07 08:00"), EndsAt: at("2030-03-07 16:00")})
	if err != nil {
		t.Fatal(err)
	}

	// Unpublished shifts are the manager's: the employee sees nothing yet.
	week := ShiftFilter{From: at("2030-03-04 00:00"), To: at("2030-03-11 00:00")}
	if l, _ := f.svc.Shifts(f.ctx, f.org, f.ana, week); len(l) != 0 {
		t.Fatalf("an employee saw %d unpublished shifts", len(l))
	}
	n, err := f.svc.Publish(f.ctx, f.org, f.hr, week.From, week.To, "")
	if err != nil || n != 3 {
		t.Fatalf("published %d: %v", n, err)
	}
	var events int
	if err := f.db.QueryRow(f.ctx, `SELECT count(*) FROM calendar_events WHERE org_id = $1 AND principal_id IN ($2, $3) AND deleted_at IS NULL`, f.org, f.ana, f.colleague).Scan(&events); err != nil || events != 2 {
		t.Fatalf("publishing wrote %d calendar events, want one per assigned shift (2): %v", events, err)
	}
	if l, _ := f.svc.Shifts(f.ctx, f.org, f.ana, week); len(l) != 3 {
		t.Fatalf("an employee sees %d published shifts, want all 3", len(l))
	}

	// A swap: Ana for Colin's shift. Nothing approves itself, and only a decider may decide.
	req, err := f.svc.Ask(f.ctx, f.org, f.ana, RequestParams{Kind: "swap", ShiftID: a[0].ID, OtherShiftID: c[0].ID})
	if err != nil || req.Status != "pending" {
		t.Fatalf("swap: %+v %v", req, err)
	}
	if _, err := f.svc.Ask(f.ctx, f.org, f.ana, RequestParams{Kind: "swap", ShiftID: a[0].ID, OtherShiftID: c[0].ID}); !errors.Is(err, ErrInvalid) {
		t.Fatalf("a second request on the same shift was accepted: %v", err)
	}
	if _, _, err := f.svc.Decide(f.ctx, f.org, f.ana, req.ID, true, ""); !errors.Is(err, ErrDenied) {
		t.Fatalf("the requester approved their own swap: %v", err)
	}
	if _, _, err := f.svc.Decide(f.ctx, f.org, f.outsider, req.ID, true, ""); !errors.Is(err, ErrDenied) {
		t.Fatalf("somebody with no say approved a swap: %v", err)
	}
	if l, _ := f.svc.Requests(f.ctx, f.org, f.outsider, "decide"); len(l) != 0 {
		t.Fatalf("an outsider sees %d requests to decide", len(l))
	}
	if l, _ := f.svc.Requests(f.ctx, f.org, f.boss, "decide"); len(l) != 1 {
		t.Fatalf("the approver sees %d requests, want 1", len(l))
	}
	if _, _, err := f.svc.Decide(f.ctx, f.org, f.boss, req.ID, true, "fine"); err != nil {
		t.Fatalf("the approver could not approve: %v", err)
	}
	now, _ := f.svc.shift(f.ctx, f.db, f.org, a[0].ID)
	if now.PersonID != f.colleague {
		t.Fatalf("the swap did not move the shift: %s", now.PersonID)
	}
	// Each now holds the other's shift, with its calendar event moved to them: one event each.
	for _, who := range []string{f.colleague, f.ana} {
		if err := f.db.QueryRow(f.ctx, `SELECT count(*) FROM calendar_events WHERE org_id = $1 AND principal_id = $2 AND deleted_at IS NULL`, f.org, who).Scan(&events); err != nil || events != 1 {
			t.Fatalf("after the swap %s has %d events, want 1: %v", who, events, err)
		}
	}
	if _, _, err := f.svc.Decide(f.ctx, f.org, f.boss, req.ID, false, ""); !errors.Is(err, ErrDenied) {
		t.Fatalf("a decided request was decided again: %v", err)
	}

	// A drop makes the shift open and off the person's calendar; a claim takes an open one.
	d, err := f.svc.Ask(f.ctx, f.org, f.ana, RequestParams{Kind: "drop", ShiftID: c[0].ID})
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err := f.svc.Decide(f.ctx, f.org, f.boss, d.ID, true, ""); err != nil {
		t.Fatal(err)
	}
	if sh, _ := f.svc.shift(f.ctx, f.db, f.org, c[0].ID); sh.PersonID != "" {
		t.Fatal("a dropped shift is not open")
	}
	cl, err := f.svc.Ask(f.ctx, f.org, f.ana, RequestParams{Kind: "claim", ShiftID: open[0].ID})
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err := f.svc.Decide(f.ctx, f.org, f.boss, cl.ID, false, "no"); err != nil {
		t.Fatal(err)
	}
	if sh, _ := f.svc.shift(f.ctx, f.db, f.org, open[0].ID); sh.PersonID != "" {
		t.Fatal("a denied claim assigned the shift")
	}
	var audits int
	if err := f.db.QueryRow(f.ctx, `SELECT count(*) FROM audit_log WHERE org_id = $1 AND action = $2`, f.org, ActionRequestDecide).Scan(&audits); err != nil || audits != 3 {
		t.Fatalf("%d decisions audit logged, want 3: %v", audits, err)
	}

	// Removing a shift takes its event off the calendar; restoring puts it back.
	if err := f.svc.ArchiveShift(f.ctx, f.org, f.hr, a[0].ID, true); err != nil {
		t.Fatal(err)
	}
	if err := f.db.QueryRow(f.ctx, `SELECT count(*) FROM calendar_events WHERE org_id = $1 AND principal_id = $2 AND deleted_at IS NULL`, f.org, f.colleague).Scan(&events); err != nil || events != 0 {
		t.Fatalf("an archived shift left %d events: %v", events, err)
	}
	if err := f.svc.ArchiveShift(f.ctx, f.org, f.hr, a[0].ID, false); err != nil {
		t.Fatal(err)
	}
	if err := f.db.QueryRow(f.ctx, `SELECT count(*) FROM calendar_events WHERE org_id = $1 AND principal_id = $2 AND deleted_at IS NULL`, f.org, f.colleague).Scan(&events); err != nil || events != 1 {
		t.Fatalf("a restored shift has %d events, want 1: %v", events, err)
	}
}

func TestAvailabilityWaitsForAManager(t *testing.T) {
	f := setup(t)
	wd := 2
	a, err := f.svc.SetAvailability(f.ctx, f.org, f.ana, "", AvailabilityParams{Weekday: &wd, Available: false})
	if err != nil || a.Status != "pending" {
		t.Fatalf("own availability: %+v %v", a, err)
	}
	if err := f.svc.DecideAvailability(f.ctx, f.org, f.outsider, a.ID, true); !errors.Is(err, ErrDenied) {
		t.Fatalf("an outsider approved availability: %v", err)
	}
	if l, _ := f.svc.Availabilities(f.ctx, f.org, f.boss, "", true); len(l) != 1 {
		t.Fatalf("the approver sees %d pending changes", len(l))
	}
	if err := f.svc.DecideAvailability(f.ctx, f.org, f.boss, a.ID, true); err != nil {
		t.Fatal(err)
	}
	// An approved "not available" Tuesday now warns when a Tuesday shift is scheduled.
	on := true
	if _, err := f.svc.SetSite(f.ctx, f.org, f.hr, f.site, SiteUpdate{Schedulable: &on, GeofenceOn: ptr(false)}); err != nil {
		t.Fatal(err)
	}
	_, warns, err := f.svc.CreateShifts(f.ctx, f.org, f.hr, ShiftParams{SiteID: f.site, PersonIDs: []string{f.ana}, StartsAt: at("2030-03-05 08:00"), EndsAt: at("2030-03-05 16:00")})
	if err != nil || !hasCode(warns, "unavailable") {
		t.Fatalf("a Tuesday shift for somebody unavailable on Tuesdays gave no warning: %v %v", warns, err)
	}
	if _, err := f.svc.SetAvailability(f.ctx, f.org, f.boss, f.ana, AvailabilityParams{Weekday: &wd, Available: false}); err != nil {
		t.Fatalf("a manager could not set somebody's availability: %v", err)
	}
	if _, err := f.svc.SetAvailability(f.ctx, f.org, f.outsider, f.ana, AvailabilityParams{Weekday: &wd, Available: false}); !errors.Is(err, ErrDenied) {
		t.Fatalf("an outsider set somebody's availability: %v", err)
	}
}

func TestPunchKeepsItsEvidenceAndOutsideTheFenceIsFlaggedNotRefused(t *testing.T) {
	f := setup(t)
	lat, lng := 41.0, -81.0
	on := true
	if _, err := f.svc.SetSite(f.ctx, f.org, f.hr, f.site, SiteUpdate{Lat: &lat, Lng: &lng, Schedulable: &on, AllowedIPs: &[]string{"203.0.113.0/24"}}); err != nil {
		t.Fatal(err)
	}
	near, far := 41.0003, 41.02
	punch := func(person string, la float64, ip string) (*Punch, error) {
		return f.svc.ClockIn(f.ctx, f.org, person, PunchParams{SiteID: f.site, Source: "phone", Fix: Fix{Lat: &la, Lng: &lng, AccuracyM: ptr(12.0), IP: ip}})
	}
	// Inside the fence passes with its distance kept.
	p, err := punch(f.ana, near, "198.51.100.9")
	if err != nil || p.Flagged || p.Pass == nil || !*p.Pass || p.DistanceM == nil {
		t.Fatalf("a punch inside the fence: %+v %v", p, err)
	}
	if _, err := punch(f.ana, near, ""); !errors.Is(err, ErrAlreadyRunning) {
		t.Fatalf("a second clock-in while clocked in: %v", err)
	}
	out, err := f.svc.ClockOut(f.ctx, f.org, f.ana, PunchParams{Fix: Fix{Lat: &near, Lng: &lng}})
	if err != nil || out.Out == nil {
		t.Fatalf("clock out: %+v %v", out, err)
	}
	// Outside the fence: allowed, flagged, in the approver's queue and nobody else's.
	p, err = punch(f.colleague, far, "198.51.100.9")
	if err != nil || !p.Flagged || *p.Pass || p.DistanceM == nil || *p.DistanceM < 1500 {
		t.Fatalf("a punch outside the fence was not allowed and flagged: %+v %v", p, err)
	}
	if l, _ := f.svc.FlaggedPunches(f.ctx, f.org, f.boss); len(l) != 1 || l[0].EntryID != p.EntryID {
		t.Fatalf("the approver's flagged queue: %v", l)
	}
	if l, _ := f.svc.FlaggedPunches(f.ctx, f.org, f.outsider); len(l) != 0 {
		t.Fatalf("an outsider sees %d flagged punches", len(l))
	}
	if err := f.svc.ReviewPunch(f.ctx, f.org, f.outsider, p.EntryID); !errors.Is(err, ErrDenied) {
		t.Fatalf("an outsider reviewed a punch: %v", err)
	}
	if err := f.svc.ReviewPunch(f.ctx, f.org, f.mgr, p.EntryID); err != nil {
		t.Fatalf("the department manager could not review: %v", err)
	}
	var n int
	if err := f.db.QueryRow(f.ctx, `SELECT count(*) FROM audit_log WHERE org_id = $1 AND action IN ($2, $3)`, f.org, ActionPunchFlagged, ActionPunchReview).Scan(&n); err != nil || n != 2 {
		t.Fatalf("%d flag and review audit rows, want 2: %v", n, err)
	}
	// An exempt person is never judged; a location set to block refuses.
	f.exec(`INSERT INTO capacity (principal_id, org_id, geofence_exempt) VALUES ($1, $2, true) ON CONFLICT (principal_id) DO UPDATE SET geofence_exempt = true`, f.hr, f.org)
	if _, err := f.svc.ClockOut(f.ctx, f.org, f.colleague, PunchParams{}); err != nil {
		t.Fatal(err)
	}
	if p, err = punch(f.hr, far, ""); err != nil || p.Flagged || p.Pass != nil {
		t.Fatalf("an exempt person was judged: %+v %v", p, err)
	}
	if _, err := f.svc.ClockOut(f.ctx, f.org, f.hr, PunchParams{}); err != nil {
		t.Fatal(err)
	}
	block := "block"
	if _, err := f.svc.SetSite(f.ctx, f.org, f.hr, f.site, SiteUpdate{OutsideAction: &block}); err != nil {
		t.Fatal(err)
	}
	if _, err := punch(f.colleague, far, ""); !errors.Is(err, ErrBlocked) {
		t.Fatalf("a block location let a punch through: %v", err)
	}
	var running int
	if err := f.db.QueryRow(f.ctx, `SELECT count(*) FROM time_entries WHERE org_id = $1 AND ended_at IS NULL`, f.org).Scan(&running); err != nil || running != 0 {
		t.Fatalf("a refused punch left %d timers running: %v", running, err)
	}
}

func TestKioskNeedsThePINAndTheSiteNetwork(t *testing.T) {
	f := setup(t)
	on := true
	if _, err := f.svc.SetSite(f.ctx, f.org, f.hr, f.site, SiteUpdate{Schedulable: &on, GeofenceOn: ptr(false), AllowedIPs: &[]string{"203.0.113.5"}}); err != nil {
		t.Fatal(err)
	}
	if err := f.svc.SetKioskPIN(f.ctx, f.org, f.colleague, f.ana, "1234"); !errors.Is(err, ErrDenied) {
		t.Fatalf("somebody set another person's PIN: %v", err)
	}
	if err := f.svc.SetKioskPIN(f.ctx, f.org, f.ana, f.ana, "12"); !errors.Is(err, ErrInvalid) {
		t.Fatalf("a two digit PIN was accepted: %v", err)
	}
	if err := f.svc.SetKioskPIN(f.ctx, f.org, f.ana, f.ana, "4821"); err != nil {
		t.Fatal(err)
	}
	var hash string
	if err := f.db.QueryRow(f.ctx, `SELECT kiosk_pin_hash FROM capacity WHERE principal_id = $1`, f.ana).Scan(&hash); err != nil || hash == "" || strings.Contains(hash, "4821") {
		t.Fatalf("the PIN is not stored hashed: %q %v", hash, err)
	}
	kiosk := func(pin, ip string) (*Punch, error) {
		return f.svc.KioskPunch(f.ctx, f.org, f.hr, f.ana, pin, PunchParams{SiteID: f.site, Fix: Fix{IP: ip}})
	}
	if _, err := kiosk("4821", "198.51.100.1"); !errors.Is(err, ErrBlocked) {
		t.Fatalf("a kiosk off the site's network punched: %v", err)
	}
	if _, err := kiosk("0000", "203.0.113.5"); !errors.Is(err, ErrBadPIN) {
		t.Fatalf("a wrong PIN punched: %v", err)
	}
	p, err := kiosk("4821", "203.0.113.5")
	if err != nil || p.Source != "kiosk" || p.Out != nil {
		t.Fatalf("kiosk clock in: %+v %v", p, err)
	}
	p, err = kiosk("4821", "203.0.113.5")
	if err != nil || p.Out == nil {
		t.Fatalf("the second kiosk punch did not clock out: %+v %v", p, err)
	}
	for i := 0; i < 5; i++ {
		_, _ = kiosk("1111", "203.0.113.5")
	}
	if _, err := kiosk("4821", "203.0.113.5"); !errors.Is(err, ErrBadPIN) {
		t.Fatalf("five wrong PINs did not lock the kiosk: %v", err)
	}
}

func TestGustoFileIsApprovedTimeWithWeeklyOvertime(t *testing.T) {
	f := setup(t)
	f.exec(`INSERT INTO user_identities (principal_id, issuer, subject, email) VALUES ($1, 'test', 'ana', 'ana@example.com')`, f.ana)
	f.exec(`INSERT INTO capacity (principal_id, org_id, employee_number) VALUES ($1, $2, 'E-17') ON CONFLICT (principal_id) DO UPDATE SET employee_number = 'E-17'`, f.ana, f.org)
	entry := func(person, start string, minutes int, approved bool) {
		st := at(start)
		if approved {
			f.exec(`INSERT INTO time_entries (id, org_id, principal_id, started_at, ended_at, minutes, approved, decided_at, decided_by)
				VALUES ($1, $2, $3, $4, $5, $6, true, now(), $7)`, uuid.NewString(), f.org, person, st, st.Add(time.Duration(minutes)*time.Minute), minutes, f.boss)
			return
		}
		f.exec(`INSERT INTO time_entries (id, org_id, principal_id, started_at, ended_at, minutes) VALUES ($1, $2, $3, $4, $5, $6)`,
			uuid.NewString(), f.org, person, st, st.Add(time.Duration(minutes)*time.Minute), minutes)
	}
	// Mon to Wed, 15 hours each: 45 hours in one week, 5 of them overtime. A pending entry and a second week stay out or stand alone.
	entry(f.ana, "2030-03-04 08:00", 900, true)
	entry(f.ana, "2030-03-05 08:00", 900, true)
	entry(f.ana, "2030-03-06 08:00", 900, true)
	entry(f.ana, "2030-03-07 08:00", 600, false)
	entry(f.ana, "2030-03-11 08:00", 480, true)
	entry(f.colleague, "2030-03-04 08:00", 120, true)

	var rows [][]string
	collect := func(r []string) error { rows = append(rows, r); return nil }
	if err := f.svc.GustoCSV(f.ctx, f.org, f.ana, at("2030-03-04 00:00"), at("2030-03-18 00:00"), collect); err == nil {
		t.Fatal("somebody without the time report's access exported payroll")
	}
	rows = nil
	if err := f.svc.GustoCSV(f.ctx, f.org, f.hr, at("2030-03-04 00:00"), at("2030-03-18 00:00"), collect); err != nil {
		t.Fatal(err)
	}
	if strings.Join(rows[0], ",") != strings.Join(GustoHeaders, ",") {
		t.Fatalf("headers: %v", rows[0])
	}
	var ana []string
	for _, r := range rows[1:] {
		if r[0] == "Ana" {
			ana = r
		}
	}
	// Week one: 45 h is 40 regular and 5 overtime. Week two: 8 regular. Total 48 regular, 5 overtime. The pending 10 h is not in it.
	if ana == nil || ana[1] != "Alvarez" || ana[2] != "ana@example.com" || ana[3] != "E-17" || ana[4] != "48.00" || ana[5] != "5.00" || ana[6] != "0.00" {
		t.Fatalf("Ana's row: %v (all: %v)", ana, rows)
	}
	if len(rows) != 3 {
		t.Fatalf("%d rows, want header plus two people: %v", len(rows), rows)
	}
}

func TestProfileSeesAreScopedAndWagesArePrivate(t *testing.T) {
	f := setup(t)
	if _, err := f.svc.AddWage(f.ctx, f.org, f.boss, f.ana, Wage{RateCents: 2000, EffectiveFrom: at("2030-01-01 00:00")}); !errors.Is(err, ErrDenied) {
		t.Fatalf("a non-admin added a wage: %v", err)
	}
	if _, err := f.svc.AddWage(f.ctx, f.org, f.hr, f.ana, Wage{PositionID: f.pos, RateCents: 2250, EffectiveFrom: at("2030-01-01 00:00")}); err != nil {
		t.Fatal(err)
	}
	own, err := f.svc.Profile(f.ctx, f.org, f.ana, f.ana)
	if err != nil || len(own.Wages) != 1 {
		t.Fatalf("a person's own profile: %+v %v", own, err)
	}
	if _, err := f.svc.Profile(f.ctx, f.org, f.colleague, f.ana); !errors.Is(err, ErrDenied) {
		t.Fatalf("a colleague read somebody's profile: %v", err)
	}
	boss, err := f.svc.Profile(f.ctx, f.org, f.boss, f.ana)
	if err != nil || len(boss.Wages) != 0 {
		t.Fatalf("an approver saw wages: %+v %v", boss, err)
	}
	if err := f.svc.SetNotes(f.ctx, f.org, f.boss, f.ana, "late twice"); err != nil {
		t.Fatal(err)
	}
	if p, _ := f.svc.Profile(f.ctx, f.org, f.ana, f.ana); p.Notes != "" {
		t.Fatal("a person read the private notes about themselves")
	}
	if p, _ := f.svc.Profile(f.ctx, f.org, f.boss, f.ana); p.Notes != "late twice" {
		t.Fatalf("the approver did not see the note: %q", p.Notes)
	}
	if err := f.svc.SetProfile(f.ctx, f.org, f.ana, f.ana, ProfileUpdate{PayType: ptr("salary")}); !errors.Is(err, ErrDenied) {
		t.Fatalf("a person changed their own pay type: %v", err)
	}
	if err := f.svc.SetProfile(f.ctx, f.org, f.ana, f.ana, ProfileUpdate{ShiftAlarmMinutes: ptr(30), ShiftAlarmChannel: ptr("push")}); err != nil {
		t.Fatalf("a person could not set their own shift alarm: %v", err)
	}
	if err := f.svc.SetProfile(f.ctx, f.org, f.hr, f.ana, ProfileUpdate{PositionIDs: &[]string{f.pos}, SiteIDs: &[]string{f.site}, PayType: ptr("salary")}); err != nil {
		t.Fatal(err)
	}
	p, _ := f.svc.Profile(f.ctx, f.org, f.hr, f.ana)
	if len(p.PositionIDs) != 1 || len(p.SiteIDs) != 1 || p.PayType != "salary" || p.ShiftAlarmMinutes != 30 || p.ShiftAlarmChannel != "push" {
		t.Fatalf("profile after edits: %+v", p)
	}
}

// The person a profile belongs to reports to a manager (principals.approver_id): that manager sets where they work and what they are
// set up for, though they hold no capability and run no department, which is what a manager named only by the reporting line got
// "you cannot do that" for. Pay stays with the admins, and a colleague who does not manage them is still refused.
func TestAManagerNamedByTheReportingLineSetsTheirReportsWorkFieldsButNotPay(t *testing.T) {
	f := setup(t)
	if c, err := f.svc.Caps(f.ctx, f.org, f.boss); err != nil || c.Manage {
		t.Fatalf("the fixture's boss must hold no schedule capability: %+v %v", c, err)
	}
	if err := f.svc.SetProfile(f.ctx, f.org, f.boss, f.ana, ProfileUpdate{PositionIDs: &[]string{f.pos}, SiteIDs: &[]string{f.site}}); err != nil {
		t.Fatalf("the approver could not set their report's positions and sites: %v", err)
	}
	if p, err := f.svc.Profile(f.ctx, f.org, f.boss, f.ana); err != nil || len(p.PositionIDs) != 1 || len(p.SiteIDs) != 1 {
		t.Fatalf("what the approver set did not stick: %+v %v", p, err)
	}
	if err := f.svc.SetProfile(f.ctx, f.org, f.boss, f.ana, ProfileUpdate{PayType: ptr("salary")}); !errors.Is(err, ErrDenied) {
		t.Fatalf("an approver changed their report's pay: %v", err)
	}
	if err := f.svc.SetProfile(f.ctx, f.org, f.colleague, f.ana, ProfileUpdate{PositionIDs: &[]string{f.pos}}); !errors.Is(err, ErrDenied) {
		t.Fatalf("a colleague set somebody's positions: %v", err)
	}
	if err := f.svc.SetProfile(f.ctx, f.org, f.outsider, f.ana, ProfileUpdate{SiteIDs: &[]string{f.site}}); !errors.Is(err, ErrDenied) {
		t.Fatalf("a stranger set somebody's sites: %v", err)
	}
}

type alarmed struct {
	person, channel string
	n               int
}

func (a *alarmed) ShiftsPublished(context.Context, string, string, []string, int) {}
func (a *alarmed) RequestMade(context.Context, string, *Request, []string)        {}
func (a *alarmed) RequestDecided(context.Context, string, string, *Request)       {}
func (a *alarmed) ShiftAlarm(_ context.Context, _, person string, _ Shift, channel string) {
	a.person, a.channel = person, channel
	a.n++
}

func TestShiftAlarmGoesOutOnceAtTheLeadTimeAndOffIsOff(t *testing.T) {
	f := setup(t)
	n := &alarmed{}
	f.svc.notify = n
	on := true
	if _, err := f.svc.SetSite(f.ctx, f.org, f.hr, f.site, SiteUpdate{Schedulable: &on, GeofenceOn: ptr(false)}); err != nil {
		t.Fatal(err)
	}
	if _, _, err := f.svc.CreateShifts(f.ctx, f.org, f.hr, ShiftParams{SiteID: f.site, PersonIDs: []string{f.ana, f.colleague}, StartsAt: at("2030-03-05 13:00"), EndsAt: at("2030-03-05 21:00"), Publish: true}); err != nil {
		t.Fatal(err)
	}
	if err := f.svc.SetProfile(f.ctx, f.org, f.colleague, f.colleague, ProfileUpdate{ShiftAlarmChannel: ptr("off")}); err != nil {
		t.Fatal(err)
	}
	if sent, _ := f.svc.SendAlarms(f.ctx, at("2030-03-05 11:30")); sent != 0 {
		t.Fatalf("an alarm went out 90 minutes ahead with a 60 minute lead: %d", sent)
	}
	if sent, _ := f.svc.SendAlarms(f.ctx, at("2030-03-05 12:15")); sent != 1 || n.person != f.ana || n.channel != "email" {
		t.Fatalf("alarm at 45 minutes: sent %d to %s on %s (the colleague turned theirs off)", sent, n.person, n.channel)
	}
	if sent, _ := f.svc.SendAlarms(f.ctx, at("2030-03-05 12:30")); sent != 0 {
		t.Fatalf("the alarm went out twice: %d", sent)
	}
	// Moving the shift sets it up to be announced again.
	st := at("2030-03-05 15:00")
	en := at("2030-03-05 21:00")
	var id string
	_ = f.db.QueryRow(f.ctx, `SELECT id::text FROM shifts WHERE principal_id = $1`, f.ana).Scan(&id)
	if _, _, err := f.svc.ChangeShift(f.ctx, f.org, f.hr, id, ShiftChange{StartsAt: &st, EndsAt: &en}); err != nil {
		t.Fatal(err)
	}
	if sent, _ := f.svc.SendAlarms(f.ctx, at("2030-03-05 14:30")); sent != 1 {
		t.Fatalf("a moved shift was not announced again: %d", sent)
	}
}

func TestCoverageCountsTheDay(t *testing.T) {
	f := setup(t)
	on := true
	if _, err := f.svc.SetSite(f.ctx, f.org, f.hr, f.site, SiteUpdate{Schedulable: &on, GeofenceOn: ptr(false)}); err != nil {
		t.Fatal(err)
	}
	if _, _, err := f.svc.CreateShifts(f.ctx, f.org, f.hr, ShiftParams{SiteID: f.site, PersonIDs: []string{f.ana, f.colleague}, StartsAt: at("2030-03-05 08:00"), EndsAt: at("2030-03-05 16:00"), Publish: true, BreakMinutes: 60}); err != nil {
		t.Fatal(err)
	}
	if _, _, err := f.svc.CreateShifts(f.ctx, f.org, f.hr, ShiftParams{SiteID: f.site, StartsAt: at("2030-03-05 08:00"), EndsAt: at("2030-03-05 16:00"), Publish: true}); err != nil {
		t.Fatal(err)
	}
	if _, err := f.svc.Coverage(f.ctx, f.org, f.ana, at("2030-03-05 00:00")); !errors.Is(err, ErrDenied) {
		t.Fatalf("an employee read the coverage: %v", err)
	}
	f.svc.now = func() time.Time { return at("2030-03-05 09:00") }
	rows, err := f.svc.Coverage(f.ctx, f.org, f.hr, at("2030-03-05 00:00"))
	if err != nil || len(rows) != 1 {
		t.Fatalf("coverage: %v %v", rows, err)
	}
	c := rows[0]
	if c.Site != "Plant One" || c.Scheduled != 2 || c.Open != 1 || c.ClockedIn != 0 || c.Late != 2 || c.Hours != 14 {
		t.Fatalf("coverage = %+v (two scheduled, one open, nobody punched, both late by 9:00, 7 h each)", c)
	}
}

func TestAutoClockOutStopsTheTimerAfterTheWindowAndFlagsIt(t *testing.T) {
	f := setup(t)
	on := true
	if _, err := f.svc.SetSite(f.ctx, f.org, f.hr, f.site, SiteUpdate{Schedulable: &on, GeofenceOn: ptr(false)}); err != nil {
		t.Fatal(err)
	}
	if _, _, err := f.svc.CreateShifts(f.ctx, f.org, f.hr, ShiftParams{SiteID: f.site, PersonIDs: []string{f.ana, f.colleague}, StartsAt: at("2030-03-05 08:00"), EndsAt: at("2030-03-05 16:00"), Publish: true}); err != nil {
		t.Fatal(err)
	}
	f.svc.now = func() time.Time { return at("2030-03-05 08:00") }
	for _, p := range []string{f.ana, f.colleague} {
		if _, err := f.svc.ClockIn(f.ctx, f.org, p, PunchParams{SiteID: f.site}); err != nil {
			t.Fatal(err)
		}
	}
	// Inside the window (the shift ended at 16:00 and the location waits 60 minutes) nothing is touched.
	if n, err := f.svc.AutoClockOut(f.ctx, at("2030-03-05 16:59")); err != nil || n != 0 {
		t.Fatalf("clocked out %d before the window: %v", n, err)
	}
	if n, err := f.svc.AutoClockOut(f.ctx, at("2030-03-05 17:01")); err != nil || n != 2 {
		t.Fatalf("clocked out %d after the window, want 2: %v", n, err)
	}
	var running, flagged, closed int
	if err := f.db.QueryRow(f.ctx, `SELECT count(*) FROM time_entries WHERE org_id = $1 AND ended_at IS NULL`, f.org).Scan(&running); err != nil || running != 0 {
		t.Fatalf("%d timers still running: %v", running, err)
	}
	if err := f.db.QueryRow(f.ctx, `SELECT count(*) FILTER (WHERE flagged AND flag_reason = $2), count(*) FILTER (WHERE punched_out_at IS NOT NULL AND time_entry_id IS NOT NULL) FROM time_punches WHERE org_id = $1`,
		f.org, autoOut).Scan(&flagged, &closed); err != nil || flagged != 2 || closed != 2 {
		t.Fatalf("flagged %d, closed %d, want 2 and 2: %v", flagged, closed, err)
	}
	if l, _ := f.svc.FlaggedPunches(f.ctx, f.org, f.boss); len(l) != 2 {
		t.Fatalf("the approver sees %d automatic clock-outs, want both people's", len(l))
	}
	if n, _ := f.svc.AutoClockOut(f.ctx, at("2030-03-05 18:00")); n != 0 {
		t.Fatalf("clocked out again: %d", n)
	}
}

func TestAutoClockOutOnlyFlagsWhereATimerCannotBeStoppedForSomebodyElse(t *testing.T) {
	f := setup(t)
	f.svc.WithoutBackgroundStop()
	on := true
	if _, err := f.svc.SetSite(f.ctx, f.org, f.hr, f.site, SiteUpdate{Schedulable: &on, GeofenceOn: ptr(false)}); err != nil {
		t.Fatal(err)
	}
	if _, _, err := f.svc.CreateShifts(f.ctx, f.org, f.hr, ShiftParams{SiteID: f.site, PersonIDs: []string{f.ana}, StartsAt: at("2030-03-05 08:00"), EndsAt: at("2030-03-05 16:00"), Publish: true}); err != nil {
		t.Fatal(err)
	}
	f.svc.now = func() time.Time { return at("2030-03-05 08:00") }
	if _, err := f.svc.ClockIn(f.ctx, f.org, f.ana, PunchParams{SiteID: f.site}); err != nil {
		t.Fatal(err)
	}
	if n, err := f.svc.AutoClockOut(f.ctx, at("2030-03-05 17:30")); err != nil || n != 1 {
		t.Fatalf("flagged %d: %v", n, err)
	}
	if n, _ := f.svc.AutoClockOut(f.ctx, at("2030-03-05 17:40")); n != 0 {
		t.Fatalf("flagged twice: %d", n)
	}
	var running, flagged int
	_ = f.db.QueryRow(f.ctx, `SELECT count(*) FROM time_entries WHERE org_id = $1 AND ended_at IS NULL`, f.org).Scan(&running)
	_ = f.db.QueryRow(f.ctx, `SELECT count(*) FROM time_punches WHERE org_id = $1 AND flagged AND flag_reason = $2 AND punched_out_at IS NULL`, f.org, ranLong).Scan(&flagged)
	if running != 1 || flagged != 1 {
		t.Fatalf("the timer was stopped (%d running) or the punch not flagged (%d)", running, flagged)
	}
}

// A long-term shift is one series of daily rows. A manager takes the rest of it off in one step: this day, this and following days,
// the whole shift, or a range of dates, only for the person whose day it is, and every day is archived (never deleted) and can come back.
func TestRemovingALongTermShiftByScope(t *testing.T) {
	f := setup(t)
	// Monday 2030-03-04 to Friday 2030-03-15: ten weekdays for two people from one create call, so they share a series.
	made, _, err := f.svc.CreateShifts(f.ctx, f.org, f.hr, ShiftParams{SiteID: f.site, PersonIDs: []string{f.ana, f.colleague}, StartsAt: at("2030-03-04 13:00"),
		EndsAt: at("2030-03-04 21:00"), Repeat: "weekdays", RepeatUntil: at("2030-03-15 00:00"), Publish: true})
	if err != nil || len(made) != 20 {
		t.Fatalf("created %d shifts: %v", len(made), err)
	}
	live := func(person string) int {
		var n int
		if err := f.db.QueryRow(f.ctx, `SELECT count(*) FROM shifts WHERE org_id = $1 AND principal_id = $2 AND archived_at IS NULL`, f.org, person).Scan(&n); err != nil {
			t.Fatal(err)
		}
		return n
	}
	events := func(person string) int {
		var n int
		if err := f.db.QueryRow(f.ctx, `SELECT count(*) FROM calendar_events WHERE org_id = $1 AND principal_id = $2 AND deleted_at IS NULL`, f.org, person).Scan(&n); err != nil {
			t.Fatal(err)
		}
		return n
	}
	day := func(person, d string) string {
		for _, m := range made {
			if m.PersonID == person && m.StartsAt.Format("2006-01-02") == d {
				return m.ID
			}
		}
		t.Fatalf("no shift for %s on %s", person, d)
		return ""
	}
	if live(f.ana) != 10 || events(f.ana) != 10 {
		t.Fatalf("start: %d shifts, %d events", live(f.ana), events(f.ana))
	}

	// Nobody but a manager removes a range.
	if _, err := f.svc.ArchiveShifts(f.ctx, f.org, f.ana, day(f.ana, "2030-03-06"), true, Removal{Scope: RemoveAll}); !errors.Is(err, ErrDenied) {
		t.Fatalf("an employee removed a long-term shift: %v", err)
	}
	if live(f.ana) != 10 {
		t.Fatal("a refused removal still changed the schedule")
	}

	// This day only is today's behavior.
	if n, err := f.svc.ArchiveShifts(f.ctx, f.org, f.hr, day(f.ana, "2030-03-05"), true, Removal{Scope: RemoveOne}); err != nil || n != 1 || live(f.ana) != 9 {
		t.Fatalf("this day only: %d, %v, %d left", n, err, live(f.ana))
	}
	// This and following: Thursday the 7th on, for Ana only. Colin's days are untouched.
	if n, err := f.svc.ArchiveShifts(f.ctx, f.org, f.hr, day(f.ana, "2030-03-07"), true, Removal{Scope: RemoveFollowing}); err != nil || n != 7 {
		t.Fatalf("this and following removed %d: %v", n, err)
	}
	if live(f.ana) != 2 || live(f.colleague) != 10 || events(f.ana) != 2 || events(f.colleague) != 10 {
		t.Fatalf("after following: Ana %d shifts %d events, Colin %d shifts %d events", live(f.ana), events(f.ana), live(f.colleague), events(f.colleague))
	}
	// A date range, inclusive at both ends, inside the series.
	if n, err := f.svc.ArchiveShifts(f.ctx, f.org, f.hr, day(f.colleague, "2030-03-04"), true, Removal{Scope: RemoveRange, From: at("2030-03-06 00:00"), To: at("2030-03-08 00:00")}); err != nil || n != 3 {
		t.Fatalf("range removed %d: %v", n, err)
	}
	if live(f.colleague) != 7 || live(f.ana) != 2 {
		t.Fatalf("after range: Colin %d, Ana %d", live(f.colleague), live(f.ana))
	}
	if _, err := f.svc.ArchiveShifts(f.ctx, f.org, f.hr, day(f.colleague, "2030-03-04"), true, Removal{Scope: RemoveRange, From: at("2030-03-09 00:00"), To: at("2030-03-08 00:00")}); !errors.Is(err, ErrInvalid) {
		t.Fatalf("a backwards range was accepted: %v", err)
	}
	// The whole shift, from any one day of it.
	if n, err := f.svc.ArchiveShifts(f.ctx, f.org, f.hr, day(f.colleague, "2030-03-12"), true, Removal{Scope: RemoveAll}); err != nil || n != 7 {
		t.Fatalf("the whole shift removed %d: %v", n, err)
	}
	if live(f.colleague) != 0 || events(f.colleague) != 0 || live(f.ana) != 2 {
		t.Fatalf("after the whole shift: Colin %d shifts %d events, Ana %d", live(f.colleague), events(f.colleague), live(f.ana))
	}
	// Nothing was deleted: every row is still there, archived, with an audit entry for each removal.
	var rows, audits int
	if err := f.db.QueryRow(f.ctx, `SELECT count(*) FROM shifts WHERE org_id = $1`, f.org).Scan(&rows); err != nil || rows != 20 {
		t.Fatalf("%d shift rows remain, want all 20: %v", rows, err)
	}
	if err := f.db.QueryRow(f.ctx, `SELECT count(*) FROM audit_log WHERE org_id = $1 AND action = $2`, f.org, audit.Archived("shift")).Scan(&audits); err != nil || audits != 1+7+3+7 {
		t.Fatalf("%d removals audit logged, want 18: %v", audits, err)
	}
	// And it all comes back.
	if n, err := f.svc.ArchiveShifts(f.ctx, f.org, f.hr, day(f.colleague, "2030-03-12"), false, Removal{Scope: RemoveAll}); err != nil || n != 10 {
		t.Fatalf("restoring the whole shift restored %d: %v", n, err)
	}
	if live(f.colleague) != 10 || events(f.colleague) != 10 {
		t.Fatalf("after restore: Colin %d shifts %d events", live(f.colleague), events(f.colleague))
	}
	// A shift that is not part of a series removes only itself, whatever the scope.
	one, _, err := f.svc.CreateShifts(f.ctx, f.org, f.hr, ShiftParams{SiteID: f.site, PersonIDs: []string{f.ana}, StartsAt: at("2030-04-01 13:00"), EndsAt: at("2030-04-01 21:00")})
	if err != nil {
		t.Fatal(err)
	}
	if n, err := f.svc.ArchiveShifts(f.ctx, f.org, f.hr, one[0].ID, true, Removal{Scope: RemoveAll}); err != nil || n != 1 {
		t.Fatalf("a one-off shift removed %d: %v", n, err)
	}
}

func TestAddALocationFromSchedule(t *testing.T) {
	f := setup(t)
	var company string
	if err := f.db.QueryRow(f.ctx, `SELECT company_id::text FROM company_sites WHERE id = $1`, f.site).Scan(&company); err != nil {
		t.Fatal(err)
	}
	lat, lng := 41.4993, -81.6944
	in := NewSite{CompanyID: company, Name: "Cleveland plant", Location: "1 Public Sq, Cleveland, OH", Lat: &lat, Lng: &lng, Timezone: "America/New_York"}
	if _, err := f.svc.CreateSite(f.ctx, f.org, f.ana, in); !errors.Is(err, ErrDenied) {
		t.Fatalf("an employee added a location: %v", err)
	}
	x, err := f.svc.CreateSite(f.ctx, f.org, f.hr, in)
	if err != nil || !x.Schedulable || !x.Rules.GeofenceOn || x.Rules.RadiusM != DefaultRadiusM || x.Company != "Steel Co" {
		t.Fatalf("a new location starts scheduled, fenced at 150 m, under its company: %+v %v", x, err)
	}
	if cs, err := f.svc.Companies(f.ctx, f.org, f.hr); err != nil || len(cs) == 0 {
		t.Fatalf("the company picker is empty: %v", err)
	}
	// The company is required, the name is unique inside it, and each error names its field.
	var fe FieldErrors
	if _, err := f.svc.CreateSite(f.ctx, f.org, f.hr, NewSite{Name: "No company"}); !errors.As(err, &fe) || fe["company_id"] == "" {
		t.Fatalf("a location without a company saved: %v", err)
	}
	if _, err := f.svc.CreateSite(f.ctx, f.org, f.hr, in); !errors.As(err, &fe) || fe["name"] == "" {
		t.Fatalf("a duplicate name saved: %v", err)
	}
	r := 5
	in.Name, in.RadiusM, in.Timezone = "Other", &r, "Mars/Base"
	if _, err := f.svc.CreateSite(f.ctx, f.org, f.hr, in); !errors.As(err, &fe) || fe["radius_m"] == "" || fe["timezone"] == "" {
		t.Fatalf("a bad radius and zone saved: %v", err)
	}
	// Edit takes the same fields: the name, the address and a moved pin.
	name, addr, lat2 := "Cleveland works", "2 Public Sq", 41.5
	y, err := f.svc.SetSite(f.ctx, f.org, f.hr, x.ID, SiteUpdate{Name: &name, Location: &addr, Lat: &lat2, Lng: &lng})
	if err != nil || y.Name != name || y.Location != addr || *y.Rules.Lat != lat2 {
		t.Fatalf("edit did not take the name, address and pin: %+v %v", y, err)
	}
}
