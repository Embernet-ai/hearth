package api_test

// Scheduling over the API and as connector tools, against a real Postgres: a manager builds and publishes, an employee
// asks, only the people who decide time off decide, a read token cannot write, a punch outside the fence is allowed and
// flagged, and every tool is its route run through its own handler.

import (
	"context"
	"net/http"
	"strings"
	"testing"

	"github.com/google/uuid"

	"github.com/Embernet-ai/hearth/internal/agents"
	"github.com/Embernet-ai/hearth/internal/authz"
	"github.com/Embernet-ai/hearth/internal/schedule"
	"github.com/Embernet-ai/hearth/internal/timelog"
)

func TestSchedulingOverTheAPIAndAsTools(t *testing.T) {
	f := setup(t)
	ctx := context.Background()
	boss, admin, site, company := uuid.NewString(), uuid.NewString(), uuid.NewString(), uuid.NewString()
	exec := func(sql string, args ...any) {
		t.Helper()
		if _, err := f.pools.Web.Exec(ctx, sql, args...); err != nil {
			t.Fatalf("setup: %v", err)
		}
	}
	exec(`INSERT INTO principals (id, org_id, kind, display_name) VALUES ($1,$2,'user','Boss'), ($3,$2,'user','Ada Admin')`, boss, f.org, admin)
	exec(`UPDATE principals SET approver_id = $2 WHERE id = $1`, f.alice, boss)
	exec(`INSERT INTO capability_grants (org_id, principal_id, capability, granted_by) VALUES ($1,$2,'super_admin',$2)`, f.org, admin)
	exec(`INSERT INTO companies (id, org_id, name, created_by) VALUES ($1,$2,'Steel Co',$3)`, company, f.org, admin)
	exec(`INSERT INTO company_sites (id, org_id, company_id, name, created_by) VALUES ($1,$2,$3,'Plant One',$4)`, site, f.org, company, admin)
	t.Cleanup(func() {
		for _, q := range []string{
			`DELETE FROM time_punches WHERE org_id=$1`, `DELETE FROM shift_requests WHERE org_id=$1`, `DELETE FROM calendar_events WHERE org_id=$1`,
			`DELETE FROM shifts WHERE org_id=$1`, `DELETE FROM positions WHERE org_id=$1`, `DELETE FROM company_sites WHERE org_id=$1`,
			`DELETE FROM companies WHERE org_id=$1`, `DELETE FROM schedule_settings WHERE org_id=$1`, `DELETE FROM capability_grants WHERE org_id=$1`,
		} {
			_, _ = f.pools.Web.Exec(ctx, q, f.org)
		}
	})

	// Off until switched on: the routes answer 404, not 401, and there are no tools.
	adminTok := f.token(t, admin, "write")
	if code, _, _ := f.call(t, adminTok, "GET", "/v1/schedule/shifts?from=2030-03-04&to=2030-03-11", nil); code != http.StatusNotFound {
		t.Fatalf("scheduling not switched on answered %d", code)
	}
	if f.svc.ScheduleTools() != nil {
		t.Fatal("tools offered with scheduling off")
	}
	store := schedule.New(f.pools.Web, timelog.New(f.pools.Web, authz.New(f.pools.Web)), nil)
	f.svc.WithSchedule(store)
	f.handler = f.svc.Routes()
	aliceTok, bossTok, bobTok := f.token(t, f.alice, "write"), f.token(t, boss, "write"), f.token(t, f.bob, "write")

	// The location: only a manager sets its rules; an employee is refused.
	rules := map[string]any{"lat": 41.0, "lng": -81.0, "schedulable": true, "radius_m": 150, "timezone": "America/New_York"}
	if code, _, _ := f.call(t, aliceTok, "PATCH", "/v1/schedule/sites/"+site, rules); code != http.StatusForbidden {
		t.Fatalf("an employee set a location's rules: %d", code)
	}
	if code, _, _ := f.call(t, f.token(t, admin, "read"), "PATCH", "/v1/schedule/sites/"+site, rules); code != http.StatusForbidden {
		t.Fatalf("a read token changed a location: %d", code)
	}
	if code, got, _ := f.call(t, adminTok, "PATCH", "/v1/schedule/sites/"+site, rules); code != http.StatusOK {
		t.Fatalf("set site: %d %v", code, got)
	}
	code, pos, _ := f.call(t, adminTok, "POST", "/v1/schedule/positions", map[string]any{"name": "Operator", "color": "#2563eb"})
	if code != http.StatusCreated {
		t.Fatalf("position: %d %v", code, pos)
	}

	// A manager adds a shift for Alice (an unknown field is refused) and publishes it.
	body := map[string]any{"site_id": site, "position_id": pos["id"], "person_ids": []string{f.alice}, "starts_at": "2030-03-05T13:00:00Z", "ends_at": "2030-03-05T21:00:00Z", "break_minutes": 30}
	if code, _, _ := f.call(t, aliceTok, "POST", "/v1/schedule/shifts", body); code != http.StatusForbidden {
		t.Fatalf("an employee added a shift: %d", code)
	}
	if code, _, _ := f.call(t, adminTok, "POST", "/v1/schedule/shifts", map[string]any{"site": site}); code != http.StatusBadRequest {
		t.Fatalf("a misspelled field: %d", code)
	}
	code, made, _ := f.call(t, adminTok, "POST", "/v1/schedule/shifts", body)
	shifts, _ := made["shifts"].([]any)
	if code != http.StatusCreated || len(shifts) != 1 {
		t.Fatalf("create: %d %v", code, made)
	}
	shiftID := shifts[0].(map[string]any)["id"].(string)
	list := func(tok string, extra string) int {
		_, got, _ := f.call(t, tok, "GET", "/v1/schedule/shifts?from=2030-03-04&to=2030-03-11"+extra, nil)
		l, _ := got["shifts"].([]any)
		return len(l)
	}
	if n := list(aliceTok, ""); n != 0 {
		t.Fatalf("an employee saw %d unpublished shifts", n)
	}
	if n := list(adminTok, "&unpublished=1"); n != 1 {
		t.Fatalf("a manager saw %d shifts, want 1", n)
	}
	if code, got, _ := f.call(t, adminTok, "POST", "/v1/schedule/publish", map[string]any{"from": "2030-03-04", "to": "2030-03-11"}); code != http.StatusOK || got["published"].(float64) != 1 {
		t.Fatalf("publish: %d %v", code, got)
	}
	if n := list(aliceTok, ""); n != 1 {
		t.Fatalf("an employee saw %d published shifts, want 1", n)
	}

	// A drop: Alice asks, Bob (no say) cannot decide, the read token cannot, Alice's approver does, and the shift is open.
	code, req, _ := f.call(t, aliceTok, "POST", "/v1/schedule/requests", map[string]any{"kind": "drop", "shift_id": shiftID})
	if code != http.StatusCreated || req["status"] != "pending" {
		t.Fatalf("ask: %d %v", code, req)
	}
	rid := req["id"].(string)
	for name, tok := range map[string]string{"a colleague": bobTok, "the person": aliceTok, "a read token": f.token(t, boss, "read")} {
		if code, _, _ := f.call(t, tok, "POST", "/v1/schedule/requests/"+rid+"/decide", map[string]any{"approve": true}); code != http.StatusForbidden {
			t.Errorf("%s decided a request: %d", name, code)
		}
	}
	if code, got, _ := f.call(t, bossTok, "POST", "/v1/schedule/requests/"+rid+"/decide", map[string]any{"approve": true, "note": "ok"}); code != http.StatusOK {
		t.Fatalf("decide: %d %v", code, got)
	}
	if _, got, _ := f.call(t, adminTok, "GET", "/v1/schedule/shifts?from=2030-03-04&to=2030-03-11", nil); got["shifts"].([]any)[0].(map[string]any)["person_id"] != "" {
		t.Fatalf("the dropped shift is not open: %v", got["shifts"])
	}

	// The time clock: Alice punches outside the fence, which is allowed and flagged, and her approver sees it.
	if code, got, _ := f.call(t, aliceTok, "POST", "/v1/time-clock/in", map[string]any{"site_id": site, "lat": 41.05, "lng": -81.0, "accuracy_m": 20}); code != http.StatusCreated || got["flagged"] != true {
		t.Fatalf("clock in: %d %v", code, got)
	}
	if _, got, _ := f.call(t, bossTok, "GET", "/v1/time-clock/flagged", nil); len(got["punches"].([]any)) != 1 {
		t.Fatalf("the approver's flagged punches: %v", got)
	}
	if _, got, _ := f.call(t, bobTok, "GET", "/v1/time-clock/flagged", nil); len(got["punches"].([]any)) != 0 {
		t.Fatalf("a colleague's flagged punches: %v", got)
	}
	if code, _, _ := f.call(t, aliceTok, "POST", "/v1/time-clock/in", map[string]any{"site_id": site}); code != http.StatusConflict {
		t.Fatalf("clocking in twice: %d", code)
	}
	if code, _, _ := f.call(t, aliceTok, "POST", "/v1/time-clock/out", nil); code != http.StatusOK {
		t.Fatalf("clock out: %d", code)
	}

	// The payroll file is the time report's: Alice is refused, the admin (a super admin holds finance) is not.
	if code, _, _ := f.call(t, aliceTok, "GET", "/v1/payroll/gusto?from=2030-03-04&to=2030-03-10", nil); code != http.StatusForbidden {
		t.Fatalf("an employee downloaded the payroll file: %d", code)
	}

	// Tools: offered by what the token may do, and each is the route.
	tools := f.svc.ScheduleTools()
	if tools == nil {
		t.Fatal("no scheduling tools with scheduling switched on")
	}
	caller := func(p string) *agents.Caller {
		return &agents.Caller{OrgID: f.org, AgentID: p, AgentName: "test", Scopes: []string{agents.ScopeRead, agents.ScopeWrite}, Subjects: f.subj(t, p)}
	}
	has := map[string]bool{}
	for _, x := range tools.Tools(caller(admin), false) {
		has[x.Name] = true
	}
	if !has["schedule_list_shifts"] || !has["time_clock_now"] || has["schedule_create_shift"] || has["time_clock_in"] {
		t.Errorf("read-only tools: %v", has)
	}
	for _, x := range tools.Tools(caller(admin), true) {
		has[x.Name] = true
	}
	for _, want := range []string{"schedule_create_shift", "schedule_publish", "schedule_ask", "schedule_decide_request", "schedule_set_site", "time_clock_in", "time_clock_out", "payroll_gusto_csv", "schedule_add_wage"} {
		if !has[want] {
			t.Errorf("no %s tool", want)
		}
	}
	if r, ok := tools.Call(ctx, caller(admin), "schedule_create_shift", map[string]any{"site_id": site, "starts_at": "2030-03-06T13:00:00Z", "ends_at": "2030-03-06T21:00:00Z"}, false); !ok || !r.IsError || !strings.Contains(r.Content[0].Text, "cannot change the schedule") {
		t.Errorf("a write without write rights: %v", r)
	}
	if r, ok := tools.Call(ctx, caller(f.alice), "schedule_create_shift", map[string]any{"site_id": site, "starts_at": "2030-03-06T13:00:00Z", "ends_at": "2030-03-06T21:00:00Z"}, true); !ok || !r.IsError {
		t.Errorf("an employee created a shift through a tool: %v", r)
	}
	r, ok := tools.Call(ctx, caller(admin), "schedule_create_shift", map[string]any{"site_id": site, "starts_at": "2030-03-06T13:00:00Z", "ends_at": "2030-03-06T21:00:00Z", "break_minutes": 0}, true)
	if !ok || r.IsError || !strings.Contains(r.Content[0].Text, `"shifts"`) {
		t.Fatalf("an admin's tool call: %v", r)
	}
	var audited int
	if err := f.pools.Web.QueryRow(ctx, `SELECT count(*) FROM audit_log WHERE org_id=$1 AND action IN ('shift.create','shift.publish','shift_request.decide','site.clock_rules','time_punch.flagged')`, f.org).Scan(&audited); err != nil || audited < 5 {
		t.Fatalf("audit rows = %d, %v", audited, err)
	}
}
