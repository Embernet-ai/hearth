package main

// Out of office, read from Google into Hearth.
//
//	hearthctl ooo-sync [-domain fireballz.ai]
//
// For each active person at the domain it reads their Google Calendar out-of-office events and their Gmail vacation responder, as that
// person, through the keyless delegation the groups sync uses, and stores the stretches so the daily report roll call and The Machine's
// morning post excuse them (internal/outofoffice). It writes only Hearth's own table and changes nothing in Google.

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"log/slog"
	"os"
	"strings"
	"time"

	"github.com/Embernet-ai/hearth/internal/docs"
	"github.com/Embernet-ai/hearth/internal/groupsync"
	"github.com/Embernet-ai/hearth/internal/outofoffice"
	"github.com/Embernet-ai/hearth/internal/platform/pg"
)

func runOOOSync(ctx context.Context, args []string) error {
	fs := flag.NewFlagSet("ooo-sync", flag.ExitOnError)
	dsn := envFlag(fs, "dsn", "HEARTH_DATABASE_URL", "Postgres URL, or HEARTH_DATABASE_URL")
	domain := fs.String("domain", "fireballz.ai", "the company mail domain whose people are read")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if strings.TrimSpace(*dsn) == "" {
		return errors.New("a database (-dsn or HEARTH_DATABASE_URL) is required")
	}
	if os.Getenv("HEARTH_GOOGLE_GROUPS_VORD_TOKEN_URL") == "" {
		return errors.New("set HEARTH_GOOGLE_GROUPS_VORD_TOKEN_URL and the other HEARTH_GOOGLE_GROUPS_* values: the sync reads Google through the keyless delegation")
	}
	fed := &groupsync.Federated{
		VordTokenURL:   os.Getenv("HEARTH_GOOGLE_GROUPS_VORD_TOKEN_URL"),
		ClientID:       os.Getenv("HEARTH_GOOGLE_GROUPS_CLIENT_ID"),
		ClientSecret:   os.Getenv("HEARTH_GOOGLE_GROUPS_CLIENT_SECRET"),
		Audience:       os.Getenv("HEARTH_GOOGLE_GROUPS_AUDIENCE"),
		ServiceAccount: os.Getenv("HEARTH_GOOGLE_GROUPS_SERVICE_ACCOUNT"),
	}
	pools, err := pg.Open(ctx, pg.DefaultOptions(*dsn))
	if err != nil {
		return err
	}
	defer pools.Close()
	svc := outofoffice.New(batchPool(pools), &outofoffice.Google{Account: fed.ServiceAccount, Sign: fed.Signer()}, slog.New(slog.NewTextHandler(os.Stderr, nil)))
	res, err := svc.Sync(ctx, *domain, time.Now(), docs.OfficeZone())
	fmt.Printf("%d people read, %d out-of-office stretches stored, %d could not be read\n", res.People, res.Stretches, res.Failed)
	return err
}
