package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"strings"

	"github.com/Embernet-ai/hearth/internal/auth"
	"github.com/Embernet-ai/hearth/internal/authz"
	"github.com/Embernet-ai/hearth/internal/platform/pg"
)

// runPersonHoliday sets each named person's Based in country (US, MX or AR, empty clears it) through auth.SetHolidayCountry, the same
// audited call the People page uses, so an admin can set a list in one run without the browser. Each PERSON is an email or a principal id.
func runPersonHoliday(ctx context.Context, args []string) error {
	fs := flag.NewFlagSet("person-holiday", flag.ExitOnError)
	dsn := envFlag(fs, "dsn", "HEARTH_DATABASE_URL", "Postgres URL, or HEARTH_DATABASE_URL")
	as := fs.String("as", "", "email of the super admin setting them (required)")
	set := fs.String("set", "", "comma list of PERSON:CC, PERSON an email or principal id, CC US, MX, AR or empty (required)")
	apply := fs.Bool("apply", false, "write them. Without this nothing changes")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if *as == "" || strings.TrimSpace(*set) == "" {
		return errors.New("-as and -set are required")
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
	svc := auth.New(pools.Web, authz.New(pools.Web), false)
	for _, pair := range strings.Split(*set, ",") {
		i := strings.LastIndex(pair, ":")
		if i < 0 {
			return fmt.Errorf("%q is not PERSON:CC", pair)
		}
		who, cc := strings.TrimSpace(pair[:i]), strings.ToUpper(strings.TrimSpace(pair[i+1:]))
		id := who
		if strings.Contains(who, "@") {
			if id, err = personByEmail(ctx, pools.Web, orgID, who); err != nil {
				return fmt.Errorf("%s: %w", who, err)
			}
		}
		before, _ := svc.HolidayCountry(ctx, orgID, id)
		if !*apply {
			fmt.Printf("would set %s: %q -> %q\n", who, before, cc)
			continue
		}
		if err := svc.SetHolidayCountry(ctx, orgID, actor, id, cc); err != nil {
			return fmt.Errorf("%s: %w", who, err)
		}
		after, _ := svc.HolidayCountry(ctx, orgID, id)
		fmt.Printf("set %s: %q -> %q (read back)\n", who, before, after)
	}
	return nil
}
