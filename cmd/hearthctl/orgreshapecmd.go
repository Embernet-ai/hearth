package main

// org-reshape: Hearth's departments in the shape the company asked for. Executive (the people who run the company) holds Finance,
// Operations and HR; Sales holds Marketing and Sales Pipeline; the duplicate Engineering, Operations and Sales folders fold into their
// areas; Scrum, Team Space, Tutorial and the test spaces are archived. Every move keeps documents, tasks, comments, files, history,
// links and grants, and an old space address opens the space it became.
//
//	hearthctl org-reshape -as ADMIN -exec EMAIL,EMAIL,EMAIL -dry-run     what a run would do, with counts before and after, nothing written
//	hearthctl org-reshape -as ADMIN -exec EMAIL,EMAIL,EMAIL              do it (one transaction; safe to run again)
//	hearthctl org-reshape -verify                                        check the shape and that nothing was lost
//
// -archive-kb also archives the Knowledge base, once the EmberOps move has verified.

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"sort"
	"strings"

	"github.com/Embernet-ai/hearth/internal/orgreshape"
	"github.com/Embernet-ai/hearth/internal/platform/pg"
)

func runOrgReshape(ctx context.Context, args []string) error {
	fs := flag.NewFlagSet("org-reshape", flag.ExitOnError)
	dsn := envFlag(fs, "dsn", "HEARTH_DATABASE_URL", "Postgres URL, or HEARTH_DATABASE_URL")
	as := fs.String("as", "", "email of the super admin the changes are recorded under")
	execs := fs.String("exec", "", "emails of the people who run the company, comma separated")
	dry := fs.Bool("dry-run", false, "do everything, then roll it back, and print what a real run would do")
	verify := fs.Bool("verify", false, "check the shape and that nothing was lost, change nothing")
	kb := fs.Bool("archive-kb", false, "also archive the Knowledge base")
	if err := fs.Parse(args); err != nil {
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
	orgID, ownerID, err := soleOwner(ctx, pools)
	if err != nil {
		return err
	}
	if *verify {
		probs, err := orgreshape.Verify(ctx, pools.Web, orgID, *kb)
		if err != nil {
			return err
		}
		if len(probs) == 0 {
			fmt.Println("verify: the shape is right and nothing recorded at the run is missing")
			return nil
		}
		for _, p := range probs {
			fmt.Println("PROBLEM:", p)
		}
		return fmt.Errorf("verify: %d problem(s)", len(probs))
	}
	actor := ownerID
	if strings.TrimSpace(*as) != "" {
		if actor, err = personByEmail(ctx, pools.Web, orgID, *as); err != nil {
			return err
		}
	}
	var ids []string
	for _, e := range strings.Split(*execs, ",") {
		if e = strings.TrimSpace(e); e == "" {
			continue
		}
		id, err := personByEmail(ctx, pools.Web, orgID, e)
		if err != nil {
			return err
		}
		ids = append(ids, id)
	}
	rep, err := orgreshape.Run(ctx, pools.Web, orgreshape.Options{OrgID: orgID, ActorID: actor, Executives: ids, DryRun: *dry, ArchiveKnowledgeBase: *kb})
	if err != nil {
		return err
	}
	if rep.DryRun {
		fmt.Println("DRY RUN: nothing was written")
	}
	for _, s := range rep.Steps {
		fmt.Println("-", s)
	}
	names := map[string]bool{}
	for k := range rep.Before {
		names[k] = true
	}
	for k := range rep.After {
		names[k] = true
	}
	var list []string
	for k := range names {
		list = append(list, k)
	}
	sort.Strings(list)
	fmt.Printf("%-24s %-34s %s\n", "area", "before (spaces docs tasks vers cmts)", "after")
	f := func(c orgreshape.Count) string {
		return fmt.Sprintf("%d %d %d %d %d", c.Spaces, c.Documents, c.Tasks, c.Versions, c.Comments)
	}
	for _, k := range list {
		fmt.Printf("%-24s %-34s %s\n", k, f(rep.Before[k]), f(rep.After[k]))
	}
	fmt.Printf("totals before %+v\ntotals after  %+v\n", rep.TotalsBefore, rep.TotalsAfter)
	return nil
}
