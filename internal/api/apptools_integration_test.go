package api_test

// Archive and restore, comments, time, assigning and sites as connector tools,
// against a real Postgres. Every kind is archived, shown to be gone from the
// normal read, listed in the archive, restored, and refused to somebody without
// rights, and a second archive is a clean not-found.

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/Embernet-ai/hearth/internal/agents"
	"github.com/Embernet-ai/hearth/internal/calendar"
	"github.com/Embernet-ai/hearth/internal/calls"
	"github.com/Embernet-ai/hearth/internal/channels"
	"github.com/Embernet-ai/hearth/internal/docs"
	"github.com/Embernet-ai/hearth/internal/maint"
	"github.com/Embernet-ai/hearth/internal/plant"
)

type toolFx struct {
	*crmFx
	maint *maint.Service
	calls *calls.Service
	t     *testing.T
	tools agents.ToolSet
}

func (f *toolFx) caller(principal string) *agents.Caller {
	subj, err := f.az.SubjectsFor(context.Background(), f.org, principal)
	if err != nil {
		f.t.Fatal(err)
	}
	return &agents.Caller{OrgID: f.org, AgentID: principal, AgentName: "test", Scopes: []string{agents.ScopeRead, agents.ScopeWrite}, Subjects: subj}
}

func (f *toolFx) call(c *agents.Caller, name string, args map[string]any) (string, bool) {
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

func (f *toolFx) ok(c *agents.Caller, name string, args map[string]any) string {
	f.t.Helper()
	out, isErr := f.call(c, name, args)
	if isErr {
		f.t.Fatalf("%s %v: %s", name, args, out)
	}
	return out
}

func (f *toolFx) refused(c *agents.Caller, name string, args map[string]any) string {
	f.t.Helper()
	out, isErr := f.call(c, name, args)
	if !isErr {
		f.t.Fatalf("%s %v should have been refused, got %s", name, args, out)
	}
	return out
}

func toolSetup(t *testing.T) *toolFx {
	f := crmSetup(t)
	f.svc.WithComments(channels.New(f.pools.Web, f.az))
	f.svc.WithCalendar(calendar.New(f.pools.Web))
	msvc := maint.New(f.pools.Web, f.az, f.docs)
	f.svc.WithMaint(msvc)
	f.svc.WithCalls(calls.New(f.pools.Web, f.az, nil))
	t.Cleanup(func() {
		for _, q := range []string{`DELETE FROM messages WHERE org_id=$1`, `DELETE FROM company_sites WHERE org_id=$1`, `DELETE FROM calendar_events WHERE org_id=$1`, `DELETE FROM calls WHERE org_id=$1`, `DELETE FROM pm_schedules WHERE org_id=$1`} {
			_, _ = f.pools.Web.Exec(context.Background(), q, f.org)
		}
	})
	return &toolFx{crmFx: f, t: t, tools: f.svc.AppTools(), maint: msvc, calls: calls.New(f.pools.Web, f.az, nil)}
}

func TestWriteToolsAreOfferedOnlyToACallerWhoseWritesLand(t *testing.T) {
	f := toolSetup(t)
	names := func(write bool) map[string]bool {
		m := map[string]bool{}
		for _, x := range f.tools.Tools(f.caller(f.alice), write) {
			m[x.Name] = true
		}
		return m
	}
	ro, rw := names(false), names(true)
	for _, n := range []string{"archive", "restore", "assign", "add_comment", "edit_comment", "log_time", "crm_create_site", "crm_update_site"} {
		if ro[n] || !rw[n] {
			t.Errorf("%s: read-only offered %v, write offered %v", n, ro[n], rw[n])
		}
	}
	for _, n := range []string{"list_archived", "list_comments", "list_time", "list_attachments", "crm_list_sites"} {
		if !ro[n] || !rw[n] {
			t.Errorf("%s should be offered to both", n)
		}
	}
	if r, ok := f.tools.Call(context.Background(), f.caller(f.alice), "archive", map[string]any{"type": "document", "id": "x"}, false); !ok || !r.IsError {
		t.Errorf("archive without write rights: %v %v", r, ok)
	}
}

func TestArchiveAndRestoreADocument(t *testing.T) {
	f := toolSetup(t)
	ctx := context.Background()
	alice, bob := f.caller(f.alice), f.caller(f.bob)
	d, err := f.docs.Create(ctx, f.org, f.subj(t, f.alice), docs.CreateParams{Kind: docs.KindTask, Title: "Fix belt " + f.org[:6]})
	if err != nil {
		t.Fatal(err)
	}
	args := map[string]any{"type": "document", "id": d.ID}

	// Bob holds no grant: the same refusal as the page's, and nothing changed.
	f.refused(bob, "archive", args)
	if _, err := f.docs.Get(ctx, f.org, f.subj(t, f.alice), d.ID); err != nil {
		t.Fatalf("a refused archive removed it: %v", err)
	}

	out := f.ok(alice, "archive", args)
	if !strings.Contains(out, "archived, not lost") {
		t.Errorf("the answer should say it is archived and restorable: %s", out)
	}
	if _, err := f.docs.Get(ctx, f.org, f.subj(t, f.alice), d.ID); err == nil {
		t.Error("an archived document still reads")
	}
	if got := f.ok(alice, "list_archived", map[string]any{"type": "document"}); !strings.Contains(got, d.ID) {
		t.Errorf("the archive does not list it: %s", got)
	}
	if got := f.ok(bob, "list_archived", map[string]any{"type": "document"}); strings.Contains(got, d.ID) {
		t.Errorf("somebody without rights saw it in the archive: %s", got)
	}
	f.refused(alice, "archive", args) // a second archive is a clean not-found
	f.refused(bob, "restore", args)
	f.ok(alice, "restore", args)
	if _, err := f.docs.Get(ctx, f.org, f.subj(t, f.alice), d.ID); err != nil {
		t.Errorf("a restored document does not read: %v", err)
	}
	f.refused(alice, "restore", args) // not archived any more

	var action string
	if err := f.pools.Web.QueryRow(ctx, `SELECT string_agg(action, ',' ORDER BY at) FROM audit_log WHERE org_id=$1 AND entity_id=$2`, f.org, d.ID).Scan(&action); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(action, "document.delete") || !strings.Contains(action, "document.restore") {
		t.Errorf("the audit trail: %q", action)
	}
}

func TestArchiveAndRestoreTheCRM(t *testing.T) {
	f := toolSetup(t)
	alice, carol := f.caller(f.alice), f.caller(f.carol)
	id := func(out string) string {
		var m map[string]any
		_ = json.Unmarshal([]byte(out), &m)
		s, _ := m["id"].(string)
		return s
	}
	crmTools := f.svc.CRMTools()
	create := func(name string, args map[string]any) string {
		r, _ := crmTools.Call(context.Background(), alice, name, args, true)
		if r.IsError {
			t.Fatalf("%s: %s", name, r.Content[0].Text)
		}
		return id(r.Content[0].Text)
	}
	company := create("crm_create_company", map[string]any{"name": "Acme " + f.org[:6], "domain": f.org[:6] + ".example"})
	contact := create("crm_create_contact", map[string]any{"name": "Dana", "email": "d@" + f.org[:6] + ".example", "company_id": company})
	deal := create("crm_create_deal", map[string]any{"name": "Line", "company_id": company})
	note := create("crm_add_activity", map[string]any{"kind": "note", "title": "chat", "targets": []map[string]any{{"type": "company", "id": company}}})
	site := strings.TrimSuffix(strings.TrimPrefix(f.ok(alice, "crm_create_site", map[string]any{"company_id": company, "name": "Plant 1"}), "Added site Plant 1, id "), ".")

	reads := func(kind, id string) bool {
		var q string
		switch kind {
		case "company":
			q = `SELECT count(*) FROM companies WHERE id=$1 AND deleted_at IS NULL`
		case "contact":
			q = `SELECT count(*) FROM contacts WHERE id=$1 AND deleted_at IS NULL`
		case "deal":
			q = `SELECT count(*) FROM deals WHERE id=$1 AND deleted_at IS NULL`
		case "activity":
			q = `SELECT count(*) FROM crm_activities WHERE id=$1 AND deleted_at IS NULL`
		case "site":
			q = `SELECT count(*) FROM company_sites WHERE id=$1 AND deleted_at IS NULL`
		}
		var n int
		if err := f.pools.Web.QueryRow(context.Background(), q, id).Scan(&n); err != nil {
			t.Fatal(err)
		}
		return n == 1
	}
	// Everything but the company first, so the company's own archive is tested last.
	for _, c := range []struct{ typ, id string }{{"contact", contact}, {"deal", deal}, {"activity", note}, {"site", site}, {"company", company}} {
		args := map[string]any{"type": c.typ, "id": c.id, "company_id": company}
		f.refused(carol, "archive", args)
		if !reads(c.typ, c.id) {
			t.Fatalf("%s: a refused archive removed it", c.typ)
		}
		out := f.ok(alice, "archive", args)
		if !strings.Contains(out, "archived, not lost") || reads(c.typ, c.id) {
			t.Errorf("%s: archive: %s, still reads %v", c.typ, out, reads(c.typ, c.id))
		}
		if got := f.ok(alice, "list_archived", map[string]any{"type": c.typ}); !strings.Contains(got, c.id) {
			t.Errorf("%s: not in the archive list: %s", c.typ, got)
		}
		f.refused(alice, "archive", args)
		f.refused(carol, "restore", args)
		f.ok(alice, "restore", args)
		if !reads(c.typ, c.id) {
			t.Errorf("%s: restore did not bring it back", c.typ)
		}
		f.refused(alice, "restore", args)
	}

	// A company archived with a person at it takes them off it and puts them back.
	f.ok(alice, "archive", map[string]any{"type": "company", "id": company})
	var at *string
	_ = f.pools.Web.QueryRow(context.Background(), `SELECT company_id::text FROM contacts WHERE id=$1`, contact).Scan(&at)
	if at != nil {
		t.Errorf("the person is still at an archived company: %v", *at)
	}
	f.ok(alice, "restore", map[string]any{"type": "company", "id": company})
	_ = f.pools.Web.QueryRow(context.Background(), `SELECT company_id::text FROM contacts WHERE id=$1`, contact).Scan(&at)
	if at == nil || *at != company {
		t.Errorf("restoring the company did not put its person back: %v", at)
	}
	var actions string
	_ = f.pools.Web.QueryRow(context.Background(), `SELECT string_agg(DISTINCT action, ',') FROM audit_log WHERE org_id=$1`, f.org).Scan(&actions)
	if !strings.Contains(actions, "crm.archive") || !strings.Contains(actions, "crm.restore") {
		t.Errorf("the audit trail: %q", actions)
	}
}

func TestCommentsAssignAndTimeTools(t *testing.T) {
	f := toolSetup(t)
	ctx := context.Background()
	alice, bob := f.caller(f.alice), f.caller(f.bob)
	d, err := f.docs.Create(ctx, f.org, f.subj(t, f.alice), docs.CreateParams{Kind: docs.KindTask, Title: "Tools " + f.org[:6], Task: &docs.TaskFields{Status: docs.StatusTodo}})
	if err != nil {
		t.Fatal(err)
	}

	// Comments: bob has no grant, so he can neither read nor write the thread.
	f.refused(bob, "add_comment", map[string]any{"id": d.ID, "body": "hi"})
	out := f.ok(alice, "add_comment", map[string]any{"id": d.ID, "body": "the belt is slipping"})
	cid := strings.TrimSuffix(strings.TrimPrefix(out, "Commented, id "), ".")
	if got := f.ok(alice, "list_comments", map[string]any{"id": d.ID}); !strings.Contains(got, "belt is slipping") {
		t.Errorf("list_comments: %s", got)
	}
	f.ok(alice, "edit_comment", map[string]any{"id": cid, "body": "the belt is slipping badly"})
	f.refused(bob, "archive", map[string]any{"type": "comment", "id": cid})
	f.ok(alice, "archive", map[string]any{"type": "comment", "id": cid})
	if got := f.ok(alice, "list_comments", map[string]any{"id": d.ID}); strings.Contains(got, "slipping") {
		t.Errorf("an archived comment still lists: %s", got)
	}
	// The page's own contract for a comment is idempotent: a second archive is a no-op, not an error.
	f.ok(alice, "archive", map[string]any{"type": "comment", "id": cid})
	f.ok(alice, "restore", map[string]any{"type": "comment", "id": cid})
	if got := f.ok(alice, "list_comments", map[string]any{"id": d.ID}); !strings.Contains(got, "slipping badly") {
		t.Errorf("a restored comment does not list: %s", got)
	}

	// Assigning: the owner may, somebody with no rights may not.
	f.refused(bob, "assign", map[string]any{"id": d.ID, "assignees": []string{f.bob}})
	// Alice names herself too: a task handed only to Bob would leave her sight, because a person who is not an admin sees only
	// the tasks assigned to them.
	f.ok(alice, "assign", map[string]any{"id": d.ID, "assignees": []string{f.bob, f.alice}})
	var primary *string
	if err := f.pools.Web.QueryRow(ctx, `SELECT assignee_id::text FROM task_fields WHERE document_id=$1`, d.ID).Scan(&primary); err != nil {
		t.Fatal(err)
	}
	if primary == nil || *primary != f.bob {
		t.Errorf("the primary assignee after assign: %v", primary)
	}
	f.ok(alice, "assign", map[string]any{"id": d.ID, "assignees": []string{}})
	primary = nil
	if err := f.pools.Web.QueryRow(ctx, `SELECT assignee_id::text FROM task_fields WHERE document_id=$1`, d.ID).Scan(&primary); err != nil {
		t.Fatal(err)
	}
	if primary != nil {
		t.Errorf("the primary assignee after unassign: %v", *primary)
	}
}

func TestTimeAndSiteTools(t *testing.T) {
	f := toolSetup(t)
	alice, carol := f.caller(f.alice), f.caller(f.carol)

	out := f.ok(alice, "log_time", map[string]any{"minutes": 25, "note": "belt " + f.org[:6]})
	if !strings.Contains(out, "entry ") {
		t.Fatalf("log_time: %s", out)
	}
	entry := strings.TrimSuffix(strings.Split(strings.Split(out, "entry ")[1], ",")[0], ".")
	entry = strings.Fields(entry)[0]
	entry = strings.TrimSuffix(entry, ".")
	if got := f.ok(alice, "list_time", map[string]any{}); !strings.Contains(got, entry) {
		t.Errorf("list_time does not show the entry: %s", got)
	}
	f.refused(alice, "log_time", map[string]any{"minutes": 5, "date": "yesterday"})
	// Another person cannot archive it.
	f.refused(carol, "archive", map[string]any{"type": "time_entry", "id": entry})
	f.ok(alice, "archive", map[string]any{"type": "time_entry", "id": entry})
	if got := f.ok(alice, "list_time", map[string]any{}); strings.Contains(got, entry) {
		t.Errorf("an archived entry still lists: %s", got)
	}
	if got := f.ok(alice, "list_archived", map[string]any{"type": "time_entry"}); !strings.Contains(got, entry) {
		t.Errorf("the archive does not list the entry: %s", got)
	}
	f.ok(alice, "restore", map[string]any{"type": "time_entry", "id": entry})
	if got := f.ok(alice, "list_time", map[string]any{}); !strings.Contains(got, entry) {
		t.Errorf("a restored entry does not list: %s", got)
	}

	// Sites: create, a duplicate name refused, update, list; carol sees none of it.
	crmTools := f.svc.CRMTools()
	r, _ := crmTools.Call(context.Background(), alice, "crm_create_company", map[string]any{"name": "Sited " + f.org[:6]}, true)
	var co map[string]any
	_ = json.Unmarshal([]byte(r.Content[0].Text), &co)
	company := co["id"].(string)
	made := f.ok(alice, "crm_create_site", map[string]any{"company_id": company, "name": "North plant", "city": "Dayton"})
	site := strings.TrimSuffix(strings.TrimPrefix(made, "Added site North plant, id "), ".")
	f.refused(alice, "crm_create_site", map[string]any{"company_id": company, "name": "north plant"})
	f.refused(carol, "crm_create_site", map[string]any{"company_id": company, "name": "Spy"})
	f.ok(alice, "crm_update_site", map[string]any{"company_id": company, "id": site, "equipment_notes": "two drives"})
	got := f.ok(alice, "crm_list_sites", map[string]any{"company_id": company})
	if !strings.Contains(got, "North plant") || !strings.Contains(got, "Dayton") {
		t.Errorf("crm_list_sites: %s", got)
	}
	f.refused(carol, "crm_list_sites", map[string]any{"company_id": company})
	var notes string
	_ = f.pools.Web.QueryRow(context.Background(), `SELECT equipment_notes FROM company_sites WHERE id=$1`, site).Scan(&notes)
	if notes != "two drives" {
		t.Errorf("update kept %q", notes)
	}
}

func TestCalendarTools(t *testing.T) {
	f := toolSetup(t)
	alice, bob := f.caller(f.alice), f.caller(f.bob)
	title := "Shutdown " + f.org[:6]
	out := f.ok(alice, "calendar_create", map[string]any{"title": title, "starts": "2031-03-04T09:00", "ends": "2031-03-04T11:00"})
	id := strings.TrimSuffix(strings.TrimPrefix(out, "Added event "+title+", id "), ".")
	list := func(c *agents.Caller) string {
		return f.ok(c, "calendar_list", map[string]any{"from": "2031-03-01", "to": "2031-03-31"})
	}
	if got := list(alice); !strings.Contains(got, id) {
		t.Fatalf("calendar_list does not show the new event: %s", got)
	}
	f.refused(alice, "calendar_create", map[string]any{"title": "", "starts": "2031-03-04"})
	f.refused(alice, "calendar_create", map[string]any{"title": "x", "starts": "next tuesday"})
	// Somebody else's personal event is theirs alone.
	f.refused(bob, "archive", map[string]any{"type": "event", "id": id})
	f.ok(alice, "archive", map[string]any{"type": "event", "id": id})
	if got := list(alice); strings.Contains(got, id) {
		t.Errorf("an archived event is still on the calendar: %s", got)
	}
	if got := f.ok(alice, "list_archived", map[string]any{"type": "event"}); !strings.Contains(got, id) {
		t.Errorf("the archive does not list the event: %s", got)
	}
	if got := f.ok(bob, "list_archived", map[string]any{"type": "event"}); strings.Contains(got, id) {
		t.Errorf("somebody else saw the archived event: %s", got)
	}
	f.refused(alice, "archive", map[string]any{"type": "event", "id": id})
	f.refused(bob, "restore", map[string]any{"type": "event", "id": id})
	f.ok(alice, "restore", map[string]any{"type": "event", "id": id})
	if got := list(alice); !strings.Contains(got, id) {
		t.Errorf("a restored event is not back: %s", got)
	}
	f.refused(alice, "restore", map[string]any{"type": "event", "id": id})
	var n int
	_ = f.pools.Web.QueryRow(context.Background(), `SELECT count(*) FROM calendar_events WHERE id=$1`, id).Scan(&n)
	if n != 1 {
		t.Errorf("the event row count is %d", n)
	}
}

func TestArchiveAndRestoreAScheduleAndACall(t *testing.T) {
	f := toolSetup(t)
	ctx := context.Background()
	alice, bob := f.caller(f.alice), f.caller(f.bob)
	asset, err := f.docs.Create(ctx, f.org, f.subj(t, f.alice), docs.CreateParams{Kind: docs.KindAsset, Title: "Pump " + f.org[:6]})
	if err != nil {
		t.Fatal(err)
	}
	days := 30
	sch, err := f.maint.Save(ctx, f.org, f.subj(t, f.alice), maint.Schedule{AssetID: asset.ID, Name: "Greasing", EveryDays: &days})
	if err != nil {
		t.Fatal(err)
	}
	live := func() int {
		rows, err := f.maint.List(ctx, f.org, f.subj(t, f.alice))
		if err != nil {
			t.Fatal(err)
		}
		return len(rows)
	}
	args := map[string]any{"type": "schedule", "id": sch.ID}
	f.refused(bob, "archive", args)
	if live() != 1 {
		t.Fatal("a refused archive removed the schedule")
	}
	f.ok(alice, "archive", args)
	if live() != 0 {
		t.Error("an archived schedule is still listed")
	}
	if got := f.ok(alice, "list_archived", map[string]any{"type": "schedule"}); !strings.Contains(got, sch.ID) {
		t.Errorf("not in the archive: %s", got)
	}
	if got := f.ok(bob, "list_archived", map[string]any{"type": "schedule"}); strings.Contains(got, sch.ID) {
		t.Errorf("somebody without rights saw it: %s", got)
	}
	f.refused(alice, "archive", args)
	f.refused(bob, "restore", args)
	f.ok(alice, "restore", args)
	if live() != 1 {
		t.Error("restore did not bring the schedule back")
	}
	f.refused(alice, "restore", args)

	call, err := f.calls.Log(ctx, f.org, f.subj(t, f.alice), calls.Call{Direction: calls.In, Number: "555-0100", EntityID: &asset.ID, Note: "belt " + f.org[:6]})
	if err != nil {
		t.Fatal(err)
	}
	cargs := map[string]any{"type": "call", "id": call.ID}
	f.refused(bob, "archive", cargs)
	f.ok(alice, "archive", cargs)
	if _, err := f.calls.Get(ctx, f.org, f.subj(t, f.alice), call.ID); err == nil {
		t.Error("an archived call still reads")
	}
	if got := f.ok(alice, "list_archived", map[string]any{"type": "call"}); !strings.Contains(got, call.ID) {
		t.Errorf("the call is not in the archive: %s", got)
	}
	f.refused(alice, "archive", cargs)
	f.refused(bob, "restore", cargs)
	f.ok(alice, "restore", cargs)
	if _, err := f.calls.Get(ctx, f.org, f.subj(t, f.alice), call.ID); err != nil {
		t.Errorf("a restored call does not read: %v", err)
	}
}

func TestServiceReportShowsOnlyWhatTheCallerMaySee(t *testing.T) {
	f := toolSetup(t)
	ctx := context.Background()
	alice, bob := f.caller(f.alice), f.caller(f.bob)
	title := "Belt swap " + f.org[:6]
	if _, err := f.pools.Web.Exec(ctx, `INSERT INTO capability_grants (org_id, principal_id, capability, granted_by) VALUES ($1,$2,'super_admin',$2)`, f.org, f.alice); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		_, _ = f.pools.Web.Exec(context.Background(), `DELETE FROM capability_grants WHERE org_id=$1`, f.org)
	})
	sp, err := plant.New(f.pools.Web, f.az).CreateSpace(ctx, f.org, f.subj(t, f.alice), "Press line "+f.org[:6], "folder", nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _, _ = f.pools.Web.Exec(context.Background(), `DELETE FROM spaces WHERE org_id=$1`, f.org) })
	if _, err := f.docs.Create(ctx, f.org, f.subj(t, f.alice), docs.CreateParams{Kind: docs.KindWorkOrder, Title: title, SpaceID: &sp.ID, Task: &docs.TaskFields{Status: docs.StatusTodo}}); err != nil {
		t.Fatal(err)
	}
	// The report's days are office days (America/New_York), so today is the office's date. time.Now() in the runner's
	// own zone (UTC on CI) is a day ahead between 00:00 UTC and the office's midnight, and the report was empty.
	day := docs.ReportDay(time.Now())
	args := map[string]any{"department_id": sp.ID, "from": day, "to": day}
	if got := f.ok(alice, "service_report", args); !strings.Contains(got, title) {
		t.Errorf("the report does not show the work order: %s", got)
	}
	if got := f.ok(bob, "service_report", args); strings.Contains(got, title) {
		t.Errorf("somebody without rights saw it in the report: %s", got)
	}
	f.refused(alice, "service_report", map[string]any{"department_id": sp.ID, "from": "yesterday", "to": day})
}

