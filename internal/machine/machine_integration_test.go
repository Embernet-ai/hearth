package machine_test

// The Machine against a real Postgres: the rules for who is named, the lock on its channel, and that a morning posts once.

import (
	"context"
	"errors"
	"log/slog"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/Embernet-ai/hearth/internal/channels"
	"github.com/Embernet-ai/hearth/internal/core"
	"github.com/Embernet-ai/hearth/internal/machine"
	"github.com/Embernet-ai/hearth/internal/platform/pg"
	"github.com/Embernet-ai/hearth/internal/platform/pg/pgtest"
)

type fx struct {
	t    *testing.T
	ctx  context.Context
	pool *pgxpool.Pool
	org  string
	svc  *machine.Service
	chat *channels.Service
	info *machine.Info
	ids  map[string]string
	exec func(string, ...any)
	site string
}

func setup(t *testing.T) *fx {
	t.Helper()
	dsn := pgtest.Database(t, "hearth_machine_test")
	ctx := context.Background()
	pools, err := pg.Open(ctx, pg.DefaultOptions(dsn))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(pools.Close)
	if err := pg.Migrate(ctx, pools, slog.New(slog.NewTextHandler(os.Stderr, &slog.HandlerOptions{Level: slog.LevelError}))); err != nil {
		t.Fatal(err)
	}
	f := &fx{t: t, ctx: ctx, pool: pools.Web, org: uuid.NewString(), ids: map[string]string{}}
	f.exec = func(q string, args ...any) {
		t.Helper()
		if _, err := pools.Web.Exec(ctx, q, args...); err != nil {
			t.Fatalf("%s: %v", q, err)
		}
	}
	f.exec(`INSERT INTO orgs (id, slug, name) VALUES ($1, $2, 'Machine Co')`, f.org, "mc-"+f.org[:8])
	// People made long before any day the tests ask about, so the "was here that day" rule does not hide them.
	for _, n := range []string{"ana", "ben", "cara", "dan", "eve"} {
		id := uuid.NewString()
		f.ids[n] = id
		f.exec(`INSERT INTO principals (id, org_id, kind, display_name, handle, created_at) VALUES ($1,$2,'user',$3,$4,'2020-01-01')`,
			id, f.org, strings.ToUpper(n[:1])+n[1:], n)
	}
	f.chat = channels.New(pools.Web, nil)
	f.svc = machine.New(pools.Web, f.chat, "https://hearth.test", slog.New(slog.NewTextHandler(os.Stderr, &slog.HandlerOptions{Level: slog.LevelError})))
	f.info, err = f.svc.Ensure(ctx, f.org)
	if err != nil {
		t.Fatal(err)
	}
	company, hr := uuid.NewString(), f.ids["ana"]
	f.site = uuid.NewString()
	f.exec(`INSERT INTO companies (id, org_id, name, created_by) VALUES ($1,$2,'Plant Co',$3)`, company, f.org, hr)
	f.exec(`INSERT INTO company_sites (id, org_id, company_id, name, created_by) VALUES ($1,$2,$3,'Plant One',$4)`, f.site, f.org, company, hr)
	return f
}

var ny = func() *time.Location { l, _ := time.LoadLocation("America/New_York"); return l }()

// at is a moment in the org's zone.
func at(day string, hm string) time.Time {
	t, err := time.ParseInLocation("2006-01-02 15:04", day+" "+hm, ny)
	if err != nil {
		panic(err)
	}
	return t
}

func (f *fx) report(person, day string) {
	f.t.Helper()
	space := uuid.NewString()
	f.exec(`INSERT INTO spaces (id, org_id, kind, name, created_by) VALUES ($1,$2,'folder','Reports '||$4,$3)`, space, f.org, f.ids[person], space[:8])
	f.exec(`INSERT INTO documents (id, org_id, kind, title, space_id, owner_id, created_by, updated_by, report_date) VALUES ($1,$2,'daily_report','Daily report',$3,$4,$4,$4,$5::date)`,
		uuid.NewString(), f.org, space, f.ids[person], day)
}

