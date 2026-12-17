package university_test

import (
	"context"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/Embernet-ai/hearth/internal/platform/pg"
	"github.com/Embernet-ai/hearth/internal/platform/pg/pgtest"
	"github.com/Embernet-ai/hearth/internal/university"
)

// fakePlatform stands in for the learning platform: it remembers who was enrolled and who has finished.
type fakePlatform struct {
	down     bool
	enrolled map[string]bool
	done     map[string]university.Progress
}

func key(u, c string) string { return u + "|" + c }

func (f *fakePlatform) Courses(context.Context) ([]university.Course, error) {
	return []university.Course{{ID: "safety-101", Title: "Safety 101"}}, nil
}
func (f *fakePlatform) Enroll(_ context.Context, u, c string) error {
	if f.down {
		return context.DeadlineExceeded
	}
	f.enrolled[key(u, c)] = true
	return nil
}
func (f *fakePlatform) Status(_ context.Context, pairs []university.Pair) ([]university.Progress, error) {
	var out []university.Progress
	for _, p := range pairs {
		if d, ok := f.done[key(p.User, p.Course)]; ok {
			out = append(out, d)
		}
	}
	return out, nil
}

type fx struct {
	svc            *university.Service
	pl             *fakePlatform
	pools          *pg.Pools
	org, boss, emp string
	closed         []string
}

func setup(t *testing.T) *fx {
	t.Helper()
	dsn := pgtest.Database(t, "hearth_test_university")
	ctx := context.Background()
	pools, err := pg.Open(ctx, pg.DefaultOptions(dsn))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(pools.Close)
	log := slog.New(slog.NewTextHandler(io.Discard, nil))
	if err := pg.Migrate(ctx, pools, log); err != nil {
		t.Fatal(err)
	}
	f := &fx{pl: &fakePlatform{enrolled: map[string]bool{}, done: map[string]university.Progress{}}, pools: pools,
		org: uuid.NewString(), boss: uuid.NewString(), emp: uuid.NewString()}
	exec := func(q string, a ...any) {
		t.Helper()
		if _, err := pools.Web.Exec(ctx, q, a...); err != nil {
			t.Fatalf("setup: %v", err)
		}
	}
	exec(`INSERT INTO orgs (id, slug, name) VALUES ($1,$2,'University Test')`, f.org, "ut-"+f.org[:8])
	for id, who := range map[string][2]string{f.boss: {"Boss", "boss@example.invalid"}, f.emp: {"Emp", "Emp@Example.invalid"}} {
		exec(`INSERT INTO principals (id, org_id, kind, display_name, handle) VALUES ($1,$2,'user',$3,$4)`, id, f.org, who[0], who[0]+"-"+id[:8])
		exec(`INSERT INTO local_credentials (principal_id, org_id, email, password_hash) VALUES ($1,$2,$3,'x')`, id, f.org, who[1])
	}
	f.svc = university.New(university.Config{DB: pools.Web, Platform: f.pl, WebhookSecret: "s3cret", Log: log,
		CloseTask: func(_ context.Context, _, _, doc string) error { f.closed = append(f.closed, doc); return nil }})
	t.Cleanup(func() {
		c := context.Background()
		for _, q := range []string{`DELETE FROM university_assignments WHERE org_id=$1`, `DELETE FROM university_assigners WHERE org_id=$1`,
			`DELETE FROM documents WHERE org_id=$1`, `DELETE FROM local_credentials WHERE org_id=$1`, `DELETE FROM principals WHERE org_id=$1`, `DELETE FROM orgs WHERE id=$1`} {
			_, _ = pools.Web.Exec(c, q, f.org)
		}
	})
	return f
}

func (f *fx) task(t *testing.T) university.MakeTask {
	return func(ctx context.Context, assignee, title, body string, due *time.Time) (string, error) {
		id := uuid.NewString()
		_, err := f.pools.Web.Exec(ctx, `INSERT INTO documents (id, org_id, kind, title, body, body_format, owner_id, version, created_by, updated_by)
			VALUES ($1,$2,'task',$3,$4,'markdown',$5,1,$5,$5)`, id, f.org, title, body, f.boss)
		return id, err
	}
}

func TestOnlyAnAssignerAssigns(t *testing.T) {
	f := setup(t)
	ctx := context.Background()
	in := university.AssignInput{OrgID: f.org, AssignerID: f.emp, People: []string{f.emp}, Course: "safety-101", CourseTitle: "Safety 101"}
	if _, err := f.svc.Assign(ctx, in, f.task(t)); err != university.ErrNotAssigner {
		t.Fatalf("a person who is not an assigner got %v, want ErrNotAssigner", err)
	}
	if err := f.svc.SeedAssigners(ctx, f.org, []string{"BOSS@example.invalid"}); err != nil {
		t.Fatal(err)
	}
	in.AssignerID = f.boss
	if _, err := f.svc.Assign(ctx, in, f.task(t)); err != nil {
		t.Fatalf("an assigner could not assign: %v", err)
	}
}

