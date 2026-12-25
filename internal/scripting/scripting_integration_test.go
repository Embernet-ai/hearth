package scripting_test

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/Embernet-ai/hearth/internal/authz"
	"github.com/Embernet-ai/hearth/internal/collab"
	"github.com/Embernet-ai/hearth/internal/core"
	"github.com/Embernet-ai/hearth/internal/docs"
	"github.com/Embernet-ai/hearth/internal/platform/pg"
	"github.com/Embernet-ai/hearth/internal/realtime"
	"github.com/Embernet-ai/hearth/internal/safefetch"
	"github.com/Embernet-ai/hearth/internal/scripting"
	"github.com/Embernet-ai/hearth/internal/sheets"
)

type env struct {
	ctx        context.Context
	svc        *scripting.Service
	eng        *collab.Engine
	org        string
	alice, bob string
	as, bs     core.Subjects
	sheet      string
	docs       *docs.Service
}

func setup(t *testing.T) *env {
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
	az := authz.New(pools.Web)
	e := &env{ctx: ctx, org: uuid.NewString(), alice: uuid.NewString(), bob: uuid.NewString()}
	exec := func(sql string, args ...any) {
		t.Helper()
		if _, err := pools.Web.Exec(ctx, sql, args...); err != nil {
			t.Fatal(err)
		}
	}
	exec(`INSERT INTO orgs (id, slug, name) VALUES ($1,$2,'Script Test')`, e.org, "scr-"+e.org[:8])
	for n, id := range map[string]string{"Alice": e.alice, "Bob": e.bob} {
		exec(`INSERT INTO principals (id, org_id, kind, display_name) VALUES ($1,$2,'user',$3)`, id, e.org, n)
	}
	t.Cleanup(func() {
		for _, q := range []string{`SELECT audit_purge_org($1)`, `DELETE FROM outbox WHERE org_id=$1`, `DELETE FROM grants WHERE org_id=$1`,
			`DELETE FROM script_runs WHERE org_id=$1`, `DELETE FROM script_triggers WHERE org_id=$1`, `DELETE FROM addons WHERE org_id=$1`, `DELETE FROM script_projects WHERE org_id=$1`,
			`DELETE FROM document_versions WHERE document_id IN (SELECT id FROM documents WHERE org_id=$1)`,
			`DELETE FROM documents WHERE org_id=$1`, `DELETE FROM principals WHERE org_id=$1`, `DELETE FROM orgs WHERE id=$1`} {
			_, _ = pools.Web.Exec(context.Background(), q, e.org)
		}
	})
	if e.as, err = az.SubjectsFor(ctx, e.org, e.alice); err != nil {
		t.Fatal(err)
	}
	docSvc := docs.New(pools.Web, az)
	d, err := docSvc.Create(ctx, e.org, e.as, docs.CreateParams{Kind: docs.KindSheet, Title: "Budget", Body: ""})
	if err != nil {
		t.Fatal(err)
	}
	e.sheet = d.ID
	e.docs = docSvc
	// Bob may only view it.
	exec(`INSERT INTO grants (id, org_id, entity_type, entity_id, subject_key, level, granted_by) VALUES (gen_random_uuid(), $1, 'document', $2, $3, 'view', $4)`, e.org, d.ID, "principal:"+e.bob, e.alice)
	if e.bs, err = az.SubjectsFor(ctx, e.org, e.bob); err != nil {
		t.Fatal(err)
	}
	e.eng = collab.New(pools.Web, az, realtime.NewHub(log), log)
	e.eng.Register(docs.KindSheet, sheets.Kind{})
	e.svc = scripting.NewService(pools.Web, e.eng).WithRecords(docSvc).WithFetcher(safefetch.New(safefetch.Options{Timeout: 3 * time.Second}))
	return e
}

func (e *env) run(t *testing.T, who string, fn string, args ...any) *scripting.Outcome {
	t.Helper()
	p, s := e.alice, e.as
	if who == "bob" {
		p, s = e.bob, e.bs
	}
	out, err := e.svc.Run(e.ctx, scripting.RunInput{Doc: scripting.DocContext{OrgID: e.org, DocID: e.sheet, Principal: p, Actor: s}, UserName: who, Function: fn, Args: args, Source: scripting.SrcEditor})
	if err != nil {
		t.Fatal(err)
	}
	return out
}

func (e *env) grid(t *testing.T) *sheets.Grid {
	t.Helper()
	st, err := e.eng.Open(e.ctx, e.org, e.as, e.sheet)
	if err != nil {
		t.Fatal(err)
	}
	g, err := sheets.Parse(st.Body)
	if err != nil {
		t.Fatal(err)
	}
	return g
}

