package main

// What the reminders job reads from the event store, for a window, read only.
//
//	hearthctl reminder-view [-back MINUTES] [-ahead MINUTES] [-as EMAIL]
//
// With HEARTH_BACKEND=emberops it asks EmberOps the way the job does (stores.Calendar.Upcoming), so a reminder that does not ring can be told
// from an event the source never listed. It prints what the source listed and what it dropped and why, then each event (optionally only one
// person's). Nothing is changed.

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"strings"
	"time"

	"github.com/Embernet-ai/hearth/internal/authz"
	"github.com/Embernet-ai/hearth/internal/calendar"
	"github.com/Embernet-ai/hearth/internal/platform/pg"
)

func runReminderView(ctx context.Context, args []string) error {
	fs := flag.NewFlagSet("reminder-view", flag.ExitOnError)
	dsn := envFlag(fs, "dsn", "HEARTH_DATABASE_URL", "Postgres URL, or HEARTH_DATABASE_URL")
	back := fs.Int("back", 5, "minutes before now the window starts (the job uses 5)")
	ahead := fs.Int("ahead", 1441, "minutes after now the window ends (the job uses a day and a minute)")
	as := fs.String("as", "", "only this person's events, by email")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if strings.TrimSpace(*dsn) == "" {
		return errors.New("a database is required: -dsn or HEARTH_DATABASE_URL")
	}
	pools, err := pg.Open(ctx, pg.DefaultOptions(*dsn))
	if err != nil {
		return err
	}
	defer pools.Close()
	set, err := backendSet(ctx, pools.Web, authz.New(pools.Web))
	if err != nil {
		return err
	}
	src, ok := set.Calendar.(calendar.ReminderSource)
	if !ok {
		return errors.New("this back end keeps its events in Postgres, which the reminders job reads itself")
	}
	now := time.Now()
	from, to := now.Add(-time.Duration(*back)*time.Minute), now.Add(time.Duration(*ahead)*time.Minute)
	began := time.Now()
	ups, err := src.Upcoming(ctx, from, to)
	took := time.Since(began)
	if st, ok := src.(interface{ LastStats() string }); ok {
		fmt.Println(st.LastStats())
	}
	if err != nil {
		fmt.Println("the source answered with an error as well:", err)
	}
	only := ""
	if *as != "" {
		orgID, _, err := soleOwner(ctx, pools)
		if err != nil {
			return err
		}
		if only, err = personByEmail(ctx, pools.Web, orgID, *as); err != nil {
			return err
		}
	}
	n := 0
	for _, u := range ups {
		if only != "" && u.Who != only {
			continue
		}
		n++
		fmt.Printf("%s  %s  who %s  item %s\n", u.StartsAt.Format("2006-01-02 15:04 MST"), u.Title, u.Who, u.Item)
	}
	fmt.Printf("%d events listed in %d ms, window %s to %s\n", n, took.Milliseconds(), from.UTC().Format(time.RFC3339), to.UTC().Format(time.RFC3339))
	return nil
}
