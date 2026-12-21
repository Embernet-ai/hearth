package archivekinds_test

// Every settings kind that used to be a hard delete is archived, shown to be gone from the normal read,
// listed in the archive, refused to somebody without rights, a clean not-found the second time, and restored
// whole, against a real Postgres through the connector tools.

import (
	"context"
	"log/slog"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/Embernet-ai/hearth/internal/agents"
	"github.com/Embernet-ai/hearth/internal/api"
	"github.com/Embernet-ai/hearth/internal/archivekinds"
	"github.com/Embernet-ai/hearth/internal/authz"
	"github.com/Embernet-ai/hearth/internal/canvas"
	"github.com/Embernet-ai/hearth/internal/core"
	"github.com/Embernet-ai/hearth/internal/crm"
	"github.com/Embernet-ai/hearth/internal/crm/crmviews"
	"github.com/Embernet-ai/hearth/internal/docs"
	"github.com/Embernet-ai/hearth/internal/plant"
	"github.com/Embernet-ai/hearth/internal/platform/pg"
	"github.com/Embernet-ai/hearth/internal/rules"
	"github.com/Embernet-ai/hearth/internal/teams"
	"github.com/Embernet-ai/hearth/internal/views"
)

type adminByCapability struct{ az *authz.Service }

func (a adminByCapability) IsAdmin(ctx context.Context, org, principal string) (bool, error) {
	return a.az.HasCapability(ctx, org, principal, "super_admin")
}

type fx struct {
	t        *testing.T
	pools    *pg.Pools
	org      string
	alice    string // super admin
	bob      string // nobody
	az       *authz.Service
	docs     *docs.Service
	plant    *plant.Service
	teams    *teams.Service
	rules    *rules.Service
	views    *views.Service
	crmViews *crmviews.Service
	canvas   *canvas.Service
	crm      *crm.Service
	api      *api.Service
	tools    agents.ToolSet
	uniq     string
}