func TestFormsMarketingAndSocialAreRefusedCleanlyWhenNotSetUp(t *testing.T) {
	f := toolSetup(t)
	alice := f.caller(f.alice)
	for _, typ := range []string{"form", "post", "email", "campaign", "segment", "marketing_contact"} {
		if out := f.refused(alice, "archive", map[string]any{"type": typ, "id": "1"}); !strings.Contains(out, "not set up") {
			t.Errorf("%s: %s", typ, out)
		}
		if out := f.refused(alice, "list_archived", map[string]any{"type": typ}); !strings.Contains(out, "not set up") {
			t.Errorf("list %s: %s", typ, out)
		}
	}
}

func TestCreatePurchaseOrderNeedsASupplierAndNamesTheChoices(t *testing.T) {
	f := toolSetup(t)
	ctx := context.Background()
	alice := f.caller(f.alice)
	crmTools := f.svc.CRMTools()
	mk := func(name, kind string) string {
		r, _ := crmTools.Call(ctx, alice, "crm_create_company", map[string]any{"name": name, "kind": kind}, true)
		var m map[string]any
		_ = json.Unmarshal([]byte(r.Content[0].Text), &m)
		id, _ := m["id"].(string)
		return id
	}
	vendor, customer := mk("Grainger "+f.org[:6], "vendor"), mk("Acme Buyer "+f.org[:6], "customer")
	_ = customer

	out := f.refused(alice, "create_purchase_order", map[string]any{"title": "Belts", "supplier": "Nobody Inc"})
	if !strings.Contains(out, "no supplier \"Nobody Inc\"") || !strings.Contains(out, "Grainger "+f.org[:6]) {
		t.Errorf("the refusal should name the choices: %s", out)
	}
	if strings.Contains(out, "Acme Buyer") {
		t.Errorf("a customer was offered as a supplier: %s", out)
	}
	f.refused(alice, "create_purchase_order", map[string]any{"title": "Belts", "supplier": "Acme Buyer " + f.org[:6]})
	f.refused(alice, "create_purchase_order", map[string]any{"title": "Belts", "supplier": "Grainger", "due_date": "soon"})

	for _, who := range []string{"grainger " + f.org[:6], vendor} { // by name, ignoring case, and by id
		got := f.ok(alice, "create_purchase_order", map[string]any{"title": "Belts for " + who[:4], "supplier": who, "due_date": "2031-06-01"})
		id := strings.TrimSuffix(got[strings.LastIndex(got, "id ")+3:], ".")
		var linked string
		if err := f.pools.Web.QueryRow(ctx, `SELECT to_id::text FROM entity_links WHERE from_id=$1 AND to_type='company' AND kind='concerns'`, id).Scan(&linked); err != nil {
			t.Fatalf("the supplier is not linked to the order: %v", err)
		}
		_ = linked
	}
	// somebody who cannot see the supplier is told there is none
	carol := f.caller(f.carol)
	if out := f.refused(carol, "create_purchase_order", map[string]any{"title": "Belts", "supplier": vendor}); !strings.Contains(out, "no supplier") {
		t.Errorf("an outsider: %s", out)
	}
}
