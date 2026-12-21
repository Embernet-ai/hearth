package web

// The Executive Calendar, the company view and the employee picker against a real Postgres: the Executive team and super admins get
// them, and everybody else is refused by the server (403), not only left without the tab.

import (
	"context"
	"encoding/json"
	"net/http"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	cal "github.com/Embernet-ai/hearth/internal/calendar"
)

type calEnv struct {
	Page struct {
		Entries []cal.Entry
		Exec    *ExecPage
	}
}

func (f *deskFx) calendar(as, query string) (int, calEnv) {
	f.t.Helper()
	w := f.do(as, "GET", "/calendar"+query, nil)
	var env calEnv
	if w.Code == http.StatusOK {
		if err := json.Unmarshal(w.Body.Bytes(), &env); err != nil {
			f.t.Fatalf("%s: %v: %s", query, err, w.Body.String())
		}
	}
	return w.Code, env
}

func TestTheExecutiveCalendarAndTheCompanyViewAreForSuperAdminsOnly(t *testing.T) {
	f := newDeskFx(t)
	ctx := context.Background()
	f.srv.calendar = cal.WithSeries(cal.New(f.pool), cal.NewSeries(f.pool, nil))
	f.mux.HandleFunc("GET /calendar", f.srv.getCalendar)
	f.mux.HandleFunc("POST /calendar", f.srv.postCalendarEvent)

	eve, space := uuid.NewString(), uuid.NewString()
	run := func(sql string, args ...any) {
		t.Helper()
		if _, err := f.pool.Exec(ctx, sql, args...); err != nil {
			t.Fatalf("setup: %v", err)
		}
	}
	run(`INSERT INTO principals (id, org_id, kind, display_name) VALUES ($1,$2,'user','Eve')`, eve, f.org)
	run(`INSERT INTO spaces (id, org_id, name, kind, created_by) VALUES ($1,$2,'Executive','area',$3)`, space, f.org, eve)
	run(`INSERT INTO grants (id, org_id, entity_type, entity_id, subject_key, level, granted_by) VALUES (gen_random_uuid(),$1,'space',$2,$3,'edit',$4)`, f.org, space, "principal:"+eve, eve)
	t.Cleanup(func() {
		for _, q := range []string{`DELETE FROM calendar_series WHERE org_id=$1`, `DELETE FROM calendar_events WHERE org_id=$1`, `DELETE FROM grants WHERE org_id=$1`, `DELETE FROM spaces WHERE org_id=$1`} {
			_, _ = f.pool.Exec(context.Background(), q, f.org)
		}
	})
	// The 15th of this month at nine: the events and the month asked for are in one month whatever day and hour the test runs (a start of
	// an hour from now crosses into the next month in a month's last hours).
	n := time.Now()
	start := time.Date(n.Year(), n.Month(), 15, 9, 0, 0, 0, n.Location())
	if _, err := f.srv.calendar.Create(ctx, f.org, f.member, cal.Params{Title: "Dentist", StartsAt: start, EndsAt: start.Add(time.Hour)}); err != nil {
		t.Fatal(err)
	}
	if _, err := f.srv.calendar.Create(ctx, f.org, f.member, cal.Params{Title: "Job hunt", Notes: "quiet", StartsAt: start.Add(2 * time.Hour), EndsAt: start.Add(3 * time.Hour), Private: true}); err != nil {
		t.Fatal(err)
	}
	month := "?month=" + start.Format("2006-01")

	// A member of the Executive area who is not a super admin has the same plain page and the same 403s as an ordinary employee.
	if code, env := f.calendar(eve, month); code != http.StatusOK || (env.Page.Exec != nil && env.Page.Exec.On) {
		t.Fatalf("a non-super member of the Executive area has the plain calendar: %d %+v", code, env.Page.Exec)
	}
	for _, q := range []string{"&view=all", "&view=exec", "&person=" + f.member} {
		if code, _ := f.calendar(eve, month+q); code != http.StatusForbidden {
			t.Errorf("a non-super member of the Executive area asked for %s and got %d, want 403", q, code)
		}
	}
	if w := f.do(eve, "POST", "/calendar", url.Values{"title": {"Sneak"}, "starts": {start.Format("2006-01-02T15:04")}, "department": {space}}); w.Code != http.StatusForbidden {
		t.Errorf("a non-super member of the Executive area posted to the Executive Calendar: %d", w.Code)
	}
	// An employee outside the team: the plain page, and a 403 for each of the three Executive views, whatever the address says.
	if code, env := f.calendar(f.out, month); code != http.StatusOK || (env.Page.Exec != nil && env.Page.Exec.On) {
		t.Fatalf("an ordinary employee's own calendar: %d %+v", code, env.Page.Exec)
	}
	for _, q := range []string{"&view=all", "&view=exec", "&person=" + f.member, "&person=" + eve} {
		if code, _ := f.calendar(f.out, month+q); code != http.StatusForbidden {
			t.Errorf("an ordinary employee asked for %s and got %d, want 403", q, code)
		}
	}
	// Nor can they put an event on the Executive Calendar.
	form := url.Values{"title": {"Sneak"}, "starts": {start.Format("2006-01-02T15:04")}, "department": {space}}
	if w := f.do(f.out, "POST", "/calendar", form); w.Code != http.StatusForbidden {
		t.Errorf("an ordinary employee posted to the Executive Calendar: %d", w.Code)
	}

	// A super admin: the company view shows everybody, private events in full; one person's calendar through the picker.
	code, env := f.calendar(f.admin, month+"&view=all")
	if code != http.StatusOK || env.Page.Exec == nil || !env.Page.Exec.On || len(env.Page.Exec.People) < 5 {
		t.Fatalf("the company view: %d %+v", code, env.Page.Exec)
	}
	seen := map[string]cal.Entry{}
	for _, e := range env.Page.Entries {
		seen[e.Title] = e
	}
	if seen["Dentist"].OwnerName != "Mia" {
		t.Errorf("the company view misses Mia's event: %+v", env.Page.Entries)
	}
	if j := seen["Job hunt"]; j.Masked || j.Notes != "quiet" || j.OwnerName != "Mia" {
		t.Errorf("a super admin does not read the private event in full: %+v", env.Page.Entries)
	}
	if _, env = f.calendar(f.admin, month+"&person="+f.member); len(env.Page.Entries) != 2 || len(env.Page.Exec.Legend) != 1 {
		t.Errorf("one person's calendar: %+v", env.Page)
	}
	// A super admin reads the private event in full.
	if _, env = f.calendar(f.admin, month+"&person="+f.member); func() bool {
		for _, e := range env.Page.Entries {
			if e.Title == "Job hunt" && e.Notes == "quiet" {
				return false
			}
		}
		return true
	}() {
		t.Errorf("a super admin does not read a private event in full: %+v", env.Page.Entries)
	}

	// A super admin adds to the Executive Calendar; it opens on its own tab, and the ordinary employee does not read it.
	form = url.Values{"title": {"Board prep"}, "starts": {start.Format("2006-01-02T15:04")}, "department": {space}}
	w := f.do(f.admin, "POST", "/calendar", form)
	if w.Code != http.StatusSeeOther || !strings.Contains(w.Header().Get("Location"), "view=exec") {
		t.Fatalf("add to the Executive Calendar: %d %q", w.Code, w.Header().Get("Location"))
	}
	// The Executive Calendar also carries the Executive area's people's own events (private ones as busy), so it is never empty while one of them has a day planned
	// (Patrick 2026-12-21: it showed nothing). An ordinary employee's events stay off it.
	// Eve and the admin are in the Executive area; the member and the outsider are not, and a super admin who is not in it stays off.
	run(`INSERT INTO principal_departments (org_id, principal_id, space_id) VALUES ($1,$2,$3),($1,$4,$3)`, f.org, eve, space, f.admin)
	if _, err := f.srv.calendar.Create(ctx, f.org, eve, cal.Params{Title: "Eve secret", Notes: "hush", StartsAt: start.Add(8 * time.Hour), EndsAt: start.Add(9 * time.Hour), Private: true}); err != nil {
		t.Fatal(err)
	}
	if _, err := f.srv.calendar.Create(ctx, f.org, f.admin, cal.Params{Title: "Admin planning", StartsAt: start.Add(4 * time.Hour), EndsAt: start.Add(5 * time.Hour)}); err != nil {
		t.Fatal(err)
	}
	if _, err := f.srv.calendar.Create(ctx, f.org, eve, cal.Params{Title: "Eve sync", StartsAt: start.Add(6 * time.Hour), EndsAt: start.Add(7 * time.Hour)}); err != nil {
		t.Fatal(err)
	}
	for _, who := range []string{f.admin} {
		_, env = f.calendar(who, month+"&view=exec")
		got := map[string]string{}
		for _, e := range env.Page.Entries {
			got[e.Title] = e.OwnerName
		}
		if len(got) != 4 || got["Admin planning"] == "" || got["Eve sync"] != "Eve" || got["Dentist"] != "" || got["Busy"] != "Eve" || len(env.Page.Entries) != 4 {
			t.Errorf("the Executive Calendar for %s: %+v", who, env.Page.Entries)
		}
		if _, ok := got["Board prep"]; !ok || len(env.Page.Exec.Legend) != 2 {
			t.Errorf("the Executive Calendar misses the area's event or its legend: %+v %+v", got, env.Page.Exec.Legend)
		}
	}
	if _, env = f.calendar(f.out, month); func() bool {
		for _, e := range env.Page.Entries {
			if e.Title == "Board prep" {
				return true
			}
		}
		return false
	}() {
		t.Error("an ordinary employee's own calendar shows the Executive Calendar")
	}
}
