package university_test

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/Embernet-ai/hearth/internal/notify"
	"github.com/Embernet-ai/hearth/internal/university"
)

const wantCongrats = "Ada Lovelace is a Hard Target\u2122. Congratulations on completing the training. Red Team approved. Patrick thanks you personally for completing this arduous task."

func TestTheCongratulationIsWordForWord(t *testing.T) {
	if got := university.Congratulation("Ada Lovelace"); got != wantCongrats {
		t.Fatalf("the message is %q, want %q", got, wantCongrats)
	}
	if strings.ContainsAny(wantCongrats, "\u2013\u2014") {
		t.Fatal("the message holds a dash that is not in the words Patrick gave")
	}
}

// staffer adds a person to the test org and says which of them the platform shows as finished.
func (f *fx) staffer(t *testing.T, name, email string, set string) string {
	t.Helper()
	id := uuid.NewString()
	ctx := context.Background()
	if _, err := f.pools.Web.Exec(ctx, `INSERT INTO principals (id, org_id, kind, display_name, handle) VALUES ($1,$2,'user',$3,$4)`, id, f.org, name, "p"+id[:8]); err != nil {
		t.Fatal(err)
	}
	if _, err := f.pools.Web.Exec(ctx, `INSERT INTO local_credentials (principal_id, org_id, email, password_hash) VALUES ($1,$2,$3,'x')`, id, f.org, email); err != nil {
		t.Fatal(err)
	}
	if set != "" {
		if _, err := f.pools.Web.Exec(ctx, `UPDATE principals SET `+set+` WHERE id = $1`, id); err != nil {
			t.Fatal(err)
		}
	}
	return id
}

func (f *fx) finish(email string) {
	f.pl.done[key(email, university.RequiredCourse)] = university.Progress{User: email, Course: university.RequiredCourse, Completed: true, CompletedOn: "2026-11-15"}
}

func (f *fx) alerts(t *testing.T, id string) []string {
	t.Helper()
	rows, err := f.pools.Web.Query(context.Background(), `SELECT title || ' | ' || excerpt FROM notifications WHERE principal_id = $1 AND reason = 'training' ORDER BY created_at`, id)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	var out []string
	for rows.Next() {
		var s string
		if err := rows.Scan(&s); err != nil {
			t.Fatal(err)
		}
		out = append(out, s)
	}
	return out
}

type said struct{ posts []string }

func (f *fx) wire(t *testing.T) *said {
	s := &said{}
	f.svc.SetTraining(university.Training{
		Alerts: notify.New(f.pools.Web), CourseURL: "https://university.test/lms/courses/" + university.RequiredCourse,
		Say: func(_ context.Context, _, body string) error { s.posts = append(s.posts, body); return nil },
	})
	return s
}

