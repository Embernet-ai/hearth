package main

// What a person's Calendar page lists for a window, read through the same store the page uses.
//
//	hearthctl calendar-view -as EMAIL [-from YYYY-MM-DD] [-to YYYY-MM-DD] [-kind event]
//
// It reads and prints; nothing is changed. With HEARTH_BACKEND=emberops it goes to EmberOps the way the server does, as
// the service client for the person it names, so it shows what that person sees on /calendar. Use it to check a person's
// own events are all there after a change to how Hearth asks EmberOps for them.

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"strings"
	"time"

	"github.com/Embernet-ai/hearth/internal/authz"
	"github.com/Embernet-ai/hearth/internal/platform/pg"
)

func runCalendarView(ctx context.Context, args []string) error {
	fs := flag.NewFlagSet("calendar-view", flag.ExitOnError)
	dsn := envFlag(fs, "dsn", "HEARTH_DATABASE_URL", "Postgres URL, or HEARTH_DATABASE_URL")
	as := fs.String("as", "", "email of the person whose calendar to list (required)")
	from := fs.String("from", "", "first day, YYYY-MM-DD (default: 30 days ago)")
	to := fs.String("to", "", "day after the last, YYYY-MM-DD (default: 90 days ahead)")
	kind := fs.String("kind", "", "only this kind of entry, for example event (default: every kind)")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if *as == "" {
		return errors.New("-as is required")
	}
	if strings.TrimSpace(*dsn) == "" {
		return errors.New("a database is required: -dsn or HEARTH_DATABASE_URL")
	}
	now := time.Now()
	start, end := now.AddDate(0, 0, -30), now.AddDate(0, 0, 90)
	var err error
	if *from != "" {
		if start, err = time.Parse("2006-01-02", *from); err != nil {
			return fmt.Errorf("-from: %w", err)
		}
	}
	if *to != "" {
		if end, err = time.Parse("2006-01-02", *to); err != nil {
			return fmt.Errorf("-to: %w", err)
		}
	}
	pools, err := pg.Open(ctx, pg.DefaultOptions(*dsn))
	if err != nil {
		return err
	}
	defer pools.Close()
	orgID, _, err := soleOwner(ctx, pools)
	if err != nil {
		return err
	}
	who, err := personByEmail(ctx, pools.Web, orgID, *as)
	if err != nil {
		return err
	}
	set, err := backendSet(ctx, pools.Web, authz.New(pools.Web))
	if err != nil {
		return err
	}
	entries, err := set.Calendar.Between(ctx, orgID, who, start, end)
	if err != nil {
		return err
	}
	n := 0
	for _, e := range entries {
		if *kind != "" && !strings.EqualFold(string(e.Kind), *kind) {
			continue
		}
		n++
		fmt.Printf("%s  %-6s  %s\n", e.StartsAt.Format("2006-01-02 15:04"), e.Kind, e.Title)
	}
	fmt.Printf("%d entries for %s from %s to %s\n", n, *as, start.Format("2006-01-02"), end.Format("2006-01-02"))
	return nil
}
