package main

// Taking back training from the command line: the open assignment goes and its Training task is archived.
//
//	hearthctl university-unassign -as ASSIGNER -person EMAIL -course SLUG
//
// The -as person must be a University assigner. A person with no open assignment of the course is reported and nothing is written. The learning
// platform's enrollment is taken back first, and only when the person has done nothing in it.

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"os"

	"github.com/Embernet-ai/hearth/internal/authz"
	"github.com/Embernet-ai/hearth/internal/platform/pg"
	"github.com/Embernet-ai/hearth/internal/university"
)

func runUniversityUnassign(ctx context.Context, args []string) error {
	fs := flag.NewFlagSet("university-unassign", flag.ExitOnError)
	dsn := envFlag(fs, "dsn", "HEARTH_DATABASE_URL", "Postgres URL, or HEARTH_DATABASE_URL")
	as := fs.String("as", "", "email of the assigner (required)")
	person := fs.String("person", "", "email of the person (required)")
	course := fs.String("course", "", "the course slug (required)")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if *as == "" || *person == "" || *course == "" {
		return errors.New("-as, -person and -course are required")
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
	personID, err := personByEmail(ctx, pools.Web, orgID, *person)
	if err != nil {
		return err
	}
	az := authz.New(pools.Web)
	platform, err := universityPlatform(ctx)
	if err != nil {
		return err
	}
	uni := university.New(university.Config{DB: pools.Web, Platform: platform})
	doc, err := uni.Unassign(ctx, orgID, actorID, personID, *course)
	if err != nil {
		return err
	}
	if doc != "" {
		set, err := backendSet(ctx, pools.Web, az)
		if err != nil {
			return fmt.Errorf("the assignment is gone but its task was not archived: %w", err)
		}
		subjects, err := az.SubjectsFor(ctx, orgID, actorID)
		if err != nil {
			return err
		}
		if err := deleteDocuments(ctx, set.Docs, az, orgID, actorID, subjects, []docRef{{id: doc, title: "Training task"}}, os.Stdout); err != nil {
			return fmt.Errorf("the assignment is gone but its task was not archived: %w", err)
		}
	}
	fmt.Printf("%s no longer has %s assigned\n", *person, *course)
	return nil
}
