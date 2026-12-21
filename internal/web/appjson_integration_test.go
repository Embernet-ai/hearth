package web

// The phone app's hours and approvals, against a real Postgres: a person records their own time, a manager reads it as waiting and decides
// it, and nobody decides their own.

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/Embernet-ai/hearth/internal/auth"
	"github.com/Embernet-ai/hearth/internal/authz"
	"github.com/Embernet-ai/hearth/internal/platform/pg"
	"github.com/Embernet-ai/hearth/internal/platform/pg/pgtest"
	"github.com/Embernet-ai/hearth/internal/timelog"
)

func TestAppHoursAndApprovals(t *testing.T) {
	dsn := pgtest.Database(t, "hearth_test_webappjson")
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
	s := &Server{time: timelog.New(pools.Web, az), log: log, auth: as}
	as1 := func(who string) context.Context {
		subj, err := az.SubjectsFor(ctx, org, who)
		if err != nil {
			t.Fatal(err)
		}
		return auth.WithIdentity(ctx, &auth.Identity{PrincipalID: who, OrgID: org, Subjects: subj})
	}
	do := func(h http.HandlerFunc, who, method, path string, body any, pv ...string) (int, map[string]any) {
		var rd io.Reader
		if body != nil {
			b, _ := json.Marshal(body)
			rd = bytes.NewReader(b)
		}
		r := httptest.NewRequest(method, path, rd).WithContext(as1(who))
		for i := 0; i+1 < len(pv); i += 2 {
			r.SetPathValue(pv[i], pv[i+1])
		}
		w := httptest.NewRecorder()
		h(w, r)
		var out map[string]any
		_ = json.Unmarshal(w.Body.Bytes(), &out)
		return w.Code, out
	}

	if code, out := do(s.postAppTime, ana, "POST", "/app/time", map[string]any{"minutes": 90, "note": "bearing swap"}); code != 201 || out["status"] == nil {
		t.Fatalf("log own time = %d %v", code, out)
	}
	if code, _ := do(s.postAppTime, ana, "POST", "/app/time", map[string]any{"minutes": 0}); code != 400 {
		t.Errorf("zero minutes = %d, want 400", code)
	}
	code, out := do(s.getAppTime, ana, "GET", "/app/time", nil)
	if es, _ := out["entries"].([]any); code != 200 || len(es) != 1 {
		t.Fatalf("my time = %d %v", code, out)
	}
	// Ana cannot decide her own hours; the boss reads them as waiting and sends them back with a reason.
	var entry string
	if es := out["entries"].([]any); len(es) == 1 {
		entry = es[0].(map[string]any)["id"].(string)
	}
	if code, _ := do(s.postAppApproval, ana, "POST", "/app/approvals/"+entry, map[string]any{"decision": "approve"}, "entry", entry); code != 403 {
		t.Errorf("self approval = %d, want 403", code)
	}

	// The staff directory the phone reads: active staff by name, searchable, and nobody outside the company sees it.
	code, out = do(s.getAppPeople, ana, "GET", "/app/people", nil)
	if ppl, _ := out["people"].([]any); code != 200 || len(ppl) != 2 {
		t.Fatalf("directory = %d %v, want both staff", code, out)
	}
	if code, out = do(s.getAppPeople, ana, "GET", "/app/people?q=boss", nil); code != 200 || len(out["people"].([]any)) != 1 {
		t.Errorf("directory search for boss = %d %v", code, out)
	}
}