func (f *fx) posts() []string {
	f.t.Helper()
	msgs, err := f.chat.ChannelTimeline(f.ctx, f.org, f.ids["ana"], f.info.ChannelID, 100)
	if err != nil {
		f.t.Fatal(err)
	}
	var out []string
	for _, m := range msgs {
		out = append(out, m.Body)
	}
	return out
}

func (f *fx) tick(now time.Time) int {
	f.t.Helper()
	n, err := f.svc.TickOrg(f.ctx, f.org, now)
	if err != nil {
		f.t.Fatal(err)
	}
	return n
}

// Wednesday 2030-03-13, so Tuesday 12 is the day before, Friday 8 is the Friday before it, and Monday 11 follows the weekend.
const (
	tue = "2030-03-12"
	wed = "2030-03-13"
	fri = "2030-03-08"
	sat = "2030-03-09"
	sun = "2030-03-10"
	mon = "2030-03-11"
)

func TestEveryInstallGetsTheLockedChannelAndEveryoneIsInIt(t *testing.T) {
	f := setup(t)
	// A person who joins later is in the channel after the next pass, and the second call changes nothing.
	late := uuid.NewString()
	f.exec(`INSERT INTO principals (id, org_id, kind, display_name, handle) VALUES ($1,$2,'user','Late','late')`, late, f.org)
	guest := uuid.NewString()
	f.exec(`INSERT INTO principals (id, org_id, kind, display_name, handle, guest, contractor) VALUES ($1,$2,'user','Gus','gus',true,true)`, guest, f.org)
	again, err := f.svc.Ensure(f.ctx, f.org)
	if err != nil || again.ChannelID != f.info.ChannelID || again.PrincipalID != f.info.PrincipalID {
		t.Fatalf("ensure twice: %+v %v", again, err)
	}
	for _, p := range []string{f.ids["ana"], f.ids["eve"], late} {
		ok, err := f.chat.IsMember(f.ctx, f.info.ChannelID, p)
		if err != nil || !ok {
			t.Errorf("%s is not in The Machine: %v", p, err)
		}
	}
	if ok, _ := f.chat.IsMember(f.ctx, f.info.ChannelID, guest); ok {
		t.Error("a guest is in the company's channel")
	}
	c, err := f.chat.Get(f.ctx, f.org, f.ids["ana"], f.info.ChannelID)
	if err != nil || !c.System || c.Name != machine.Name || c.Visibility != channels.Public {
		t.Fatalf("the channel: %+v %v", c, err)
	}
}

