package main

// The block list from the command line, as an admin who is named and audited like on the page.
//
//	hearthctl blocklist -as ADMIN list [-removed]
//	hearthctl blocklist -as ADMIN add -kind company -name "TS Controls" -domain ts-controls.com -reason "why"
//	hearthctl blocklist -as ADMIN add -kind person -name "Tom Sisk" -email tom@example.com -reason "why"
//	hearthctl blocklist -as ADMIN remove -id ENTRY
//
// It is the same service the Settings page and the MCP tools use, so the admin check, the matching and the audit rows
// (blocklist.add and blocklist.remove, naming -as) are the page's. -as must be an admin: the owner or a super admin.

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"strings"

	"github.com/Embernet-ai/hearth/internal/auth"
	"github.com/Embernet-ai/hearth/internal/authz"
	"github.com/Embernet-ai/hearth/internal/blocklist"
	"github.com/Embernet-ai/hearth/internal/platform/pg"
)

func runBlocklist(ctx context.Context, args []string) error {
	fs := flag.NewFlagSet("blocklist", flag.ExitOnError)
	dsn := envFlag(fs, "dsn", "HEARTH_DATABASE_URL", "Postgres URL, or HEARTH_DATABASE_URL")
	as := fs.String("as", "", "email of the admin making the change (required)")
	if err := fs.Parse(args); err != nil {
		return err
	}
	rest := fs.Args()
	if *as == "" || len(rest) == 0 {
		return errors.New("usage: hearthctl blocklist -as ADMIN list|add|remove ...")
	}
	if strings.TrimSpace(*dsn) == "" {
		return errors.New("a database is required: -dsn or HEARTH_DATABASE_URL")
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
	actor, err := personByEmail(ctx, pools.Web, orgID, *as)
	if err != nil {
		return err
	}
	az := authz.New(pools.Web)
	svc := blocklist.New(pools.Web, auth.New(pools.Web, az, false))
	return blocklistDo(ctx, svc, orgID, actor, rest)
}

// blocklistDo runs one subcommand, apart from the flags and the database, so a test can drive it.
func blocklistDo(ctx context.Context, svc *blocklist.Service, orgID, actor string, rest []string) error {
	sub := flag.NewFlagSet(rest[0], flag.ContinueOnError)
	switch rest[0] {
	case "list":
		removed := sub.Bool("removed", false, "also the entries that were taken off")
		if err := sub.Parse(rest[1:]); err != nil {
			return err
		}
		list, err := svc.List(ctx, orgID, *removed)
		if err != nil {
			return err
		}
		for _, e := range list {
			state := "active"
			if !e.Active() {
				state = "removed " + e.RemovedAt.Format("2006-01-02") + " by " + e.RemovedByName
			}
			fmt.Printf("%s\t%s\t%s\tadded by %s on %s\t%q\t%s\n", e.ID, e.Kind, e.Covers(), e.AddedByName, e.AddedAt.Format("2006-01-02"), e.Reason, state)
		}
		fmt.Printf("%d entries\n", len(list))
		return nil
	case "add":
		kind := sub.String("kind", "", "person or company")
		name := sub.String("name", "", "the person's or company's name")
		email := sub.String("email", "", "a person's email address")
		domain := sub.String("domain", "", "a company's email domain")
		reason := sub.String("reason", "", "why")
		if err := sub.Parse(rest[1:]); err != nil {
			return err
		}
		e, err := svc.Add(ctx, orgID, actor, blocklist.Input{Kind: blocklist.Kind(*kind), Name: *name, Email: *email, Domain: *domain, Reason: *reason})
		if err != nil {
			return err
		}
		fmt.Printf("blocked %s %s (id %s), added by %s\n", e.Kind, e.Covers(), e.ID, e.AddedByName)
		return nil
	case "remove":
		id := sub.String("id", "", "the entry id, from list")
		if err := sub.Parse(rest[1:]); err != nil {
			return err
		}
		if err := svc.Remove(ctx, orgID, actor, *id); err != nil {
			return err
		}
		fmt.Printf("took %s off the block list\n", *id)
		return nil
	}
	return fmt.Errorf("blocklist: %q is not list, add or remove", rest[0])
}