func setup(t *testing.T) *fx {
	t.Helper()
	dsn := os.Getenv("TEST_DATABASE_URL")
	if dsn == "" {
		t.Skip("TEST_DATABASE_URL not set")
	}
	ctx := context.Background()
	pools, err := pg.Open(ctx, pg.DefaultOptions(dsn))
	if err != nil {
		t.Fatalf("open: %v", err)
	}
	t.Cleanup(pools.Close)
	log := slog.New(slog.NewTextHandler(os.Stderr, &slog.HandlerOptions{Level: slog.LevelError}))
	if err := pg.Migrate(ctx, pools, log); err != nil {
		t.Fatalf("migrate: %v", err)
	}
	az := authz.New(pools.Web)
	d := docs.New(pools.Web, az)
	f := &fx{t: t, pools: pools, org: uuid.NewString(), alice: uuid.NewString(), bob: uuid.NewString(), az: az, docs: d,
		plant: plant.New(pools.Web, az), teams: teams.New(pools.Web), rules: rules.New(pools.Web), views: views.New(pools.Web),
		crmViews: crmviews.New(pools.Web), canvas: canvas.New(pools.Web, az), crm: crm.New(pools.Web, az), uniq: uuid.NewString()[:8]}
	exec := func(sql string, args ...any) {
		t.Helper()
		if _, err := pools.Web.Exec(ctx, sql, args...); err != nil {
			t.Fatalf("setup: %v", err)
		}
	}
	exec(`INSERT INTO orgs (id, slug, name) VALUES ($1,$2,'Archive Test')`, f.org, "ak-"+f.org[:8])
	exec(`INSERT INTO principals (id, org_id, kind, display_name) VALUES ($1,$2,'user','Alice')`, f.alice, f.org)
	exec(`INSERT INTO principals (id, org_id, kind, display_name) VALUES ($1,$2,'user','Bob')`, f.bob, f.org)
	exec(`INSERT INTO capability_grants (org_id, principal_id, capability, granted_by) VALUES ($1,$2,'super_admin',$2)`, f.org, f.alice)
	t.Cleanup(func() {
		ctx := context.Background()
		for _, q := range []string{
			`SELECT audit_purge_org($1)`,
			`DELETE FROM webhooks WHERE org_id=$1`,
			`DELETE FROM crm_favorites WHERE org_id=$1`,
			`DELETE FROM crm_saved_views WHERE org_id=$1`,
			`DELETE FROM saved_views WHERE org_id=$1`,
			`DELETE FROM rules WHERE org_id=$1`,
			`DELETE FROM property_values WHERE def_id IN (SELECT id FROM property_defs WHERE org_id=$1)`,
			`DELETE FROM property_defs WHERE org_id=$1`,
			`DELETE FROM canvas_edges WHERE org_id=$1`,
			`DELETE FROM canvas_nodes WHERE org_id=$1`,
			`DELETE FROM canvases WHERE org_id=$1`,
			`DELETE FROM asset_downtime WHERE org_id=$1`,
			`DELETE FROM checklist_items WHERE document_id IN (SELECT id FROM documents WHERE org_id=$1)`,
			`DELETE FROM companies WHERE org_id=$1`,
			`DELETE FROM grants WHERE org_id=$1`,
			`DELETE FROM team_members WHERE team_id IN (SELECT id FROM teams WHERE org_id=$1)`,
			`DELETE FROM teams WHERE org_id=$1`,
			`DELETE FROM outbox WHERE org_id=$1`,
			`DELETE FROM entity_links WHERE org_id=$1`,
			`DELETE FROM document_versions WHERE document_id IN (SELECT id FROM documents WHERE org_id=$1)`,
			`DELETE FROM task_fields WHERE document_id IN (SELECT id FROM documents WHERE org_id=$1)`,
			`DELETE FROM asset_fields WHERE document_id IN (SELECT id FROM documents WHERE org_id=$1)`,
			`DELETE FROM documents WHERE org_id=$1`,
			`DELETE FROM spaces WHERE org_id=$1 AND parent_id IS NOT NULL`,
			`DELETE FROM spaces WHERE org_id=$1`,
			`DELETE FROM capability_grants WHERE org_id=$1`,
			`DELETE FROM principals WHERE org_id=$1`,
			`DELETE FROM orgs WHERE id=$1`,
		} {
			_, _ = pools.Web.Exec(ctx, q, f.org)
		}
	})
	f.api = api.New(pools.Web, az, d).WithCRM(f.crm, f.crm).WithAdmin(adminByCapability{az})
	archivekinds.Register(archivekinds.Deps{API: f.api, Plant: f.plant, Teams: f.teams, Rules: f.rules, Views: f.views,
		CRMViews: f.crmViews, Canvas: f.canvas, Docs: d, CRM: f.crm})
	f.tools = f.api.AppTools()
	return f
}

func (f *fx) subj(principal string) core.Subjects {
	s, err := f.az.SubjectsFor(context.Background(), f.org, principal)
	if err != nil {
		f.t.Fatal(err)
	}
	return s
}

func (f *fx) caller(principal string) *agents.Caller {
	return &agents.Caller{OrgID: f.org, AgentID: principal, AgentName: "test", Scopes: []string{agents.ScopeRead, agents.ScopeWrite}, Subjects: f.subj(principal)}
}

func (f *fx) call(c *agents.Caller, name string, args map[string]any) (string, bool) {
	f.t.Helper()
	r, ok := f.tools.Call(context.Background(), c, name, args, true)
	if !ok {
		f.t.Fatalf("%s is not a tool", name)
	}
	var b strings.Builder
	for _, part := range r.Content {
		b.WriteString(part.Text)
	}
	return b.String(), r.IsError
}

func (f *fx) ok(c *agents.Caller, name string, args map[string]any) string {
	f.t.Helper()
	out, isErr := f.call(c, name, args)
	if isErr {
		f.t.Fatalf("%s %v: %s", name, args, out)
	}
	return out
}

func (f *fx) refused(c *agents.Caller, name string, args map[string]any) string {
	f.t.Helper()
	out, isErr := f.call(c, name, args)
	if !isErr {
		f.t.Fatalf("%s %v should have been refused, got %s", name, args, out)
	}
	return out
}