func TestNobodyButTheSystemPostsInTheMachine(t *testing.T) {
	f := setup(t)
	ana := core.Subjects{{Kind: core.SubjectPrincipal, ID: f.ids["ana"]}}
	if _, err := f.chat.Post(f.ctx, f.org, ana, channels.PostParams{ChannelID: f.info.ChannelID, Body: "hello"}); !errors.Is(err, channels.ErrLocked) {
		t.Fatalf("a person posted in The Machine: %v", err)
	}
	m, err := f.svc.PostAs(f.ctx, f.org, f.ids["ana"], "System check")
	if err != nil {
		t.Fatal(err)
	}
	// A reply is a post too, and so are edit, delete and restore, even for an owner of the channel.
	if _, err := f.chat.Post(f.ctx, f.org, ana, channels.PostParams{ChannelID: f.info.ChannelID, ParentID: m.ID, Body: "reply"}); !errors.Is(err, channels.ErrLocked) {
		t.Errorf("a person replied: %v", err)
	}
	if err := f.chat.Edit(f.ctx, f.org, ana, m.ID, "edited"); !errors.Is(err, channels.ErrLocked) {
		t.Errorf("a person edited: %v", err)
	}
	if err := f.chat.Delete(f.ctx, f.org, ana, m.ID); !errors.Is(err, channels.ErrLocked) {
		t.Errorf("a person deleted: %v", err)
	}
	if err := f.chat.Restore(f.ctx, f.org, ana, m.ID); !errors.Is(err, channels.ErrLocked) {
		t.Errorf("a person restored: %v", err)
	}
	if err := f.chat.Leave(f.ctx, f.info.ChannelID, f.ids["ana"]); !errors.Is(err, channels.ErrLocked) {
		t.Errorf("a person left: %v", err)
	}
	if err := f.chat.SetArchived(f.ctx, f.org, f.ids["ana"], f.info.ChannelID, true); !errors.Is(err, channels.ErrLocked) {
		t.Errorf("a person archived it: %v", err)
	}
	// Reactions are the one thing people do there.
	if _, err := f.chat.ToggleReaction(f.ctx, f.org, f.ids["ana"], m.ID, "👍"); err != nil {
		t.Errorf("a reaction was refused: %v", err)
	}
	if got := f.posts(); len(got) != 1 || got[0] != "System check" {
		t.Errorf("the channel reads %v", got)
	}
	// The system's own post is on the audit log with who asked.
	var n int
	if err := f.pool.QueryRow(f.ctx, `SELECT count(*) FROM audit_log WHERE org_id=$1 AND action='machine.post' AND actor_id=$2`, f.org, f.ids["ana"]).Scan(&n); err != nil || n != 1 {
		t.Errorf("audit rows for the post: %d %v", n, err)
	}
}

func TestMondayCoversFridayAndTheMachineNamesWhoHasNotFiled(t *testing.T) {
	f := setup(t)
	f.report("ana", fri)
	f.report("ben", fri)
	// Before 08:00 nothing is due.
	if n := f.tick(at(mon, "07:59")); n != 0 {
		t.Fatalf("ran before its time: %d", n)
	}
	if n := f.tick(at(mon, "08:00")); n != 1 {
		t.Fatalf("ran %d jobs at 08:00", n)
	}
	posts := f.posts()
	if len(posts) != 1 {
		t.Fatalf("posts: %v", posts)
	}
	p := posts[0]
	// Friday only: nobody was on the schedule over the weekend, so Saturday and Sunday ask nobody.
	if !strings.Contains(p, "Friday 8 Mar") || strings.Contains(p, "Saturday") || strings.Contains(p, "Sunday") {
		t.Errorf("Monday should cover Friday alone:\n%s", p)
	}
	for _, who := range []string{"@cara", "@dan", "@eve"} {
		if !strings.Contains(p, who) {
			t.Errorf("%s is not named:\n%s", who, p)
		}
	}
	// Filed means not named.
	for _, who := range []string{"@ana", "@ben"} {
		if strings.Contains(p, who) {
			t.Errorf("%s filed and is named:\n%s", who, p)
		}
	}
	if !strings.Contains(p, "https://hearth.test/reports/daily/new?day=2030-03-08") {
		t.Errorf("no link to file it:\n%s", p)
	}
}

func TestTuesdayCoversMondayAndEveryoneFiledIsAnAllClear(t *testing.T) {
	f := setup(t)
	for _, n := range []string{"ana", "ben", "cara", "dan", "eve"} {
		f.report(n, mon)
	}
	f.tick(at(tue, "08:00"))
	posts := f.posts()
	if len(posts) != 1 || !strings.Contains(posts[0], "Every daily report for Monday 11 Mar is in") {
		t.Fatalf("the all-clear: %v", posts)
	}
	if strings.Contains(posts[0], "@") {
		t.Errorf("an all-clear names somebody: %s", posts[0])
	}
}

