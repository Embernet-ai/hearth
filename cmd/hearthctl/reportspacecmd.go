package main

// The department a person's daily reports file into, set by an admin and written to the audit log.
//
//	hearthctl report-space -as ADMIN -person EMAIL[,EMAIL] -space "Engineering / Red Team"          what would change
//	hearthctl report-space -as ADMIN -person EMAIL[,EMAIL] -space "Engineering / Red Team" -apply   change it
//
// It is the same call as the Daily reports department field on the person's page (auth.SetReportSpace), so the audit row is the same.
// -space is a department's name, or "Parent / Child" when the name alone is not enough. Nothing is written without -apply.

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"os"
	"strings"

	"github.com/Embernet-ai/hearth/internal/auth"
	"github.com/Embernet-ai/hearth/internal/authz"
	"github.com/Embernet-ai/hearth/internal/platform/config"
	"github.com/Embernet-ai/hearth/internal/platform/pg"
)

func runReportSpace(ctx context.Context, args []string) error {
	fs := flag.NewFlagSet("report-space", flag.ExitOnError)
	dsn := envFlag(fs, "dsn", "HEARTH_DATABASE_URL", "Postgres URL, or HEARTH_DATABASE_URL")
	as := fs.String("as", "", "email of the admin making the change (required)")
	person := fs.String("person", "", "email of the person, or several separated by commas (required)")
	space := fs.String("space", "", "the department, by name or \"Parent / Child\" (required)")
	apply := fs.Bool("apply", false, "make the change (the default is a dry run that writes nothing)")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if *as == "" || *person == "" || *space == "" {
		return errors.New("-as, -person and -space are required")
	}
	if _, err := config.Load(); err != nil {
		return err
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
	actorID, err := personByEmail(ctx, pools.Web, orgID, *as)
	if err != nil {
		return err
	}
	parts := strings.Split(*space, "/")
	name := strings.TrimSpace(parts[len(parts)-1])
	parent := ""
	if len(parts) > 1 {
		parent = strings.TrimSpace(parts[len(parts)-2])
	}
	rows, err := pools.Web.Query(ctx, `
		SELECT s.id::text FROM spaces s LEFT JOIN spaces p ON p.id = s.parent_id
		 WHERE s.org_id = $1 AND s.deleted_at IS NULL AND lower(s.name) = lower($2) AND ($3 = '' OR lower(p.name) = lower($3))`, orgID, name, parent)
	if err != nil {
		return err
	}
	var ids []string
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			rows.Close()
			return err
		}
		ids = append(ids, id)
	}
	rows.Close()
	if len(ids) != 1 {
		return fmt.Errorf("%q names %d departments, want exactly one: write it as \"Parent / Child\"", *space, len(ids))
	}
	svc := auth.New(pools.Web, authz.New(pools.Web), false)
	for _, e := range strings.Split(*person, ",") {
		if e = strings.TrimSpace(e); e == "" {
			continue
		}
		id, err := personByEmail(ctx, pools.Web, orgID, e)
		if err != nil {
			return err
		}
		var cur string
		_ = pools.Web.QueryRow(ctx, `SELECT COALESCE(report_space_id::text, '') FROM principals WHERE id = $1`, id).Scan(&cur)
		switch {
		case cur == ids[0]:
			fmt.Fprintf(os.Stdout, "%s already files into %s, nothing to do\n", e, *space)
		case !*apply:
			fmt.Fprintf(os.Stdout, "would set %s to file daily reports into %s; nothing written, add -apply\n", e, *space)
		default:
			if err := svc.SetReportSpace(ctx, orgID, actorID, id, ids[0]); err != nil {
				return fmt.Errorf("%s: %w", e, err)
			}
			fmt.Fprintf(os.Stdout, "%s now files daily reports into %s, from %s\n", e, *space, *as)
		}
	}
	return nil
}
