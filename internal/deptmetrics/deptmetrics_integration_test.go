package deptmetrics_test

// Department numbers, against a real Postgres. Two departments, one inside the other, and people in each: the numbers of the
// outer one take in the inner one, and nothing leaks across to a department that is neither.

import (
	"context"
	"log/slog"
	"os"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/Embernet-ai/hearth/internal/deptmetrics"
	"github.com/Embernet-ai/hearth/internal/platform/pg"
)

func TestDepartmentNumbersCountTheirOwnPeopleAndEverythingBeneath(t *testing.T) {
	dsn := os.Getenv("TEST_DATABASE_URL")
	if dsn == "" {
		t.Skip("TEST_DATABASE_URL not set")
	}
	ctx := context.Background()
	pools, err := pg.Open(ctx, pg.DefaultOptions(dsn))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(pools.Close)
	log := slog.New(slog.NewTextHandler(os.Stderr, &slog.HandlerOptions{Level: slog.LevelError}))
	if err := pg.Migrate(ctx, pools, log); err != nil {
		t.Fatal(err)
	}
	db := pools.Web
	org, ana, ben, cy, boss := uuid.NewString(), uuid.NewString(), uuid.NewString(), uuid.NewString(), uuid.NewString()
	exec := func(sql string, args ...any) {
		t.Helper()
		if _, err := db.Exec(ctx, sql, args...); err != nil {
			t.Fatalf("%v\n%s", err, sql)
		}
	}
	exec(`INSERT INTO orgs (id, slug, name) VALUES ($1,$2,'Dept Test')`, org, "dm-"+org[:8])
	for id, name := range map[string]string{ana: "Ana", ben: "Ben", cy: "Cy", boss: "Boss"} {
		exec(`INSERT INTO principals (id, org_id, kind, display_name) VALUES ($1,$2,'user',$3)`, id, org, name)
	}
	t.Cleanup(func() {
		for _, q := range []string{
			`SELECT audit_purge_org($1)`,
			`DELETE FROM report_approvals WHERE org_id=$1`,
			`DELETE FROM university_assignments WHERE org_id=$1`,
			`DELETE FROM time_off_requests WHERE org_id=$1`,
			`DELETE FROM time_entries WHERE org_id=$1`,
			`DELETE FROM notifications WHERE org_id=$1`,
			`DELETE FROM outbox WHERE org_id=$1`,
			`DELETE FROM grants WHERE org_id=$1`,
			`DELETE FROM document_versions WHERE document_id IN (SELECT id FROM documents WHERE org_id=$1)`,
			`DELETE FROM documents WHERE org_id=$1`,
			`DELETE FROM space_managers WHERE org_id=$1`,
			`DELETE FROM principal_departments WHERE org_id=$1`,
			`DELETE FROM spaces WHERE org_id=$1 AND parent_id IS NOT NULL`,
			`DELETE FROM spaces WHERE org_id=$1`,
			`DELETE FROM principals WHERE org_id=$1`,
			`DELETE FROM orgs WHERE id=$1`,
		} {
			_, _ = db.Exec(context.Background(), q, org)
		}
	})

	exec_, inner, other := uuid.NewString(), uuid.NewString(), uuid.NewString()
	exec(`INSERT INTO spaces (id, org_id, name, kind, created_by) VALUES ($1,$2,'Executive','area',$3)`, exec_, org, boss)
	exec(`INSERT INTO spaces (id, org_id, parent_id, name, kind, created_by) VALUES ($1,$2,$3,'Finance','area',$4)`, inner, org, exec_, boss)
	exec(`INSERT INTO spaces (id, org_id, name, kind, created_by) VALUES ($1,$2,'Sales','area',$3)`, other, org, boss)
	pd := func(p, sp string) {
		exec(`INSERT INTO principal_departments (org_id, principal_id, space_id) VALUES ($1,$2,$3)`, org, p, sp)
	}
	pd(ana, exec_)
	pd(ben, inner)
	pd(cy, other)
	exec(`INSERT INTO space_managers (org_id, space_id, principal_id) VALUES ($1,$2,$3)`, org, exec_, boss)

	now := time.Now()
	weekFrom := now.AddDate(0, 0, -3)
	weekTo := now.AddDate(0, 0, 4)
	hours := func(p string, mins int, at time.Time, deleted bool) {
		del := "NULL"
		if deleted {
			del = "now()"
		}
		exec(`INSERT INTO time_entries (id, org_id, principal_id, started_at, ended_at, minutes, deleted_at)
		      VALUES (gen_random_uuid(), $1, $2, $3::timestamptz, $3::timestamptz + make_interval(mins => $4::int), $4::int, `+del+`)`, org, p, at, mins)
	}
	hours(ana, 60, now.Add(-time.Hour), false)
	hours(ben, 90, now.Add(-2*time.Hour), false)
	hours(ben, 500, now.Add(-2*time.Hour), true)   // removed
	hours(ben, 300, now.AddDate(0, 0, -30), false) // last month
	hours(cy, 700, now.Add(-time.Hour), false)     // another department

	off := func(p, status string, from, to time.Time) {
		exec(`INSERT INTO time_off_requests (id, org_id, requester_id, starts_on, ends_on, days, kind, status)
		      VALUES (gen_random_uuid(), $1, $2, $3::date, $4::date, 1, 'vacation', $5)`, org, p, from, to, status)
	}
	off(ana, "approved", now, now)
	off(ben, "approved", now.AddDate(0, 0, -1), now.AddDate(0, 0, 1))
	off(ben, "pending", now.AddDate(0, 0, 9), now.AddDate(0, 0, 9))
	off(ana, "denied", now, now)
	off(cy, "approved", now, now)

	uni := func(p, course, status string, due *time.Time) {
		done := "NULL"
		if status == "completed" {
			done = "now()"
		}
		exec(`INSERT INTO university_assignments (id, org_id, principal_id, course, course_title, assigned_by, due_at, status, completed_at)
		      VALUES (gen_random_uuid(), $1, $2, $3, $3, $4, $5, $6, `+done+`)`, org, p, course, boss, due, status)
	}
	past, soon := now.AddDate(0, 0, -5), now.AddDate(0, 0, 5)
	uni(ana, "c1", "assigned", &past)
	uni(ben, "c2", "enrolled", &past)
	uni(ben, "c3", "assigned", &soon)
	uni(ana, "c4", "completed", &past)
	uni(cy, "c5", "assigned", &past)

	report := func(author, space string, approver *string, auto bool) {
		exec(`UPDATE principals SET report_approver_id = $2, report_auto_approve = $3 WHERE id = $1`, author, approver, auto)
		exec(`INSERT INTO documents (id, org_id, kind, title, space_id, created_by, updated_by, owner_id, report_date)
		      VALUES (gen_random_uuid(), $1, 'daily_report', 'Daily report', $2, $3, $3, $3, current_date)`, org, space, author)
	}
	bossS := boss
	report(ana, exec_, &bossS, false)
	report(ben, inner, &bossS, false)
	report(cy, other, &bossS, false)

	svc := deptmetrics.New(db)
	ask := deptmetrics.Ask{OrgID: org, SpaceID: exec_, ViewerID: boss, Admin: false,
		Today: now, WeekFrom: weekFrom, WeekTo: weekTo}
	got, err := svc.Read(ctx, ask)
	if err != nil {
		t.Fatal(err)
	}
	want := deptmetrics.Numbers{People: 2, HoursWeekMinutes: 150, OutToday: 2, TimeOffPending: 1,
		TrainingPastDue: 2, CoursesCompleted: 1, ReportsWaiting: 2}
	if *got != want {
		t.Errorf("executive numbers\n got %+v\nwant %+v", *got, want)
	}

	// The inner department is only its own person, and a viewer who is not its approver sees no waiting reports.
	ask.SpaceID, ask.ViewerID = inner, ana
	got, err = svc.Read(ctx, ask)
	if err != nil {
		t.Fatal(err)
	}
	want = deptmetrics.Numbers{People: 1, HoursWeekMinutes: 90, OutToday: 1, TimeOffPending: 1,
		TrainingPastDue: 1, CoursesCompleted: 0, ReportsWaiting: 0}
	if *got != want {
		t.Errorf("finance numbers\n got %+v\nwant %+v", *got, want)
	}
	// An admin counts every waiting report in the department.
	ask.Admin = true
	if got, _ = svc.Read(ctx, ask); got.ReportsWaiting != 1 {
		t.Errorf("admin waiting reports = %d, want 1", got.ReportsWaiting)
	}

	// Managing a department reaches the ones inside it, and not a department beside it.
	for _, c := range []struct {
		space, who string
		want       bool
	}{{exec_, boss, true}, {inner, boss, true}, {other, boss, false}, {inner, ana, false}} {
		if ok, err := svc.Manages(ctx, org, c.space, c.who); err != nil || ok != c.want {
			t.Errorf("Manages(%s, %s) = %v, %v; want %v", c.space[:4], c.who[:4], ok, err, c.want)
		}
	}
}