func TestAWeekendShiftCountsAndAWeekendWithoutOneDoesNot(t *testing.T) {
	f := setup(t)
	shift := func(person, day, from, to string) {
		f.exec(`INSERT INTO shifts (id, org_id, site_id, principal_id, starts_at, ends_at, created_by) VALUES ($1,$2,$3,$4,$5,$6,$7)`,
			uuid.NewString(), f.org, f.site, f.ids[person], at(day, from), at(day, to), f.ids["ana"])
	}
	shift("cara", sat, "07:00", "15:00") // works Saturday, files nothing
	shift("dan", sun, "07:00", "15:00")  // works Sunday, files
	f.report("dan", sun)
	// A cancelled weekend shift is not an expectation.
	f.exec(`INSERT INTO shifts (id, org_id, site_id, principal_id, starts_at, ends_at, status, created_by) VALUES ($1,$2,$3,$4,$5,$6,'cancelled',$7)`,
		uuid.NewString(), f.org, f.site, f.ids["eve"], at(sat, "07:00"), at(sat, "15:00"), f.ids["ana"])
	for _, n := range []string{"ana", "ben", "cara", "dan", "eve"} {
		f.report(n, fri)
	}
	f.tick(at(mon, "08:00"))
	posts := f.posts()
	if len(posts) != 1 {
		t.Fatalf("posts: %v", posts)
	}
	p := posts[0]
	if !strings.Contains(p, "Saturday 9 Mar") || !strings.Contains(p, "@cara") {
		t.Errorf("the Saturday worker is not named:\n%s", p)
	}
	if strings.Contains(p, "Sunday") || strings.Contains(p, "@dan") || strings.Contains(p, "@eve") || strings.Contains(p, "@ben") {
		t.Errorf("somebody not owed a report is named:\n%s", p)
	}
	if strings.Contains(p, "Friday") {
		t.Errorf("Friday was all filed:\n%s", p)
	}
}

func TestTimeOffAndCompanyHolidaysExcuse(t *testing.T) {
	f := setup(t)
	f.exec(`INSERT INTO time_off_requests (id, org_id, requester_id, starts_on, ends_on, days, kind, status) VALUES ($1,$2,$3,$4::date,$5::date,1,'vacation','approved')`,
		uuid.NewString(), f.org, f.ids["cara"], tue, tue)
	// Pending and denied do not excuse anybody.
	f.exec(`INSERT INTO time_off_requests (id, org_id, requester_id, starts_on, ends_on, days, kind, status) VALUES ($1,$2,$3,$4::date,$5::date,1,'vacation','pending')`,
		uuid.NewString(), f.org, f.ids["dan"], tue, tue)
	f.exec(`INSERT INTO time_off_requests (id, org_id, requester_id, starts_on, ends_on, days, kind, status) VALUES ($1,$2,$3,$4::date,$5::date,1,'vacation','denied')`,
		uuid.NewString(), f.org, f.ids["eve"], tue, tue)
	f.report("ana", tue)
	f.report("ben", tue)
	f.tick(at(wed, "08:00"))
	p := f.posts()[0]
	if strings.Contains(p, "@cara") {
		t.Errorf("approved time off was chased:\n%s", p)
	}
	if !strings.Contains(p, "@dan") || !strings.Contains(p, "@eve") {
		t.Errorf("pending and denied time off excused somebody:\n%s", p)
	}

	// A company holiday excuses everybody: the Thursday after is covered by Friday's morning.
	if err := f.svc.SetHoliday(f.ctx, f.org, f.ids["ana"], "2030-03-14", "Founders day", false); err != nil {
		t.Fatal(err)
	}
	f.tick(at("2030-03-15", "08:00"))
	last := f.posts()[1]
	if !strings.Contains(last, "company holiday") || strings.Contains(last, "@") {
		t.Errorf("a holiday chased somebody:\n%s", last)
	}
	// Taking it off puts the chase back for a day nobody has run yet, and is archived, never deleted.
	if err := f.svc.SetHoliday(f.ctx, f.org, f.ids["ana"], "2030-03-14", "", true); err != nil {
		t.Fatal(err)
	}
	if hs, _ := f.svc.Holidays(f.ctx, f.org); len(hs) != 0 {
		t.Errorf("holidays after removal: %v", hs)
	}
	var archived int
	if err := f.pool.QueryRow(f.ctx, `SELECT count(*) FROM machine_holidays WHERE org_id=$1 AND archived_at IS NOT NULL`, f.org).Scan(&archived); err != nil || archived != 1 {
		t.Errorf("a removed holiday was not archived: %d %v", archived, err)
	}
}

