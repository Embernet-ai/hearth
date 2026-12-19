package calendar_test

import (
	"context"
	"errors"
	"log/slog"
	"os"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/Embernet-ai/hearth/internal/calendar"
	"github.com/Embernet-ai/hearth/internal/platform/pg"
)

type sfx struct {
	store          calendar.Store
	rep            calendar.Repeater
	org            string
	owner, friend  string
	editor, nobody string
	pools          *pg.Pools
}

func setupSeries(t *testing.T) *sfx {
	t.Helper()
	dsn := os.Getenv("TEST_DATABASE_URL")
	if dsn == "" {
		t.Skip("TEST_DATABASE_URL not set")
	}
	ctx := context.Background()
	pools, err := pg.Open(ctx, pg.DefaultOptions(dsn))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(pools.Close)
	if err := pg.Migrate(ctx, pools, slog.New(slog.NewTextHandler(os.Stderr, &slog.HandlerOptions{Level: slog.LevelError}))); err != nil {
		t.Fatal(err)
	}
	f := &sfx{org: uuid.NewString(), owner: uuid.NewString(), friend: uuid.NewString(), editor: uuid.NewString(), nobody: uuid.NewString(), pools: pools}
	for _, q := range []string{`INSERT INTO orgs (id, slug, name) VALUES ($1,$2,'Series Test')`} {
		if _, err := pools.Web.Exec(ctx, q, f.org, "se-"+f.org[:8]); err != nil {
			t.Fatal(err)
		}
	}
	for i, p := range []string{f.owner, f.friend, f.editor, f.nobody} {
		if _, err := pools.Web.Exec(ctx, `INSERT INTO principals (id, org_id, kind, display_name) VALUES ($1,$2,'user',$3)`, p, f.org, []string{"Owner", "Friend", "Editor", "Nobody"}[i]); err != nil {
			t.Fatal(err)
		}
	}
	svc := calendar.New(pools.Web)
	f.store = calendar.WithSeries(svc, calendar.NewSeries(pools.Web, nil))
	f.rep = f.store.(calendar.Repeater)
	sh := f.store.(calendar.Sharing)
	if err := sh.Share(ctx, f.org, f.owner, "person", f.friend, false); err != nil {
		t.Fatal(err)
	}
	if err := sh.Share(ctx, f.org, f.owner, "person", f.editor, true); err != nil {
		t.Fatal(err)
	}
	return f
}

func (f *sfx) titles(t *testing.T, who string, from, to time.Time) []string {
	t.Helper()
	es, err := f.store.Between(context.Background(), f.org, who, from, to)
	if err != nil {
		t.Fatal(err)
	}
	var out []string
	for _, e := range es {
		out = append(out, e.Title+"@"+e.StartsAt.UTC().Format("01-02T15"))
	}
	return out
}

// A daily series: one occurrence skipped, a later one changed, then "this and following" split, then all, each reading back as it should,
// and every removal can be brought back.
func TestARepeatingEventScopesThisFollowingAndAll(t *testing.T) {
	f := setupSeries(t)
	ctx := context.Background()
	d0 := time.Date(2027, 5, 3, 13, 0, 0, 0, time.UTC)
	win0, win1 := d0.Add(-time.Hour), d0.AddDate(0, 0, 10)
	rule, err := calendar.BuildRule(calendar.RuleForm{Freq: "daily", End: "after", Count: 6, Start: d0})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := f.store.Create(ctx, f.org, f.owner, calendar.Params{Title: "Walk", StartsAt: d0, EndsAt: d0.Add(time.Hour), Rule: rule, TZ: "UTC"}); err != nil {
		t.Fatal(err)
	}
	if got := f.titles(t, f.owner, win0, win1); len(got) != 6 {
		t.Fatalf("six days: %v", got)
	}
	if got := f.titles(t, f.nobody, win0, win1); len(got) != 0 {
		t.Fatalf("a stranger sees it: %v", got)
	}
	es, _ := f.store.Between(ctx, f.org, f.owner, win0, win1)
	day := func(n int) string { return es[n].ID }

	// This event only: day 2 is gone, the others stay.
	if err := f.rep.RemoveScoped(ctx, f.org, f.owner, day(1), calendar.ScopeThis); err != nil {
		t.Fatal(err)
	}
	if got := f.titles(t, f.owner, win0, win1); len(got) != 5 {
		t.Fatalf("after skipping one: %v", got)
	}
	// ...and it comes back.
	if err := f.store.Restore(ctx, f.org, f.owner, day(1)); err != nil {
		t.Fatal(err)
	}
	if got := f.titles(t, f.owner, win0, win1); len(got) != 6 {
		t.Fatalf("after restoring it: %v", got)
	}

	// This event only, changed: day 3 moves to the evening with a new title.
	p := calendar.Params{Title: "Walk (late)", StartsAt: es[2].StartsAt.Add(6 * time.Hour), EndsAt: es[2].StartsAt.Add(7 * time.Hour)}
	if err := f.rep.ChangeScoped(ctx, f.org, f.owner, day(2), calendar.ScopeThis, p); err != nil {
		t.Fatal(err)
	}
	got := f.titles(t, f.owner, win0, win1)
	if len(got) != 6 || got[2] != "Walk (late)@05-05T19" {
		t.Fatalf("one changed: %v", got)
	}

	// This and following: from day 4 on the walk is "Run" an hour earlier. The first three stay Walk, and the count carries (3 left).
	q := calendar.Params{Title: "Run", StartsAt: es[3].StartsAt.Add(-time.Hour), EndsAt: es[3].StartsAt}
	if err := f.rep.ChangeScoped(ctx, f.org, f.owner, day(3), calendar.ScopeFollowing, q); err != nil {
		t.Fatal(err)
	}
	got = f.titles(t, f.owner, win0, win1)
	want := []string{"Walk@05-03T13", "Walk@05-04T13", "Walk (late)@05-05T19", "Run@05-06T12", "Run@05-07T12", "Run@05-08T12"}
	if len(got) != len(want) {
		t.Fatalf("after the split: %v", got)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("after the split: %v want %v", got, want)
		}
	}

	// All events: from the last of the Runs, every event in that series moves an hour later. Walk is untouched.
	es, _ = f.store.Between(ctx, f.org, f.owner, win0, win1)
	r := calendar.Params{Title: "Run hard", StartsAt: es[5].StartsAt.Add(time.Hour), EndsAt: es[5].StartsAt.Add(2 * time.Hour)}
	if err := f.rep.ChangeScoped(ctx, f.org, f.owner, es[5].ID, calendar.ScopeAll, r); err != nil {
		t.Fatal(err)
	}
	got = f.titles(t, f.owner, win0, win1)
	if got[3] != "Run hard@05-06T13" || got[0] != "Walk@05-03T13" {
		t.Fatalf("after all: %v", got)
	}

	// Delete this and following from day 5: the Walk before it stays, and what was removed is an archived series that comes back whole.
	es, _ = f.store.Between(ctx, f.org, f.owner, win0, win1)
	if err := f.rep.RemoveScoped(ctx, f.org, f.owner, es[4].ID, calendar.ScopeFollowing); err != nil {
		t.Fatal(err)
	}
	if got = f.titles(t, f.owner, win0, win1); len(got) != 4 {
		t.Fatalf("after removing the rest: %v", got)
	}
	arch, _ := f.store.Archived(ctx, f.org, f.owner, 20)
	if len(arch) != 1 {
		t.Fatalf("the removed tail is not kept: %+v", arch)
	}
	if err := f.store.Restore(ctx, f.org, f.owner, arch[0].ID); err != nil {
		t.Fatal(err)
	}
	if got = f.titles(t, f.owner, win0, win1); len(got) != 6 {
		t.Fatalf("after restoring the tail: %v", got)
	}

	// Delete all.
	es, _ = f.store.Between(ctx, f.org, f.owner, win0, win1)
	if err := f.rep.RemoveScoped(ctx, f.org, f.owner, es[0].ID, calendar.ScopeAll); err != nil {
		t.Fatal(err)
	}
	if got = f.titles(t, f.owner, win0, win1); len(got) != 3 { // the "Run hard" series, from day 4, is its own series
		t.Fatalf("after all: %v", got)
	}
}

