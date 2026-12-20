package calendar_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/Embernet-ai/hearth/internal/calendar"
	"github.com/Embernet-ai/hearth/internal/platform/pg"
	"github.com/Embernet-ai/hearth/internal/platform/pg/pgtest"
)

// The Executive Calendar, the company view and the employee picker: who gets them, what they read, and what stays closed.
func TestTheExecutiveTeamReadsEveryCalendarAndSharesOneOfItsOwn(t *testing.T) {
	dsn := pgtest.Database(t, "hearth_test_calexec")
	ctx := context.Background()
	pools, err := pg.Open(ctx, pg.DefaultOptions(dsn))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(pools.Close)
	org, patrick, eric, yessid, carol, dana, gone, frank := uuid.NewString(), uuid.NewString(), uuid.NewString(), uuid.NewString(), uuid.NewString(), uuid.NewString(), uuid.NewString(), uuid.NewString()
	space := uuid.NewString()
	exec := func(sql string, args ...any) {
		t.Helper()
		if _, err := pools.Web.Exec(ctx, sql, args...); err != nil {
			t.Fatalf("setup: %v", err)
		}
	}
	exec(`INSERT INTO orgs (id, slug, name) VALUES ($1,$2,'Cal Exec Test')`, org, "ce-"+org[:8])
	for id, n := range map[string]string{patrick: "Patrick", eric: "Eric", yessid: "Yessid", carol: "Carol", dana: "Dana", frank: "Frank"} {
		exec(`INSERT INTO principals (id, org_id, kind, display_name) VALUES ($1,$2,'user',$3)`, id, org, n)
	}
	exec(`INSERT INTO principals (id, org_id, kind, display_name, status) VALUES ($1,$2,'user','Gone','suspended')`, gone, org)
	exec(`INSERT INTO spaces (id, org_id, name, kind, created_by) VALUES ($1,$2,'Executive','area',$3)`, space, org, patrick)
	// Patrick, Eric and Yessid are super admins and also in the Executive area, Dana is a super admin outside it, and Frank holds a grant on the
	// Executive area and is filed under it without being a super admin: the area opens nothing for him, because only super admins get these views.
	for _, p := range []string{patrick, eric, frank} {
		exec(`INSERT INTO grants (id, org_id, entity_type, entity_id, subject_key, level, granted_by) VALUES (gen_random_uuid(),$1,'space',$2,$3,'edit',$4)`, org, space, "principal:"+p, patrick)
	}
	exec(`INSERT INTO principal_departments (org_id, principal_id, space_id) VALUES ($1,$2,$3)`, org, yessid, space)
	exec(`INSERT INTO principal_departments (org_id, principal_id, space_id) VALUES ($1,$2,$3)`, org, frank, space)
	for _, p := range []string{patrick, eric, yessid, dana} {
		exec(`INSERT INTO capability_grants (org_id, principal_id, capability, granted_by) VALUES ($1,$2,'super_admin',$2)`, org, p)
	}
	t.Cleanup(func() {
		for _, q := range []string{`DELETE FROM calendar_series WHERE org_id=$1`, `DELETE FROM calendar_events WHERE org_id=$1`, `DELETE FROM capability_grants WHERE org_id=$1`,
			`DELETE FROM grants WHERE org_id=$1`, `DELETE FROM principal_departments WHERE org_id=$1`, `DELETE FROM spaces WHERE org_id=$1`} {
			_, _ = pools.Web.Exec(context.Background(), q, org)
		}
	})

	s := calendar.WithSeries(calendar.New(pools.Web), calendar.NewSeries(pools.Web, nil))
	ex := s.(calendar.Executive)
	sh := s.(calendar.Sharing)
	start := time.Now().Add(time.Hour)
	win := func() (time.Time, time.Time) { return start.Add(-2 * time.Hour), start.Add(30 * time.Hour) }
	from, to := win()

	// Who counts.
	for who, want := range map[string]bool{patrick: true, eric: true, yessid: true, dana: true, frank: false, carol: false, gone: false} {
		a, err := ex.ExecutiveAccess(ctx, org, who)
		if err != nil || a.All != want {
			t.Errorf("access for %s: %+v %v, want All=%v", who, a, err, want)
		}
	}
	if a, _ := ex.ExecutiveAccess(ctx, org, dana); !a.Super || a.SpaceID != space {
		t.Errorf("a super admin: %+v", a)
	}
	if a, _ := ex.ExecutiveAccess(ctx, org, eric); !a.Super || a.SpaceID != space || a.SpaceName != "Executive" {
		t.Errorf("an executive super admin: %+v", a)
	}
	if a, _ := ex.ExecutiveAccess(ctx, org, frank); a.All || a.SpaceID != "" {
		t.Errorf("a member of the Executive area who is not a super admin was given the Executive views: %+v", a)
	}
	if got, err := sh.SharedBetween(ctx, org, frank, []string{carol}, from, to); err != nil || len(got) != 0 {
		t.Errorf("a member of the Executive area who is not a super admin reads Carol's calendar: %+v %v", got, err)
	}
	if a, _ := ex.ExecutiveAccess(ctx, org, carol); a.SpaceID != "" {
		t.Errorf("an ordinary employee was shown the Executive area: %+v", a)
	}

	// Carol has a plain event and a private one. Dana, a super admin, and Carol herself read both in full.
	if _, err := s.Create(ctx, org, carol, calendar.Params{Title: "Dentist", StartsAt: start, EndsAt: start.Add(time.Hour)}); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Create(ctx, org, carol, calendar.Params{Title: "Interview elsewhere", Notes: "secret", Place: "Chicago", StartsAt: start.Add(2 * time.Hour), EndsAt: start.Add(3 * time.Hour), Private: true}); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Create(ctx, org, carol, calendar.Params{Title: "Private weekly", Rule: "FREQ=DAILY;COUNT=3", StartsAt: start.Add(4 * time.Hour), EndsAt: start.Add(5 * time.Hour), Private: true}); err != nil {
		t.Fatal(err)
	}
	read := func(viewer string, owners ...string) []calendar.Entry {
		es, err := sh.SharedBetween(ctx, org, viewer, owners, from, to)
		if err != nil {
			t.Fatal(err)
		}
		return es
	}
	byTitle := func(es []calendar.Entry, title string) (calendar.Entry, int) {
		var found calendar.Entry
		n := 0
		for _, e := range es {
			if e.Title == title {
				found = e
				n++
			}
		}
		return found, n
	}
	for _, viewer := range []string{patrick, eric, yessid, dana} {
		got := read(viewer, carol)
		if e, n := byTitle(got, "Dentist"); n != 1 || e.OwnerName != "Carol" || e.OwnerID != carol {
			t.Errorf("%s does not read Carol's plain event: %+v", viewer, got)
		}
		if len(got) != 4 {
			t.Errorf("%s reads %d entries of Carol's, want 4 (one plain, one private, two of the private weekly inside the window): %+v", viewer, len(got), got)
		}
		if e, n := byTitle(got, "Interview elsewhere"); n != 1 || e.Notes != "secret" || e.Masked {
			t.Errorf("%s, a super admin, does not read a private event in full: %+v", viewer, got)
		}
	}
	super := read(dana, carol)
	if e, n := byTitle(super, "Interview elsewhere"); n != 1 || e.Notes != "secret" || e.Place != "Chicago" {
		t.Errorf("a super admin does not read a private event in full: %+v", super)
	}
	if _, n := byTitle(super, "Private weekly"); n != 2 {
		t.Errorf("a super admin does not read the private series in full: %+v", super)
	}
	// The master view is every employee at once; a suspended one is not an employee.
	people, err := ex.Employees(ctx, org)
	if err != nil || len(people) != 6 {
		t.Errorf("employees: %v %v, want the six active people", people, err)
	}
	var ids []string
	for _, p := range people {
		ids = append(ids, p.ID)
	}
	if got := read(eric, ids...); func() bool { e, _ := byTitle(got, "Dentist"); return e.OwnerName != "Carol" }() {
		t.Errorf("the company view misses Carol: %+v", got)
	}

	// An ordinary employee is shown nobody's calendar, and cannot add to anybody's.
	if got := read(carol, patrick, eric, yessid, dana); len(got) != 0 {
		t.Errorf("an ordinary employee reads other people's calendars: %+v", got)
	}
	if mine, err := sh.SharedWithMe(ctx, org, carol); err != nil || len(mine) != 0 {
		t.Errorf("an ordinary employee has shared calendars: %+v %v", mine, err)
	}
	execs, err := sh.SharedWithMe(ctx, org, patrick)
	if err != nil || len(execs) != 5 {
		t.Fatalf("a super admin should read the other five active people: %+v %v", execs, err)
	}
	for _, e := range execs {
		if !e.Implicit || e.CanEdit {
			t.Errorf("an implicit share must be read only and marked implicit: %+v", e)
		}
	}
	if _, err := sh.CreateOn(ctx, org, patrick, carol, calendar.Params{Title: "Put on Carol", StartsAt: start, EndsAt: start.Add(time.Hour)}); err == nil {
		t.Error("the Executive team may read everyone's calendar but not write on it")
	}
	// An explicit share with edit rights still wins over the read.
	if err := sh.Share(ctx, org, carol, "person", patrick, true); err != nil {
		t.Fatal(err)
	}
	if execs, _ = sh.SharedWithMe(ctx, org, patrick); !func() bool {
		for _, e := range execs {
			if e.OwnerID == carol {
				return e.CanEdit && !e.Implicit
			}
		}
		return false
	}() {
		t.Errorf("a share Carol made with edit rights should win: %+v", execs)
	}

	// The Executive Calendar: one set of events, read and written by the three, closed to everybody else.
	if _, err := s.Create(ctx, org, patrick, calendar.Params{Title: "Board prep", SpaceID: space, StartsAt: start, EndsAt: start.Add(time.Hour)}); err != nil {
		t.Fatal(err)
	}
	ser, err := s.Create(ctx, org, eric, calendar.Params{Title: "Exec weekly", SpaceID: space, Rule: "FREQ=DAILY;COUNT=2", StartsAt: start, EndsAt: start.Add(time.Hour)})
	if err != nil {
		t.Fatal(err)
	}
	titles := func(viewer string) map[string]calendar.Entry {
		es, err := s.Between(ctx, org, viewer, from, to)
		if err != nil {
			t.Fatal(err)
		}
		out := map[string]calendar.Entry{}
		for _, e := range es {
			out[e.Title] = e
		}
		return out
	}
	for _, viewer := range []string{patrick, eric, yessid, dana} {
		got := titles(viewer)
		if got["Board prep"].SpaceID != space || got["Exec weekly"].SpaceID != space {
			t.Errorf("%s does not see the Executive Calendar: %+v", viewer, got)
		}
	}
	if got := titles(carol); got["Board prep"].Title != "" || got["Exec weekly"].Title != "" {
		t.Errorf("an ordinary employee sees the Executive Calendar: %+v", got)
	}
	if sp, _ := ex.ExecutiveSpace(ctx, org); sp != space {
		t.Errorf("executive space %q", sp)
	}
	if spaces, err := calendar.New(pools.Web).SpacesOf(ctx, yessid); err != nil || len(spaces) != 1 {
		t.Errorf("spaces of an executive: %v %v", spaces, err)
	}
	// Any of the three removes and brings back an event another of them made; Carol cannot.
	board := titles(yessid)["Board prep"]
	if err := s.Delete(ctx, org, carol, board.ID); !errors.Is(err, calendar.ErrNotFound) {
		t.Errorf("an ordinary employee archived an Executive event: %v", err)
	}
	if err := s.Delete(ctx, org, yessid, board.ID); err != nil {
		t.Errorf("Yessid could not remove what Patrick put on the Executive Calendar: %v", err)
	}
	if got := titles(patrick); got["Board prep"].Title != "" {
		t.Error("the event is still on after it was removed")
	}
	if err := s.Restore(ctx, org, eric, board.ID); err != nil {
		t.Errorf("restore: %v", err)
	}
	rep := s.(calendar.Repeater)
	if err := rep.RemoveScoped(ctx, org, carol, ser.ID, calendar.ScopeAll); err == nil {
		t.Error("an ordinary employee removed an Executive series")
	}
	if err := rep.RemoveScoped(ctx, org, yessid, ser.ID, calendar.ScopeAll); err != nil {
		t.Errorf("Yessid could not remove an Executive series: %v", err)
	}

	// Leaving the Executive area changes nothing, because the area was never what opened these views.
	exec(`DELETE FROM principal_departments WHERE principal_id=$1`, yessid)
	if a, _ := ex.ExecutiveAccess(ctx, org, yessid); !a.All {
		t.Error("Yessid lost the Executive calendar by leaving the Executive area while still a super admin")
	}
	// Losing super admin takes it all away on the next read, with nothing to unshare.
	exec(`DELETE FROM capability_grants WHERE principal_id=$1`, yessid)
	if a, _ := ex.ExecutiveAccess(ctx, org, yessid); a.All {
		t.Error("Yessid kept the Executive calendar after losing super admin")
	}
	if got := read(yessid, carol); len(got) != 0 {
		t.Errorf("Yessid still reads Carol's calendar: %+v", got)
	}
}
