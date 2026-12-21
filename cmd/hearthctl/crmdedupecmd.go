package main

// Duplicate contacts and companies, folded together through the same Merge the Duplicates page uses.
//
//	hearthctl crm-dedupe -as ADMIN [-type contact|company|both]           the plan: which record is kept and which fold into it, nothing changed
//	hearthctl crm-dedupe -as ADMIN [-type contact|company|both] -apply    do it, one group at a time
//	hearthctl crm-dedupe -as ADMIN -type contact|company -into ID -from ID -apply    fold that one record into the other, archived or not, and print the rows that moved
//
// Detection and the merge are the service's own (crm.Duplicates and crm.Merge), so what this does is what a person pressing Merge on
// the Duplicates page would do, with the same access rules: the records that fold in are archived and restorable, and everything that
// pointed at them moves to the one kept, the most complete record of its group (the first in the group). The plan is printed as tab
// separated lines, so a dry run is saved as the record of what was done. After an apply the groups are read again until none are left or a
// round makes no progress, because folding two records can make a third show up.

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"sort"
	"strings"

	"github.com/Embernet-ai/hearth/internal/authz"
	"github.com/Embernet-ai/hearth/internal/core"
	"github.com/Embernet-ai/hearth/internal/crm"
	"github.com/Embernet-ai/hearth/internal/platform/pg"
)

func runCRMDedupe(ctx context.Context, args []string) error {
	fs := flag.NewFlagSet("crm-dedupe", flag.ExitOnError)
	dsn := envFlag(fs, "dsn", "HEARTH_DATABASE_URL", "Postgres URL, or HEARTH_DATABASE_URL")
	as := fs.String("as", "", "email of the super admin merging (required)")
	typ := fs.String("type", "both", "contact, company or both")
	apply := fs.Bool("apply", false, "do it. Without this only the plan is printed")
	into := fs.String("into", "", "with -from: fold this one record into the one named here, instead of planning groups (needs -type contact or company and -apply)")
	from := fs.String("from", "", "the record to fold in and archive, with -into")
	limit := fs.Int("limit", 0, "fold at most this many groups, in plan order, then stop (0 for all): a batch")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if *as == "" {
		return errors.New("-as is required")
	}
	var kinds []core.EntityType
	switch *typ {
	case "contact":
		kinds = []core.EntityType{core.EntityContact}
	case "company":
		kinds = []core.EntityType{core.EntityCompany}
	case "both":
		kinds = []core.EntityType{core.EntityCompany, core.EntityContact}
	default:
		return errors.New("-type is contact, company or both")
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
	if *into != "" || *from != "" {
		if *into == "" || *from == "" || len(kinds) != 1 || !*apply {
			return errors.New("-into and -from go together with -type contact or company and -apply")
		}
		// The record named with -from is folded even when it is archived already: everything still pointing at it moves.
		res, err := svc.MergeExact(ctx, orgID, actor, kinds[0], *into, []string{*from})
		if err != nil {
			return err
		}
		fmt.Println(foldLine(kinds[0], *from, *into, res))
		return nil
	}
	for _, k := range kinds {
		if err := dedupeKind(ctx, svc, orgID, actor, k, *apply, *limit); err != nil {
			return err
		}
	}
	return nil
}

// foldLine says what a -into/-from fold did: MERGED with the rows that moved, or NOTHING MOVED when no row pointed at the record.
func foldLine(k core.EntityType, from, into string, res crm.MergeResult) string {
	if res.Total() == 0 {
		return fmt.Sprintf("NOTHING MOVED\t%s\t%s\tinto\t%s\tnothing pointed at it", k, from, into)
	}
	var parts []string
	for t, n := range res.Moved {
		parts = append(parts, fmt.Sprintf("%s=%d", t, n))
	}
	sort.Strings(parts)
	return fmt.Sprintf("MERGED\t%s\t%s\tinto\t%s\tmoved %d rows: %s", k, from, into, res.Total(), strings.Join(parts, " "))
}

func dedupeKind(ctx context.Context, svc *crm.Service, orgID string, actor core.Subjects, k core.EntityType, apply bool, limit int) error {
	merged, refused, groupsSeen, done := 0, 0, 0, 0
	for round := 1; round <= 40; round++ {
		groups, err := svc.Duplicates(ctx, orgID, actor, k)
		if err != nil {
			return err
		}
		if round == 1 {
			groupsSeen = len(groups)
		}
		fmt.Printf("%s round %d: %d groups\n", k, round, len(groups))
		progress := 0
		for gi, g := range groups {
			keep := g.Records[0]
			if apply && limit > 0 && done >= limit {
				break
			}
			if !apply {
				for i, r := range g.Records {
					role := "keep"
					if i > 0 {
						role = "merge"
					}
					fmt.Printf("PLAN\t%s\t%d\t%s\t%s\t%s\t%s\tscore %d\tdeals %d\tnotes %d\n", k, gi+1, g.Reason, role, r.ID, r.Name, r.Score, r.Deals, r.Notes)
				}
				continue
			}
			done++
			var losers []string
			for _, r := range g.Records[1:] {
				losers = append(losers, r.ID)
			}
			for len(losers) > 0 {
				n := min(len(losers), 100)
				if err := svc.Merge(ctx, orgID, actor, k, keep.ID, losers[:n]); err != nil {
					refused++
					fmt.Printf("REFUSED\t%s\t%s\tinto %s\t%v\n", k, g.Reason, keep.ID, err)
					break
				}
				for _, id := range losers[:n] {
					fmt.Printf("MERGED\t%s\t%s\t%s\tinto\t%s\t%s\n", k, g.Reason, id, keep.ID, keep.Name)
				}
				merged += n
				progress += n
				losers = losers[n:]
			}
		}
		if !apply || progress == 0 || (limit > 0 && done >= limit) {
			break
		}
	}
	fmt.Printf("%s: %d groups at the start, %d records folded in, %d groups refused\n", k, groupsSeen, merged, refused)
	return nil
}