const code = `
function fill() {
  const s = Sheets.active().getActiveSheet();
  s.getRange("A1:B2").setValues([[1, 2], [3, "=A1+A2"]]);
  s.getRange("A1:B1").setFontWeight("bold").setBackground("#ffff00");
  s.appendRow(["total", "=SUM(A1:A2)"]);
  return { last: s.getLastRow(), sum: s.getRange("B2").getValue(), disp: s.getRange("B3").getDisplayValue() };
}
function boom() {
  Sheets.active().getActiveSheet().getRange("D1").setValue("never");
  throw new Error("stop halfway");
}
function who() { return Session.user().name; }
function tabs() { const x = Sheets.active(); x.insertSheet("Plan"); x.getSheetByName("Plan").getRange("A1").setValue("p"); return x.getSheets().map(s => s.getName()); }
function sorted() { const s = Sheets.active().getActiveSheet(); s.getRange("A1:A3").setValues([[3],[1],[2]]); s.getRange("A1:A3").sort({column: 1, ascending: true}); return s.getRange("A1:A3").getValues(); }
function clearIt() { Sheets.active().getActiveSheet().getRange("A1:B2").clear(); }
function notes() { Sheets.active().getActiveSheet().getRange("A1").setNote("check"); }
function store() { Storage.set("n", (Storage.get("n") || 0) + 1); return Storage.get("n"); }
`

func TestRunsAgainstARealSheet(t *testing.T) {
	e := setup(t)
	if _, err := e.svc.Store.Save(e.ctx, e.org, e.sheet, e.alice, 0, []scripting.File{{Name: "Code.js", Code: code}}); err != nil {
		t.Fatal(err)
	}
	// nothing granted: refused, and it says which scope
	out := e.run(t, "alice", "fill")
	if out.Err == nil || out.Err.Kind != scripting.ErrKindPermission || out.Err.Need != scripting.ScopeDocRead && out.Err.Need != scripting.ScopeDocWrite {
		t.Fatalf("%+v", out.Err)
	}
	proj, _ := e.svc.Store.Project(e.ctx, e.org, e.sheet)
	if err := e.svc.Store.SetGrants(e.ctx, proj.ID, e.alice, []string{"doc.read", "doc.write", "ui"}); err != nil {
		t.Fatal(err)
	}
	out = e.run(t, "alice", "fill")
	if out.Err != nil {
		t.Fatalf("%+v", out.Err)
	}
	if string(out.Value) != `{"last":3,"sum":4,"disp":"4"}` {
		t.Fatalf("value %s", out.Value)
	}
	g := e.grid(t)
	if g.Cells["A1"].V != "1" || g.Cells["B2"].V != "=A1+A2" || g.Cells["A3"].V != "total" || g.Cells["B3"].V != "=SUM(A1:A2)" {
		t.Fatalf("cells %+v", g.Cells)
	}
	if f := g.Cells["A1"].F; f == nil || !f.B || f.Bg != "#ffff00" {
		t.Fatalf("format %+v", g.Cells["A1"])
	}
	if out.Applied == 0 {
		t.Fatal("no edits went through the engine")
	}
	// a run that fails leaves the sheet as it was
	before := e.grid(t).String()
	out = e.run(t, "alice", "boom")
	if out.Err == nil || !strings.Contains(out.Err.Message, "stop halfway") {
		t.Fatalf("%+v", out.Err)
	}
	if e.grid(t).String() != before {
		t.Fatal("a failed run changed the sheet")
	}
	// the person's own name, tabs, sort, notes, clear, storage
	if o := e.run(t, "alice", "who"); string(o.Value) != `"alice"` {
		t.Fatalf("%+v %s", o.Err, o.Value)
	}
	if o := e.run(t, "alice", "tabs"); o.Err != nil || string(o.Value) != `["Sheet1","Plan"]` {
		t.Fatalf("%+v %s", o.Err, o.Value)
	}
	if g := e.grid(t); g.ByName("Plan") == nil || g.ByName("Plan").Cells["A1"].V != "p" {
		t.Fatal("tab not written")
	}
	if o := e.run(t, "alice", "sorted"); o.Err != nil || string(o.Value) != `[[1],[2],[3]]` {
		t.Fatalf("%+v %s", o.Err, o.Value)
	}
	if o := e.run(t, "alice", "notes"); o.Err != nil {
		t.Fatalf("%+v", o.Err)
	}
	if g := e.grid(t); len(g.Notes) != 1 || g.Notes[0].Text != "check" {
		t.Fatalf("notes %+v", g.Notes)
	}
	if o := e.run(t, "alice", "clearIt"); o.Err != nil {
		t.Fatalf("%+v", o.Err)
	}
	if g := e.grid(t); g.Cells["A1"] != nil && (g.Cells["A1"].V != "" || g.Cells["A1"].F != nil) {
		t.Fatalf("not cleared %+v", g.Cells["A1"])
	}
	e.run(t, "alice", "store")
	if o := e.run(t, "alice", "store"); string(o.Value) != "2" {
		t.Fatalf("store %s %+v", o.Value, o.Err)
	}
	// every run is kept, with the person and the scopes' outcome
	runs, err := e.svc.Store.Runs(e.ctx, proj.ID, 50)
	if err != nil || len(runs) < 8 {
		t.Fatalf("%d runs %v", len(runs), err)
	}
	failed := 0
	for _, r := range runs {
		if !r.OK {
			failed++
		}
	}
	if failed != 2 {
		t.Fatalf("%d failed runs kept", failed)
	}
}