func TestAssigningEnrollsAndFinishingClosesTheTask(t *testing.T) {
	f := setup(t)
	ctx := context.Background()
	_ = f.svc.SeedAssigners(ctx, f.org, []string{"boss@example.invalid"})
	due := time.Now().Add(-time.Hour) // already late, to prove the overdue read
	in := university.AssignInput{OrgID: f.org, AssignerID: f.boss, People: []string{f.emp}, Course: "safety-101", CourseTitle: "Safety 101", DueAt: &due}
	res, err := f.svc.Assign(ctx, in, f.task(t))
	if err != nil || len(res) != 1 || res[0].Err != nil || res[0].Existing {
		t.Fatalf("assign: %v %+v", err, res)
	}
	if !f.pl.enrolled["emp@example.invalid|safety-101"] {
		t.Fatalf("the person was not enrolled on the platform: %v", f.pl.enrolled)
	}
	again, _ := f.svc.Assign(ctx, in, f.task(t))
	if !again[0].Existing {
		t.Error("assigning the same open course twice made a second one")
	}
	rows, _ := f.svc.ForPerson(ctx, f.org, f.emp)
	if len(rows) != 1 || rows[0].Status != university.StatusEnrolled || !rows[0].Overdue(time.Now()) {
		t.Fatalf("the person's training reads %+v", rows)
	}

	// The platform says they finished; the poll catches it with no message at all.
	f.pl.done["emp@example.invalid|safety-101"] = university.Progress{User: "emp@example.invalid", Course: "safety-101", Completed: true, Certificate: "CERT-1", CompletedOn: "2026-12-17"}
	if err := f.svc.Poll(ctx); err != nil {
		t.Fatal(err)
	}
	rows, _ = f.svc.ForPerson(ctx, f.org, f.emp)
	if rows[0].Status != university.StatusCompleted || rows[0].Certificate != "CERT-1" {
		t.Fatalf("after the poll: %+v", rows[0])
	}
	if len(f.closed) != 1 || f.closed[0] != rows[0].DocumentID {
		t.Fatalf("the task was not closed: closed=%v doc=%s", f.closed, rows[0].DocumentID)
	}
	// Finishing again changes nothing.
	if err := f.svc.Poll(ctx); err != nil || len(f.closed) != 1 {
		t.Fatalf("a second poll closed again: %v %v", err, f.closed)
	}
}

func TestAnEnrollmentThatFailsIsRetriedByThePoll(t *testing.T) {
	f := setup(t)
	ctx := context.Background()
	_ = f.svc.SeedAssigners(ctx, f.org, []string{"boss@example.invalid"})
	f.pl.down = true
	res, _ := f.svc.Assign(ctx, university.AssignInput{OrgID: f.org, AssignerID: f.boss, People: []string{f.emp}, Course: "safety-101"}, f.task(t))
	if res[0].Err != nil {
		t.Fatalf("a platform that is down lost the assignment: %v", res[0].Err)
	}
	rows, _ := f.svc.ForPerson(ctx, f.org, f.emp)
	if rows[0].Status != university.StatusAssigned || rows[0].EnrollError == "" {
		t.Fatalf("a failed enrollment should wait with its reason: %+v", rows[0])
	}
	f.pl.down = false
	if err := f.svc.Poll(ctx); err != nil {
		t.Fatal(err)
	}
	rows, _ = f.svc.ForPerson(ctx, f.org, f.emp)
	if rows[0].Status != university.StatusEnrolled || !f.pl.enrolled["emp@example.invalid|safety-101"] {
		t.Fatalf("the poll did not finish the enrollment: %+v", rows[0])
	}
}

func TestASignedMessageClosesTheTask(t *testing.T) {
	f := setup(t)
	ctx := context.Background()
	_ = f.svc.SeedAssigners(ctx, f.org, []string{"boss@example.invalid"})
	_, _ = f.svc.Assign(ctx, university.AssignInput{OrgID: f.org, AssignerID: f.boss, People: []string{f.emp}, Course: "safety-101"}, f.task(t))
	body := `{"user":"EMP@example.invalid","course":"safety-101","certificate":"CERT-2","completed_on":"2026-12-17"}`
	r := httptest.NewRequest(http.MethodPost, "/api/university/completed", strings.NewReader(body))
	r.Header.Set(university.SignatureHeader, university.Sign("s3cret", []byte(body)))
	w := httptest.NewRecorder()
	f.svc.Completed(w, r)
	if w.Code != http.StatusOK || !strings.Contains(w.Body.String(), `"closed":1`) {
		t.Fatalf("status %d body %s", w.Code, w.Body.String())
	}
	if len(f.closed) != 1 {
		t.Fatalf("the task was not closed: %v", f.closed)
	}
}

func TestTheLastAssignerStays(t *testing.T) {
	f := setup(t)
	ctx := context.Background()
	_ = f.svc.SeedAssigners(ctx, f.org, []string{"boss@example.invalid"})
	if err := f.svc.RemoveAssigner(ctx, f.org, f.boss, f.boss); err == nil {
		t.Fatal("the last assigner was removed")
	}
	if err := f.svc.AddAssigner(ctx, f.org, f.boss, f.emp); err != nil {
		t.Fatal(err)
	}
	if err := f.svc.RemoveAssigner(ctx, f.org, f.boss, f.emp); err != nil {
		t.Fatal(err)
	}
}
