package web

// The University screen for each role against a real Postgres: a person sees their own training only, a manager their department's, Executive
// leadership everybody's, and the server (not only the page) refuses an assign the person may not make.

import (
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/Embernet-ai/hearth/internal/university"
	"github.com/Embernet-ai/hearth/internal/usearch"
)

type uniFakePlatform struct{ enrolled []string }

func (p *uniFakePlatform) Courses(context.Context) ([]university.Course, error) {
	return []university.Course{{ID: "safety-101", Title: "Safety 101"}}, nil
}
func (p *uniFakePlatform) Enroll(_ context.Context, u, c string) error {
	p.enrolled = append(p.enrolled, u+"|"+c)
	return nil
}
func (p *uniFakePlatform) Unenroll(_ context.Context, u, c string) (string, error) {
	return "", nil
}
func (p *uniFakePlatform) Status(context.Context, []university.Pair) ([]university.Progress, error) {
	return nil, nil
}

type uniEnv struct {
	Page struct {
		Uni *UniversityView
	}
}

func (f *deskFx) uniPage(as, query string) (int, *UniversityView) {
	f.t.Helper()
	w := f.do(as, "GET", "/university"+query, nil)
	if w.Code != http.StatusOK {
		return w.Code, nil
	}
	var env uniEnv
	if err := json.Unmarshal(w.Body.Bytes(), &env); err != nil {
		f.t.Fatalf("decode: %v: %s", err, w.Body.String())
	}
	return w.Code, env.Page.Uni
}

