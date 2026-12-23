package plant_test

import (
	"context"
	"testing"

	"github.com/google/uuid"
)

// A department is a workspace of its own: somebody filed in Finance sees Finance, not Executive above it or Sales beside it, and the
// executive team and super admins still see down into every sub-department.
func TestADepartmentIsAWorkspaceOfItsOwn(t *testing.T) {
	f := setup(t)
	ctx := context.Background()
	exec := func(q string, args ...any) {
		t.Helper()
		if _, err := f.pools.Web.Exec(ctx, q, args...); err != nil {
			t.Fatalf("%s: %v", q, err)
		}
	}
	person := func(name string) string {
		id := uuid.NewString()
		exec(`INSERT INTO principals (id, org_id, kind, display_name) VALUES ($1,$2,'user',$3)`, id, f.org, name)
		return id
	}
	space := func(name string, parent *string, department, members bool) string {
		id := uuid.NewString()
		exec(`INSERT INTO spaces (id, org_id, parent_id, name, kind, created_by, is_department, members_only) VALUES ($1,$2,$3,$4,'area',$5,$6,$7)`,
			id, f.org, parent, name, f.alice, department, members)
		return id
	}
	execD := space("Executive", nil, true, true)
	finance := space("Finance", &execD, false, false)
	hr := space("HR", &execD, false, false)
	sales := space("Sales", nil, true, false)
	pipeline := space("Sales Pipeline", &sales, false, false)
	kb := space("Knowledge base", nil, false, false) // outside any department
	budgets := space("Budgets", &finance, false, false)
	yessid, david, jeff, nobody, boss := person("Yessid"), person("David"), person("Jeff"), person("Nobody"), person("Boss")
	exec(`INSERT INTO principal_departments (org_id, principal_id, space_id) VALUES ($1,$2,$3)`, f.org, yessid, execD)
	exec(`INSERT INTO principal_departments (org_id, principal_id, space_id) VALUES ($1,$2,$3)`, f.org, david, finance)
	exec(`INSERT INTO space_managers (org_id, space_id, principal_id) VALUES ($1,$2,$3)`, f.org, sales, jeff)
	exec(`INSERT INTO capability_grants (org_id, principal_id, capability, granted_by) VALUES ($1,$2,'super_admin',$2)`, f.org, boss)

	allows := func(who string, want map[string]bool) {
		t.Helper()
		ws, err := f.svc.WorkspaceFor(ctx, f.org, f.subj(t, who))
		if err != nil {
			t.Fatal(err)
		}
		for id, w := range want {
			if ws.Allows(id) != w {
				t.Errorf("%s: allows %s = %v, want %v", who, id, !w, w)
			}
		}
	}
	// A Finance member works in Finance and under it. Executive above, HR beside and Sales are not theirs; the knowledge base is outside
	// every department and stays.
	allows(david, map[string]bool{finance: true, budgets: true, execD: false, hr: false, sales: false, pipeline: false, kb: true})
	// The Sales manager works in Sales and Sales Pipeline.
	allows(jeff, map[string]bool{sales: true, pipeline: true, finance: false, execD: false, kb: true})
	// The executive team and a super admin see down into everything, and somebody in no department sees what they always did.
	for _, who := range []string{yessid, boss, nobody} {
		allows(who, map[string]bool{execD: true, finance: true, hr: true, sales: true, pipeline: true, kb: true})
	}

	// The rail is the person's tree cut to their workspace.
	// Every department is shared with the whole organisation here, which is how a Finance member came to see the rest.
	for _, sp := range []string{sales, hr, pipeline, kb} {
		exec(`INSERT INTO grants (id, org_id, entity_type, entity_id, subject_key, level, granted_by) VALUES (gen_random_uuid(),$1::uuid,'space',$2::uuid,'org:'||$1::text,'view',$3)`,
			f.org, sp, f.alice)
	}
	dav := f.subj(t, david)
	tree, err := f.svc.SpaceTree(ctx, f.org, dav)
	if err != nil {
		t.Fatal(err)
	}
	ws, _ := f.svc.WorkspaceFor(ctx, f.org, dav)
	cut := ws.Filter(tree)
	if len(cut) >= len(tree) {
		t.Errorf("David's rail was not cut down: %d of %d", len(cut), len(tree))
	}
	names := map[string]bool{}
	for _, sp := range cut {
		names[sp.Name] = true
	}
	if !names["Finance"] || !names["Budgets"] || !names["Knowledge base"] || names["Sales"] || names["HR"] || names["Sales Pipeline"] {
		t.Errorf("David's rail = %v, want Finance, Budgets and the knowledge base only", names)
	}
}
