package main

// hearthctl person-contractor, the audited way to mark an account as a contractor's or clear it:
//
//	hearthctl person-contractor [-as ADMIN] -person EMAIL on|off            what would change, nothing changed
//	hearthctl person-contractor [-as ADMIN] -person EMAIL on|off -apply     change it and read it back
//
// It goes through auth.SetContractor, the call the People page makes, so the admin check, the owner rule and the audit row are the
// same. A contractor account sees no schedule location, no company-wide channel and no company meeting, and reaches only what it was
// given. -as is the admin making the change and is the organisation's owner when left out.

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"strings"

	"github.com/Embernet-ai/hearth/internal/auth"
	"github.com/Embernet-ai/hearth/internal/authz"
	"github.com/Embernet-ai/hearth/internal/platform/pg"
)

func runPersonContractor(ctx context.Context, args []string) error {
	fs := flag.NewFlagSet("person-contractor", flag.ExitOnError)
	dsn := envFlag(fs, "dsn", "HEARTH_DATABASE_URL", "Postgres URL, or HEARTH_DATABASE_URL")
	as := fs.String("as", "", "email of the admin making the change (default: the organisation's owner)")
	person := fs.String("person", "", "email or principal id of the account (required)")
	apply := fs.Bool("apply", false, "make the change. Without this nothing changes")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if strings.TrimSpace(*person) == "" || fs.NArg() != 1 || (fs.Arg(0) != "on" && fs.Arg(0) != "off") {
		return errors.New("usage: person-contractor [-as ADMIN] -person EMAIL on|off [-apply]")
	}
	if strings.TrimSpace(*dsn) == "" {
		return errors.New("a database is required: -dsn or HEARTH_DATABASE_URL")
	}
	pools, err := pg.Open(ctx, pg.DefaultOptions(*dsn))
	if err != nil {
		return err
	}
	defer pools.Close()
	orgID, owner, err := soleOwner(ctx, pools)
	if err != nil {
		return err
	}
	actor := owner
	if strings.TrimSpace(*as) != "" {
		if actor, err = personByEmail(ctx, pools.Web, orgID, *as); err != nil {
			return err
		}
	}
	who := strings.TrimSpace(*person)
	id := who
	if strings.Contains(who, "@") {
		if id, err = personByEmail(ctx, pools.Web, orgID, who); err != nil {
			return err
		}
	}
	return setPersonContractor(ctx, pools, orgID, actor, id, fs.Arg(0) == "on", *apply, os.Stdout)
}

// setPersonContractor shows the account's flag, and with apply changes it through auth.SetContractor and reads it back.
func setPersonContractor(ctx context.Context, pools *pg.Pools, orgID, actorID, personID string, on, apply bool, out io.Writer) error {
	read := func() (bool, error) {
		var c bool
		err := pools.Web.QueryRow(ctx, `SELECT contractor FROM principals WHERE id = $1::uuid AND org_id = $2 AND kind = 'user'`, personID, orgID).Scan(&c)
		return c, err
	}
	before, err := read()
	if err != nil {
		return fmt.Errorf("find %s: %w", personID, err)
	}
	if !apply {
		fmt.Fprintf(out, "would set %s contractor: %v -> %v\n", personID, before, on)
		return nil
	}
	svc := auth.New(pools.Web, authz.New(pools.Web), false)
	if err := svc.SetContractor(ctx, orgID, actorID, personID, on); err != nil {
		return err
	}
	after, err := read()
	if err != nil {
		return err
	}
	if after != on {
		return fmt.Errorf("%s contractor reads %v after the change, wanted %v", personID, after, on)
	}
	fmt.Fprintf(out, "set %s contractor: %v -> %v (read back)\n", personID, before, after)
	return nil
}