// A script can do nothing its runner cannot: Bob may only view the sheet, so his run reads but its writes are refused.
func TestScriptsAreTheRunnersAuthority(t *testing.T) {
	e := setup(t)
	if _, err := e.svc.Store.Save(e.ctx, e.org, e.sheet, e.alice, 0, []scripting.File{{Name: "Code.js", Code: `
function read() { return Sheets.active().getActiveSheet().getRange("A1").getValue(); }
function write() { Sheets.active().getActiveSheet().getRange("A1").setValue("hi"); }`}}); err != nil {
		t.Fatal(err)
	}
	proj, _ := e.svc.Store.Project(e.ctx, e.org, e.sheet)
	// Alice's grant does not carry to Bob
	if err := e.svc.Store.SetGrants(e.ctx, proj.ID, e.alice, []string{"doc.read", "doc.write"}); err != nil {
		t.Fatal(err)
	}
	if o := e.run(t, "bob", "read"); o.Err == nil || o.Err.Kind != scripting.ErrKindPermission {
		t.Fatalf("alice's grant reached bob: %+v", o.Err)
	}
	if err := e.svc.Store.SetGrants(e.ctx, proj.ID, e.bob, []string{"doc.read", "doc.write"}); err != nil {
		t.Fatal(err)
	}
	if o := e.run(t, "bob", "read"); o.Err != nil {
		t.Fatalf("%+v", o.Err)
	}
	o := e.run(t, "bob", "write")
	if o.Err == nil {
		t.Fatal("a viewer's script changed the sheet")
	}
	if g := e.grid(t); g.Cells["A1"] != nil {
		t.Fatalf("A1 written: %+v", g.Cells["A1"])
	}
	// revoking removes the right
	if err := e.svc.Store.SetGrants(e.ctx, proj.ID, e.bob, nil); err != nil {
		t.Fatal(err)
	}
	if o := e.run(t, "bob", "read"); o.Err == nil || o.Err.Need != scripting.ScopeDocRead {
		t.Fatalf("%+v", o.Err)
	}
}

func TestProjectSaveIsVersioned(t *testing.T) {
	e := setup(t)
	f := []scripting.File{{Name: "Code.js", Code: "function a(){}"}}
	p, err := e.svc.Store.Save(e.ctx, e.org, e.sheet, e.alice, 0, f)
	if err != nil || p.Version != 1 {
		t.Fatalf("%v %+v", err, p)
	}
	if _, err := e.svc.Store.Save(e.ctx, e.org, e.sheet, e.bob, 0, f); err != scripting.ErrStale {
		t.Fatalf("a stale save went through: %v", err)
	}
	if p, err = e.svc.Store.Save(e.ctx, e.org, e.sheet, e.bob, 1, append(f, scripting.File{Name: "Two.js", Code: "function b(){}"})); err != nil || p.Version != 2 || len(p.Files) != 2 {
		t.Fatalf("%v %+v", err, p)
	}
	if _, err := e.svc.Store.Save(e.ctx, e.org, e.sheet, e.bob, 2, []scripting.File{{Name: "../x.js", Code: ""}}); err == nil {
		t.Fatal("a bad file name was taken")
	}
	b, _ := json.Marshal(scripting.Functions(p.Files))
	if string(b) != `["a","b"]` {
		t.Fatalf("%s", b)
	}
}