// The noon run alerts only the people who still owe the course. Somebody who has finished is never pinged, and neither is a suspended account,
// an automation account, a guest or a contractor. Running noon twice in a day alerts nobody twice and keeps one snapshot.
func TestNoonAlertsOnlyThoseWhoStillOweTheCourse(t *testing.T) {
	f := setup(t)
	ctx := context.Background()
	say := f.wire(t)
	done := f.staffer(t, "Done Person", "done@fireballz.invalid", "")
	owes := f.staffer(t, "Owes Person", "owes@fireballz.invalid", "")
	susp := f.staffer(t, "Suspended Person", "susp@fireballz.invalid", "status = 'suspended'")
	auto := f.staffer(t, "CRM Automation", "auto@fireballz.invalid", "automation = true")
	guest := f.staffer(t, "Guest Person", "guest@fireballz.invalid", "guest = true, contractor = true")
	contr := f.staffer(t, "Contractor Person", "contr@fireballz.invalid", "contractor = true")
	f.finish("done@fireballz.invalid")
	for _, e := range []string{"boss@example.invalid", "emp@example.invalid"} {
		f.finish(e)
	}

	day := time.Date(2026, 12, 22, 0, 0, 0, 0, time.UTC)
	msg, err := f.svc.DailyRoster(ctx, f.org, day)
	if err != nil {
		t.Fatal(err)
	}
	if got := f.alerts(t, owes); len(got) != 1 || !strings.Contains(got[0], "https://university.test/lms/courses/security-awareness-and-cui-handling") ||
		!strings.Contains(got[0], "Please finish Security Awareness and CUI Handling") {
		t.Fatalf("the person who owes it got %q, want one Alert with the course link", got)
	}
	for name, id := range map[string]string{"done": done, "suspended": susp, "automation": auto, "guest": guest, "contractor": contr, "boss": f.boss, "emp": f.emp} {
		if got := f.alerts(t, id); len(got) != 0 {
			t.Errorf("%s was pinged: %q", name, got)
		}
	}
	if !strings.Contains(msg, "Owes Person") || strings.Contains(msg, "Done Person") || strings.Contains(msg, "CRM Automation") || strings.Contains(msg, "Suspended") {
		t.Fatalf("the roster is %q", msg)
	}
	if !strings.HasPrefix(msg, "\"The following are not Hard Targets. Fix yourselves. Complete the CyberSecurity Training it is Mandatory.\"\n- Patrick Ryan, CTO\n\nSecurity training roster") {
		t.Fatalf("the roster does not open with Patrick's words: %q", msg)
	}
	if !strings.Contains(msg, "1 of 4 staff still owe") {
		t.Fatalf("the roster counts are wrong: %q", msg)
	}
	if len(say.posts) != 0 {
		t.Fatalf("the first look at the course posted %q; nobody finished after shipping", say.posts)
	}

	if _, err := f.svc.DailyRoster(ctx, f.org, day); err != nil {
		t.Fatal(err)
	}
	if got := f.alerts(t, owes); len(got) != 1 {
		t.Fatalf("noon twice in a day alerted %d times", len(got))
	}
	// The next noon alerts again, and the history keeps both days.
	if _, err := f.svc.DailyRoster(ctx, f.org, day.AddDate(0, 0, 1)); err != nil {
		t.Fatal(err)
	}
	if got := f.alerts(t, owes); len(got) != 2 {
		t.Fatalf("the next noon alerted %d times in all, want 2", len(got))
	}
	hist, err := f.svc.RosterHistory(ctx, f.org, 10)
	if err != nil || len(hist) != 2 || hist[0].Day != "2026-12-23" || hist[0].Owed != 1 || hist[0].Completed != 3 || hist[0].Total != 4 ||
		len(hist[0].People) != 1 || hist[0].People[0].Name != "Owes Person" {
		t.Fatalf("history = %+v, %v", hist, err)
	}
}

// What was finished before this shipped is the baseline: nothing goes out for it. Somebody who finishes afterwards gets exactly one Alert with the
// exact words and one post, however many times the sweep runs, and once they are done the noon run leaves them alone.
func TestExistingCompletionsGetNoCongratulationsAndANewOneGetsExactlyOne(t *testing.T) {
	f := setup(t)
	ctx := context.Background()
	say := f.wire(t)
	before := f.staffer(t, "Ada Early", "early@fireballz.invalid", "")
	later := f.staffer(t, "Ada Lovelace", "later@fireballz.invalid", "")
	f.finish("early@fireballz.invalid")
	f.finish("boss@example.invalid")
	f.finish("emp@example.invalid")

	for i := 0; i < 2; i++ {
		if err := f.svc.SweepTraining(ctx, f.org); err != nil {
			t.Fatal(err)
		}
	}
	if len(say.posts) != 0 || len(f.alerts(t, before)) != 0 || len(f.alerts(t, f.boss)) != 0 || len(f.alerts(t, f.emp)) != 0 {
		t.Fatalf("people who had finished before this shipped were congratulated: %q", say.posts)
	}

	f.finish("later@fireballz.invalid")
	for i := 0; i < 3; i++ {
		if err := f.svc.SweepTraining(ctx, f.org); err != nil {
			t.Fatal(err)
		}
	}
	got := f.alerts(t, later)
	if len(got) != 1 || got[0] != wantCongrats+" | " {
		t.Fatalf("the Alert is %q, want exactly %q", got, wantCongrats)
	}
	if len(say.posts) != 1 || say.posts[0] != wantCongrats {
		t.Fatalf("the channel got %q, want the one message", say.posts)
	}
	if len(f.alerts(t, before)) != 0 {
		t.Fatal("the person who finished before was congratulated after all")
	}

	// A finished person is not in the noon run.
	if _, err := f.svc.DailyRoster(ctx, f.org, time.Date(2026, 12, 22, 0, 0, 0, 0, time.UTC)); err != nil {
		t.Fatal(err)
	}
	if got := f.alerts(t, later); len(got) != 1 {
		t.Fatalf("the person who finished was pinged at noon: %q", got)
	}
}