func TestAMorningPostsOnceEvenWhenTheTickRunsAgainAndAfterARestart(t *testing.T) {
	f := setup(t)
	if n := f.tick(at(wed, "08:00")); n != 1 {
		t.Fatalf("first tick ran %d", n)
	}
	for i := 0; i < 3; i++ {
		if n := f.tick(at(wed, "08:01").Add(time.Duration(i) * time.Minute)); n != 0 {
			t.Errorf("tick %d ran again: %d", i, n)
		}
	}
	// A restart is a new service on the same database.
	again := machine.New(f.pool, f.chat, "https://hearth.test", nil)
	if n, err := again.TickOrg(f.ctx, f.org, at(wed, "09:30")); err != nil || n != 0 {
		t.Errorf("after a restart: %d %v", n, err)
	}
	if len(f.posts()) != 1 {
		t.Errorf("posts: %v", f.posts())
	}
	// Late by more than the catch-up window, the day is let go rather than posted in the afternoon.
	if n := f.tick(at("2030-03-14", "15:00")); n != 0 {
		t.Errorf("an afternoon post: %d", n)
	}
	// The next morning it posts again.
	if n := f.tick(at("2030-03-14", "08:00")); n != 1 {
		t.Errorf("next morning: %d", n)
	}
	// A run claimed and never finished is taken over after five minutes, not left stuck.
	f.exec(`DELETE FROM machine_runs WHERE org_id=$1 AND run_day='2030-03-14'`, f.org)
	f.exec(`INSERT INTO machine_runs (job_id, run_day, org_id, status, claimed_at) SELECT id, '2030-03-14', org_id, 'started', now() - interval '10 minutes' FROM machine_jobs WHERE org_id=$1`, f.org)
	if n := f.tick(at("2030-03-14", "08:30")); n != 1 {
		t.Errorf("a stuck claim was not taken over: %d", n)
	}
}

func TestOffSwitchAndSchedule(t *testing.T) {
	f := setup(t)
	off := false
	if _, err := f.svc.SetSettings(f.ctx, f.org, f.ids["ana"], &off, nil); err != nil {
		t.Fatal(err)
	}
	if n := f.tick(at(wed, "08:00")); n != 0 {
		t.Errorf("a switched off Machine ran: %d", n)
	}
	on := true
	zone := "America/Chicago"
	if _, err := f.svc.SetSettings(f.ctx, f.org, f.ids["ana"], &on, &zone); err != nil {
		t.Fatal(err)
	}
	// 08:00 Eastern is 07:00 Chicago: not yet. 09:00 Eastern is 08:00 Chicago: due.
	if n := f.tick(at(wed, "08:00")); n != 0 {
		t.Errorf("ran before 08:00 in Chicago: %d", n)
	}
	if n := f.tick(at(wed, "09:00")); n != 1 {
		t.Errorf("did not run at 08:00 in Chicago: %d", n)
	}
	bad := "Mars/Olympus"
	if _, err := f.svc.SetSettings(f.ctx, f.org, f.ids["ana"], nil, &bad); !errors.Is(err, machine.ErrInvalid) {
		t.Errorf("a bad zone: %v", err)
	}
}

func TestCoveredDays(t *testing.T) {
	d := func(s string) time.Time { t, _ := time.Parse("2006-01-02", s); return t }
	str := func(ds []time.Time) string {
		var s []string
		for _, x := range ds {
			s = append(s, x.Format("Mon"))
		}
		return strings.Join(s, ",")
	}
	weekdays := []int{1, 2, 3, 4, 5}
	for fire, want := range map[string]string{mon: "Fri,Sat,Sun", tue: "Mon", wed: "Tue", "2030-03-14": "Wed", "2030-03-15": "Thu"} {
		if got := str(machine.CoveredDays(weekdays, d(fire))); got != want {
			t.Errorf("fired %s covers %s, want %s", fire, got, want)
		}
	}
	if got := str(machine.CoveredDays([]int{0, 1, 2, 3, 4, 5, 6}, d(mon))); got != "Sun" {
		t.Errorf("every day covers %s", got)
	}
	if got := str(machine.CoveredDays([]int{1}, d(mon))); got != "Mon,Tue,Wed,Thu,Fri,Sat,Sun" {
		t.Errorf("weekly covers %s", got)
	}
}

