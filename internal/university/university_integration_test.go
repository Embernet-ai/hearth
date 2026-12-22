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
	down      bool
	statusErr error
	enrolled  map[string]bool
	done      map[string]university.Progress
	keep      map[string]string // enrollments the platform keeps, with its reason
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
func (f *fakePlatform) Unenroll(_ context.Context, u, c string) (string, error) {
	if r := f.keep[key(u, c)]; r != "" {
		return r, nil
	}
	if !f.enrolled[key(u, c)] {
		return "not enrolled", nil
	}
	delete(f.enrolled, key(u, c))
	return "", nil
}
func (f *fakePlatform) Status(_ context.Context, pairs []university.Pair) ([]university.Progress, error) {
	if f.statusErr != nil {
		return nil, f.statusErr
	}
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

// Training admin follows Executive both ways, and takes back only what the sync gave.
func TestTrainingAdminFollowsExecutiveBothWays(t *testing.T) {
	f := setup(t)
	ctx := context.Background()
	exec := func(q string, a ...any) {
		t.Helper()
		if _, err := f.pools.Web.Exec(ctx, q, a...); err != nil {
			t.Fatalf("setup: %v", err)
		}
	}
	person := func(name, email string) string {
		id := uuid.NewString()
		exec(`INSERT INTO principals (id, org_id, kind, display_name, handle) VALUES ($1,$2,'user',$3,$4)`, id, f.org, name, name+"-"+id[:8])
		exec(`INSERT INTO local_credentials (principal_id, org_id, email, password_hash) VALUES ($1,$2,$3,'x')`, id, f.org, email)
		return id
	}
	lead := person("Lead", "lead@example.invalid")    // joins Executive with edit on Training: raised, then restored
	fresh := person("Fresh", "fresh@example.invalid") // joins with no Training grant: given, then removed
	hand := person("Hand", "hand@example.invalid")    // admin by hand before joining: never touched
	kept := person("Kept", "kept@example.invalid")    // on the keep list: never loses anything
	stays := person("Stays", "stays@example.invalid") // stays in Executive throughout
	ex, fin, hr, tr := uuid.NewString(), uuid.NewString(), uuid.NewString(), uuid.NewString()
	space := func(id, parent, name, kind string) {
		var p any
		if parent != "" {
			p = parent
		}
		exec(`INSERT INTO spaces (id, org_id, parent_id, name, kind, created_by) VALUES ($1,$2,$3,$4,$5,$6)`, id, f.org, p, name, kind, f.boss)
	}
	space(ex, "", "Executive", "area")
	space(fin, ex, "Finance", "area")
	space(hr, ex, "HR", "area")
	space(tr, hr, "Training", "folder")
	grant := func(sp, who, level string) {
		exec(`INSERT INTO grants (id, org_id, entity_type, entity_id, subject_key, level, granted_by) VALUES (gen_random_uuid(),$1,'space',$2,$3,$4,$5)`, f.org, sp, "principal:"+who, level, f.boss)
	}
	svc := university.New(university.Config{DB: f.pools.Web, Keep: []string{"KEPT@example.invalid"}})
	level := func(who string) string {
		var l string
		if err := f.pools.Web.QueryRow(ctx, `SELECT level::text FROM grants WHERE entity_id=$1 AND subject_key=$2`, tr, "principal:"+who).Scan(&l); err != nil {
			return "none"
		}
		return l
	}
	run := func() {
		t.Helper()
		for i := 0; i < 2; i++ { // the second pass changes nothing
			if _, err := svc.EnsureTrainingAdmins(ctx, f.org); err != nil {
				t.Fatal(err)
			}
		}
	}
	t.Cleanup(func() {
		c := context.Background()
		for _, q := range []string{`DELETE FROM university_training_admins WHERE org_id=$1`, `DELETE FROM grants WHERE org_id=$1`, `DELETE FROM spaces WHERE org_id=$1 AND parent_id IS NOT NULL AND name='Training'`,
			`DELETE FROM spaces WHERE org_id=$1 AND parent_id IS NOT NULL`, `DELETE FROM spaces WHERE org_id=$1`} {
			_, _ = f.pools.Web.Exec(c, q, f.org)
		}
		for _, id := range []string{lead, fresh, hand, kept, stays} {
			_, _ = f.pools.Web.Exec(c, `DELETE FROM local_credentials WHERE principal_id=$1`, id)
			_, _ = f.pools.Web.Exec(c, `DELETE FROM principals WHERE id=$1`, id)
		}
	})

	grant(ex, stays, "edit")
	grant(tr, lead, "edit")
	grant(tr, hand, "admin")
	grant(tr, kept, "edit")
	grant(fin, lead, "edit")
	grant(fin, fresh, "edit")
	grant(hr, hand, "edit")
	grant(fin, kept, "edit")
	run()
	for who, want := range map[string]string{stays: "admin", lead: "admin", fresh: "admin", hand: "admin", kept: "admin"} {
		if got := level(who); got != want {
			t.Fatalf("joined: %s has %s on Training, want %s", who, got, want)
		}
	}

	// They all leave Executive.
	exec(`DELETE FROM grants WHERE entity_id IN ($1,$2)`, fin, hr)
	run()
	if got := level(lead); got != "edit" {
		t.Errorf("a person who left should be back to what they held (edit), is %s", got)
	}
	if got := level(fresh); got != "none" {
		t.Errorf("a person the sync gave Training to from nothing should have none after leaving, has %s", got)
	}
	if got := level(hand); got != "admin" {
		t.Errorf("an admin given by hand was taken: %s", got)
	}
	if got := level(kept); got != "admin" {
		t.Errorf("somebody on the keep list lost their Training admin: %s", got)
	}
	if got := level(stays); got != "admin" {
		t.Errorf("somebody still in Executive lost it: %s", got)
	}

	// An Executive with nobody in it changes nothing.
	exec(`DELETE FROM grants WHERE entity_id=$1`, ex)
	before := level(stays)
	run()
	if level(stays) != before {
		t.Errorf("an empty Executive changed a grant")
	}
}

func TestRescheduleMovesTheAssignmentTheTaskAndTellsThePerson(t *testing.T) {
	f := setup(t)
	ctx := context.Background()
	_ = f.svc.SeedAssigners(ctx, f.org, []string{"boss@example.invalid"})
	old := time.Date(2027, 1, 18, 23, 59, 0, 0, time.UTC)
	in := university.AssignInput{OrgID: f.org, AssignerID: f.boss, People: []string{f.emp}, Course: "safety-101", CourseTitle: "Safety 101", DueAt: &old}
	if _, err := f.svc.Assign(ctx, in, f.task(t)); err != nil {
		t.Fatal(err)
	}
	nd := time.Date(2027, 1, 29, 23, 59, 0, 0, time.UTC)
	var movedDoc string
	var moved, told int
	move := func(_ context.Context, doc string, d *time.Time) error { moved++; movedDoc = doc; return nil }
	note := func(_ context.Context, _, title string, d *time.Time) error { told++; return nil }

	if _, err := f.svc.Reschedule(ctx, f.org, f.emp, f.emp, "safety-101", &nd, move, note); err != university.ErrNotAssigner {
		t.Fatalf("a person who is not an assigner got %v, want ErrNotAssigner", err)
	}
	changed, err := f.svc.Reschedule(ctx, f.org, f.boss, f.emp, "safety-101", &nd, move, note)
	if err != nil || !changed {
		t.Fatalf("changed %v err %v", changed, err)
	}
	var got time.Time
	if err := f.pools.Web.QueryRow(ctx, `SELECT due_at FROM university_assignments WHERE org_id=$1 AND principal_id=$2`, f.org, f.emp).Scan(&got); err != nil || !got.Equal(nd) {
		t.Fatalf("due_at %v, want %v (%v)", got, nd, err)
	}
	if moved != 1 || told != 1 || movedDoc == "" {
		t.Fatalf("task moved %d, person told %d, doc %q", moved, told, movedDoc)
	}
	// The same date again is left alone: no second move, no second note.
	if changed, err := f.svc.Reschedule(ctx, f.org, f.boss, f.emp, "safety-101", &nd, move, note); err != nil || changed || moved != 1 || told != 1 {
		t.Fatalf("a date already set must be left alone: %v %v moved %d told %d", changed, err, moved, told)
	}
	if _, err := f.svc.Reschedule(ctx, f.org, f.boss, f.emp, "no-such-course", &nd, move, note); err == nil {
		t.Fatal("a person with no open assignment of the course must be refused")
	}
}

// certPlatform is the fake platform that can also print a certificate.
type certPlatform struct {
	*fakePlatform
	printed []string
}

func (c *certPlatform) CertificatePDF(_ context.Context, cert string) (*university.CertificatePDF, error) {
	c.printed = append(c.printed, cert)
	return &university.CertificatePDF{Filename: "Safety-101-Certificate-Emp-Example.pdf", PDF: []byte("%PDF-1.7\nx")}, nil
}

func TestAFinishedCourseFilesItsCertificateOnceUnderARealFileName(t *testing.T) {
	f := setup(t)
	ctx := context.Background()
	cp := &certPlatform{fakePlatform: f.pl}
	log := slog.New(slog.NewTextHandler(io.Discard, nil))
	svc := university.New(university.Config{DB: f.pools.Web, Platform: cp, WebhookSecret: "s3cret", Log: log,
		CloseTask: func(context.Context, string, string, string) error { return nil }})
	var filed []university.CertFile
	fail := true
	svc.SetCertificateFiler(func(_ context.Context, c university.CertFile) (string, error) {
		if fail {
			return "", context.DeadlineExceeded
		}
		filed = append(filed, c)
		return "file-" + c.PersonID[:8], nil
	})
	_ = svc.SeedAssigners(ctx, f.org, []string{"boss@example.invalid"})
	in := university.AssignInput{OrgID: f.org, AssignerID: f.boss, People: []string{f.emp}, Course: "safety-101", CourseTitle: "Safety 101"}
	if _, err := svc.Assign(ctx, in, f.task(t)); err != nil {
		t.Fatal(err)
	}
	// The certificate comes with the finish. The filer fails once: the finish stands and nothing is filed.
	if n, err := svc.Complete(ctx, "emp@example.invalid", "safety-101", "CERT-7", time.Now()); err != nil || n != 1 {
		t.Fatalf("complete: %d %v", n, err)
	}
	if len(filed) != 0 {
		t.Fatalf("filed despite the failure: %v", filed)
	}
	// The next poll retries and files it, once, with the platform's file name, on the right person, as the assigner.
	fail = false
	if err := svc.Poll(ctx); err != nil {
		t.Fatal(err)
	}
	if len(filed) != 1 || filed[0].Filename != "Safety-101-Certificate-Emp-Example.pdf" || filed[0].PersonID != f.emp || filed[0].ActorID != f.boss || filed[0].Name != "Safety 101 certificate" {
		t.Fatalf("filed: %+v", filed)
	}
	for i := 0; i < 2; i++ {
		_ = svc.Poll(ctx)
		_, _ = svc.Complete(ctx, "emp@example.invalid", "safety-101", "CERT-7", time.Now())
	}
	if len(filed) != 1 || len(cp.printed) != 2 {
		t.Fatalf("a second sweep filed again: filed %d, printed %v", len(filed), cp.printed)
	}
}

func TestACertificateThatArrivesAfterTheFinishIsRecordedAndFiled(t *testing.T) {
	f := setup(t)
	ctx := context.Background()
	cp := &certPlatform{fakePlatform: f.pl}
	svc := university.New(university.Config{DB: f.pools.Web, Platform: cp, WebhookSecret: "s3cret", Log: slog.New(slog.NewTextHandler(io.Discard, nil)),
		CloseTask: func(context.Context, string, string, string) error { return nil }})
	var filed int
	svc.SetCertificateFiler(func(context.Context, university.CertFile) (string, error) { filed++; return "file-1", nil })
	_ = svc.SeedAssigners(ctx, f.org, []string{"boss@example.invalid"})
	in := university.AssignInput{OrgID: f.org, AssignerID: f.boss, People: []string{f.emp}, Course: "safety-101", CourseTitle: "Safety 101"}
	if _, err := svc.Assign(ctx, in, f.task(t)); err != nil {
		t.Fatal(err)
	}
	_, _ = svc.Complete(ctx, "emp@example.invalid", "safety-101", "", time.Now()) // finished by progress, no certificate yet
	if filed != 0 {
		t.Fatal("filed with no certificate")
	}
	_, _ = svc.Complete(ctx, "emp@example.invalid", "safety-101", "CERT-8", time.Now()) // the certificate arrives
	rows, _ := svc.ForPerson(ctx, f.org, f.emp)
	if filed != 1 || rows[0].Certificate != "CERT-8" {
		t.Fatalf("filed %d, certificate %q", filed, rows[0].Certificate)
	}
}

func TestUnassignTakesBackOnlyAnOpenAssignmentAndOnlyForAnAssigner(t *testing.T) {
	f := setup(t)
	ctx := context.Background()
	_ = f.svc.SeedAssigners(ctx, f.org, []string{"boss@example.invalid"})
	in := university.AssignInput{OrgID: f.org, AssignerID: f.boss, People: []string{f.emp}, Course: "safety-101", CourseTitle: "Safety 101"}
	if _, err := f.svc.Assign(ctx, in, f.task(t)); err != nil {
		t.Fatal(err)
	}
	if _, err := f.svc.Unassign(ctx, f.org, f.emp, f.emp, "safety-101"); err != university.ErrNotAssigner {
		t.Fatalf("a person who is not an assigner got %v", err)
	}
	f.pl.keep = map[string]string{"emp@example.invalid|safety-101": "the person has progress or a certificate, so the enrollment stays"}
	if _, err := f.svc.Unassign(ctx, f.org, f.boss, f.emp, "safety-101"); err == nil {
		t.Fatal("an enrollment the platform keeps was unassigned anyway")
	}
	if rows, _ := f.svc.ForPerson(ctx, f.org, f.emp); len(rows) != 1 {
		t.Fatalf("the assignment went although the platform kept the enrollment: %+v", rows)
	}
	f.pl.keep = nil
	doc, err := f.svc.Unassign(ctx, f.org, f.boss, f.emp, "safety-101")
	if f.pl.enrolled["emp@example.invalid|safety-101"] {
		t.Error("the platform enrollment was not taken back")
	}
	if err != nil || doc == "" {
		t.Fatalf("unassign: %q %v", doc, err)
	}
	if rows, _ := f.svc.ForPerson(ctx, f.org, f.emp); len(rows) != 0 {
		t.Fatalf("the assignment is still there: %+v", rows)
	}
	if _, err := f.svc.Unassign(ctx, f.org, f.boss, f.emp, "safety-101"); err == nil {
		t.Error("taking back what is not there reported success")
	}
}