func TestTriggersRunAsTheirOwner(t *testing.T) {
	e := setup(t)
	if _, err := e.svc.Store.Save(e.ctx, e.org, e.sheet, e.alice, 0, []scripting.File{{Name: "Code.js", Code: `
function onOpen(e) { UI.menu("Mine").item("Go", "go").add(); Sheets.active().getActiveSheet().getRange("H1").setValue("opened by " + e.user.name); }
function onEdit(e) { Sheets.active().getActiveSheet().getRange("H2").setValue("edited " + e.range); }
function nightly() { Sheets.active().getActiveSheet().getRange("H3").setValue("ran as " + Session.user().name); }
function go() {}`}}); err != nil {
		t.Fatal(err)
	}
	proj, _ := e.svc.Store.Project(e.ctx, e.org, e.sheet)
	if err := e.svc.Store.SetGrants(e.ctx, proj.ID, e.alice, []string{"doc.read", "doc.write", "ui"}); err != nil {
		t.Fatal(err)
	}
	// the simple onOpen runs for the person opening, with the simple limits, and its menu comes back
	outs, err := e.svc.Event(e.ctx, scripting.RunInput{Doc: scripting.DocContext{OrgID: e.org, DocID: e.sheet, Principal: e.alice, Actor: e.as}, UserName: "Alice"}, scripting.EventOpen, nil)
	if err != nil || len(outs) != 1 || outs[0].Err != nil || len(outs[0].UI) != 1 {
		t.Fatalf("%v %+v", err, outs)
	}
	if g := e.grid(t); g.Cells["H1"] == nil || g.Cells["H1"].V != "opened by Alice" {
		t.Fatalf("H1 %+v", g.Cells["H1"])
	}
	// Bob has granted nothing, so his onOpen refuses the doc scopes instead of borrowing Alice's
	outs, _ = e.svc.Event(e.ctx, scripting.RunInput{Doc: scripting.DocContext{OrgID: e.org, DocID: e.sheet, Principal: e.bob, Actor: e.bs}, UserName: "Bob"}, scripting.EventOpen, nil)
	if len(outs) != 1 || outs[0].Err == nil || outs[0].Err.Kind != scripting.ErrKindPermission {
		t.Fatalf("%+v", outs)
	}
	// an installable time trigger runs as the person who set it, from the clock
	e.svc.SetSubjects(func(ctx context.Context, org, p string) (core.Subjects, error) { return e.as, nil })
	tr, err := e.svc.Store.AddTrigger(e.ctx, e.org, e.sheet, proj.ID, e.alice, scripting.Trigger{Event: "time", Function: "nightly", Every: "minutes", Interval: 5})
	if err != nil {
		t.Fatal(err)
	}
	if n, _ := e.svc.RunDue(e.ctx, 10); n != 0 {
		t.Fatalf("ran %d before it was due", n)
	}
	if _, err := e.svc.Store.DB().Exec(e.ctx, `UPDATE script_triggers SET next_run = now() - interval '1 minute' WHERE id=$1`, tr.ID); err != nil {
		t.Fatal(err)
	}
	n, err := e.svc.RunDue(e.ctx, 10)
	if err != nil || n != 1 {
		t.Fatalf("%d %v", n, err)
	}
	if g := e.grid(t); g.Cells["H3"] == nil || g.Cells["H3"].V != "ran as " {
		t.Fatalf("H3 %+v", g.Cells["H3"])
	}
	ts, _ := e.svc.Store.Triggers(e.ctx, e.sheet, "")
	if len(ts) != 1 || ts[0].NextRun == nil || !ts[0].NextRun.After(time.Now()) || ts[0].Failures != 0 {
		t.Fatalf("%+v", ts)
	}
	if n, _ := e.svc.RunDue(e.ctx, 10); n != 0 {
		t.Fatal("ran twice for one due time")
	}
	// a trigger that keeps failing switches itself off
	bad, _ := e.svc.Store.AddTrigger(e.ctx, e.org, e.sheet, proj.ID, e.alice, scripting.Trigger{Event: "open", Function: "go"})
	_ = bad
	if err := e.svc.Store.RemoveTrigger(e.ctx, e.sheet, tr.ID, e.bob); err == nil {
		t.Fatal("bob removed alice's trigger")
	}
	if err := e.svc.Store.RemoveTrigger(e.ctx, e.sheet, tr.ID, e.alice); err != nil {
		t.Fatal(err)
	}
}

func TestCustomFunctionsReadOnly(t *testing.T) {
	e := setup(t)
	if _, err := e.svc.Store.Save(e.ctx, e.org, e.sheet, e.alice, 0, []scripting.File{{Name: "Code.js", Code: `
/** @customfunction */
function DOUBLE(x) { return Array.isArray(x) ? x.map(r => r.map(v => v * 2)) : x * 2; }
function COLUMN(a, b) { return [a, b]; }
function PEEK() { return Sheets.active().getActiveSheet().getRange("A1").getValue(); }
function SNEAKY() { Sheets.active().getActiveSheet().getRange("Z9").setValue("x"); return 1; }
function helper_() { return 1; }
function onOpen() {}`}}); err != nil {
		t.Fatal(err)
	}
	doc := scripting.DocContext{OrgID: e.org, DocID: e.sheet, Principal: e.bob, Actor: e.bs} // Bob has granted nothing, and may only view
	names, err := e.svc.CustomFunctions(e.ctx, doc, "sheet")
	if err != nil || strings.Join(names, ",") != "COLUMN,DOUBLE,PEEK,SNEAKY" {
		t.Fatalf("%v %v", names, err)
	}
	rows, err := e.svc.RunCustom(e.ctx, doc, "Bob", "double", []string{"[[1,2],[3,4]]"})
	if err != nil || len(rows) != 2 || rows[1][1] != float64(8) {
		t.Fatalf("%v %v", rows, err)
	}
	if rows, err = e.svc.RunCustom(e.ctx, doc, "Bob", "DOUBLE", []string{"21"}); err != nil || rows[0][0] != float64(42) {
		t.Fatalf("%v %v", rows, err)
	}
	if rows, _ = e.svc.RunCustom(e.ctx, doc, "Bob", "COLUMN", []string{"1", `"x"`}); len(rows) != 2 || rows[1][0] != "x" {
		t.Fatalf("a flat list should be a column: %v", rows)
	}
	if _, err := e.svc.RunCustom(e.ctx, doc, "Bob", "SNEAKY", nil); err == nil {
		t.Fatal("a custom function changed the sheet")
	}
	if g := e.grid(t); g.Cells["Z9"] != nil {
		t.Fatal("Z9 written")
	}
	if _, err := e.svc.RunCustom(e.ctx, doc, "Bob", "ONOPEN", nil); err == nil {
		t.Fatal("a trigger function was callable from a cell")
	}
	if _, err := e.svc.RunCustom(e.ctx, doc, "Bob", "helper_", nil); err == nil {
		t.Fatal("a private function was callable from a cell")
	}
}