func TestMoreJobsWithNoCode(t *testing.T) {
	f := setup(t)
	post, err := f.svc.AddJob(f.ctx, f.org, f.ids["ana"], machine.JobParams{Name: "Friday note", Kind: machine.KindPost, RunAt: "08:00", Days: []int{5}, Body: "Lock up the shop floor today."})
	if err != nil {
		t.Fatal(err)
	}
	prompt, err := f.svc.AddJob(f.ctx, f.org, f.ids["ana"], machine.JobParams{Name: "Open work digest", Kind: machine.KindPrompt, RunAt: "08:30", Days: []int{1, 2, 3, 4, 5}, Body: "Summarise what is overdue."})
	if err != nil {
		t.Fatal(err)
	}
	for name, p := range map[string]machine.JobParams{
		"no name":    {Kind: machine.KindPost, Body: "x"},
		"no text":    {Name: "x", Kind: machine.KindPost},
		"bad kind":   {Name: "x", Kind: "shell", Body: "x"},
		"bad time":   {Name: "x", Kind: machine.KindPost, Body: "x", RunAt: "25:00"},
		"bad days":   {Name: "x", Kind: machine.KindPost, Body: "x", Days: []int{9}},
		"dupe days":  {Name: "x", Kind: machine.KindPost, Body: "x", Days: []int{1, 1}},
		"empty note": {Name: "x", Kind: machine.KindPrompt},
	} {
		if _, err := f.svc.AddJob(f.ctx, f.org, f.ids["ana"], p); !errors.Is(err, machine.ErrInvalid) {
			t.Errorf("%s was accepted: %v", name, err)
		}
	}
	// Wednesday: only the prompt is on, and it hands its text over rather than posting.
	f.tick(at(wed, "08:30"))
	if got := f.posts(); len(got) != 1 || !strings.Contains(got[0], "Good morning") {
		t.Fatalf("Wednesday posts: %v", got)
	}
	pend, err := f.svc.Pending(f.ctx, f.org)
	if err != nil || len(pend) != 1 || pend[0].JobID != prompt.ID || pend[0].Prompt != "Summarise what is overdue." || pend[0].Day != wed {
		t.Fatalf("pending: %+v %v", pend, err)
	}
	if _, err := f.svc.CompleteRun(f.ctx, f.org, f.ids["ana"], prompt.ID, "", "sent the digest"); err != nil {
		t.Fatal(err)
	}
	if pend, _ := f.svc.Pending(f.ctx, f.org); len(pend) != 0 {
		t.Errorf("still pending after done: %+v", pend)
	}
	if _, err := f.svc.CompleteRun(f.ctx, f.org, f.ids["ana"], prompt.ID, "", ""); !errors.Is(err, machine.ErrNotFound) {
		t.Errorf("done twice: %v", err)
	}
	// Friday: the fixed message goes out in the channel as the system.
	f.tick(at(fri, "08:00"))
	found := false
	for _, p := range f.posts() {
		if p == "Lock up the shop floor today." {
			found = true
		}
	}
	if !found {
		t.Errorf("the Friday note did not post: %v", f.posts())
	}
	// Change and archive, nothing deleted; every change is on the audit log.
	name, off := "Friday reminder", false
	if j, err := f.svc.ChangeJob(f.ctx, f.org, f.ids["ana"], post.ID, machine.JobPatch{Name: &name, Enabled: &off}); err != nil || j.Name != name || j.Enabled {
		t.Fatalf("change: %+v %v", j, err)
	}
	yes := true
	if j, err := f.svc.ChangeJob(f.ctx, f.org, f.ids["ana"], post.ID, machine.JobPatch{Archived: &yes}); err != nil || j.ArchivedAt == nil {
		t.Fatalf("archive: %+v %v", j, err)
	}
	if jobs, _ := f.svc.Jobs(f.ctx, f.org, false); len(jobs) != 2 {
		t.Errorf("active jobs after archive: %d", len(jobs))
	}
	if jobs, _ := f.svc.Jobs(f.ctx, f.org, true); len(jobs) != 3 {
		t.Errorf("all jobs: %d", len(jobs))
	}
	var n int
	if err := f.pool.QueryRow(f.ctx, `SELECT count(*) FROM audit_log WHERE org_id=$1 AND action LIKE 'machine.%'`, f.org).Scan(&n); err != nil || n < 6 {
		t.Errorf("machine audit rows: %d %v", n, err)
	}
}

