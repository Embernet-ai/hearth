package web

// The Schedule & Time screens through the real handlers: a shift added the way the browser posts it, and the picker.

import (
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/Embernet-ai/hearth/internal/auth"
	"github.com/Embernet-ai/hearth/internal/authz"
	"github.com/Embernet-ai/hearth/internal/platform/pg"
	"github.com/Embernet-ai/hearth/internal/platform/pg/pgtest"
	"github.com/Embernet-ai/hearth/internal/schedule"
)

type schedFx struct {
	t                     *testing.T
	srv                   *Server
	pool                  *pgxpool.Pool
	mux                   *http.ServeMux
	az                    *authz.Service
	org, boss, ana, colin string
	site, pos             string
}

func newSchedFx(t *testing.T) *schedFx {
	t.Helper()
	dsn := pgtest.Database(t, "hearth_test_websched")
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
	f := &schedFx{t: t, pool: pools.Web, az: authz.New(pools.Web), org: uuid.NewString(), boss: uuid.NewString(), ana: uuid.NewString(), colin: uuid.NewString(), site: uuid.NewString(), pos: uuid.NewString()}
	exec := func(q string, a ...any) {
		t.Helper()
		if _, err := pools.Web.Exec(ctx, q, a...); err != nil {
			t.Fatalf("%s: %v", q, err)
		}
	}
	exec(`INSERT INTO orgs (id, slug, name) VALUES ($1,$2,'Sched Web')`, f.org, "sw-"+f.org[:8])
	for id, n := range map[string]string{f.boss: "Yessid", f.ana: "Ana Alvarez", f.colin: "Colin Cole"} {
		exec(`INSERT INTO principals (id, org_id, kind, display_name) VALUES ($1,$2,'user',$3)`, id, f.org, n)
	}
	exec(`INSERT INTO capability_grants (org_id, principal_id, capability, granted_by) VALUES ($1,$2,'super_admin',$2)`, f.org, f.boss)
	co := uuid.NewString()
	exec(`INSERT INTO companies (id, org_id, name, created_by) VALUES ($1,$2,'Plant Co',$3)`, co, f.org, f.boss)
	exec(`INSERT INTO company_sites (id, org_id, company_id, name, timezone, schedulable, created_by) VALUES ($1,$2,$3,'Plant One','',true,$4)`, f.site, f.org, co, f.boss)
	exec(`INSERT INTO positions (id, org_id, name, color) VALUES ($1,$2,'Operator','#2563eb')`, f.pos, f.org)
	t.Cleanup(func() {
		_, _ = pools.Web.Exec(context.Background(), `SELECT audit_purge_org($1)`, f.org)
	})
	srv, err := New(Deps{Log: log, Authz: f.az, Schedule: schedule.New(pools.Web, nil, nil)})
	if err != nil {
		t.Fatal(err)
	}
	f.srv = srv
	f.mux = http.NewServeMux()
	f.mux.HandleFunc("GET /schedule", srv.getSchedule)
	f.mux.HandleFunc("GET /schedule/shifts", srv.getSchedule)
	f.mux.HandleFunc("POST /schedule/shifts", srv.postScheduleShift)
	f.mux.HandleFunc("POST /schedule/shifts/{id}/archive", srv.postScheduleShiftArchive)
	return f
}

func (f *schedFx) do(as, method, path string, form url.Values) *httptest.ResponseRecorder {
	f.t.Helper()
	var body io.Reader
	if form != nil {
		body = strings.NewReader(form.Encode())
	}
	r := httptest.NewRequest(method, path, body)
	r.Header.Set("Accept", "application/json")
	if form != nil {
		r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	}
	subj, err := f.az.SubjectsFor(context.Background(), f.org, as)
	if err != nil {
		f.t.Fatal(err)
	}
	r = r.WithContext(auth.WithIdentity(r.Context(), &auth.Identity{PrincipalID: as, OrgID: f.org, Subjects: subj}))
	w := httptest.NewRecorder()
	f.mux.ServeHTTP(w, r)
	return w
}

// addForm is what the browser posts from the add-a-shift form.
func (f *schedFx) addForm(who ...string) url.Values {
	v := url.Values{"date": {"2026-12-14"}, "start": {"08:00"}, "end": {"16:00"}, "break_minutes": {"0"}, "site_id": {f.site}, "position_id": {""},
		"repeat": {""}, "every_weeks": {"1"}, "repeat_until": {""}, "notes": {""}, "keep_site": {""}, "keep_view": {"week"}, "keep_d": {""}, "keep_section": {"schedule"}, "keep_person": {""}}
	v["person_id"] = who
	return v
}

func TestAShiftAddedForAPickedEmployeeKeepsThem(t *testing.T) {
	f := newSchedFx(t)
	w := f.do(f.boss, http.MethodPost, "/schedule/shifts", f.addForm(f.ana))
	if w.Code != http.StatusSeeOther && w.Code != http.StatusOK {
		t.Fatalf("add a shift: %d %s %s", w.Code, w.Header().Get("X-Hearth-Reason"), w.Body.String())
	}
	var who string
	if err := f.pool.QueryRow(context.Background(), `SELECT principal_id::text FROM shifts WHERE org_id=$1`, f.org).Scan(&who); err != nil || who != f.ana {
		t.Fatalf("the shift is for %q (%v), want Ana", who, err)
	}
}