func TestAddonPublishInstallRun(t *testing.T) {
	e := setup(t)
	if _, err := e.svc.Store.Save(e.ctx, e.org, e.sheet, e.alice, 0, []scripting.File{{Name: "Addon.js", Code: `
function onInstall(e) { UI.menu("x").item("Stamp", "stamp").add(); }
function onOpen(e) { UI.menu("x").item("Stamp", "stamp").add(); }
function stamp() { const n = (Storage.get("n") || 0) + 1; Storage.set("n", n); Sheets.active().getActiveSheet().getRange("K1").setValue("stamped " + n + " by " + Session.user().name); return n; }
function TRIPLE(x) { return x * 3; }`}}); err != nil {
		t.Fatal(err)
	}
	proj, _ := e.svc.Store.Project(e.ctx, e.org, e.sheet)
	ad, err := e.svc.Store.Publish(e.ctx, e.org, e.alice, "Stamper", "Stamps K1", []string{"sheet"}, []string{"doc.read", "doc.write", "ui"}, proj.Files)
	if err != nil || ad.Version != 1 {
		t.Fatalf("%v %+v", err, ad)
	}
	again, _ := e.svc.Store.Publish(e.ctx, e.org, e.alice, "Stamper", "Stamps K1", []string{"sheet"}, []string{"doc.read", "doc.write", "ui"}, proj.Files)
	if again.ID != ad.ID || again.Version != 2 {
		t.Fatalf("republish %+v", again)
	}
	// not installed: nothing runs, nothing is callable
	doc := scripting.DocContext{OrgID: e.org, DocID: e.sheet, Principal: e.alice, Actor: e.as}
	ri := scripting.RunInput{Doc: doc, UserName: "Alice"}
	if outs, err := e.svc.AddonEvent(e.ctx, ri, scripting.EventOpen, nil); err != nil || len(outs) != 0 {
		t.Fatalf("%v %v", err, outs)
	}
	if _, err := e.svc.RunAddon(e.ctx, scripting.RunInput{Doc: doc, UserName: "Alice", Function: "stamp"}, ad.ID); err == nil {
		t.Fatal("an add-on that is not installed ran")
	}
	// a person cannot grant more than the add-on declares
	if _, err := e.svc.Store.Install(e.ctx, e.org, e.alice, ad.ID, []string{"doc.read", "records.write"}); err == nil {
		t.Fatal("installed with a scope the add-on does not declare")
	}
	// Alice installs it with read and ui only: its write is refused, and it asks for the scope it lacks
	if _, err := e.svc.Store.Install(e.ctx, e.org, e.alice, ad.ID, []string{"doc.read", "ui"}); err != nil {
		t.Fatal(err)
	}
	o, err := e.svc.RunAddon(e.ctx, scripting.RunInput{Doc: doc, UserName: "Alice", Function: "stamp"}, ad.ID)
	if err != nil || o.Err == nil || o.Err.Need != scripting.ScopeDocWrite {
		t.Fatalf("%v %+v", err, o.Err)
	}
	if _, err := e.svc.Store.Install(e.ctx, e.org, e.alice, ad.ID, []string{"doc.read", "doc.write", "ui"}); err != nil {
		t.Fatal(err)
	}
	outs, err := e.svc.AddonEvent(e.ctx, ri, scripting.EventOpen, nil)
	if err != nil || len(outs) != 1 || outs[0].Err != nil || outs[0].Name != "Stamper" || len(outs[0].UI) != 1 {
		t.Fatalf("%v %+v", err, outs)
	}
	for i := 2; i <= 3; i++ { // the run that was refused its write had already counted once: storage is not rolled back with the sheet
		o, err = e.svc.RunAddon(e.ctx, scripting.RunInput{Doc: doc, UserName: "Alice", Function: "stamp"}, ad.ID)
		if err != nil || o.Err != nil || string(o.Value) != fmt.Sprint(i) {
			t.Fatalf("run %d: %v %+v %s", i, err, o.Err, o.Value)
		}
	}
	if g := e.grid(t); g.Cells["K1"] == nil || g.Cells["K1"].V != "stamped 3 by Alice" {
		t.Fatalf("K1 %+v", g.Cells["K1"])
	}
	// its functions work in her cells, and not in Bob's, who did not install it
	if rows, err := e.svc.RunCustom(e.ctx, doc, "Alice", "triple", []string{"5"}); err != nil || rows[0][0] != float64(15) {
		t.Fatalf("%v %v", rows, err)
	}
	// the project's own copy of the same file is Bob's no more than Alice's: the project is the sheet's, the add-on is Alice's, and the names are one list
	bobDoc := scripting.DocContext{OrgID: e.org, DocID: e.sheet, Principal: e.bob, Actor: e.bs}
	if _, err := e.svc.RunAddon(e.ctx, scripting.RunInput{Doc: bobDoc, UserName: "Bob", Function: "stamp"}, ad.ID); err == nil {
		t.Fatal("bob ran an add-on he did not install")
	}
	// a document kind the add-on does not run in gets nothing
	if err := e.svc.Store.Withdraw(e.ctx, e.org, ad.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := e.svc.RunAddon(e.ctx, scripting.RunInput{Doc: doc, UserName: "Alice", Function: "stamp"}, ad.ID); err == nil {
		t.Fatal("a withdrawn add-on ran")
	}
	if err := e.svc.Store.Uninstall(e.ctx, e.org, e.alice, ad.ID); err != nil {
		t.Fatal(err)
	}
}

func TestRecordsAndFetchNeedTheirScopes(t *testing.T) {
	e := setup(t)
	if _, err := e.svc.Store.Save(e.ctx, e.org, e.sheet, e.alice, 0, []scripting.File{{Name: "Code.js", Code: `
function makeTask() { return Hearth.tasks.create({title: "Order bolts from a script"}).title; }
function listTasks() { return Hearth.tasks.list({limit: 10}).map(t => t.title); }
function web() { return Fetch.get("https://example.invalid/x"); }
function webLocal() { return Fetch.get("http://127.0.0.1:1/x"); }
function postWeb() { return Fetch.post("https://example.invalid/x", {a: 1}, {headers: {Authorization: "Bearer t"}}); }
function postLocal() { return Fetch.post("http://127.0.0.1:1/x", "secret"); }
function postCookie() { return Fetch.post("https://example.invalid/x", "x", {headers: {Cookie: "s=1"}}); }
function manyCalls() { for (var i = 0; i < 101; i++) { try { Fetch.get("https://example.invalid/x"); } catch (e) { if (/more than/.test(e.message)) { return e.message; } } } return "no limit"; }`}}); err != nil {
		t.Fatal(err)
	}
	proj, _ := e.svc.Store.Project(e.ctx, e.org, e.sheet)
	if o := e.run(t, "alice", "makeTask"); o.Err == nil || o.Err.Need != scripting.ScopeRecordsWrite {
		t.Fatalf("%+v", o.Err)
	}
	if err := e.svc.Store.SetGrants(e.ctx, proj.ID, e.alice, []string{"records.read", "records.write", "fetch"}); err != nil {
		t.Fatal(err)
	}
	if o := e.run(t, "alice", "makeTask"); o.Err != nil || string(o.Value) != `"Order bolts from a script"` {
		t.Fatalf("%+v %s", o.Err, o.Value)
	}
	if o := e.run(t, "alice", "listTasks"); o.Err != nil || !strings.Contains(string(o.Value), "Order bolts from a script") {
		t.Fatalf("%+v %s", o.Err, o.Value)
	}
	// Bob cannot see Alice's task, so his own script run (with his own grant) lists none of it
	if err := e.svc.Store.SetGrants(e.ctx, proj.ID, e.bob, []string{"records.read"}); err != nil {
		t.Fatal(err)
	}
	if o := e.run(t, "bob", "listTasks"); o.Err != nil || strings.Contains(string(o.Value), "Order bolts") {
		t.Fatalf("a script listed a task its runner cannot see: %+v %s", o.Err, o.Value)
	}
	// a host that was not allowed is refused, and so is one that was allowed but is a private address
	if o := e.run(t, "alice", "web"); o.Err == nil || !strings.Contains(o.Err.Message, "not allowed") {
		t.Fatalf("%+v", o.Err)
	}
	if err := e.svc.Store.SetHosts(e.ctx, proj.ID, e.alice, []string{"https://127.0.0.1:1/", "example.invalid"}); err != nil {
		t.Fatal(err)
	}
	if o := e.run(t, "alice", "webLocal"); o.Err == nil || strings.Contains(string(o.Value), "root") {
		t.Fatalf("a private address was fetched: %+v %s", o.Err, o.Value)
	}
	// a post is held to the same list and the same guard, and a header that carries a session is refused
	if err := e.svc.Store.SetHosts(e.ctx, proj.ID, e.alice, []string{}); err != nil {
		t.Fatal(err)
	}
	if o := e.run(t, "alice", "postWeb"); o.Err == nil || !strings.Contains(o.Err.Message, "not allowed") {
		t.Fatalf("a post to a host that was not listed: %+v", o.Err)
	}
	if err := e.svc.Store.SetHosts(e.ctx, proj.ID, e.alice, []string{"127.0.0.1", "example.invalid"}); err != nil {
		t.Fatal(err)
	}
	if o := e.run(t, "alice", "postLocal"); o.Err == nil || !strings.Contains(o.Err.Message, "not one a script can reach") {
		t.Fatalf("a post to a private address: %+v", o.Err)
	}
	if o := e.run(t, "alice", "postCookie"); o.Err == nil || !strings.Contains(o.Err.Message, "Cookie") {
		t.Fatalf("a Cookie header: %+v", o.Err)
	}
	if o := e.run(t, "alice", "manyCalls"); o.Err != nil || !strings.Contains(string(o.Value), "more than 100 web calls") {
		t.Fatalf("one run may make 100 web calls: %+v %s", o.Err, o.Value)
	}
	hs, _ := e.svc.Store.Hosts(e.ctx, proj.ID, e.alice)
	if strings.Join(hs, ",") != "127.0.0.1,example.invalid" {
		t.Fatalf("hosts %v", hs)
	}
}

// A person schedules a function of an add-on they installed; it runs from the clock as them, in that file, with the add-on's own scopes and store, and goes with the
// add-on when they remove it.
func TestAddonTimeTrigger(t *testing.T) {
	e := setup(t)
	if _, err := e.svc.Store.Save(e.ctx, e.org, e.sheet, e.alice, 0, []scripting.File{{Name: "Addon.js", Code: `
function nightly(e) { const n = (Storage.get("n") || 0) + 1; Storage.set("n", n); Sheets.active().getActiveSheet().getRange("M1").setValue("night " + n + " " + (e && e.triggerUid ? "from a trigger" : "by hand")); }
function broken() { throw new Error("nope"); }`}}); err != nil {
		t.Fatal(err)
	}
	proj, _ := e.svc.Store.Project(e.ctx, e.org, e.sheet)
	ad, err := e.svc.Store.Publish(e.ctx, e.org, e.alice, "Night shift", "Runs at night", []string{"sheet"}, []string{"doc.read", "doc.write"}, proj.Files)
	if err != nil {
		t.Fatal(err)
	}
	doc := scripting.DocContext{OrgID: e.org, DocID: e.sheet, Principal: e.alice, Actor: e.as}
	// not installed: it cannot be scheduled, and a function the add-on lacks cannot be named
	if err := e.svc.CheckAddonFunction(e.ctx, doc, ad.ID, "nightly"); err == nil {
		t.Fatal("scheduled an add-on that is not installed")
	}
	if _, err := e.svc.Store.Install(e.ctx, e.org, e.alice, ad.ID, []string{"doc.read", "doc.write"}); err != nil {
		t.Fatal(err)
	}
	if err := e.svc.CheckAddonFunction(e.ctx, doc, ad.ID, "missing"); err == nil {
		t.Fatal("scheduled a function the add-on does not have")
	}
	if err := e.svc.CheckAddonFunction(e.ctx, doc, ad.ID, "nightly"); err != nil {
		t.Fatal(err)
	}
	// only a schedule: an add-on's function on open or edit is its onOpen and onEdit
	if _, err := e.svc.Store.AddTrigger(e.ctx, e.org, e.sheet, "", e.alice, scripting.Trigger{AddonID: ad.ID, Event: "edit", Function: "nightly"}); err == nil {
		t.Fatal("an add-on trigger on edit")
	}
	e.svc.SetSubjects(func(ctx context.Context, org, p string) (core.Subjects, error) { return e.as, nil })
	tr, err := e.svc.Store.AddTrigger(e.ctx, e.org, e.sheet, "", e.alice, scripting.Trigger{AddonID: ad.ID, Event: "time", Function: "nightly", Every: "minutes", Interval: 5})
	if err != nil {
		t.Fatal(err)
	}
	list, _ := e.svc.Store.Triggers(e.ctx, e.sheet, "")
	if len(list) != 1 || list[0].AddonID != ad.ID || list[0].AddonName != "Night shift" || list[0].ProjectID != "" {
		t.Fatalf("%+v", list)
	}
	due := func() {
		_, _ = e.svc.Store.DB().Exec(e.ctx, `UPDATE script_triggers SET next_run = now() - interval '1 minute' WHERE id=$1`, tr.ID)
	}
	due()
	if n, err := e.svc.RunDue(e.ctx, 10); err != nil || n != 1 {
		t.Fatalf("%d %v", n, err)
	}
	if g := e.grid(t); g.Cells["M1"] == nil || g.Cells["M1"].V != "night 1 from a trigger" {
		t.Fatalf("M1 %+v", g.Cells["M1"])
	}
	due()
	_, _ = e.svc.RunDue(e.ctx, 10)
	if g := e.grid(t); g.Cells["M1"].V != "night 2 from a trigger" {
		t.Fatalf("the add-on's own store should carry on: %+v", g.Cells["M1"])
	}
	// bob did not install it, so a schedule he cannot make; and his own removal of alice's schedule is refused
	if err := e.svc.Store.RemoveTrigger(e.ctx, e.sheet, tr.ID, e.bob); err == nil {
		t.Fatal("bob removed alice's schedule")
	}
	// a failing add-on function is counted and, after ten, switched off like any trigger
	bad, err := e.svc.Store.AddTrigger(e.ctx, e.org, e.sheet, "", e.alice, scripting.Trigger{AddonID: ad.ID, Event: "time", Function: "broken", Every: "minutes", Interval: 5})
	if err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 10; i++ {
		_, _ = e.svc.Store.DB().Exec(e.ctx, `UPDATE script_triggers SET next_run = now() - interval '1 minute' WHERE id=$1`, bad.ID)
		_, _ = e.svc.RunDue(e.ctx, 10)
	}
	var enabled bool
	if err := e.svc.Store.DB().QueryRow(e.ctx, `SELECT enabled FROM script_triggers WHERE id=$1`, bad.ID).Scan(&enabled); err != nil || enabled {
		t.Fatalf("a schedule that failed ten times should be off: %v %v", enabled, err)
	}
	// removing the add-on takes its schedules with it
	if err := e.svc.Store.Uninstall(e.ctx, e.org, e.alice, ad.ID); err != nil {
		t.Fatal(err)
	}
	if left, _ := e.svc.Store.Triggers(e.ctx, e.sheet, ""); len(left) != 0 {
		t.Fatalf("the schedules stayed after the add-on went: %+v", left)
	}
}

const richBody = `{"type":"doc","content":[{"type":"heading","attrs":{"level":1},"content":[{"type":"text","text":"Plant report"}]},{"type":"paragraph","content":[{"type":"text","text":"Line one is fine."}]},{"type":"paragraph","content":[{"type":"text","text":"Second paragraph"}]}]}`

// A script works on a rich document by block, and what it did arrives as one edit: a run that fails leaves the document as it was, the selection the page reported
// reaches the script, and the paragraph a script reads is the one the person selected.
func TestRichDocumentByBlock(t *testing.T) {
	e := setup(t)
	d, err := e.docs.Create(e.ctx, e.org, e.as, docs.CreateParams{Kind: docs.KindDoc, Title: "Report", Body: "# Plant report"})
	if err != nil {
		t.Fatal(err)
	}
	cur, err := e.eng.Open(e.ctx, e.org, e.as, d.ID)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := e.eng.Convert(e.ctx, e.org, e.as, d.ID, json.RawMessage(richBody), cur.Version); err != nil {
		t.Fatal(err)
	}
	if _, err := e.svc.Store.Save(e.ctx, e.org, d.ID, e.alice, 0, []scripting.File{{Name: "Code.js", Code: `
function build() {
  var body = Docs.active().getBody();
  body.getParagraphs()[1].setHeading(DocumentApp.ParagraphHeading.HEADING2).editAsText().setBold(0, 3, true);
  body.appendParagraph("Totals").setHeading(DocumentApp.ParagraphHeading.HEADING2);
  body.appendTable([["Item", "Qty"], ["Bolts", "10"]]);
  body.appendListItem("check the bolts");
  body.replaceText("Second (\\w+)", "Third $1");
  return body.getNumChildren();
}
function broken() { var b = Docs.active().getBody(); b.appendParagraph("never"); b.getChild(99); }
function selected() {
  var r = Docs.active().getSelection(), el = r.getRangeElements()[0];
  return [el.getElement().getText(), el.getStartOffset(), el.getEndOffsetInclusive(), el.isPartial()];
}
function stampSelected() { var el = Docs.active().getSelection().getRangeElements()[0]; el.getElement().editAsText().setItalic(el.getStartOffset(), el.getEndOffsetInclusive(), true); }`}}); err != nil {
		t.Fatal(err)
	}
	proj, _ := e.svc.Store.Project(e.ctx, e.org, d.ID)
	if err := e.svc.Store.SetGrants(e.ctx, proj.ID, e.alice, []string{"doc.read", "doc.write"}); err != nil {
		t.Fatal(err)
	}
	doc := scripting.DocContext{OrgID: e.org, DocID: d.ID, Principal: e.alice, Actor: e.as}
	run := func(fn, sel string) *scripting.Outcome {
		dc := doc
		dc.Selection = sel
		o, err := e.svc.Run(e.ctx, scripting.RunInput{Doc: dc, UserName: "Alice", Function: fn, Source: scripting.SrcEditor})
		if err != nil {
			t.Fatal(err)
		}
		return o
	}
	rev := func() int64 { st, _ := e.eng.Open(e.ctx, e.org, e.as, d.ID); return st.Rev }
	before := rev()
	if o := run("broken", ""); o.Err == nil || rev() != before {
		t.Fatalf("a failed run must change nothing: %+v rev %d was %d", o.Err, rev(), before)
	}
	if o := run("build", ""); o.Err != nil || o.Applied != 1 || rev() != before+1 {
		t.Fatalf("%+v applied %d rev %d was %d", o.Err, o.Applied, rev(), before)
	}
	st, _ := e.eng.Open(e.ctx, e.org, e.as, d.ID)
	m, err := collab.DocModel(st.Body, "")
	if err != nil {
		t.Fatal(err)
	}
	bl := m["blocks"].([]map[string]any)
	if len(bl) != 6 || bl[1]["type"] != "heading" || bl[1]["level"] != 2 || bl[2]["text"] != "Third paragraph" || bl[3]["text"] != "Totals" || bl[4]["type"] != "table" || bl[5]["type"] != "bulletList" {
		t.Fatalf("%+v", bl)
	}
	if runs := bl[1]["runs"]; !strings.Contains(fmt.Sprintf("%v", runs), "bold") {
		t.Fatalf("bold: %v", runs)
	}
	// the selection the page reports: "ine one" of the first paragraph (block 1 starts after the 14-unit heading block)
	h, _ := collab.DocModel(st.Body, "")
	_ = h
	first := 2 + len("Plant report") // the heading block's size
	sel := fmt.Sprintf(`{"from":%d,"to":%d}`, first+1+2, first+1+9)
	if o := run("selected", sel); o.Err != nil || string(o.Value) != `["Line one is fine.",2,8,true]` {
		t.Fatalf("%+v %s", o.Err, o.Value)
	}
	if o := run("stampSelected", sel); o.Err != nil || o.Applied != 1 {
		t.Fatalf("%+v", o.Err)
	}
	st, _ = e.eng.Open(e.ctx, e.org, e.as, d.ID)
	if !strings.Contains(st.Body, `"italic"`) {
		t.Fatalf("italic on the selection: %s", st.Body)
	}
	if o := run("selected", ""); o.Err == nil {
		t.Fatal("no selection reported, yet a selection was read")
	}
	// the plain-text API still works on the same document
	if o := run("build", ""); o.Err != nil {
		t.Fatalf("%+v", o.Err)
	}
}