// Overdue University training is chased by name, and a morning when nobody is late posts nothing.
func TestOverdueTrainingIsChasedAndASilentMorningPostsNothing(t *testing.T) {
	list := []machine.Overdue{{Name: "Ana Diaz", Handle: "ana", Course: "Safety 101", Due: time.Date(2030, 3, 11, 0, 0, 0, 0, time.UTC)}}
	got := machine.ComposeTrainingOverdue("https://hearth.test", list)
	for _, want := range []string{"past due", "@ana: Safety 101, due Mon 11 Mar", "https://hearth.test/university"} {
		if !strings.Contains(got, want) {
			t.Errorf("the message %q is missing %q", got, want)
		}
	}
	if machine.ComposeTrainingOverdue("https://hearth.test", nil) != "" {
		t.Error("with nobody late the message is not empty, so The Machine would post an all-clear every morning")
	}
}

func TestTheTrainingJobIsAddedOnceAndNameYesterdaysLateOnes(t *testing.T) {
	f := setup(t)
	ctx := context.Background()
	for i := 0; i < 2; i++ {
		if err := f.svc.EnsureTrainingJob(ctx, f.org); err != nil {
			t.Fatal(err)
		}
	}
	jobs, err := f.svc.Jobs(ctx, f.org, false)
	if err != nil {
		t.Fatal(err)
	}
	n := 0
	for _, j := range jobs {
		if j.Kind == machine.KindTrainingOverdue {
			n++
		}
	}
	if n != 1 {
		t.Fatalf("the training job was added %d times, want once", n)
	}
}

type recordingTrainer struct{ days []time.Time }

func (r *recordingTrainer) DailyRoster(_ context.Context, _ string, day time.Time) (string, error) {
	r.days = append(r.days, day)
	return "roster for " + day.Format("2006-01-02"), nil
}