// kind is one thing to archive: how to make it, how the normal read sees it, and who may not archive it.
type kind struct {
	name string
	// make returns the id and extra tool arguments (a canvas, an asset).
	make func(f *fx) (string, map[string]any)
	// live says whether the normal read still finds it.
	live func(f *fx, id string, extra map[string]any) bool
	// nobody is the caller who must be refused (bob owns nothing, and is not an admin).
	nobody string
	// asBob is true when bob owns the thing, so the refused caller is alice's peer instead.
	owner string
}

func args(typ, id string, extra map[string]any) map[string]any {
	m := map[string]any{"type": typ, "id": id}
	for k, v := range extra {
		m[k] = v
	}
	return m
}

func TestEverySettingsKindArchivesAndRestores(t *testing.T) {
	f := setup(t)
	ctx := context.Background()
	alice, bob := f.caller(f.alice), f.caller(f.bob)
	as := f.subj(f.alice)

	mkAsset := func() string {
		d, err := f.docs.Create(ctx, f.org, as, docs.CreateParams{Kind: docs.KindAsset, Title: "Press " + f.uniq})
		if err != nil {
			t.Fatal(err)
		}
		return d.ID
	}
	mkCanvas := func() (string, string) {
		c, err := f.canvas.Create(ctx, f.org, as, "Board "+f.uniq, nil)
		if err != nil {
			t.Fatal(err)
		}
		a, err := f.canvas.AddNode(ctx, f.org, as, c.ID, canvas.Node{Text: "one", X: 1, Y: 1})
		if err != nil {
			t.Fatal(err)
		}
		b, err := f.canvas.AddNode(ctx, f.org, as, c.ID, canvas.Node{Text: "two", X: 300, Y: 1})
		if err != nil {
			t.Fatal(err)
		}
		if err := f.canvas.AddEdge(ctx, f.org, as, c.ID, a.ID, b.ID, "feeds"); err != nil {
			t.Fatal(err)
		}
		return c.ID, a.ID + "," + b.ID
	}

	kinds := []kind{
		{name: "space", make: func(f *fx) (string, map[string]any) {
			sp, err := f.plant.CreateSpace(ctx, f.org, as, "Line "+f.uniq, "project", nil)
			if err != nil {
				t.Fatal(err)
			}
			return sp.ID, nil
		}, live: func(f *fx, id string, _ map[string]any) bool {
			_, err := f.plant.GetSpace(ctx, f.org, as, id)
			return err == nil
		}},
		{name: "team", make: func(f *fx) (string, map[string]any) {
			tm, err := f.teams.Create(ctx, f.org, f.alice, "Crew "+f.uniq, "")
			if err != nil {
				t.Fatal(err)
			}
			return tm.ID, nil
		}, live: func(f *fx, id string, _ map[string]any) bool {
			_, err := f.teams.Get(ctx, f.org, id)
			return err == nil
		}},
		{name: "webhook", make: func(f *fx) (string, map[string]any) {
			h, err := f.api.SaveWebhook(ctx, f.org, f.alice, api.Webhook{URL: "https://example.test/" + f.uniq})
			if err != nil {
				t.Fatal(err)
			}
			return h.ID, nil
		}, live: func(f *fx, id string, _ map[string]any) bool {
			hs, _ := f.api.Webhooks(ctx, f.org)
			for _, h := range hs {
				if h.ID == id {
					return true
				}
			}
			return false
		}},
		{name: "rule", make: func(f *fx) (string, map[string]any) {
			r, err := f.rules.Save(ctx, f.org, f.alice, rules.Rule{Name: "Say hi " + f.uniq, Trigger: rules.Trigger{Event: "created"},
				Actions: []rules.Action{{Kind: rules.ActionComment, Text: "hi"}}})
			if err != nil {
				t.Fatal(err)
			}
			return r.ID, nil
		}, live: func(f *fx, id string, _ map[string]any) bool {
			_, err := f.rules.Get(ctx, f.org, id)
			return err == nil
		}},
		{name: "view", owner: "alice", make: func(f *fx) (string, map[string]any) {
			v, err := f.views.Save(ctx, f.org, f.alice, views.View{Name: "Mine " + f.uniq, Kind: "table"})
			if err != nil {
				t.Fatal(err)
			}
			return v.ID, nil
		}, live: func(f *fx, id string, _ map[string]any) bool {
			_, err := f.views.Get(ctx, f.org, f.alice, id)
			return err == nil
		}},
		{name: "crm_view", owner: "alice", make: func(f *fx) (string, map[string]any) {
			v, err := f.crmViews.Save(ctx, f.org, f.alice, crmviews.View{List: "companies", Name: "Vendors " + f.uniq, Query: "kind=vendor"})
			if err != nil {
				t.Fatal(err)
			}
			return v.ID, nil
		}, live: func(f *fx, id string, _ map[string]any) bool {
			vs, _ := f.crmViews.List(ctx, f.org, f.alice, "companies")
			for _, v := range vs {
				if v.ID == id {
					return true
				}
			}
			return false
		}},
		{name: "property", make: func(f *fx) (string, map[string]any) {
			p, err := f.crm.SaveProperty(ctx, f.org, as, crm.PropertyInput{Kind: core.EntityCompany, Label: "Tier " + f.uniq, DataType: crm.PropText})
			if err != nil {
				t.Fatal(err)
			}
			return p.ID, map[string]any{"kind": "company"}
		}, live: func(f *fx, id string, _ map[string]any) bool {
			ds, _ := f.crm.PropertyDefs(ctx, f.org, core.EntityCompany)
			for _, d := range ds {
				if d.ID == id {
					return true
				}
			}
			return false
		}},
		{name: "canvas_node", make: func(f *fx) (string, map[string]any) {
			cv, nodes := mkCanvas()
			return strings.Split(nodes, ",")[0], map[string]any{"canvas_id": cv}
		}, live: func(f *fx, id string, extra map[string]any) bool {
			ns, _ := f.canvas.Nodes(ctx, f.org, as, extra["canvas_id"].(string))
			for _, n := range ns {
				if n.ID == id {
					return true
				}
			}
			return false
		}},
		{name: "canvas_edge", make: func(f *fx) (string, map[string]any) {
			cv, _ := mkCanvas()
			es, _ := f.canvas.Edges(ctx, f.org, as, cv)
			return es[0].ID, map[string]any{"canvas_id": cv}
		}, live: func(f *fx, id string, extra map[string]any) bool {
			es, _ := f.canvas.Edges(ctx, f.org, as, extra["canvas_id"].(string))
			for _, e := range es {
				if e.ID == id {
					return true
				}
			}
			return false
		}},
		{name: "downtime", make: func(f *fx) (string, map[string]any) {
			asset := mkAsset()
			d, err := f.plant.LogDowntime(ctx, f.org, as, asset, time.Now().Add(-3*time.Hour), time.Now().Add(-2*time.Hour), false, nil, "jam "+f.uniq)
			if err != nil {
				t.Fatal(err)
			}
			return d.ID, map[string]any{"document_id": asset}
		}, live: func(f *fx, id string, extra map[string]any) bool {
			ds, _ := f.plant.DowntimeFor(ctx, f.org, as, extra["document_id"].(string), 50)
			for _, d := range ds {
				if d.ID == id {
					return true
				}
			}
			return false
		}},
		{name: "checklist_item", make: func(f *fx) (string, map[string]any) {
			doc, err := f.docs.Create(ctx, f.org, as, docs.CreateParams{Kind: docs.KindWorkOrder, Title: "Procedure " + f.uniq})
			if err != nil {
				t.Fatal(err)
			}
			it, err := f.docs.AddChecklistItem(ctx, f.org, as, doc.ID, "Lock out the press", "")
			if err != nil {
				t.Fatal(err)
			}
			return it.ID, map[string]any{"document_id": doc.ID}
		}, live: func(f *fx, id string, extra map[string]any) bool {
			items, _ := f.docs.Checklist(ctx, f.org, as, extra["document_id"].(string))
			for _, it := range items {
				if it.ID == id {
					return true
				}
			}
			return false
		}},
		{name: "favorite", owner: "alice", make: func(f *fx) (string, map[string]any) {
			co, err := f.crm.CreateCompany(ctx, f.org, as, crm.Company{Name: "Acme " + f.uniq})
			if err != nil {
				t.Fatal(err)
			}
			if err := f.crm.SetFavorite(ctx, f.org, as, core.Ref{Type: core.EntityCompany, ID: co.ID}, true); err != nil {
				t.Fatal(err)
			}
			return co.ID, map[string]any{"kind": "company"}
		}, live: func(f *fx, id string, _ map[string]any) bool {
			on, _ := f.crm.IsFavorite(ctx, f.org, as, core.Ref{Type: core.EntityCompany, ID: id})
			return on
		}},
	}

	for _, k := range kinds {
		t.Run(k.name, func(t *testing.T) {
			id, extra := k.make(f)
			if !k.live(f, id, extra) {
				t.Fatal("the new record does not read")
			}
			a := args(k.name, id, extra)

			// Somebody without rights is refused and nothing changes. A favorite or a view belongs to its
			// owner, so for those bob simply has none of his own to archive: not found, and alice's stays.
			f.refused(bob, "archive", a)
			if !k.live(f, id, extra) {
				t.Fatal("a refused archive changed it")
			}

			out := f.ok(alice, "archive", a)
			if !strings.Contains(out, "archived, not lost") {
				t.Errorf("the answer should say it is archived and restorable: %s", out)
			}
			if k.live(f, id, extra) {
				t.Error("an archived record still reads normally")
			}
			la := map[string]any{"type": k.name}
			for kk, v := range extra {
				la[kk] = v
			}
			if got := f.ok(alice, "list_archived", la); !strings.Contains(got, id) {
				t.Errorf("the archive does not list it: %s", got)
			}
			f.refused(alice, "archive", a) // a second archive is a clean not-found
			f.refused(bob, "restore", a)
			if k.live(f, id, extra) {
				t.Error("a refused restore brought it back")
			}
			f.ok(alice, "restore", a)
			if !k.live(f, id, extra) {
				t.Error("a restored record does not read again")
			}
			f.refused(alice, "restore", a) // not archived any more
			if got := f.ok(alice, "list_archived", la); strings.Contains(got, id) {
				t.Errorf("a restored record is still in the archive: %s", got)
			}
			// And archived again at the end, which is how the live proof leaves its own records.
			f.ok(alice, "archive", a)
			if k.live(f, id, extra) {
				t.Error("it did not archive a second time")
			}
		})
	}
}

