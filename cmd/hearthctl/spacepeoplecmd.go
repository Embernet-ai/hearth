package main

// Putting people in a department, and in charge of one, from the command line, as a super admin.
//
//	hearthctl space-people -as ADMIN -space ID [-manager EMAIL[,EMAIL]] [-member EMAIL[,EMAIL]]
//
// -manager makes each person a manager of the department (authz.Service.AddManager, the call the department page makes) and -member adds
// the department to each person's own, keeping the ones they already have (authz.Service.SetDepartments gets the whole set, so the set
// is read first and the new one added). Both are audited by the service, a person already there is left alone, and running it twice
// changes nothing the second time.

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"sort"
	"strings"

	"github.com/Embernet-ai/hearth/internal/authz"
	"github.com/Embernet-ai/hearth/internal/platform/pg"
)

// withDepartment is the set a person's departments become: what they hold, plus the one named, each once, in a steady order.
func withDepartment(have []string, add string) []string {
	seen := map[string]bool{add: true}
	out := []string{add}
	for _, id := range have {
		if !seen[id] {
			seen[id] = true
			out = append(out, id)
		}
	}
	sort.Strings(out)
	return out
}

func emails(list string) []string {
	var out []string
	for _, e := range strings.Split(list, ",") {
		if e = strings.TrimSpace(e); e != "" {
			out = append(out, e)
		}
	}
	return out
}

func runSpacePeople(ctx context.Context, args []string) error {
	fs := flag.NewFlagSet("space-people", flag.ExitOnError)
	dsn := envFlag(fs, "dsn", "HEARTH_DATABASE_URL", "Postgres URL, or HEARTH_DATABASE_URL")
	as := fs.String("as", "", "email of the super admin doing it (required)")
	space := fs.String("space", "", "id of the department (required)")
	managers := fs.String("manager", "", "emails to put in charge of it, comma separated")
	members := fs.String("member", "", "emails to add to it, comma separated")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if *as == "" || strings.TrimSpace(*space) == "" || (*managers == "" && *members == "") {
		return errors.New("-as, -space and one of -manager or -member are required")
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
	for _, e := range emails(*managers) {
		id, err := personByEmail(ctx, pools.Web, orgID, e)
		if err != nil {
			return err
		}
		if err := az.AddManager(ctx, orgID, adminID, *space, id); err != nil {
			return err
		}
		fmt.Printf("%s manages %s\n", e, *space)
	}
	for _, e := range emails(*members) {
		id, err := personByEmail(ctx, pools.Web, orgID, e)
		if err != nil {
			return err
		}
		rows, err := pools.Web.Query(ctx, `SELECT space_id::text FROM principal_departments WHERE org_id = $1 AND principal_id = $2`, orgID, id)
		if err != nil {
			return err
		}
		var have []string
		for rows.Next() {
			var s string
			if err := rows.Scan(&s); err != nil {
				rows.Close()
				return err
			}
			have = append(have, s)
		}
		rows.Close()
		if err := rows.Err(); err != nil {
			return err
		}
		if err := az.SetDepartments(ctx, orgID, adminID, id, withDepartment(have, *space)); err != nil {
			return err
		}
		fmt.Printf("%s is in %s\n", e, *space)
	}
	return nil
}