// The roster job is added once, runs every day of the week at 12:00 Eastern, and keeps doing so across the change to daylight saving time:
// noon is 17:00 UTC before it and 16:00 UTC after it.
func TestTheTrainingRosterRunsAtNoonEasternAcrossTheClockChange(t *testing.T) {
	f := setup(t)
	ctx := context.Background()
	for i := 0; i < 2; i++ {
		if err := f.svc.EnsureTrainingJob(ctx, f.org); err != nil {
			t.Fatal(err)
		}
	}
	jobs, err := f.svc.Jobs(ctx, f.org, false)
	if err != nil {
		t.Fatal(err)
	}
	n := 0
	for _, j := range jobs {
		if j.Kind == machine.KindTrainingRoster {
			n++
			if j.RunAt != "12:00" || len(j.Days) != 7 || !j.Enabled {
				t.Fatalf("the roster job is %+v, want on, every day, at 12:00", j)
			}
		}
	}
	if n != 1 {
		t.Fatalf("the roster job was added %d times, want once", n)
	}
	tr := &recordingTrainer{}
	f.svc.SetTrainer(tr)

	// The clocks go forward on Sunday 2027-03-14. Saturday noon is EST (17:00Z), Monday noon is EDT (16:00Z).
	sat, mon := "2027-03-13", "2027-03-15"
	for _, c := range []struct {
		when time.Time
		runs int
	}{
		{time.Date(2027, 3, 13, 16, 59, 0, 0, time.UTC), 0}, // 11:59 in New York
		{time.Date(2027, 3, 13, 17, 0, 0, 0, time.UTC), 1},  // 12:00 EST
		{time.Date(2027, 3, 13, 17, 5, 0, 0, time.UTC), 0},  // the same day again
		{time.Date(2027, 3, 14, 16, 0, 0, 0, time.UTC), 1},  // Sunday, 12:00 EDT: the day itself changed zone
		{time.Date(2027, 3, 15, 15, 59, 0, 0, time.UTC), 0}, // 11:59 EDT
		{time.Date(2027, 3, 15, 16, 0, 0, 0, time.UTC), 1},  // 12:00 EDT, not 13:00
	} {
		// The morning jobs fire on their own days; only the roster is counted here.
		before := len(tr.days)
		f.tick(c.when)
		if got := len(tr.days) - before; got != c.runs {
			t.Fatalf("at %s the roster ran %d times, want %d", c.when.Format(time.RFC3339), got, c.runs)
		}
	}
	if len(tr.days) != 3 || tr.days[0].Format("2006-01-02") != sat || tr.days[2].Format("2006-01-02") != mon {
		t.Fatalf("the roster ran for %v, want Saturday, Sunday and Monday", tr.days)
	}
	rosters := 0
	for _, p := range f.posts() {
		if strings.HasPrefix(p, "roster for ") {
			rosters++
		}
	}
	if rosters != 3 {
		t.Fatalf("the channel holds %d roster posts, want one per noon", rosters)
	}
}

// Somebody marked out of office in Google (a Calendar event or a vacation responder, stored in out_of_office) is not chased, and
// the people around them still are.
func TestOutOfOfficeExcuses(t *testing.T) {
	f := setup(t)
	f.exec(`INSERT INTO out_of_office (principal_id, org_id, source, starts_at, ends_at) VALUES ($1, $2, 'gmail', $3::date - 3, $3::date + 3)`,
		f.ids["dan"], f.org, tue)
	f.report("ana", tue)
	f.report("ben", tue)
	f.tick(at(wed, "08:00"))
	p := f.posts()[0]
	if strings.Contains(p, "@dan") {
		t.Errorf("somebody out of office was chased:\n%s", p)
	}
	if !strings.Contains(p, "@eve") {
		t.Errorf("an out-of-office mark excused somebody else:\n%s", p)
	}
}

// Somebody based in a country owes no daily report on that country's federal holidays, and everybody else still does.
func TestFederalHolidaysOfTheirOwnCountryExcuse(t *testing.T) {
	f := setup(t)
	f.exec(`UPDATE principals SET holiday_country = 'US' WHERE id = $1`, f.ids["dan"])
	f.exec(`UPDATE principals SET holiday_country = 'MX' WHERE id = $1`, f.ids["eve"])
	// Thursday 4 July 2030 is Independence Day in the United States and an ordinary day in Mexico; Friday's morning covers it.
	f.tick(at("2030-07-05", "08:00"))
	p := f.posts()[0]
	if strings.Contains(p, "@dan") || !strings.Contains(p, "@eve") || !strings.Contains(p, "@ana") {
		t.Errorf("4 July 2030:\n%s", p)
	}
	// Monday 16 September 2030 is Mexico's Independence Day and nothing in the United States; Tuesday's morning covers it.
	f.tick(at("2030-09-17", "08:00"))
	q := f.posts()[1]
	if strings.Contains(q, "@eve") || !strings.Contains(q, "@dan") || !strings.Contains(q, "@ana") {
		t.Errorf("16 September 2030:\n%s", q)
	}
}
