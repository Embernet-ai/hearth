package main

// Archiving contacts, companies or deals as a named person, with that person's own access and nothing granted first.
//
//	hearthctl crm-archive -as EMAIL -contact ID[,ID] [-company ID] [-deal ID] [-restore] [-apply]
//
// It runs the same service calls the web page and the archive tool run, for the subjects of the person named, so it shows
// what that person is allowed to do. Without -apply it reads each record and says what would change. With -apply it archives
// each one and, with -restore, restores it straight after, which is how the super admin archive is proved on the live system
// without leaving anything archived. crm-delete is different: it grants itself admin on each record before it deletes.

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"strings"

	"github.com/Embernet-ai/hearth/internal/authz"
	"github.com/Embernet-ai/hearth/internal/core"
	"github.com/Embernet-ai/hearth/internal/crm"
	"github.com/Embernet-ai/hearth/internal/platform/pg"
)

func runCRMArchive(ctx context.Context, args []string) error {
	fs := flag.NewFlagSet("crm-archive", flag.ExitOnError)
	dsn := envFlag(fs, "dsn", "HEARTH_DATABASE_URL", "Postgres URL, or HEARTH_DATABASE_URL")
	as := fs.String("as", "", "email of the person who archives (required)")
	contacts := fs.String("contact", "", "comma separated contact ids")
	companies := fs.String("company", "", "comma separated company ids")
	deals := fs.String("deal", "", "comma separated deal ids")
	restore := fs.Bool("restore", false, "restore each record straight after archiving it")
	apply := fs.Bool("apply", false, "do it. Without this nothing changes")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if *as == "" {
		return errors.New("-as is required")
	}
	if strings.TrimSpace(*dsn) == "" {
		return errors.New("a database is required: -dsn or HEARTH_DATABASE_URL")
	}
	type item struct {
		kind core.EntityType
		id   string
	}
	var items []item
	for _, g := range []struct {
		kind core.EntityType
		list string
	}{{core.EntityContact, *contacts}, {core.EntityCompany, *companies}, {core.EntityDeal, *deals}} {
		for _, id := range strings.Split(g.list, ",") {
			if id = strings.TrimSpace(id); id != "" {
				items = append(items, item{g.kind, id})
			}
		}
	}
	if len(items) == 0 {
		return errors.New("name at least one -contact, -company or -deal")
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
	az := authz.New(pools.Web)
	actor, err := az.SubjectsFor(ctx, orgID, who)
	if err != nil {
		return fmt.Errorf("resolve %s's access: %w", *as, err)
	}
	svc := crm.New(pools.Web, az)
	fmt.Printf("acting as %s, super admin: %v\n", *as, actor.Super())
	failed := 0
	for _, it := range items {
		if !*apply {
			fmt.Printf("would archive %s %s\n", it.kind, it.id)
			continue
		}
		var err error
		switch it.kind {
		case core.EntityContact:
			err = svc.DeleteContact(ctx, orgID, actor, it.id)
		case core.EntityCompany:
			err = svc.DeleteCompany(ctx, orgID, actor, it.id)
		case core.EntityDeal:
			err = svc.DeleteDeal(ctx, orgID, actor, it.id)
		}
		if err != nil {
			failed++
			fmt.Printf("REFUSED %s %s: %v\n", it.kind, it.id, err)
			continue
		}
		fmt.Printf("archived %s %s\n", it.kind, it.id)
		if *restore {
			if err := svc.Restore(ctx, orgID, actor, it.kind, it.id); err != nil {
				failed++
				fmt.Printf("RESTORE FAILED %s %s: %v\n", it.kind, it.id, err)
				continue
			}
			fmt.Printf("restored %s %s\n", it.kind, it.id)
		}
	}
	if !*apply {
		fmt.Println("nothing changed, add -apply")
	}
	if failed > 0 {
		return fmt.Errorf("%d refused or failed", failed)
	}
	return nil
}
