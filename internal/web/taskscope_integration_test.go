package web

// The toggle in a task list's header: everybody opens on Mine, the wider view each level may have is saved per person, and a scope
// in the address that a person's level does not allow is a 403.

import (
	"context"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/Embernet-ai/hearth/internal/auth"
	"github.com/Embernet-ai/hearth/internal/authz"
	"github.com/Embernet-ai/hearth/internal/docs"
	"github.com/Embernet-ai/hearth/internal/platform/pg"
	"github.com/Embernet-ai/hearth/internal/platform/pg/pgtest"
)

func TestTheToggleOpensOnMineAndIsEnforcedByLevel(t *testing.T) {
	dsn := pgtest.Database(t, "hearth_test_webtaskscope")
	ctx := context.Background()
	log := slog.New(slog.NewTextHandler(io.Discard, nil))
	pools, err := pg.Open(ctx, pg.DefaultOptions(dsn))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(pools.Close)
	if err := pg.Migrate(ctx, pools, log); err != nil {
		t.Fatal(err)
	}
	az := authz.New(pools.Web)
	as := auth.New(pools.Web, az, false)
	boss, err := as.Setup(ctx, "Fireball", "Boss", "boss@example.com", "a-long-enough-password")
	if err != nil {
		t.Fatal(err)
	}
	var org string
	if err := pools.Web.QueryRow(ctx, `SELECT id::text FROM orgs LIMIT 1`).Scan(&org); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _, _ = pools.Web.Exec(context.Background(), `SELECT audit_purge_org($1)`, org) })
	add := func(name, email string) string {
		id, err := as.AddPerson(ctx, org, boss, name, email, "a-long-enough-password")
		if err != nil {
			t.Fatal(err)
		}
		return id
	}
	jeff, member, plain := add("Jeff", "jeff@example.com"), add("Mem Ber", "member@example.com"), add("Plain", "plain@example.com")
	var sales string
	if err := pools.Web.QueryRow(ctx, `INSERT INTO spaces (id, org_id, name, created_by, is_department) VALUES (gen_random_uuid(),$1,'Sales',$2,true) RETURNING id::text`, org, boss).Scan(&sales); err != nil {
		t.Fatal(err)
	}
	if _, err := pools.Web.Exec(ctx, `INSERT INTO space_managers (org_id, space_id, principal_id) VALUES ($1,$2,$3)`, org, sales, jeff); err != nil {
		t.Fatal(err)
	}
	if _, err := pools.Web.Exec(ctx, `INSERT INTO principal_departments (org_id, principal_id, space_id) VALUES ($1,$2,$3)`, org, member, sales); err != nil {
		t.Fatal(err)
	}
	s := &Server{docs: docs.New(pools.Web, az), az: az, log: log}

	identity := func(who string) *auth.Identity {
		subj, err := az.SubjectsFor(ctx, org, who)
		if err != nil {
			t.Fatal(err)
		}
		return &auth.Identity{PrincipalID: who, OrgID: org, Subjects: subj}
	}
	r := httptest.NewRequest("GET", "/tasks", nil)
	taskReq := func(scope string) listRequest {
		return listRequest{query: docs.Query{Kind: docs.KindTask, Scope: scope}, viewKind: docs.ViewTable, base: "/tasks"}
	}
	labels := func(tg *ScopeToggle) (out []string) {
		if tg != nil {
			for _, o := range tg.Options {
				out = append(out, o.Label)
			}
		}
		return
	}
	eq := func(a, b []string) bool {
		if len(a) != len(b) {
			return false
		}
		for i := range a {
			if a[i] != b[i] {
				return false
			}
		}
		return true
	}

	// Every level opens on Mine: no wide view, no team filter, and the Viewing picker then defaults to Me.
	for name, c := range map[string]struct {
		who  string
		want []string
	}{
		"the owner":   {boss, []string{"Mine", "Everyone"}},
		"a manager":   {jeff, []string{"Mine", "My departments"}},
		"a member":    {member, []string{"Mine", "My department"}},
		"nobody much": {plain, nil},
	} {
		req := taskReq("")
		_, tg, status, msg := s.resolveScope(r, identity(c.who), &req)
		if status != 0 {
			t.Fatalf("%s: %d %s", name, status, msg)
		}
		if got := labels(tg); !eq(got, c.want) {
			t.Errorf("%s: toggle %v, want %v", name, got, c.want)
		}
		if tg != nil && (tg.Wide != "" || !tg.Options[0].On) {
			t.Errorf("%s did not open on Mine: %+v", name, tg)
		}
		if req.query.Everyone || req.query.TeamFor != "" {
			t.Errorf("%s: the default was widened: %+v", name, req.query)
		}
	}

	// A forged scope is a 403 for everybody whose level does not allow it, and saves nothing.
	for name, c := range map[string]struct{ who, scope string }{
		"a member asking for everyone":  {member, "all"},
		"a manager asking for everyone": {jeff, "all"},
		"nobody asking for a team":      {plain, "team"},
		"a made-up scope":               {member, "root"},
	} {
		req := taskReq(c.scope)
		if _, _, status, _ := s.resolveScope(r, identity(c.who), &req); status != http.StatusForbidden {
			t.Errorf("%s: status %d, want 403", name, status)
		}
		if sc, _ := s.docs.ScopeOf(ctx, org, identity(c.who).Subjects); sc != "" {
			t.Errorf("%s saved %q", name, sc)
		}
	}

	// A flip is kept: the next visit with no scope in the address reads it back, and Mine goes back.
	req := taskReq("team")
	id, tg, status, _ := s.resolveScope(r, identity(jeff), &req)
	if status != 0 || tg.Wide != "team" || req.query.TeamFor != jeff || !req.query.Everyone || id.Subjects.Scope() != "team" {
		t.Fatalf("flipping to My departments: %d %+v %+v", status, tg, req.query)
	}
	req = taskReq("")
	if _, tg, _, _ := s.resolveScope(r, identity(jeff), &req); tg.Wide != "team" || req.query.TeamFor != jeff {
		t.Fatalf("the choice was not remembered: %+v %+v", tg, req.query)
	}
	// Looking at one person inside the wider view keeps the wider view's limit and that person.
	req = taskReq("")
	req.query = viewingAs(req.query, member)
	if _, _, _, _ = s.resolveScope(r, identity(jeff), &req); req.query.TeamFor != jeff || req.query.Everyone {
		t.Fatalf("a person picked inside My departments: %+v", req.query)
	}
	req = taskReq("mine")
	if _, tg, _, _ := s.resolveScope(r, identity(jeff), &req); tg.Wide != "" || req.query.TeamFor != "" || req.query.Everyone {
		t.Fatalf("back to Mine: %+v %+v", tg, req.query)
	}

	// On a department's page the toggle is drawn where the person has a stake, and only there.
	other := "00000000-0000-0000-0000-0000000000aa"
	for name, c := range map[string]struct {
		who, space string
		drawn      bool
	}{
		"the manager on Sales": {jeff, sales, true}, "the member on Sales": {member, sales, true},
		"the manager elsewhere": {jeff, other, false}, "the owner anywhere": {boss, other, true},
	} {
		req := taskReq("")
		req.query.Kind = ""
		sp := c.space
		req.query.SpaceID = &sp
		_, tg, _, _ := s.resolveScope(r, identity(c.who), &req)
		if (tg != nil) != c.drawn {
			t.Errorf("%s: toggle drawn = %v, want %v", name, tg != nil, c.drawn)
		}
	}
}
