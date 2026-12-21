package orgreshape_test

import (
	"context"
	"log/slog"
	"os"
	"sort"
	"strings"
	"testing"

	"github.com/google/uuid"

	"github.com/Embernet-ai/hearth/internal/authz"
	"github.com/Embernet-ai/hearth/internal/core"
	"github.com/Embernet-ai/hearth/internal/docs"
	"github.com/Embernet-ai/hearth/internal/orgreshape"
	"github.com/Embernet-ai/hearth/internal/plant"
	"github.com/Embernet-ai/hearth/internal/platform/pg"
	"github.com/Embernet-ai/hearth/internal/search"
)

type world struct {
	t     *testing.T
	pools *pg.Pools
	az    *authz.Service
	pl    *plant.Service
	dc    *docs.Service
	org   string
	who   map[string]string
	sp    map[string]string
}

func (w *world) exec(q string, a ...any) {
	w.t.Helper()
	if _, err := w.pools.Web.Exec(context.Background(), q, a...); err != nil {
		w.t.Fatalf("%s: %v", q, err)
	}
}

// space makes a space under parent (a key in w.sp, or ""), and files the given people under it and grants them edit, as the tree does.
func (w *world) space(key, name, kind, parent string, people ...string) string {
	w.t.Helper()
	id := uuid.NewString()
	var p *string
	if parent != "" {
		v := w.sp[parent]
		p = &v
	}
	w.exec(`INSERT INTO spaces (id, org_id, name, kind, parent_id, created_by) VALUES ($1,$2,$3,$4,$5,$6)`, id, w.org, name, kind, p, w.who["admin"])
	w.sp[key] = id
	for _, who := range people {
		w.exec(`INSERT INTO principal_departments (org_id, principal_id, space_id) VALUES ($1,$2,$3)`, w.org, w.who[who], id)
		w.exec(`INSERT INTO grants (id, org_id, entity_type, entity_id, subject_key, level, granted_by) VALUES (gen_random_uuid(),$1,'space',$2,$3,'edit',$4)`,
			w.org, id, core.Subject{Kind: core.SubjectPrincipal, ID: w.who[who]}.Key(), w.who["admin"])
	}
	return id
}

func (w *world) doc(space, title string, people ...string) string {
	w.t.Helper()
	ctx := context.Background()
	s, err := w.az.SubjectsFor(ctx, w.org, w.who["admin"])
	if err != nil {
		w.t.Fatal(err)
	}
	sp := w.sp[space]
	d, err := w.dc.Create(ctx, w.org, s, docs.CreateParams{Kind: "work_order", Title: title, SpaceID: &sp, Task: &docs.TaskFields{}})
	if err != nil {
		w.t.Fatal(err)
	}
	for _, who := range people {
		w.exec(`INSERT INTO grants (id, org_id, entity_type, entity_id, subject_key, level, granted_by) VALUES (gen_random_uuid(),$1,'document',$2,$3,'edit',$4) ON CONFLICT DO NOTHING`,
			w.org, d.ID, core.Subject{Kind: core.SubjectPrincipal, ID: w.who[who]}.Key(), w.who["admin"])
	}
	return d.ID
}

