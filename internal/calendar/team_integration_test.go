package calendar_test

import (
	"context"
	"testing"

	"github.com/google/uuid"

	"github.com/Embernet-ai/hearth/internal/calendar"
	"github.com/Embernet-ai/hearth/internal/platform/pg"
	"github.com/Embernet-ai/hearth/internal/platform/pg/pgtest"
)

// People on the same team (teams, team_members) or in the same department (principal_departments) read each other's calendars;
// nobody else does, and what a person ticks and the colours they pick are theirs alone.
func TestTeammatesAndDepartmentMatesReadEachOthersCalendars(t *testing.T) {
	dsn := pgtest.Database(t, "hearth_test_calteam")
	ctx := context.Background()
	pools, err := pg.Open(ctx, pg.DefaultOptions(dsn))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(pools.Close)
	org, red1, red2, dept1, dept2, lone, gone := uuid.NewString(), uuid.NewString(), uuid.NewString(), uuid.NewString(), uuid.NewString(), uuid.NewString(), uuid.NewString()
	team, space, otherOrg, stranger := uuid.NewString(), uuid.NewString(), uuid.NewString(), uuid.NewString()
	exec := func(sql string, args ...any) {
		t.Helper()
		if _, err := pools.Web.Exec(ctx, sql, args...); err != nil {
			t.Fatalf("setup: %v", err)
		}
	}
	exec(`INSERT INTO orgs (id, slug, name) VALUES ($1,$2,'Cal Team Test'), ($3,$4,'Cal Team Other')`, org, "ct-"+org[:8], otherOrg, "ct-"+otherOrg[:8])
	for id, n := range map[string]string{red1: "Red One", red2: "Red Two", dept1: "Dept One", dept2: "Dept Two", lone: "Lone"} {
		exec(`INSERT INTO principals (id, org_id, kind, display_name) VALUES ($1,$2,'user',$3)`, id, org, n)
	}
	exec(`INSERT INTO principals (id, org_id, kind, display_name, status) VALUES ($1,$2,'user','Gone','suspended')`, gone, org)
	exec(`INSERT INTO principals (id, org_id, kind, display_name) VALUES ($1,$2,'user','Stranger')`, stranger, otherOrg)
	exec(`INSERT INTO teams (id, org_id, name) VALUES ($1,$2,'Red Team')`, team, org)
	for _, p := range []string{red1, red2, gone} {
		exec(`INSERT INTO team_members (team_id, principal_id) VALUES ($1,$2)`, team, p)
	}
	exec(`INSERT INTO spaces (id, org_id, name, kind, created_by) VALUES ($1,$2,'Machining','area',$3)`, space, org, dept1)
	for _, p := range []string{dept1, dept2} {
		exec(`INSERT INTO principal_departments (org_id, principal_id, space_id) VALUES ($1,$2,$3)`, org, p, space)
	}
	t.Cleanup(func() {
		for _, q := range []string{`DELETE FROM calendar_prefs WHERE org_id=$1`, `DELETE FROM principal_departments WHERE org_id=$1`, `DELETE FROM spaces WHERE org_id=$1`, `DELETE FROM teams WHERE org_id=$1`} {
			_, _ = pools.Web.Exec(context.Background(), q, org)
		}
	})
	s := calendar.New(pools.Web)
	names := func(viewer string) map[string]calendar.Shared {
		all, err := s.SharedWithMe(ctx, org, viewer)
		if err != nil {
			t.Fatal(err)
		}
		out := map[string]calendar.Shared{}
		for _, sh := range all {
			out[sh.OwnerName] = sh
		}
		return out
	}
	r := names(red1)
	if sh, ok := r["Red Two"]; !ok || !sh.Mate || sh.Group != "Red Team" || sh.CanEdit {
		t.Errorf("a teammate: %+v", r)
	}
	if _, ok := r["Gone"]; ok {
		t.Error("a suspended teammate is listed")
	}
	if _, ok := r["Dept One"]; ok || len(r) != 1 {
		t.Errorf("Red One sees only the team: %+v", r)
	}
	if d := names(dept1); len(d) != 1 || !d["Dept Two"].Mate || d["Dept Two"].Group != "Machining" {
		t.Errorf("a department mate: %+v", d)
	}
	if l := names(lone); len(l) != 0 {
		t.Errorf("a person on no team sees %+v", l)
	}
	if o := names(stranger); len(o) != 0 {
		t.Errorf("a person in another org sees %+v", o)
	}

	// what a person ticked and the colours they chose
	ps, err := s.CalendarPrefs(ctx, red1)
	if err != nil || len(ps) != 0 {
		t.Fatalf("a new person has chosen nothing: %+v %v", ps, err)
	}
	if err := s.SetColor(ctx, org, red1, red2, "#AABBCC"); err != nil {
		t.Fatal(err)
	}
	if err := s.SetShown(ctx, org, red1, []string{"me", red2}); err != nil {
		t.Fatal(err)
	}
	ps, _ = s.CalendarPrefs(ctx, red1)
	if !ps[calendar.ListSaved].Shown || !ps["me"].Shown || !ps[red2].Shown || ps[red2].Color != "#aabbcc" {
		t.Errorf("prefs %+v", ps)
	}
	if err := s.SetShown(ctx, org, red1, []string{"me"}); err != nil {
		t.Fatal(err)
	}
	if ps, _ = s.CalendarPrefs(ctx, red1); ps[red2].Shown || ps[red2].Color != "#aabbcc" {
		t.Errorf("unticking keeps the colour: %+v", ps)
	}
	if err := s.SetColor(ctx, org, red1, red2, ""); err != nil {
		t.Fatal(err)
	}
	if ps, _ = s.CalendarPrefs(ctx, red1); ps[red2].Color != "" {
		t.Errorf("a colour put back: %+v", ps)
	}
	if err := s.SetColor(ctx, org, red1, red2, "blue"); err == nil {
		t.Error("a colour that is not #rrggbb was kept")
	}
	if p, _ := s.CalendarPrefs(ctx, red2); len(p) != 0 {
		t.Errorf("one person's choices reached another: %+v", p)
	}
}

func TestEveryCalendarHasAStableDefaultColour(t *testing.T) {
	if calendar.DefaultColor("me") != calendar.Palette[0] {
		t.Error("a person's own calendar is the first colour")
	}
	a, b := calendar.DefaultColor("d1b8e0a5-0000-4000-8000-000000000001"), calendar.DefaultColor("d1b8e0a5-0000-4000-8000-000000000001")
	if a != b || a == calendar.Palette[0] {
		t.Errorf("not stable, or took the colour of the person's own: %s %s", a, b)
	}
	seen := map[string]bool{}
	for i := 0; i < 200; i++ {
		seen[calendar.DefaultColor(uuid.NewString())] = true
	}
	if len(seen) < len(calendar.Palette)-2 {
		t.Errorf("colours do not spread: %d", len(seen))
	}
}
