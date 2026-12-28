package main

// hearthctl person-reviewer, the audited way to mark an account as a store reviewer's or clear it:
//
//	hearthctl person-reviewer [-as ADMIN] -person EMAIL on|off            what would change, nothing changed
//	hearthctl person-reviewer [-as ADMIN] -person EMAIL on|off -apply     change it and read it back
//
// It goes through auth.SetReviewer, the call the People page makes, so the admin check, the owner rule and the audit row are the
// same. A store reviewer account sees no schedule location, no company-wide channel and no company meeting, and reaches only the chat,
// meetings and calendar it was put in. -as is the admin making the change and is the organisation's owner when left out.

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

func runPersonReviewer(ctx context.Context, args []string) error {
	fs := flag.NewFlagSet("person-reviewer", flag.ExitOnError)
	dsn := envFlag(fs, "dsn", "HEARTH_DATABASE_URL", "Postgres URL, or HEARTH_DATABASE_URL")
	as := fs.String("as", "", "email of the admin making the change (default: the organisation's owner)")
	person := fs.String("person", "", "email or principal id of the account (required)")
	apply := fs.Bool("apply", false, "make the change. Without this nothing changes")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if strings.TrimSpace(*person) == "" || fs.NArg() != 1 || (fs.Arg(0) != "on" && fs.Arg(0) != "off") {
		return errors.New("usage: person-reviewer [-as ADMIN] -person EMAIL on|off [-apply]")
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
	return setPersonReviewer(ctx, pools, orgID, actor, id, fs.Arg(0) == "on", *apply, os.Stdout)
}

// setPersonReviewer shows the account's flag, and with apply changes it through auth.SetReviewer and reads it back.
func setPersonReviewer(ctx context.Context, pools *pg.Pools, orgID, actorID, personID string, on, apply bool, out io.Writer) error {
	read := func() (bool, error) {
		var c bool
		err := pools.Web.QueryRow(ctx, `SELECT reviewer FROM principals WHERE id = $1::uuid AND org_id = $2 AND kind = 'user'`, personID, orgID).Scan(&c)
		return c, err
	}
	before, err := read()
	if err != nil {
		return fmt.Errorf("find %s: %w", personID, err)
	}
	if !apply {
		fmt.Fprintf(out, "would set %s reviewer: %v -> %v\n", personID, before, on)
		return nil
	}
	svc := auth.New(pools.Web, authz.New(pools.Web), false)
	if err := svc.SetReviewer(ctx, orgID, actorID, personID, on); err != nil {
		return err
	}
	after, err := read()
	if err != nil {
		return err
	}
	if after != on {
		return fmt.Errorf("%s reviewer reads %v after the change, wanted %v", personID, after, on)
	}
	fmt.Fprintf(out, "set %s reviewer: %v -> %v (read back)\n", personID, before, after)
	return nil
}