func build(t *testing.T) *world {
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
	if err := pg.Migrate(ctx, pools, slog.New(slog.NewTextHandler(os.Stderr, &slog.HandlerOptions{Level: slog.LevelError}))); err != nil {
		t.Fatal(err)
	}
	az := authz.New(pools.Web)
	w := &world{t: t, pools: pools, az: az, pl: plant.New(pools.Web, az), dc: docs.New(pools.Web, az), org: uuid.NewString(), who: map[string]string{}, sp: map[string]string{}}
	w.exec(`INSERT INTO orgs (id, slug, name) VALUES ($1,$2,'Reshape')`, w.org, "rs-"+w.org[:8])
	for _, n := range []string{"admin", "patrick", "eric", "yessid", "david", "hrperson", "opsperson", "sales", "marketer", "other", "lucas"} {
		id := uuid.NewString()
		w.who[n] = id
		w.exec(`INSERT INTO principals (id, org_id, kind, display_name) VALUES ($1,$2,'user',$3)`, id, w.org, n)
	}
	w.exec(`INSERT INTO capability_grants (org_id, principal_id, capability, granted_by) VALUES ($1,$2,'super_admin',$2)`, w.org, w.who["admin"])
	w.exec(`INSERT INTO capability_grants (org_id, principal_id, capability, granted_by) VALUES ($1,$2,'super_admin',$3)`, w.org, w.who["lucas"], w.who["admin"])
	t.Cleanup(func() {
		ctx := context.Background()
		for _, q := range []string{`SELECT audit_purge_org($1)`, `DELETE FROM outbox WHERE org_id=$1`, `DELETE FROM entity_links WHERE org_id=$1`, `DELETE FROM channel_members WHERE channel_id IN (SELECT id FROM channels WHERE org_id=$1)`,
			`DELETE FROM channels WHERE org_id=$1`, `DELETE FROM principal_departments WHERE org_id=$1`, `DELETE FROM grants WHERE org_id=$1`,
			`DELETE FROM document_versions WHERE document_id IN (SELECT id FROM documents WHERE org_id=$1)`, `DELETE FROM task_fields WHERE document_id IN (SELECT id FROM documents WHERE org_id=$1)`,
			`DELETE FROM documents WHERE org_id=$1`, `DELETE FROM space_moves WHERE new_id IN (SELECT id FROM spaces WHERE org_id=$1)`, `DELETE FROM space_managers WHERE org_id=$1`,
			`UPDATE spaces SET parent_id=NULL WHERE org_id=$1`, `DELETE FROM spaces WHERE org_id=$1`,
			`DELETE FROM capability_grants WHERE org_id=$1`, `DELETE FROM principals WHERE org_id=$1`, `DELETE FROM orgs WHERE id=$1`} {
			_, _ = pools.Web.Exec(ctx, q, w.org)
		}
	})

	// The shape Hearth has today.
	w.space("fin", "Finance", "area", "", "david", "patrick", "eric", "yessid")
	w.space("hr", "HR", "area", "", "hrperson", "patrick", "eric", "yessid")
	w.space("hr-ref", "General", "folder", "hr")
	w.doc("hr-ref", "an hr task", "hrperson")
	w.space("ops", "Operations", "area", "", "opsperson", "patrick", "eric", "yessid")
	w.space("opsfp", "Finance Projects", "folder", "ops", "david")
	w.space("opsfpp", "Daily", "project", "opsfp", "david")
	w.doc("opsfpp", "a finance task", "david")
	w.space("opstr", "Training", "folder", "ops", "hrperson")
	w.doc("opstr", "a training task", "hrperson")
	w.space("opstrai", "AI & LLM Training", "project", "opstr", "hrperson")
	w.space("opsarea2", "Ops", "area", "", "eric")
	w.space("o2fp", "Finance Projects", "folder", "opsarea2")
	w.space("o2fpp", "Daily", "project", "o2fp")
	w.doc("o2fpp", "a second finance task", "eric")
	w.doc("opsarea2", "the operating standard", "eric")
	w.space("o2tr", "Training", "folder", "opsarea2")
	w.space("o2trai", "AI & LLM Training", "project", "o2tr")
	w.doc("o2trai", "an ai lesson", "eric")
	w.space("cr", "Customer Requests", "area", "", "eric")
	w.doc("cr", "a request", "eric")
	w.space("yes", "Yessid", "area", "", "yessid")
	w.space("yesrev", "Performance Reviews", "project", "yes")
	w.doc("yesrev", "a review", "yessid", "patrick")
	w.space("mkt", "Marketing", "area", "", "marketer")
	w.doc("mkt", "a post", "marketer")
	w.space("sal", "Sales", "area", "", "sales")
	w.space("pipe", "Sales Pipeline", "area", "", "eric")
	w.doc("pipe", "a deal", "eric")
	w.space("eng", "Engineering", "area", "", "other")
	w.space("rt", "Red Team", "folder", "eng", "other")
	w.space("scrum", "Ember Scrum Managment", "area", "", "eric")
	w.space("scrumq", "QA", "folder", "scrum")
	w.doc("scrumq", "a test run", "eric")
	w.space("team", "Team Space", "area", "", "eric")
	w.doc("team", "sample", "eric")
	return w
}