func TestAnArchivedSpaceKeepsItsGrantsAndComesBackWithThem(t *testing.T) {
	f := setup(t)
	ctx := context.Background()
	as := f.subj(f.alice)
	sp, err := f.plant.CreateSpace(ctx, f.org, as, "Cell "+f.uniq, "project", nil)
	if err != nil {
		t.Fatal(err)
	}
	if err := f.plant.Delegate(ctx, f.org, as, sp.ID, f.bob, core.AccessView, nil); err != nil {
		t.Fatal(err)
	}
	var before int
	count := func() int {
		var n int
		if err := f.pools.Web.QueryRow(ctx, `SELECT count(*) FROM grants WHERE entity_type='space' AND entity_id=$1`, sp.ID).Scan(&n); err != nil {
			t.Fatal(err)
		}
		return n
	}
	before = count()
	if before == 0 {
		t.Fatal("the delegation wrote no grant")
	}
	if _, err := f.plant.GetSpace(ctx, f.org, f.subj(f.bob), sp.ID); err != nil {
		t.Fatalf("bob cannot see a space shared with him: %v", err)
	}
	if err := f.plant.DeleteSpace(ctx, f.org, as, sp.ID); err != nil {
		t.Fatal(err)
	}
	if got := count(); got != before {
		t.Errorf("archiving dropped grants: %d before, %d after", before, got)
	}
	if _, err := f.plant.GetSpace(ctx, f.org, f.subj(f.bob), sp.ID); err == nil {
		t.Error("bob still reads an archived space")
	}
	tree, _ := f.plant.SpaceTree(ctx, f.org, as)
	for _, s := range tree {
		if s.ID == sp.ID {
			t.Error("an archived space is in the tree")
		}
	}
	// Its name is free again while it sits in the archive.
	again, err := f.plant.CreateSpace(ctx, f.org, as, "Cell "+f.uniq, "project", nil)
	if err != nil || again.ID == sp.ID {
		t.Fatalf("the name was not free: %v", err)
	}
	if err := f.plant.RestoreSpace(ctx, f.org, as, sp.ID); err == nil {
		t.Error("restoring into a name in use should be refused")
	}
	if err := f.plant.DeleteSpace(ctx, f.org, as, again.ID); err != nil {
		t.Fatal(err)
	}
	if err := f.plant.RestoreSpace(ctx, f.org, as, sp.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := f.plant.GetSpace(ctx, f.org, f.subj(f.bob), sp.ID); err != nil {
		t.Errorf("the restored space is not shared with bob again: %v", err)
	}
	if err := f.plant.RestoreSpace(ctx, f.org, f.subj(f.bob), sp.ID); err == nil {
		t.Error("bob restored a space")
	}
}

func TestAnArchivedTeamStopsGivingAccessAndRestoringGivesItBack(t *testing.T) {
	f := setup(t)
	ctx := context.Background()
	as := f.subj(f.alice)
	tm, err := f.teams.Create(ctx, f.org, f.alice, "Press crew "+f.uniq, "")
	if err != nil {
		t.Fatal(err)
	}
	if err := f.teams.Add(ctx, f.org, f.alice, tm.ID, f.bob); err != nil {
		t.Fatal(err)
	}
	doc, err := f.docs.Create(ctx, f.org, as, docs.CreateParams{Kind: docs.KindWorkOrder, Title: "Team job " + f.uniq})
	if err != nil {
		t.Fatal(err)
	}
	if err := f.az.Grant(ctx, f.org, core.Ref{Type: core.EntityDocument, ID: doc.ID}, tm.Subject(), core.AccessView, f.alice); err != nil {
		t.Fatal(err)
	}
	sees := func() bool {
		_, err := f.docs.Get(ctx, f.org, f.subj(f.bob), doc.ID)
		return err == nil
	}
	if !sees() {
		t.Fatal("a team member does not see what the team was given")
	}
	if err := f.teams.Delete(ctx, f.org, f.alice, tm.ID); err != nil {
		t.Fatal(err)
	}
	if sees() {
		t.Error("an archived team still gives access")
	}
	again, err := f.teams.Create(ctx, f.org, f.alice, "Press crew "+f.uniq, "")
	if err != nil {
		t.Fatalf("an archived team's name is not free: %v", err)
	}
	if err := f.teams.Restore(ctx, f.org, f.alice, tm.ID); err == nil {
		t.Error("restoring into a name in use should be refused")
	}
	if err := f.teams.Delete(ctx, f.org, f.alice, again.ID); err != nil {
		t.Fatal(err)
	}
	if err := f.teams.Restore(ctx, f.org, f.alice, tm.ID); err != nil {
		t.Fatal(err)
	}
	if !sees() {
		t.Error("a restored team does not give its access back")
	}
	members, _ := f.teams.Members(ctx, f.org, tm.ID)
	if len(members) != 1 || members[0].PrincipalID != f.bob {
		t.Errorf("a restored team lost its members: %v", members)
	}
}

func TestArchiveWritesAuditRows(t *testing.T) {
	f := setup(t)
	ctx := context.Background()
	alice := f.caller(f.alice)
	h, err := f.api.SaveWebhook(ctx, f.org, f.alice, api.Webhook{URL: "https://example.test/audit-" + f.uniq})
	if err != nil {
		t.Fatal(err)
	}
	f.ok(alice, "archive", args("webhook", h.ID, nil))
	f.ok(alice, "restore", args("webhook", h.ID, nil))
	var actions string
	if err := f.pools.Web.QueryRow(ctx, `SELECT string_agg(action, ',' ORDER BY id) FROM audit_log WHERE org_id=$1 AND entity_type='webhook'`, f.org).Scan(&actions); err != nil {
		t.Fatal(err)
	}
	if actions != "webhook.archive,webhook.restore" {
		t.Errorf("audit rows = %q", actions)
	}
}
