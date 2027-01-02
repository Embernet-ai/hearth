package main

// Granting and taking back a capability from the command line, as a super admin: the calls the Admin page makes.
//
//	hearthctl capability -as ADMIN -person EMAIL -grant CAP
//	hearthctl capability -as ADMIN -person EMAIL -revoke CAP
//
// CAP is super_admin, finance, time_all, audit, people, agents or rooms. It goes through authz.Service.GrantCapability and RevokeCapability, so
// the -as person must be a super admin, granting twice and revoking what is not held change nothing, and the last super admin cannot be revoked.

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"strings"

	"github.com/Embernet-ai/hearth/internal/authz"
	"github.com/Embernet-ai/hearth/internal/platform/pg"
)

// capabilityNamed is the capability a name stands for, or an error that lists the ones there are.
func capabilityNamed(name string) (authz.Capability, error) {
	name = strings.TrimSpace(name)
	for _, c := range append([]authz.Capability{authz.SuperAdmin}, authz.Grantable...) {
		if string(c) == name {
			return c, nil
		}
	}
	return "", fmt.Errorf("%q is not a capability: super_admin, finance, time_all, audit, people, agents or rooms", name)
}

func runCapability(ctx context.Context, args []string) error {
	fs := flag.NewFlagSet("capability", flag.ExitOnError)
	dsn := envFlag(fs, "dsn", "HEARTH_DATABASE_URL", "Postgres URL, or HEARTH_DATABASE_URL")
	as := fs.String("as", "", "email of the super admin doing it (required)")
	person := fs.String("person", "", "email or person id of the person (required; an id finds a suspended person when revoking)")
	grant := fs.String("grant", "", "the capability to grant")
	revoke := fs.String("revoke", "", "the capability to take away")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if *as == "" || *person == "" || (*grant == "") == (*revoke == "") {
		return errors.New("-as, -person and exactly one of -grant or -revoke are required")
	}
	name := *grant
	if *revoke != "" {
		name = *revoke
	}
	c, err := capabilityNamed(name)
	if err != nil {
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
	orgID, _, err := soleOwner(ctx, pools)
	if err != nil {
		return err
	}
	az := authz.New(pools.Web)
	adminID, err := personByEmail(ctx, pools.Web, orgID, *as)
	if err != nil {
		return err
	}
	// Taking a capability back finds the person whatever their status, so a grant a
	// suspended account left behind can still be removed; granting needs an active one.
	find := byEmailOrID(personByEmail, true)
	if *revoke != "" {
		find = byEmailOrID(personByEmailAnyStatus, false)
	}
	personID, err := find(ctx, pools.Web, orgID, *person)
	if err != nil {
		return err
	}
	if *revoke != "" {
		if err := az.RevokeCapability(ctx, orgID, adminID, personID, c); err != nil {
			return err
		}
		fmt.Printf("%s no longer holds %s\n", *person, c)
		return nil
	}
	if err := az.GrantCapability(ctx, orgID, adminID, personID, c); err != nil {
		return err
	}
	fmt.Printf("%s holds %s\n", *person, c)
	return nil
}