func (w *world) opts(dry bool) orgreshape.Options {
	return orgreshape.Options{OrgID: w.org, ActorID: w.who["admin"], DryRun: dry, Executives: []string{w.who["patrick"], w.who["eric"], w.who["yessid"]}}
}

func (w *world) names(t *testing.T, who string) []string {
	t.Helper()
	s, err := w.az.SubjectsFor(context.Background(), w.org, w.who[who])
	if err != nil {
		t.Fatal(err)
	}
	tree, err := w.pl.SpaceTree(context.Background(), w.org, s)
	if err != nil {
		t.Fatal(err)
	}
	var out []string
	for _, x := range tree {
		out = append(out, x.Name)
	}
	sort.Strings(out)
	return out
}

func has(list []string, name string) bool {
	for _, n := range list {
		if n == name {
			return true
		}
	}
	return false
}

func TestReshape(t *testing.T) {
	w := build(t)
	ctx := context.Background()
	live := func(q string) int {
		var n int
		if err := w.pools.Web.QueryRow(ctx, q, w.org).Scan(&n); err != nil {
			t.Fatal(err)
		}
		return n
	}
	docsBefore := live(`SELECT count(*) FROM documents WHERE org_id=$1`)

	// a dry run writes nothing and says what it would do
	rep, err := orgreshape.Run(ctx, w.pools.Web, w.opts(true))
	if err != nil {
		t.Fatal(err)
	}
	if len(rep.Steps) == 0 || live(`SELECT count(*) FROM spaces WHERE org_id=$1 AND name='Executive'`) != 0 {
		t.Fatalf("dry run: steps=%d, and it must not leave Executive behind", len(rep.Steps))
	}

	rep, err = orgreshape.Run(ctx, w.pools.Web, w.opts(false))
	if err != nil {
		t.Fatal(err)
	}
	if rep.TotalsBefore.Documents != docsBefore || rep.TotalsAfter != rep.TotalsBefore && rep.TotalsAfter.Documents != rep.TotalsBefore.Documents {
		t.Fatalf("documents changed: %+v -> %+v", rep.TotalsBefore, rep.TotalsAfter)
	}
	if got := live(`SELECT count(*) FROM documents WHERE org_id=$1`); got != docsBefore {
		t.Fatalf("documents %d -> %d", docsBefore, got)
	}

	// the shape
	probs, err := orgreshape.Verify(ctx, w.pools.Web, w.org, false)
	if err != nil || len(probs) != 0 {
		t.Fatalf("verify: %v %v", probs, err)
	}
	// where each thing went
	path := func(id string) string {
		var p string
		if err := w.pools.Web.QueryRow(ctx, `WITH RECURSIVE up AS (SELECT id, parent_id, name, 0 d FROM spaces WHERE id=$1 UNION ALL SELECT s.id, s.parent_id, s.name, up.d+1 FROM spaces s JOIN up ON s.id=up.parent_id)
			SELECT string_agg(name, ' > ' ORDER BY d DESC) FROM up`, id).Scan(&p); err != nil {
			t.Fatal(err)
		}
		return p
	}
	docPath := func(title string) string {
		var sp string
		if err := w.pools.Web.QueryRow(ctx, `SELECT space_id::text FROM documents WHERE org_id=$1 AND title=$2`, w.org, title).Scan(&sp); err != nil {
			t.Fatal(err)
		}
		return path(sp)
	}
	for title, want := range map[string]string{
		"a finance task":         "Executive > Finance > Finance Projects > Daily",
		"a second finance task":  "Executive > Finance > Finance Projects > Daily",
		"a training task":        "Executive > HR > Training",
		"an ai lesson":           "Executive > HR > Training > AI & LLM Training",
		"a review":               "Executive > HR > Yessid > Performance Reviews",
		"a request":              "Executive > Operations > Customer Requests",
		"the operating standard": "Executive > Operations",
		"a post":                 "Sales > Marketing",
		"a deal":                 "Sales > Sales Pipeline",
	} {
		if got := docPath(title); got != want {
			t.Errorf("%q is in %q, want %q", title, got, want)
		}
	}
	// the archived ones are out of view and restorable
	for _, title := range []string{"a test run", "sample"} {
		if live(`SELECT count(*) FROM documents WHERE org_id=$1 AND deleted_at IS NULL AND title='`+title+`'`) != 0 {
			t.Errorf("%q is still live", title)
		}
	}
	// an old address opens the space it became
	if live(`SELECT count(*) FROM space_moves WHERE new_id IN (SELECT id FROM spaces WHERE org_id=$1)`) < 1 {
		t.Errorf("Ops should point at the space it became")
	}

	// who sees what
	fin := w.names(t, "david")
	for _, no := range []string{"HR", "Operations", "Executive", "Yessid", "Training", "Customer Requests", "Sales"} {
		if has(fin, no) {
			t.Errorf("a Finance-only person sees %q: %v", no, fin)
		}
	}
	if !has(fin, "Finance") || !has(fin, "Finance Projects") {
		t.Errorf("a Finance-only person does not see Finance: %v", fin)
	}
	hr := w.names(t, "hrperson")
	for _, no := range []string{"Finance", "Operations", "Executive", "Finance Projects"} {
		if has(hr, no) {
			t.Errorf("an HR-only person sees %q: %v", no, hr)
		}
	}
	if !has(hr, "HR") {
		t.Errorf("an HR person does not see HR: %v", hr)
	}
	ops := w.names(t, "opsperson")
	for _, no := range []string{"Finance", "HR", "Executive", "Yessid"} {
		if has(ops, no) {
			t.Errorf("an Operations-only person sees %q: %v", no, ops)
		}
	}
	for _, who := range []string{"patrick", "eric", "yessid"} {
		all := w.names(t, who)
		for _, yes := range []string{"Executive", "Finance", "Operations", "HR", "Customer Requests", "Yessid", "Training", "Finance Projects", "Performance Reviews"} {
			if !has(all, yes) {
				t.Errorf("%s does not see %q: %v", who, yes, all)
			}
		}
	}
	// documents: David cannot open an HR or Executive document, the executives can open every one inside Executive
	var hrDoc, finDoc, revDoc string
	_ = w.pools.Web.QueryRow(ctx, `SELECT id::text FROM documents WHERE org_id=$1 AND title='an hr task'`, w.org).Scan(&hrDoc)
	_ = w.pools.Web.QueryRow(ctx, `SELECT id::text FROM documents WHERE org_id=$1 AND title='a finance task'`, w.org).Scan(&finDoc)
	_ = w.pools.Web.QueryRow(ctx, `SELECT id::text FROM documents WHERE org_id=$1 AND title='a review'`, w.org).Scan(&revDoc)
	dav, _ := w.az.SubjectsFor(ctx, w.org, w.who["david"])
	if err := w.az.Require(ctx, dav, core.Ref{Type: core.EntityDocument, ID: hrDoc}, core.AccessView); err == nil {
		t.Errorf("a Finance-only person can open an HR document")
	}
	if err := w.az.Require(ctx, dav, core.Ref{Type: core.EntityDocument, ID: finDoc}, core.AccessView); err != nil {
		t.Errorf("a Finance person cannot open a Finance document: %v", err)
	}
	if err := w.az.Require(ctx, dav, core.Ref{Type: core.EntitySpace, ID: w.mustSpace(t, "Executive")}, core.AccessView); err == nil {
		t.Errorf("a Finance-only person can open Executive")
	}
	for _, who := range []string{"patrick", "eric", "yessid"} {
		s, _ := w.az.SubjectsFor(ctx, w.org, w.who[who])
		for _, d := range []string{hrDoc, finDoc, revDoc} {
			if err := w.az.Require(ctx, s, core.Ref{Type: core.EntityDocument, ID: d}, core.AccessView); err != nil {
				t.Errorf("%s cannot open document %s inside Executive: %v", who, d, err)
			}
		}
	}

	// a super admin who is not one of the three cannot see, open or list anything inside Executive; outside it he still sees everything
	luc := w.names(t, "lucas")
	for _, no := range []string{"Executive", "Finance", "HR", "Operations", "Yessid", "Training", "Customer Requests", "Finance Projects"} {
		if has(luc, no) {
			t.Errorf("a super admin outside the three sees %q: %v", no, luc)
		}
	}
	if !has(luc, "Sales") || !has(luc, "Marketing") || !has(luc, "Engineering") {
		t.Errorf("a super admin lost what is outside Executive: %v", luc)
	}
	ls, _ := w.az.SubjectsFor(ctx, w.org, w.who["lucas"])
	for _, d := range []string{hrDoc, finDoc, revDoc} {
		if err := w.az.Require(ctx, ls, core.Ref{Type: core.EntityDocument, ID: d}, core.AccessView); err == nil {
			t.Errorf("a super admin outside the three can open Executive document %s", d)
		}
	}
	if err := w.az.Require(ctx, ls, core.Ref{Type: core.EntitySpace, ID: w.mustSpace(t, "Executive")}, core.AccessView); err == nil {
		t.Errorf("a super admin outside the three can open Executive")
	}
	var postID string
	_ = w.pools.Web.QueryRow(ctx, `SELECT id::text FROM documents WHERE org_id=$1 AND title='a post'`, w.org).Scan(&postID)
	if err := w.az.Require(ctx, ls, core.Ref{Type: core.EntityDocument, ID: postID}, core.AccessView); err != nil {
		t.Errorf("a super admin cannot open a Sales document: %v", err)
	}
	frag, args := authz.VisibleFilter("d.id", core.EntityDocument, ls, 2)
	var listed int
	if err := w.pools.Web.QueryRow(ctx, `SELECT count(*) FROM documents d WHERE d.org_id=$1 AND d.deleted_at IS NULL AND $2::text IS NOT NULL AND $3::text[] IS NOT NULL AND `+frag, append([]any{w.org}, args...)...).Scan(&listed); err != nil {
		t.Fatal(err)
	}
	var inExec int
	_ = w.pools.Web.QueryRow(ctx, `SELECT count(*) FROM documents d WHERE d.org_id=$1 AND d.deleted_at IS NULL AND d.space_id IN (SELECT id FROM spaces WHERE org_id=$1 AND deleted_at IS NULL AND (name IN ('Executive','Finance','HR','Operations','Customer Requests','Yessid','Training','Finance Projects','Daily','Performance Reviews') ))`, w.org).Scan(&inExec)
	var visibleExec int
	if err := w.pools.Web.QueryRow(ctx, `SELECT count(*) FROM documents d WHERE d.org_id=$1 AND d.deleted_at IS NULL AND d.space_id IN (SELECT id FROM spaces WHERE org_id=$1 AND name IN ('Executive','Finance','HR','Operations','Customer Requests','Yessid','Training','Finance Projects','Daily','Performance Reviews')) AND $2::text IS NOT NULL AND $3::text[] IS NOT NULL AND `+frag, append([]any{w.org}, args...)...).Scan(&visibleExec); err != nil {
		t.Fatal(err)
	}
	if visibleExec != 0 || inExec == 0 || listed == 0 {
		t.Errorf("a super admin's document list: %d of %d Executive documents shown, %d in all", visibleExec, inExec, listed)
	}
	// the other lists that used the super admin's key: linked documents and the space children
	var okDoc string
	_ = w.pools.Web.QueryRow(ctx, `SELECT id::text FROM documents WHERE org_id=$1 AND title='a post'`, w.org).Scan(&okDoc)
	w.exec(`INSERT INTO entity_links (id, org_id, from_type, from_id, to_type, to_id, created_by) VALUES (gen_random_uuid(),$1,'document',$2,'document',$3,$4), (gen_random_uuid(),$1,'document',$2,'document',$5,$4)`,
		w.org, okDoc, hrDoc, w.who["admin"], finDoc)
	if got, err := w.dc.Linked(ctx, w.org, ls, okDoc); err != nil || len(got) != 0 {
		t.Errorf("a super admin sees %d linked Executive documents: %v", len(got), err)
	}
	w.exec(`INSERT INTO grants (id, org_id, entity_type, entity_id, subject_key, level, granted_by) VALUES (gen_random_uuid(),$1,'document',$2,$3,'edit',$4)`,
		w.org, okDoc, core.Subject{Kind: core.SubjectPrincipal, ID: w.who["patrick"]}.Key(), w.who["admin"])
	ps, _ := w.az.SubjectsFor(ctx, w.org, w.who["patrick"])
	if got, err := w.dc.Linked(ctx, w.org, ps, okDoc); err != nil || len(got) != 2 {
		t.Errorf("Patrick sees %d of the 2 linked Executive documents: %v", len(got), err)
	}
	if kids, err := w.pl.SpaceChildren(ctx, w.org, ls, w.mustSpace(t, "Executive")); err != nil || len(kids) != 0 {
		t.Errorf("a super admin lists %d spaces inside Executive: %v", len(kids), err)
	}
	if kids, err := w.pl.SpaceChildren(ctx, w.org, ps, w.mustSpace(t, "Executive")); err != nil || len(kids) != 3 {
		t.Errorf("Patrick lists %d spaces inside Executive, want 3: %v", len(kids), err)
	}
	if hits, err := search.NewPostgres(w.pools.Web).Search(ctx, w.org, ls, search.Query{Text: "task", Limit: 50}); err == nil {
		for _, h := range hits.Hits {
			if h.EntityID == hrDoc || h.EntityID == finDoc || h.EntityID == revDoc {
				t.Errorf("search shows a super admin an Executive document: %s", h.Title)
			}
		}
	}

	// chat: each sub-department has its own private channel, Executive sees the ones inside it
	members := func(spaceName string) []string {
		rows, err := w.pools.Web.Query(ctx, `SELECT p.display_name FROM channels c JOIN channel_members m ON m.channel_id=c.id JOIN principals p ON p.id=m.principal_id
			WHERE c.org_id=$1 AND c.archived_at IS NULL AND c.department_id IN (SELECT id FROM spaces WHERE org_id=$1 AND name=$2 AND deleted_at IS NULL) ORDER BY 1`, w.org, spaceName)
		if err != nil {
			t.Fatal(err)
		}
		defer rows.Close()
		var out []string
		for rows.Next() {
			var s string
			_ = rows.Scan(&s)
			out = append(out, s)
		}
		return out
	}
	for name, want := range map[string]string{
		"Executive":         "eric,patrick,yessid",
		"Finance":           "david,eric,patrick,yessid",
		"HR":                "eric,hrperson,patrick,yessid",
		"Operations":        "eric,opsperson,patrick,yessid",
		"Customer Requests": "eric,patrick,yessid",
		"Marketing":         "marketer",
		"Sales":             "sales",
		"Red Team":          "other",
		"Engineering":       "other",
	} {
		if got := strings.Join(members(name), ","); got != want {
			t.Errorf("channel %s has %q, want %q", name, got, want)
		}
	}
	for _, none := range []string{"Sales Pipeline", "Yessid", "Daily reports"} {
		if got := members(none); len(got) != 0 {
			t.Errorf("%s has a channel: %v", none, got)
		}
	}

	// again changes nothing
	rep2, err := orgreshape.Run(ctx, w.pools.Web, w.opts(false))
	if err != nil {
		t.Fatal(err)
	}
	if len(rep2.Steps) != 0 || rep2.TotalsAfter.Documents != docsBefore {
		t.Fatalf("a second run did something: %v", rep2.Steps)
	}
	if probs, err := orgreshape.Verify(ctx, w.pools.Web, w.org, false); err != nil || len(probs) != 0 {
		t.Fatalf("verify after again: %v %v", probs, err)
	}
}

func (w *world) mustSpace(t *testing.T, name string) string {
	var id string
	if err := w.pools.Web.QueryRow(context.Background(), `SELECT id::text FROM spaces WHERE org_id=$1 AND name=$2 AND deleted_at IS NULL`, w.org, name).Scan(&id); err != nil {
		t.Fatal(err)
	}
	return id
}