// Sharing: a colleague it is shared with sees the occurrences, one with edit can change them, one without cannot, a stranger sees nothing.
func TestSharedRepeatingEventsFollowTheShare(t *testing.T) {
	f := setupSeries(t)
	ctx := context.Background()
	d0 := time.Date(2027, 7, 5, 15, 0, 0, 0, time.UTC)
	if _, err := f.store.Create(ctx, f.org, f.owner, calendar.Params{Title: "Sync", StartsAt: d0, EndsAt: d0.Add(time.Hour), Rule: "FREQ=WEEKLY;BYDAY=MO", TZ: "UTC"}); err != nil {
		t.Fatal(err)
	}
	sh := f.store.(calendar.Sharing)
	between := func(viewer string) []calendar.Entry {
		es, err := sh.SharedBetween(ctx, f.org, viewer, []string{f.owner}, d0.Add(-time.Hour), d0.AddDate(0, 0, 15))
		if err != nil {
			t.Fatal(err)
		}
		return es
	}
	if n := len(between(f.friend)); n != 3 {
		t.Fatalf("friend sees %d", n)
	}
	if n := len(between(f.nobody)); n != 0 {
		t.Fatalf("a stranger sees %d", n)
	}
	es := between(f.friend)
	if es[0].Editable {
		t.Error("a viewer was given edit")
	}
	if err := f.rep.RemoveScoped(ctx, f.org, f.friend, es[0].ID, calendar.ScopeThis); !errors.Is(err, calendar.ErrNotFound) {
		t.Fatalf("a viewer removed an occurrence: %v", err)
	}
	if err := f.rep.RemoveScoped(ctx, f.org, f.editor, es[0].ID, calendar.ScopeThis); err != nil {
		t.Fatalf("an editor could not: %v", err)
	}
	if n := len(between(f.friend)); n != 2 {
		t.Fatalf("after the editor removed one: %d", n)
	}
	// An editor can add a repeating event on the owner's calendar.
	if _, err := sh.CreateOn(ctx, f.org, f.editor, f.owner, calendar.Params{Title: "Cleanup", StartsAt: d0, EndsAt: d0.Add(time.Hour), Rule: "FREQ=DAILY;COUNT=2", TZ: "UTC"}); err != nil {
		t.Fatal(err)
	}
	if _, err := sh.CreateOn(ctx, f.org, f.friend, f.owner, calendar.Params{Title: "Nope", StartsAt: d0, EndsAt: d0.Add(time.Hour), Rule: "FREQ=DAILY;COUNT=2", TZ: "UTC"}); err == nil {
		t.Fatal("a viewer added a repeating event")
	}
	// A rule that cannot be kept is refused, not stored as one day.
	if _, err := f.store.Create(ctx, f.org, f.owner, calendar.Params{Title: "Bad", StartsAt: d0, EndsAt: d0.Add(time.Hour), Rule: "FREQ=HOURLY", TZ: "UTC"}); !errors.Is(err, calendar.ErrRule) {
		t.Fatalf("an hourly repeat: %v", err)
	}
}
