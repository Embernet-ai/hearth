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

func TestASharedCalendarIsSeenOnlyByThoseItIsSharedWith(t *testing.T) {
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
	org, owner, friend, stranger, team := uuid.NewString(), uuid.NewString(), uuid.NewString(), uuid.NewString(), uuid.NewString()
	exec := func(sql string, args ...any) {
		t.Helper()
		if _, err := pools.Web.Exec(ctx, sql, args...); err != nil {
			t.Fatalf("setup: %v", err)
		}
	}
	exec(`INSERT INTO orgs (id, slug, name) VALUES ($1,$2,'Cal Share Test')`, org, "cs-"+org[:8])
	exec(`INSERT INTO principals (id, org_id, kind, display_name) VALUES ($1,$2,'user','Owner'), ($3,$2,'user','Friend'), ($4,$2,'user','Stranger')`, owner, org, friend, stranger)
	exec(`INSERT INTO teams (id, org_id, name) VALUES ($1,$2,'Crew')`, team, org)
	exec(`INSERT INTO team_members (team_id, principal_id) VALUES ($1,$2)`, team, stranger)
	t.Cleanup(func() {
		for _, q := range []string{`DELETE FROM calendar_shares WHERE org_id=$1`, `DELETE FROM calendar_events WHERE org_id=$1`} {
			_, _ = pools.Web.Exec(context.Background(), q, org)
		}
	})

	s := calendar.New(pools.Web)
	start := time.Now().Add(time.Hour)
	ev, err := s.Create(ctx, org, owner, calendar.Params{Title: "Dentist", StartsAt: start, EndsAt: start.Add(time.Hour)})
	if err != nil {
		t.Fatal(err)
	}
	win := func(viewer string) []calendar.Entry {
		es, err := s.SharedBetween(ctx, org, viewer, []string{owner}, start.Add(-time.Hour), start.Add(3*time.Hour))
		if err != nil {
			t.Fatal(err)
		}
		return es
	}
	if len(win(friend)) != 0 {
		t.Fatal("nothing is shared yet")
	}
	if err := s.Share(ctx, org, owner, "person", owner, false); !errors.Is(err, calendar.ErrShare) {
		t.Fatalf("not with yourself: %v", err)
	}
	if err := s.Share(ctx, org, owner, "person", friend, false); err != nil {
		t.Fatal(err)
	}
	if es := win(friend); len(es) != 1 || es[0].Title != "Dentist" || !es[0].Shared || es[0].Editable {
		t.Fatalf("friend sees %+v", es)
	}
	if len(win(stranger)) != 0 {
		t.Fatal("a stranger sees nothing")
	}
	if _, err := s.CreateOn(ctx, org, friend, owner, calendar.Params{Title: "Nope", StartsAt: start, EndsAt: start.Add(time.Hour)}); !errors.Is(err, calendar.ErrNotFound) {
		t.Fatalf("view only cannot add: %v", err)
	}
	// a team grant reaches its members, and edit rights let them add and remove
	if err := s.Share(ctx, org, owner, "team", team, true); err != nil {
		t.Fatal(err)
	}
	if es := win(stranger); len(es) != 1 || !es[0].Editable {
		t.Fatalf("a team member sees it, editable: %+v", es)
	}
	added, err := s.CreateOn(ctx, org, stranger, owner, calendar.Params{Title: "Team added", StartsAt: start, EndsAt: start.Add(time.Hour)})
	if err != nil {
		t.Fatal(err)
	}
	if err := s.DeleteShared(ctx, org, friend, added.ID); !errors.Is(err, calendar.ErrNotFound) {
		t.Fatalf("view only cannot remove: %v", err)
	}
	if err := s.DeleteShared(ctx, org, stranger, added.ID); err != nil {
		t.Fatal(err)
	}
	shares, _ := s.MyShares(ctx, org, owner)
	if len(shares) != 2 {
		t.Fatalf("shares %+v", shares)
	}
	if err := s.Unshare(ctx, org, owner, shares[0].ID); err != nil {
		t.Fatal(err)
	}
	_ = ev
}

// A service account (the CRM Automation account) is not a person: it is left off the company view, the employee picker, the
// teammates' list, and it cannot be shared with. It is the account's flag that does this, never its name.
func TestAnAutomationAccountNeverShowsAsACalendar(t *testing.T) {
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
	org, me, ann, bot := uuid.NewString(), uuid.NewString(), uuid.NewString(), uuid.NewString()
	exec := func(sql string, args ...any) {
		t.Helper()
		if _, err := pools.Web.Exec(ctx, sql, args...); err != nil {
			t.Fatalf("setup: %v", err)
		}
	}
	exec(`INSERT INTO orgs (id, slug, name) VALUES ($1,$2,'Cal Automation Test')`, org, "ca-"+org[:8])
	exec(`INSERT INTO principals (id, org_id, kind, display_name) VALUES ($1,$2,'user','Me'), ($3,$2,'user','Ann')`, me, org, ann)
	exec(`INSERT INTO principals (id, org_id, kind, display_name, automation) VALUES ($1,$2,'user','Some Robot',true)`, bot, org)
	exec(`INSERT INTO calendar_shares (id, org_id, owner_id, person_id, can_edit) VALUES ($1,$2,$3,$4,false)`, uuid.NewString(), org, bot, me)
	t.Cleanup(func() {
		_, _ = pools.Web.Exec(context.Background(), `DELETE FROM calendar_shares WHERE org_id=$1`, org)
	})
	s := calendar.New(pools.Web)
	people, err := s.Employees(ctx, org)
	if err != nil {
		t.Fatal(err)
	}
	for _, p := range people {
		if p.ID == bot {
			t.Fatal("the employee picker lists the automation account")
		}
	}
	if err := s.Share(ctx, org, me, "person", bot, false); !errors.Is(err, calendar.ErrShare) {
		t.Fatalf("sharing with an automation account must be refused: %v", err)
	}
	others, err := s.SharedWithMe(ctx, org, me)
	if err != nil {
		t.Fatal(err)
	}
	for _, o := range others {
		if o.OwnerID == bot {
			t.Fatal("the automation account shows as a calendar")
		}
	}
}