// A platform that forgets somebody never puts them back on the list: finished is final once Hearth has seen it.
func TestAFinishedPersonStaysFinishedIfThePlatformForgets(t *testing.T) {
	f := setup(t)
	ctx := context.Background()
	f.wire(t)
	f.finish("boss@example.invalid")
	if err := f.svc.SweepTraining(ctx, f.org); err != nil {
		t.Fatal(err)
	}
	delete(f.pl.done, key("boss@example.invalid", university.RequiredCourse))
	if _, err := f.svc.DailyRoster(ctx, f.org, time.Date(2026, 12, 22, 0, 0, 0, 0, time.UTC)); err != nil {
		t.Fatal(err)
	}
	if got := f.alerts(t, f.boss); len(got) != 0 {
		t.Fatalf("a finished person was pinged after the platform forgot them: %q", got)
	}
	if got := f.alerts(t, f.emp); len(got) != 1 {
		t.Fatalf("the person who owes it got %d Alerts, want 1", len(got))
	}
}

// When the platform cannot be read, the noon run pings nobody, posts nothing and records no snapshot, and a person who finished is not put on the list.
func TestAFailedProgressReadPingsNobody(t *testing.T) {
	f := setup(t)
	ctx := context.Background()
	f.wire(t)
	done := f.staffer(t, "Done Person", "done@fireballz.invalid", "")
	owes := f.staffer(t, "Owes Person", "owes@fireballz.invalid", "")
	f.finish("done@fireballz.invalid")
	f.pl.statusErr = errors.New("university: read progress: 403 PermissionError")

	day := time.Date(2026, 12, 22, 0, 0, 0, 0, time.UTC)
	msg, err := f.svc.DailyRoster(ctx, f.org, day)
	if err == nil || msg != "" {
		t.Fatalf("a failed read gave %q, %v; it must fail with no post", msg, err)
	}
	for name, id := range map[string]string{"done": done, "owes": owes, "boss": f.boss, "emp": f.emp} {
		if got := f.alerts(t, id); len(got) != 0 {
			t.Errorf("%s was pinged on a failed read: %q", name, got)
		}
	}
	if hist, err := f.svc.RosterHistory(ctx, f.org, 10); err != nil || len(hist) != 0 {
		t.Fatalf("a failed read left a snapshot: %+v, %v", hist, err)
	}
	// The sweep fails the same way and writes no baseline.
	if err := f.svc.SweepTraining(ctx, f.org); err == nil {
		t.Fatal("the sweep did not fail on a failed read")
	}
	var n int
	if err := f.pools.Web.QueryRow(ctx, `SELECT count(*) FROM training_watch WHERE org_id = $1`, f.org).Scan(&n); err != nil || n != 0 {
		t.Fatalf("a failed read wrote a baseline: %d, %v", n, err)
	}
	// Once the platform answers again, noon works as before.
	f.pl.statusErr = nil
	if _, err := f.svc.DailyRoster(ctx, f.org, day); err != nil {
		t.Fatal(err)
	}
	if got := f.alerts(t, owes); len(got) != 1 {
		t.Fatalf("after the platform came back the person who owes got %d Alerts", len(got))
	}
	if got := f.alerts(t, done); len(got) != 0 {
		t.Fatalf("the person who finished was pinged: %q", got)
	}
}
