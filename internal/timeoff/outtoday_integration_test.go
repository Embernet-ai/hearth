package timeoff_test

// OutToday against a real Postgres: only approved time that covers the day counts, and the answer is the last day away, never a reason.

import (
	"context"
	"log/slog"
	"os"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/Embernet-ai/hearth/internal/platform/pg"
	"github.com/Embernet-ai/hearth/internal/platform/pg/pgtest"
	"github.com/Embernet-ai/hearth/internal/timeoff"
)

func TestOutTodayIsApprovedTimeThatCoversTheDay(t *testing.T) {
	dsn := pgtest.Database(t, "hearth_timeoff_out_test")
	ctx := context.Background()
	pools, err := pg.Open(ctx, pg.DefaultOptions(dsn))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(pools.Close)
	if err := pg.Migrate(ctx, pools, slog.New(slog.NewTextHandler(os.Stderr, &slog.HandlerOptions{Level: slog.LevelError}))); err != nil {
		t.Fatal(err)
	}
	db := pools.Web
	exec := func(q string, args ...any) {
		t.Helper()
		if _, err := db.Exec(ctx, q, args...); err != nil {
			t.Fatalf("%s: %v", q, err)
		}
	}
	org, other := uuid.NewString(), uuid.NewString()
	away, later, pending, back, elsewhere := uuid.NewString(), uuid.NewString(), uuid.NewString(), uuid.NewString(), uuid.NewString()
	exec(`INSERT INTO orgs (id, slug, name) VALUES ($1, $2, 'Out Co'), ($3, $4, 'Other Co')`, org, "out-"+org[:8], other, "out-"+other[:8])
	for id, o := range map[string]string{away: org, later: org, pending: org, back: org, elsewhere: other} {
		exec(`INSERT INTO principals (id, org_id, kind, display_name) VALUES ($1, $2, 'user', 'Person')`, id, o)
	}
	today := time.Date(2026, 12, 28, 0, 0, 0, 0, time.UTC)
	d := func(n int) time.Time { return today.AddDate(0, 0, n) }
	ask := func(who, o, status string, from, to time.Time) {
		exec(`INSERT INTO time_off_requests (id, org_id, requester_id, starts_on, ends_on, days, kind, reason, comments, half_day, status) VALUES ($1, $2, $3, $4, $5, 1, 'vacation', 'private reason', '', false, $6)`,
			uuid.NewString(), o, who, from, to, status)
	}
	ask(away, org, "approved", d(-1), d(2))        // out now, back on the 3rd day
	ask(later, org, "approved", d(3), d(5))        // starts later
	ask(pending, org, "pending", d(-1), d(2))      // not approved
	ask(back, org, "approved", d(-5), d(-1))       // already back
	ask(elsewhere, other, "approved", d(-1), d(2)) // another organization

	svc := timeoff.New(db, nil)
	got, err := svc.OutToday(ctx, org, today)
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 1 {
		t.Fatalf("only the person who is out today: %v", got)
	}
	if u, ok := got[away]; !ok || !u.Equal(d(2)) {
		t.Errorf("the person is out until %v, got %v", d(2), got[away])
	}
	if _, ok := got[later]; ok {
		t.Error("someone whose time starts later is not out today")
	}
}