func TestTheUniversityScreenForEachRole(t *testing.T) {
	f := newDeskFx(t)
	ctx := context.Background()
	pl := &uniFakePlatform{}
	svc := university.New(university.Config{DB: f.pool, Platform: pl, Log: slog.New(slog.NewTextHandler(io.Discard, nil)),
		CloseTask: func(context.Context, string, string, string) error { return nil }})
	f.srv.uni, f.srv.uniURL = svc, "https://university.test"
	f.mux.HandleFunc("GET /university", f.srv.getUniversity)
	f.mux.HandleFunc("POST /university/assign", f.srv.postUniversityAssign)
	f.mux.HandleFunc("GET /app/university", f.srv.getAppUniversity)

	run := func(sql string, args ...any) {
		t.Helper()
		if _, err := f.pool.Exec(ctx, sql, args...); err != nil {
			t.Fatalf("setup: %v", err)
		}
	}
	for id, email := range map[string]string{f.member: "mia@example.invalid", f.other: "omar@example.invalid", f.out: "out@example.invalid", f.admin: "ada@example.invalid"} {
		run(`INSERT INTO local_credentials (principal_id, org_id, email, password_hash) VALUES ($1,$2,$3,'x')`, id, f.org, email)
	}
	boss := uuid.NewString() // Executive leadership
	run(`INSERT INTO principals (id, org_id, kind, display_name) VALUES ($1,$2,'user','Eve')`, boss, f.org)
	run(`INSERT INTO local_credentials (principal_id, org_id, email, password_hash) VALUES ($1,$2,'eve@example.invalid','x')`, boss, f.org)
	exSpace, salesSpace := uuid.NewString(), uuid.NewString()
	run(`INSERT INTO spaces (id, org_id, name, kind, created_by) VALUES ($1,$2,'Executive','area',$3)`, exSpace, f.org, boss)
	run(`INSERT INTO spaces (id, org_id, name, kind, created_by) VALUES ($1,$2,'Sales','area',$3)`, salesSpace, f.org, boss)
	run(`INSERT INTO grants (id, org_id, entity_type, entity_id, subject_key, level, granted_by) VALUES (gen_random_uuid(),$1,'space',$2,$3,'edit',$4)`, f.org, exSpace, "principal:"+boss, boss)
	run(`INSERT INTO principal_departments (org_id, principal_id, space_id) VALUES ($1,$2,$3)`, f.org, f.member, salesSpace)
	run(`INSERT INTO space_managers (org_id, space_id, principal_id) VALUES ($1,$2,$3)`, f.org, salesSpace, f.other)

	past, future := time.Now().Add(-48*time.Hour), time.Now().Add(72*time.Hour)
	assign := func(who, title, status string, progress float64, due *time.Time, cert string) {
		run(`INSERT INTO university_assignments (id, org_id, principal_id, course, course_title, assigned_by, due_at, status, progress, certificate, completed_at)
			VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10, CASE WHEN $8 = 'completed' THEN now() END)`,
			uuid.NewString(), f.org, who, strings.ToLower(strings.ReplaceAll(title, " ", "-")), title, boss, due, status, progress, cert)
	}
	assign(f.member, "Safety 101", "enrolled", 40, &past, "")
	assign(f.member, "HotLoop 101", "completed", 100, &future, "CERT-7")
	assign(f.out, "Forklift", "enrolled", 10, &future, "")
	t.Cleanup(func() {
		c := context.Background()
		for _, q := range []string{`DELETE FROM university_assignments WHERE org_id=$1`, `DELETE FROM university_assigners WHERE org_id=$1`, `DELETE FROM space_managers WHERE org_id=$1`,
			`DELETE FROM principal_departments WHERE org_id=$1`, `DELETE FROM local_credentials WHERE org_id=$1`} {
			_, _ = f.pool.Exec(c, q, f.org)
		}
	})

	// A person: their own rows, with progress, the certificate links and the course link, and nothing of anybody else's.
	code, v := f.uniPage(f.member, "")
	if code != http.StatusOK || v.Level != "person" || v.CanAssign || len(v.Team) != 0 || len(v.Courses) != 0 || len(v.Behind) != 0 {
		t.Fatalf("a person's screen: %d %+v", code, v)
	}
	if len(v.Mine) != 2 || v.MineOpen != 1 || v.MineOverdue != 1 || v.MineDone != 1 {
		t.Fatalf("a person's own rows: %+v", v.Mine)
	}
	var open, done uniRow
	for _, r := range v.Mine {
		if r.Status == university.StatusCompleted {
			done = r
		} else {
			open = r
		}
	}
	if open.Progress != 40 || open.StatusLabel != "Overdue" || !strings.Contains(open.OpenHref, "redirect_to=%2Flms%2Fcourses%2Fsafety-101") {
		t.Errorf("open row: %+v", open)
	}
	if done.Progress != 100 || done.StatusLabel != "Done" || done.CompletedOn == "" || !strings.Contains(done.CertView, "name%3DCERT-7") || done.CertDownload == "" {
		t.Errorf("done row: %+v", done)
	}
	if w := f.do(f.member, "POST", "/university/assign", url.Values{"course": {"safety-101"}, "people": {f.other}}); w.Code != http.StatusForbidden {
		t.Errorf("a person assigning = %d, want 403", w.Code)
	}

	// A manager: Mia's department, Mia's overdue, not the outsider, and no way to assign.
	code, v = f.uniPage(f.other, "")
	if code != http.StatusOK || v.Level != "manager" || v.CanAssign || len(v.Courses) != 0 {
		t.Fatalf("a manager's screen: %d %+v", code, v)
	}
	if len(v.Team) != 1 || v.Team[0].ID != f.member || v.Team[0].Total != 2 || v.Team[0].Done != 1 || v.Team[0].Overdue != 1 {
		t.Fatalf("a manager's people: %+v", v.Team)
	}
	if len(v.Behind) != 1 || v.Behind[0].Person != "Mia" || v.TeamOverdue != 1 {
		t.Fatalf("a manager's overdue: %+v", v.Behind)
	}
	if len(v.ByCourse) != 2 {
		t.Errorf("by course: %+v", v.ByCourse)
	}
	if w := f.do(f.other, "POST", "/university/assign", url.Values{"course": {"safety-101"}, "people": {f.member}}); w.Code != http.StatusForbidden {
		t.Errorf("a manager who is not named assigning = %d, want 403", w.Code)
	}

	// Executive leadership: everybody, with the assign form's people and courses, and the person the row's Assign chose.
	code, v = f.uniPage(boss, "?assign="+f.out)
	if code != http.StatusOK || v.Level != "executive" || !v.CanAssign || !v.CanName || len(v.Courses) != 1 || v.Preselect != f.out {
		t.Fatalf("an Executive's screen: %d %+v", code, v)
	}
	seen := map[string]bool{}
	for _, p := range v.Team {
		seen[p.Name] = true
	}
	if !seen["Mia"] || !seen["Outside"] || !seen["Omar"] || len(v.People) < 5 {
		t.Errorf("an Executive's people: %v / %d", seen, len(v.People))
	}
	w := f.do(boss, "POST", "/university/assign", url.Values{"course": {"safety-101"}, "people": {f.other, f.out}, "due": {"2027-01-31"}})
	if w.Code != http.StatusSeeOther || !strings.Contains(w.Header().Get("Location"), "notice=") {
		t.Fatalf("an Executive assigning = %d %s", w.Code, w.Body.String())
	}
	if len(pl.enrolled) != 2 {
		t.Errorf("assigning two people enrolled %v on the platform", pl.enrolled)
	}

	// The phone's list is the person's own and carries the certificate and the course link.
	w = f.do(f.member, "GET", "/app/university", nil)
	var app struct{ Assignments []map[string]any }
	if err := json.Unmarshal(w.Body.Bytes(), &app); err != nil || w.Code != http.StatusOK || len(app.Assignments) != 2 {
		t.Fatalf("app list: %d %v %s", w.Code, err, w.Body.String())
	}
	for _, a := range app.Assignments {
		if a["title"] == "HotLoop 101" && (a["certificate_url"] == "" || a["progress"].(float64) != 100) {
			t.Errorf("app done row: %v", a)
		}
	}

	// Unified search finds training: a person's own, and a manager's people's.
	tf := trainingFinder{f.srv}
	hits, err := tf.Training(ctx, f.org, f.member, "safety", 10)
	if err != nil || len(hits) != 1 || hits[0].Href != "/university" || !strings.Contains(hits[0].Detail, "You") {
		t.Fatalf("a person's training search: %v %+v", err, hits)
	}
	hits, _ = tf.Training(ctx, f.org, f.other, "mia", 10)
	if len(hits) != 2 {
		t.Errorf("a manager searching a person's name: %+v", hits)
	}
	hits, _ = tf.Training(ctx, f.org, f.other, "forklift", 10)
	if len(hits) != 0 {
		t.Errorf("a manager found somebody outside their department: %+v", hits)
	}
	var _ usearch.TrainingFinder = tf
}