// A repeating shift with no end date is refused, and the form comes back with the reason and the person that was picked.
func TestARefusedShiftComesBackWithTheAssigneeStillPicked(t *testing.T) {
	f := newSchedFx(t)
	form := f.addForm(f.ana, f.colin)
	form.Set("repeat", "weekdays")
	w := f.do(f.boss, http.MethodPost, "/schedule/shifts", form)
	if w.Code != http.StatusSeeOther {
		t.Fatalf("a refused form should go back to the screen, got %d %s", w.Code, w.Body.String())
	}
	to, err := url.Parse(w.Header().Get("Location"))
	if err != nil || to.Path != "/schedule/shifts" {
		t.Fatalf("it went to %q (%v)", w.Header().Get("Location"), err)
	}
	q := to.Query()
	if !strings.Contains(q.Get("add_error"), "end date") || len(q["add_person_id"]) != 2 || q.Get("add_repeat") != "weekdays" || q.Get("add_start") != "08:00" {
		t.Fatalf("the reason or the form's values were lost: %v", q)
	}
	var n int
	if err := f.pool.QueryRow(context.Background(), `SELECT count(*) FROM shifts WHERE org_id=$1`, f.org).Scan(&n); err != nil || n != 0 {
		t.Fatalf("a refused form made %d shifts (%v)", n, err)
	}
	// And the screen draws it again from that address.
	g := f.do(f.boss, http.MethodGet, "/schedule/shifts?"+to.RawQuery, nil)
	var env struct {
		Data struct {
			Schedule struct {
				PersonID string
				Add      struct {
					Error  string
					People []string
					Repeat string
				}
			}
		} `json:"page"`
	}
	if err := json.Unmarshal(g.Body.Bytes(), &env); err != nil {
		t.Fatalf("%v: %s", err, g.Body.String()[:200])
	}
	add := env.Data.Schedule.Add
	if g.Code != 200 || !strings.Contains(add.Error, "end date") || len(add.People) != 2 || add.Repeat != "weekdays" {
		t.Fatalf("the screen did not draw the refused form back: %d %+v", g.Code, add)
	}
}

func TestThePickedPersonIsTheShiftScreensPerson(t *testing.T) {
	f := newSchedFx(t)
	g := f.do(f.boss, http.MethodGet, "/schedule/shifts?person="+f.ana, nil)
	var env struct {
		Data struct{ Schedule struct{ PersonID string } } `json:"page"`
	}
	if err := json.Unmarshal(g.Body.Bytes(), &env); err != nil || g.Code != 200 || env.Data.Schedule.PersonID != f.ana {
		t.Fatalf("%d %v person %q", g.Code, err, env.Data.Schedule.PersonID)
	}
}

func TestRepeatWordsSaysTheRuleInPlainWords(t *testing.T) {
	for in, want := range map[string]string{"weekdays:until:2027-04-02": "Every weekday until 2 Apr 2027", "weeks:1:until:2027-02-27": "Every week until 27 Feb 2027",
		"weeks:2:until:2027-02-27": "Every 2 weeks until 27 Feb 2027", "": ""} {
		if got := repeatWords(in); got != want {
			t.Errorf("repeatWords(%q) = %q, want %q", in, got, want)
		}
	}
}

// A manager takes a long-term shift off with the choices the remove form posts; an employee cannot.
func TestRemovingALongTermShiftFromTheScheduleForm(t *testing.T) {
	f := newSchedFx(t)
	form := f.addForm(f.ana)
	form.Set("repeat", "weekdays")
	form.Set("repeat_until", "2026-12-25")
	if w := f.do(f.boss, http.MethodPost, "/schedule/shifts", form); w.Code != http.StatusSeeOther && w.Code != http.StatusOK {
		t.Fatalf("add: %d %s", w.Code, w.Body.String())
	}
	ids := func(archived bool) []string {
		rows, err := f.pool.Query(context.Background(), `SELECT id::text FROM shifts WHERE org_id=$1 AND (archived_at IS NOT NULL)=$2 ORDER BY starts_at`, f.org, archived)
		if err != nil {
			t.Fatal(err)
		}
		defer rows.Close()
		var out []string
		for rows.Next() {
			var id string
			_ = rows.Scan(&id)
			out = append(out, id)
		}
		return out
	}
	all := ids(false)
	if len(all) != 10 {
		t.Fatalf("%d weekday shifts, want 10 (14 to 25 Dec)", len(all))
	}
	post := func(who, id string, v url.Values) *httptest.ResponseRecorder {
		return f.do(who, http.MethodPost, "/schedule/shifts/"+id+"/archive", v)
	}
	if w := post(f.ana, all[2], url.Values{"scope": {"all"}}); w.Code == http.StatusSeeOther || w.Code == http.StatusOK {
		t.Fatalf("an employee removed a long-term shift: %d", w.Code)
	}
	if got := len(ids(false)); got != 10 {
		t.Fatalf("a refused removal left %d", got)
	}
	if w := post(f.boss, all[2], url.Values{"scope": {"following"}}); w.Code != http.StatusSeeOther {
		t.Fatalf("this and following: %d %s", w.Code, w.Body.String())
	}
	if got := len(ids(false)); got != 2 {
		t.Fatalf("this and following left %d, want 2", got)
	}
	if w := post(f.boss, all[0], url.Values{"scope": {"range"}, "from": {"2026-12-14"}}); w.Code == http.StatusSeeOther {
		t.Fatal("a range with no last day was accepted")
	}
	if w := post(f.boss, all[0], url.Values{"scope": {"range"}, "from": {"2026-12-14"}, "to": {"2026-12-14"}}); w.Code != http.StatusSeeOther {
		t.Fatalf("range: %d %s", w.Code, w.Body.String())
	}
	if got := len(ids(false)); got != 1 {
		t.Fatalf("the range left %d, want 1", got)
	}
	if w := post(f.boss, all[1], url.Values{"scope": {"all"}, "restore": {"1"}}); w.Code != http.StatusSeeOther || len(ids(false)) != 10 {
		t.Fatalf("restoring the whole shift: %d, %d live", w.Code, len(ids(false)))
	}
}
