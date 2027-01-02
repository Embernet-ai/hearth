package main

// A person's time routing, set from the command line by a super admin, for the
// two settings the People page sets with a click.
//
//	hearthctl person-time -as ADMIN -person EMAIL -approver EMAIL      who signs off their time ("none" clears it)
//	hearthctl person-time -as ADMIN -person EMAIL -auto-approve on     time they log from now on approves itself
//	hearthctl person-time -as ADMIN -person EMAIL -auto-approve off
//
// It calls the same authz.SetApprover and authz.SetTimeAutoApprove the People
// page calls, as the named super admin, so the same checks and the same audit
// rows apply and anybody who is not a super admin is refused.

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/Embernet-ai/hearth/internal/authz"
	"github.com/Embernet-ai/hearth/internal/platform/pg"
)

// personByEmail finds an active person in the org by sign-in email.
func personByEmail(ctx context.Context, db *pgxpool.Pool, orgID, email string) (string, error) {
	var id string
	err := db.QueryRow(ctx, `
		SELECT p.id::text FROM principals p
		  LEFT JOIN user_identities u ON u.principal_id = p.id
		  LEFT JOIN local_credentials l ON l.principal_id = p.id
		 WHERE p.org_id = $1 AND p.status = 'active'
		   AND lower(COALESCE(u.email::text, l.email::text)) = lower($2) LIMIT 1`, orgID, email).Scan(&id)
	if err != nil {
		return "", fmt.Errorf("find %s: %w", email, err)
	}
	return id, nil
}

// personByEmailAnyStatus finds a person in the org by sign-in email whatever their status, so a grant a suspended
// account left behind can still be taken back. When two accounts share an email, the active one comes first, then the one that
// still holds a capability, so a leftover grant is found on whichever account carries it.
func personByEmailAnyStatus(ctx context.Context, db *pgxpool.Pool, orgID, email string) (string, error) {
	var id string
	err := db.QueryRow(ctx, `
		SELECT p.id::text FROM principals p
		  LEFT JOIN user_identities u ON u.principal_id = p.id
		  LEFT JOIN local_credentials l ON l.principal_id = p.id
		 WHERE p.org_id = $1
		   AND lower(COALESCE(u.email::text, l.email::text)) = lower($2)
		 ORDER BY (p.status = 'active') DESC,
		          EXISTS (SELECT 1 FROM capability_grants g WHERE g.principal_id = p.id) DESC, p.created_at LIMIT 1`, orgID, email).Scan(&id)
	if err != nil {
		return "", fmt.Errorf("find %s: %w", email, err)
	}
	return id, nil
}

// personFinder finds a person in the org from what the command line names them by.
type personFinder func(ctx context.Context, db *pgxpool.Pool, orgID, who string) (string, error)

// byEmailOrID is a finder that takes a person's id as well as their sign-in email. A proof person's sign-in email is gone once their
// account is deleted, but the person and what they were given are still there, and the id is the one thing that still names them. An id
// is only taken when that person is in this org (and, when active is true, is active), so a wrong id never reaches the service.
func byEmailOrID(byEmail personFinder, active bool) personFinder {
	return func(ctx context.Context, db *pgxpool.Pool, orgID, who string) (string, error) {
		who = strings.TrimSpace(who)
		if _, err := uuid.Parse(who); err != nil {
			return byEmail(ctx, db, orgID, who)
		}
		var id string
		q := `SELECT p.id::text FROM principals p WHERE p.org_id = $1 AND p.id = $2::uuid`
		if active {
			q += ` AND p.status = 'active'`
		}
		if err := db.QueryRow(ctx, q, orgID, who).Scan(&id); err != nil {
			return "", fmt.Errorf("find person %s: %w", who, err)
		}
		return id, nil
	}
}

func runPersonTime(ctx context.Context, args []string) error {
	fs := flag.NewFlagSet("person-time", flag.ExitOnError)
	dsn := envFlag(fs, "dsn", "HEARTH_DATABASE_URL", "Postgres URL, or HEARTH_DATABASE_URL")
	as := fs.String("as", "", "email of the super admin making the change (required)")
	person := fs.String("person", "", "email of the person whose time routing changes (required)")
	approver := fs.String("approver", "", "email of who signs off their time, or none to clear")
	auto := fs.String("auto-approve", "", "on or off: their time is approved as they log it")
	since := fs.String("since", "", "with -auto-approve on: count the setting from this day (YYYY-MM-DD), so time dated before the switch is covered too")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if *as == "" || *person == "" || (*approver == "" && *auto == "") {
		return errors.New("-as, -person, and at least one of -approver or -auto-approve are required")
	}
	if *auto != "" && *auto != "on" && *auto != "off" {
		return errors.New("-auto-approve is on or off")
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
	target, err := personByEmail(ctx, pools.Web, orgID, *person)
	if err != nil {
		return err
	}
	az := authz.New(pools.Web)
	if *approver != "" {
		who := ""
		if !strings.EqualFold(*approver, "none") {
			if who, err = personByEmail(ctx, pools.Web, orgID, *approver); err != nil {
				return err
			}
		}
		if err := az.SetApprover(ctx, orgID, actor, target, who); err != nil {
			return err
		}
		fmt.Printf("%s: time is signed off by %s\n", *person, map[bool]string{true: "their department", false: *approver}[who == ""])
	}
	if *auto != "" {
		var from *time.Time
		if *since != "" {
			d, err := time.Parse("2006-01-02", *since)
			if err != nil {
				return errors.New("-since is a day as YYYY-MM-DD")
			}
			from = &d
		}
		if err := az.SetTimeAutoApproveFrom(ctx, orgID, actor, target, *auto == "on", from); err != nil {
			return err
		}
		fmt.Printf("%s: time is approved automatically: %s\n", *person, *auto)
	}
	return nil
}
