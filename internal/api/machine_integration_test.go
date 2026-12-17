package api_test

// The Machine as connector tools and over the API, against a real Postgres: only an admin may use any of it, a post lands in
// the locked channel as the system and is audited, and more jobs are added and run with no code.

import (
	"context"
	"net/http"
	"strings"
	"testing"

	"github.com/google/uuid"

	"github.com/Embernet-ai/hearth/internal/agents"
	"github.com/Embernet-ai/hearth/internal/channels"
	"github.com/Embernet-ai/hearth/internal/machine"
)

func TestTheMachineToolsAreAdminOnlyPostAsTheSystemAndAreAudited(t *testing.T) {
	f := setup(t)
	ctx := context.Background()
	admin := uuid.NewString()
	exec := func(sql string, args ...any) {
		t.Helper()
		if _, err := f.pools.Web.Exec(ctx, sql, args...); err != nil {
			t.Fatalf("setup: %v", err)
		}
	}
	exec(`INSERT INTO principals (id, org_id, kind, display_name, handle) VALUES ($1,$2,'user','Ada Admin','ada')`, admin, f.org)
	exec(`INSERT INTO capability_grants (org_id, principal_id, capability, granted_by) VALUES ($1,$2,'super_admin',$2)`, f.org, admin)
	t.Cleanup(func() {
		_, _ = f.pools.Web.Exec(ctx, `DELETE FROM machine_runs WHERE org_id=$1`, f.org)
		_, _ = f.pools.Web.Exec(ctx, `DELETE FROM machine_jobs WHERE org_id=$1`, f.org)
		_, _ = f.pools.Web.Exec(ctx, `DELETE FROM capability_grants WHERE org_id=$1`, f.org)
	})
	chat := channels.New(f.pools.Web, nil)
	m := machine.New(f.pools.Web, chat, "https://hearth.test", nil)
	info, err := m.Ensure(ctx, f.org)
	if err != nil {
		t.Fatal(err)
	}
	f.svc.WithMachine(m)
	f.handler = f.svc.Routes()

	tools := f.svc.MachineTools()
	if tools == nil {
		t.Fatal("no Machine tools with The Machine switched on")
	}
	caller := func(p string) *agents.Caller {
		return &agents.Caller{OrgID: f.org, AgentID: p, AgentName: "test", Scopes: []string{agents.ScopeRead, agents.ScopeWrite}, Subjects: f.subj(t, p)}
	}
	// The tool list: reads for a read token, the writes too for a write one, and every name the brief asks for.
	names := func(write bool) map[string]bool {
		out := map[string]bool{}
		for _, x := range tools.Tools(caller(admin), write) {
			out[x.Name] = true
		}
		return out
	}
	ro, rw := names(false), names(true)
	for _, n := range []string{"machine_post", "machine_job_add", "machine_job_set", "machine_run_done"} {
		if ro[n] || !rw[n] {
			t.Errorf("%s: offered read-only=%v, with write=%v", n, ro[n], rw[n])
		}
	}
	for _, n := range []string{"machine_jobs", "machine_pending", "machine_info"} {
		if !ro[n] {
			t.Errorf("%s is not offered to a read token", n)
		}
	}

	// A person who is not an admin is refused by every tool and every route, read or write.
	for _, c := range []struct {
		tool string
		args map[string]any
	}{
		{"machine_post", map[string]any{"body": "hi"}}, {"machine_jobs", nil}, {"machine_info", nil},
		{"machine_job_add", map[string]any{"name": "x", "kind": "post", "body": "x"}}, {"machine_pending", nil},
		{"machine_settings_set", map[string]any{"enabled": false}}, {"machine_holidays", nil},
		{"machine_holiday_set", map[string]any{"day": "2030-12-25"}},
	} {
		r, ok := tools.Call(ctx, caller(f.alice), c.tool, c.args, true)
		if !ok || !r.IsError || !strings.Contains(r.Content[0].Text, "only an owner or a super admin") {
			t.Errorf("%s as an ordinary person: %v", c.tool, r)
		}
	}
	if code, _, _ := f.call(t, f.token(t, f.alice, "write"), "POST", "/v1/machine/post", map[string]any{"body": "hi"}); code != http.StatusForbidden {
		t.Errorf("an ordinary person posted over the API: %d", code)
	}
	if r, ok := tools.Call(ctx, caller(admin), "machine_post", map[string]any{"body": "hi"}, false); !ok || !r.IsError || !strings.Contains(r.Content[0].Text, "cannot change The Machine") {
		t.Errorf("a read token posted: %v", r)
	}

	// The admin posts as the system, with a mention, and the channel's author is the system principal, not the admin.
	r, ok := tools.Call(ctx, caller(admin), "machine_post", map[string]any{"body": "Plant meeting at 10:00, @ada please bring the numbers."}, true)
	if !ok || r.IsError || !strings.Contains(r.Content[0].Text, "message_id") {
		t.Fatalf("an admin's post: %v", r)
	}
	var author, kind string
	if err := f.pools.Web.QueryRow(ctx, `
		SELECT m.author_id::text, p.kind FROM messages m JOIN principals p ON p.id = m.author_id
		 WHERE m.channel_id = $1 ORDER BY m.created_at DESC LIMIT 1`, info.ChannelID).Scan(&author, &kind); err != nil {
		t.Fatal(err)
	}
	if author != info.PrincipalID || kind != "system" {
		t.Errorf("the post is by %s (%s), want the system %s", author, kind, info.PrincipalID)
	}
	var mentions int
	_ = f.pools.Web.QueryRow(ctx, `SELECT count(*) FROM entity_links l JOIN messages m ON m.id = l.from_id WHERE m.channel_id=$1 AND l.kind='mention' AND l.to_id=$2`, info.ChannelID, admin).Scan(&mentions)
	if mentions != 1 {
		t.Errorf("mention links: %d", mentions)
	}
	var audited int
	if err := f.pools.Web.QueryRow(ctx, `SELECT count(*) FROM audit_log WHERE org_id=$1 AND action='machine.post' AND actor_id=$2`, f.org, admin).Scan(&audited); err != nil || audited != 1 {
		t.Errorf("audit rows for the post: %d %v", audited, err)
	}

	// An empty post is refused, and a person still cannot post in the channel directly.
	if r, _ := tools.Call(ctx, caller(admin), "machine_post", map[string]any{"body": "  "}, true); !r.IsError {
		t.Errorf("an empty post was accepted")
	}
	if _, err := chat.Post(ctx, f.org, f.subj(t, admin), channels.PostParams{ChannelID: info.ChannelID, Body: "as myself"}); err == nil {
		t.Errorf("an admin posted in the locked channel as themselves")
	}

	// List and set the jobs: the daily report check is the first, and a new one comes from a tool.
	r, _ = tools.Call(ctx, caller(admin), "machine_jobs", nil, true)
	if r.IsError || !strings.Contains(r.Content[0].Text, `"key":"daily-reports"`) || !strings.Contains(r.Content[0].Text, `"run_at":"08:00"`) {
		t.Fatalf("jobs: %v", r)
	}
	r, _ = tools.Call(ctx, caller(admin), "machine_job_add", map[string]any{"name": "Weekly digest", "kind": "prompt", "run_at": "09:15", "days": []any{1.0}, "body": "Write the weekly digest."}, true)
	if r.IsError || !strings.Contains(r.Content[0].Text, `"run_at":"09:15"`) || !strings.Contains(r.Content[0].Text, `"days":[1]`) {
		t.Fatalf("add a job: %v", r)
	}
	var added struct{ ID string }
	if err := f.pools.Web.QueryRow(ctx, `SELECT id::text FROM machine_jobs WHERE org_id=$1 AND name='Weekly digest'`, f.org).Scan(&added.ID); err != nil {
		t.Fatal(err)
	}
	r, _ = tools.Call(ctx, caller(admin), "machine_job_set", map[string]any{"id": added.ID, "run_at": "07:45", "enabled": false}, true)
	if r.IsError || !strings.Contains(r.Content[0].Text, `"run_at":"07:45"`) || !strings.Contains(r.Content[0].Text, `"enabled":false`) {
		t.Fatalf("set a job: %v", r)
	}
	if r, _ = tools.Call(ctx, caller(admin), "machine_job_set", map[string]any{"id": added.ID, "run_at": "7:45am"}, true); !r.IsError {
		t.Errorf("a bad time was accepted: %v", r)
	}
	if r, _ = tools.Call(ctx, caller(admin), "machine_job_set", map[string]any{"id": uuid.NewString(), "enabled": true}, true); !r.IsError {
		t.Errorf("an unknown job was changed: %v", r)
	}
	// A holiday and the settings, through the tools.
	if r, _ = tools.Call(ctx, caller(admin), "machine_holiday_set", map[string]any{"day": "2030-12-25", "name": "Christmas"}, true); r.IsError {
		t.Errorf("a holiday: %v", r)
	}
	if r, _ = tools.Call(ctx, caller(admin), "machine_settings_set", map[string]any{"timezone": "America/Denver"}, true); r.IsError || !strings.Contains(r.Content[0].Text, "America/Denver") {
		t.Errorf("settings: %v", r)
	}
	if r, _ = tools.Call(ctx, caller(admin), "machine_settings_set", map[string]any{"timezone": "Nowhere/Land"}, true); !r.IsError {
		t.Errorf("a bad zone: %v", r)
	}
	// Every change above is on the audit log.
	for _, a := range []string{"machine.job.add", "machine.job.change", "machine.holiday", "machine.settings"} {
		var n int
		if err := f.pools.Web.QueryRow(ctx, `SELECT count(*) FROM audit_log WHERE org_id=$1 AND action=$2 AND actor_id=$3`, f.org, a, admin).Scan(&n); err != nil || n == 0 {
			t.Errorf("no audit row for %s: %d %v", a, n, err)
		}
	}
}
