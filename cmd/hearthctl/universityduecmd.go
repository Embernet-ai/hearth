package main

// A due date moved on training already assigned, by a named assigner.
//
//	hearthctl university-due -as ASSIGNER -person EMAIL[,EMAIL] -course SLUG -due YYYY-MM-DD       what would move
//	hearthctl university-due -as ASSIGNER -person EMAIL[,EMAIL] -course SLUG -due YYYY-MM-DD -apply move it
//
// university-assign leaves an assignment that is already open alone; this is the way to change its date. It goes through university.Service.Reschedule:
// the -as person must be an assigner, the assignment's due date and the Training task's due date both move (the task's history names the assigner),
// and the person gets an Alert saying the date moved. Nothing is written without -apply. A date already set is left alone, so running it twice moves it once.

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"strings"
	"time"

	"github.com/Embernet-ai/hearth/internal/authz"
	"github.com/Embernet-ai/hearth/internal/core"
	"github.com/Embernet-ai/hearth/internal/docs"
	"github.com/Embernet-ai/hearth/internal/notify"
	"github.com/Embernet-ai/hearth/internal/platform/config"
	"github.com/Embernet-ai/hearth/internal/platform/pg"
	"github.com/Embernet-ai/hearth/internal/university"
)

type uniDueDeps struct {
	isAssigner func(ctx context.Context, orgID, actorID string) (bool, error)
	current    func(ctx context.Context, orgID, personID, course string) (open bool, due *time.Time, err error)
	move       func(ctx context.Context, orgID, actorID, personID, course string, due *time.Time) (bool, error)
}

func moveDue(ctx context.Context, d uniDueDeps, orgID, actorID, actorLabel string, people []uniPerson, course string, due *time.Time, apply bool, w io.Writer) error {
	if due == nil || strings.TrimSpace(course) == "" || len(people) == 0 {
		return errors.New("university-due needs -course, -person and -due")
	}
	ok, err := d.isAssigner(ctx, orgID, actorID)
	if err != nil {
		return err
	}
	if !ok {
		return fmt.Errorf("%s is not an assigner, so they cannot change a due date", actorLabel)
	}
	var failed []string
	for _, p := range people {
		open, cur, err := d.current(ctx, orgID, p.ID, course)
		if err != nil {
			return err
		}
		switch {
		case !open:
			failed = append(failed, p.Label+": no open assignment of "+course)
		case cur != nil && cur.Equal(*due):
			fmt.Fprintf(w, "%s already has %s due %s, nothing to do\n", p.Label, course, due.Format("2006-01-02"))
		case !apply:
			was := "no date"
			if cur != nil {
				was = cur.Format("2006-01-02")
			}
			fmt.Fprintf(w, "would move %s for %s from %s to %s, from %s; nothing written, add -apply\n", course, p.Label, was, due.Format("2006-01-02"), actorLabel)
		default:
			if _, err := d.move(ctx, orgID, actorID, p.ID, course, due); err != nil {
				failed = append(failed, p.Label+": "+err.Error())
				continue
			}
			fmt.Fprintf(w, "moved %s for %s to %s, from %s\n", course, p.Label, due.Format("2006-01-02"), actorLabel)
		}
	}
	if len(failed) > 0 {
		return errors.New("not moved: " + strings.Join(failed, "; "))
	}
	return nil
}

func runUniversityDue(ctx context.Context, args []string) error {
	fs := flag.NewFlagSet("university-due", flag.ExitOnError)
	dsn := envFlag(fs, "dsn", "HEARTH_DATABASE_URL", "Postgres URL, or HEARTH_DATABASE_URL")
	as := fs.String("as", "", "email of the assigner moving the date (required)")
	person := fs.String("person", "", "email of the person, or several separated by commas (required)")
	course := fs.String("course", "", "the course id (required)")
	due := fs.String("due", "", "the new day it is due, YYYY-MM-DD (required)")
	apply := fs.Bool("apply", false, "move it (the default is a dry run that writes nothing)")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if *as == "" || *person == "" || *course == "" || *due == "" {
		return errors.New("-as, -person, -course and -due are required")
	}
	dueAt, err := parseDue(*due, docs.OfficeZone())
	if err != nil {
		return err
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
	var people []uniPerson
	for _, e := range strings.Split(*person, ",") {
		if e = strings.TrimSpace(e); e == "" {
			continue
		}
		id, err := personByEmail(ctx, pools.Web, orgID, e)
		if err != nil {
			return err
		}
		people = append(people, uniPerson{ID: id, Label: e})
	}
	az := authz.New(pools.Web)
	docSvc := docs.New(pools.Web, az)
	notes := notify.New(pools.Web)
	// Moving a date needs no learning platform: the service is built without one and only reads and writes Hearth's own rows.
	uni := university.New(university.Config{DB: pools.Web})
	deps := uniDueDeps{
		isAssigner: uni.IsAssigner,
		current: func(ctx context.Context, orgID, personID, course string) (bool, *time.Time, error) {
			var d *time.Time
			var n int
			err := pools.Web.QueryRow(ctx, `SELECT count(*), max(due_at) FROM university_assignments WHERE org_id = $1 AND principal_id = $2 AND course = $3 AND status <> 'completed'`,
				orgID, personID, course).Scan(&n, &d)
			return n > 0, d, err
		},
		move: func(ctx context.Context, orgID, actorID, personID, course string, due *time.Time) (bool, error) {
			subjects, err := az.SubjectsFor(ctx, orgID, actorID)
			if err != nil {
				return false, err
			}
			return uni.Reschedule(ctx, orgID, actorID, personID, course, due,
				func(ctx context.Context, documentID string, due *time.Time) error {
					d, err := docSvc.Get(ctx, orgID, subjects, documentID)
					if err != nil {
						return err
					}
					_, err = docSvc.Update(ctx, orgID, subjects, documentID, docs.UpdateParams{ExpectedVersion: d.Version, Task: &docs.TaskPatch{DueAt: due}})
					return err
				},
				func(ctx context.Context, assignmentID, title string, due *time.Time) error {
					var doc string
					_ = pools.Web.QueryRow(ctx, `SELECT COALESCE(document_id::text, '') FROM university_assignments WHERE id = $1`, assignmentID).Scan(&doc)
					_, err := notes.Deliver(ctx, notify.Delivery{
						OrgID: orgID, PrincipalID: personID, Reason: notify.ReasonChanged, Ref: core.Ref{Type: core.EntityDocument, ID: doc},
						Title: "Training due date moved: " + title + " is now due " + due.Format("2006-01-02"), ActorID: actorID,
						DedupeKey: "training-due:" + assignmentID + ":" + due.Format("2006-01-02"),
					})
					return err
				})
		},
	}
	return moveDue(ctx, deps, orgID, actorID, *as, people, *course, dueAt, *apply, os.Stdout)
}
