package web

// A department's tiles are counted as the person looking: an admin reads the whole department, a manager reads it too, and a
// member reads only the work they may open (and none of the manager-only numbers).

import (
	"context"
	"io"
	"log/slog"
	"strings"
	"testing"
	"time"

	"github.com/Embernet-ai/hearth/internal/auth"
	"github.com/Embernet-ai/hearth/internal/authz"
	"github.com/Embernet-ai/hearth/internal/deptmetrics"
	"github.com/Embernet-ai/hearth/internal/docs"
	"github.com/Embernet-ai/hearth/internal/plant"
	"github.com/Embernet-ai/hearth/internal/platform/pg"
	"github.com/Embernet-ai/hearth/internal/platform/pg/pgtest"
)

func TestDepartmentTilesAreCountedAsTheViewer(t *testing.T) {
	dsn := pgtest.Database(t, "hearth_test_webdepttiles")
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
	ana, err := as.AddPerson(ctx, org, boss, "Ana Field", "ana@example.com", "a-long-enough-password")
	if err != nil {
		t.Fatal(err)
	}
	mia, err := as.AddPerson(ctx, org, boss, "Mia Manager", "mia@example.com", "a-long-enough-password")
	if err != nil {
		t.Fatal(err)
	}
	outsider, err := as.AddPerson(ctx, org, boss, "Olly Outside", "olly@example.com", "a-long-enough-password")
	if err != nil {
		t.Fatal(err)
	}

	pl := plant.New(pools.Web, az)
	identity := func(who string) *auth.Identity {
		subj, err := az.SubjectsFor(ctx, org, who)
		if err != nil {
			t.Fatal(err)
		}
		return &auth.Identity{PrincipalID: who, OrgID: org, Subjects: subj}
	}
	bossS := identity(boss)
	exec, err := pl.CreateSpace(ctx, org, bossS.Subjects, "Executive", "area", nil)
	if err != nil {
		t.Fatal(err)
	}
	ops, err := pl.CreateSpace(ctx, org, bossS.Subjects, "Operations", "area", &exec.ID)
	if err != nil {
		t.Fatal(err)
	}
	if err := az.GrantSpace(ctx, org, boss, ana, ops.ID); err != nil {
		t.Fatal(err)
	}
	if err := az.AddManager(ctx, org, boss, exec.ID, mia); err != nil {
		t.Fatal(err)
	}

	d := docs.New(pools.Web, az)
	yesterday := time.Now().AddDate(0, 0, -2)
	task := func(title, status string, assignee string, due *time.Time) {
		t.Helper()
		if _, err := d.Create(ctx, org, bossS.Subjects, docs.CreateParams{Kind: docs.KindTask, Title: title, SpaceID: &ops.ID,
			Task: &docs.TaskFields{Status: status, AssigneeID: &assignee, DueAt: due}}); err != nil {
			t.Fatalf("create %s: %v", title, err)
		}
	}
	task("Ana's open one", docs.StatusTodo, ana, nil)
	task("Ana's late one", docs.StatusInProgress, ana, &yesterday)
	task("Boss's late one", docs.StatusTodo, boss, &yesterday)
	task("Boss's other one", docs.StatusBlocked, boss, nil)
	task("Ana's finished one", docs.StatusDone, ana, nil)

	s := &Server{docs: d, plant: pl, az: az, deptm: deptmetrics.New(pools.Web), log: log}
	tiles := func(who string, space string) map[string]statTile {
		out := map[string]statTile{}
		for _, ti := range s.deptTiles(ctx, identity(who), space) {
			out[ti.Label] = ti
		}
		return out
	}

	// An admin reads the whole department: four open tasks, two past due, and the manager-only numbers.
	b := tiles(boss, ops.ID)
	if b["Past due"].Value != "2" || b["Past due"].Of != "4" || b["Past due"].Tone != "bad" {
		t.Errorf("admin past due = %+v, want 2 of 4", b["Past due"])
	}
	if _, ok := b["Out today"]; !ok {
		t.Errorf("an admin should read Out today: %v", keys(b))
	}
	if !strings.Contains(b["Past due"].Href, "who=all") || !strings.Contains(b["Past due"].Href, "space="+ops.ID) {
		t.Errorf("the past due tile does not link to the whole department's list: %s", b["Past due"].Href)
	}

	// A manager of Executive manages Operations beneath it.
	m := tiles(mia, ops.ID)
	if len(m) == 0 {
		t.Fatalf("a manager got no tiles")
	}
	if m["Past due"].Value != "2" || m["Past due"].Of != "4" {
		t.Errorf("manager past due = %+v, want 2 of 4", m["Past due"])
	}
	if _, ok := m["Out today"]; !ok {
		t.Errorf("a manager should read Out today")
	}

	// A member sees the tasks they may open (their own two open ones, one late), and none of the manager-only numbers.
	a := tiles(ana, ops.ID)
	if a["Past due"].Value != "1" || a["Past due"].Of != "2" {
		t.Errorf("member past due = %+v, want 1 of 2 (their own tasks only)", a["Past due"])
	}
	if _, ok := a["Out today"]; ok {
		t.Errorf("a member must not read Out today: %v", keys(a))
	}

	// Somebody who cannot open the department gets nothing, whatever address they typed.
	if got := s.deptTiles(ctx, identity(outsider), ops.ID); len(got) != 0 {
		t.Errorf("an outsider got tiles: %+v", got)
	}
	// And Executive itself is no department with tiles for a person outside it.
	if got := s.deptTiles(ctx, identity(ana), exec.ID); len(got) != 0 {
		t.Errorf("a member of Operations got Executive's tiles: %+v", got)
	}
}

func keys(m map[string]statTile) []string {
	var out []string
	for k := range m {
		out = append(out, k)
	}
	return out
}
