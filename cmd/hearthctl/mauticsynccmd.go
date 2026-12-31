package main

// Keeping Hearth's CRM and Mautic, the email marketing tool, in step.
//
//	hearthctl mautic-sync                          what would be sent and pulled, writing nothing (the default)
//	hearthctl mautic-sync -write                   do it
//	hearthctl mautic-sync -write -only ID,ID       only these Hearth contacts (a proof)
//
// Reads and writes Hearth's Postgres and talks to Mautic's REST API with an OAuth2 client of its own (MAUTIC_URL, MAUTIC_CLIENT_ID,
// MAUTIC_CLIENT_SECRET). docs/mautic-sync.md says what it does and what it never does.

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"net/url"
	"os"
	"strings"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/Embernet-ai/hearth/internal/blocklist"
	"github.com/Embernet-ai/hearth/internal/mautic"
	"github.com/Embernet-ai/hearth/internal/mauticsync"
	"github.com/Embernet-ai/hearth/internal/platform/pg"
)

func runMauticSync(ctx context.Context, args []string) error {
	fs := flag.NewFlagSet("mautic-sync", flag.ExitOnError)
	write := fs.Bool("write", false, "send and record; without it nothing is written to either side")
	only := fs.String("only", "", "comma separated Hearth contact ids; empty is every contact with an email address")
	workers := fs.Int("workers", 8, "contacts sent at once")
	dsn := envFlag(fs, "dsn", "HEARTH_DATABASE_URL", "Postgres connection string, or HEARTH_DATABASE_URL")
	if err := fs.Parse(args); err != nil {
		return err
	}
	site := strings.TrimSpace(os.Getenv("MAUTIC_URL"))
	id, secret := strings.TrimSpace(os.Getenv("MAUTIC_CLIENT_ID")), strings.TrimSpace(os.Getenv("MAUTIC_CLIENT_SECRET"))
	for name, v := range map[string]string{"MAUTIC_URL": site, "MAUTIC_CLIENT_ID": id, "MAUTIC_CLIENT_SECRET": secret, "HEARTH_DATABASE_URL": *dsn} {
		if v == "" {
			return fmt.Errorf("%s is required", name)
		}
	}
	if u, err := url.Parse(site); err != nil || u.Host == "" {
		return errors.New("MAUTIC_URL is not a URL")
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
	opt := mauticsync.Options{Write: *write, Workers: *workers}
	for _, s := range strings.Split(*only, ",") {
		if s = strings.TrimSpace(s); s != "" {
			opt.OnlyContacts = append(opt.OnlyContacts, s)
		}
	}
	// The block list rides every run: whoever it covers goes to Mautic marked do not contact, and stays marked.
	db := mauticSyncPool(pools)
	blocks := blocklist.New(db, nil)
	mc := mautic.New(site, id, secret)
	mc.SetBlocks(blocks)
	rep, err := mauticsync.New(db, mc, orgID).WithBlocks(blocks).Run(ctx, opt)
	rep.Print(os.Stdout)
	if err != nil {
		return err
	}
	if rep.Failed() {
		return errors.New("some records could not be written; run it again, it is safe to repeat")
	}
	return nil
}

// mauticSyncPool is the pool the sync reads and writes on. The sync is a batch run under its own CronJob deadline, so it takes the jobs pool, which has no
// statement timeout, and not the web pool, whose 15 s limit is for requests. On 2026-12-31 the database sat on a volume that stalled for seconds at a time
// (checkpoints of about 100 buffers took 11 to 33 s) and a plain read of mautic_links, which answers in 6 ms when the disk is quiet, was cancelled with
// "canceling statement due to statement timeout" on about every third run. A slow disk now slows the run and does not fail it.
func mauticSyncPool(p *pg.Pools) *pgxpool.Pool { return batchPool(p) }
