package main

// Training assigned from the command line by a named assigner: the same assignment the University page's Assign form makes.
//
//	hearthctl university-assign -as ASSIGNER -person EMAIL[,EMAIL] -course SLUG -due YYYY-MM-DD       what would be assigned
//	hearthctl university-assign -as ASSIGNER -person EMAIL[,EMAIL] -course SLUG -due YYYY-MM-DD -apply assign it
//
// It goes through university.Service.Assign, the call POST /university/assign makes, so the -as person must be an assigner, the
// assigner recorded on the assignment is that person, each person gets a Training task with the due date (assigned on an update, which
// rings their bell), and the enrollment is made on the learning platform, or waits for the next poll if the platform is down. A person
// already holding the course open is left alone, so running it twice assigns once. Nothing is written without -apply.

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"net/http"
	"os"
	"strings"
	"time"

	"github.com/coreos/go-oidc/v3/oidc"

	"github.com/Embernet-ai/hearth/internal/authz"
	"github.com/Embernet-ai/hearth/internal/docs"
	"github.com/Embernet-ai/hearth/internal/emberops"
	"github.com/Embernet-ai/hearth/internal/platform/config"
	"github.com/Embernet-ai/hearth/internal/platform/pg"
	"github.com/Embernet-ai/hearth/internal/university"
)

// uniAssignDeps are the things a run asks, so a test can stand in for the database and the learning platform.
type uniAssignDeps struct {
	isAssigner func(ctx context.Context, orgID, actorID string) (bool, error)
	course     func(ctx context.Context, slug string) (title string, found bool, err error)
	open       func(ctx context.Context, orgID, personID, course string) (bool, error)
	assign     func(ctx context.Context, in university.AssignInput) ([]university.Result, error)
}

// parseDue is the end of that day in the office's time zone, so a person has the whole day, as the University page does.
func parseDue(day string, loc *time.Location) (*time.Time, error) {
	day = strings.TrimSpace(day)
	if day == "" {
		return nil, nil
	}
	t, err := time.ParseInLocation("2006-01-02", day, loc)
	if err != nil {
		return nil, errors.New("-due is a day as YYYY-MM-DD")
	}
	e := t.Add(24*time.Hour - time.Minute)
	return &e, nil
}

type uniPerson struct{ ID, Label string }

func assignCourse(ctx context.Context, d uniAssignDeps, orgID, actorID, actorLabel string, people []uniPerson, course string, due *time.Time, apply bool, w io.Writer) error {
	course = strings.TrimSpace(course)
	if course == "" || len(people) == 0 {
		return errors.New("university-assign needs -course and -person")
	}
	ok, err := d.isAssigner(ctx, orgID, actorID)
	if err != nil {
		return err
	}
	if !ok {
		return fmt.Errorf("%s is not an assigner, so they cannot assign training", actorLabel)
	}
	title, found, err := d.course(ctx, course)
	if err != nil {
		return fmt.Errorf("read the course list: %w", err)
	}
	if !found {
		return fmt.Errorf("there is no course %q in the University", course)
	}
	dueText := "no due date"
	if due != nil {
		dueText = "due " + due.Format("2006-01-02")
	}
	var todo []string
	var ids []string
	byID := map[string]string{}
	for _, p := range people {
		have, err := d.open(ctx, orgID, p.ID, course)
		if err != nil {
			return err
		}
		if have {
			fmt.Fprintf(w, "%s already holds %q open, left alone\n", p.Label, title)
			continue
		}
		todo = append(todo, p.Label)
		ids = append(ids, p.ID)
		byID[p.ID] = p.Label
	}
	if len(ids) == 0 {
		return nil
	}
	if !apply {
		fmt.Fprintf(w, "would assign %q (%s), %s, from %s, to %s; nothing written, add -apply\n", title, course, dueText, actorLabel, strings.Join(todo, ", "))
		return nil
	}
	res, err := d.assign(ctx, university.AssignInput{OrgID: orgID, AssignerID: actorID, People: ids, Course: course, CourseTitle: title, DueAt: due})
	if err != nil {
		return err
	}
	var failed []string
	for _, r := range res {
		switch {
		case r.Err != nil:
			failed = append(failed, fmt.Sprintf("%s: %v", byID[r.PersonID], r.Err))
		case r.Existing:
			fmt.Fprintf(w, "%s already holds %q open, left alone\n", byID[r.PersonID], title)
		default:
			fmt.Fprintf(w, "assigned %q to %s, %s, from %s\n", title, byID[r.PersonID], dueText, actorLabel)
		}
	}
	if len(failed) > 0 {
		return errors.New("not assigned: " + strings.Join(failed, "; "))
	}
	return nil
}

func runUniversityAssign(ctx context.Context, args []string) error {
	fs := flag.NewFlagSet("university-assign", flag.ExitOnError)
	dsn := envFlag(fs, "dsn", "HEARTH_DATABASE_URL", "Postgres URL, or HEARTH_DATABASE_URL")
	as := fs.String("as", "", "email of the assigner it is assigned from (required, must be a University assigner)")
	person := fs.String("person", "", "email of the person to assign, or several separated by commas (required)")
	course := fs.String("course", "", "the course id, its slug in the University (required)")
	due := fs.String("due", "", "the day it is due, YYYY-MM-DD (empty for none)")
	apply := fs.Bool("apply", false, "assign it (the default is a dry run that writes nothing)")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if *as == "" || *person == "" || *course == "" {
		return errors.New("-as, -person and -course are required")
	}
	dueAt, err := parseDue(*due, docs.OfficeZone())
	if err != nil {
		return err
	}
	platform, err := universityPlatform(ctx)
	if err != nil {
		return err
	}
	cfg, err := config.Load()
	if err != nil {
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
		e = strings.TrimSpace(e)
		if e == "" {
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
	uni := university.New(university.Config{DB: pools.Web, Platform: platform, Keep: cfg.VordSyncKeep,
		CloseTask: func(ctx context.Context, orgID, assignerID, documentID string) error {
			return docSvc.SetFieldAsRule(ctx, orgID, docs.RuleActor{PrincipalID: assignerID}, documentID, docs.Col("status"), docs.StatusDone)
		}})
	deps := uniAssignDeps{
		isAssigner: uni.IsAssigner,
		course: func(ctx context.Context, slug string) (string, bool, error) {
			cs, err := uni.Courses(ctx)
			if err != nil {
				return "", false, err
			}
			for _, c := range cs {
				if c.ID == slug {
					return c.Title, true, nil
				}
			}
			return "", false, nil
		},
		open: func(ctx context.Context, orgID, personID, course string) (bool, error) {
			var n int
			err := pools.Web.QueryRow(ctx, `SELECT count(*) FROM university_assignments WHERE org_id = $1 AND principal_id = $2 AND course = $3 AND status <> 'completed'`,
				orgID, personID, course).Scan(&n)
			return n > 0, err
		},
		assign: func(ctx context.Context, in university.AssignInput) ([]university.Result, error) {
			subjects, err := az.SubjectsFor(ctx, in.OrgID, in.AssignerID)
			if err != nil {
				return nil, err
			}
			return uni.Assign(ctx, in, func(ctx context.Context, personID, ttl, body string, dueAt *time.Time) (string, error) {
				d, err := docSvc.Create(ctx, in.OrgID, subjects, docs.CreateParams{Kind: docs.KindTask, Title: ttl, Body: body,
					BodyFormat: docs.FormatMarkdown, Task: &docs.TaskFields{Status: docs.StatusTodo, DueAt: dueAt}})
				if err != nil {
					return "", err
				}
				// Assigning on an update is what gives the person the task and rings their bell.
				if _, err := docSvc.Update(ctx, in.OrgID, subjects, d.ID, docs.UpdateParams{ExpectedVersion: d.Version,
					Task: &docs.TaskPatch{AssigneeID: &personID}}); err != nil {
					return d.ID, err
				}
				return d.ID, nil
			})
		},
	}
	return assignCourse(ctx, deps, orgID, actorID, *as, people, *course, dueAt, *apply, os.Stdout)
}

// universityPlatform is the learning platform this command's environment points at: Frappe LMS inside EmberOps, reached with the service login.
func universityPlatform(ctx context.Context) (*university.Frappe, error) {
	cfg, err := config.Load()
	if err != nil {
		return nil, err
	}
	if cfg.UniversityURL == nil {
		return nil, errors.New("HEARTH_UNIVERSITY_URL is not set in this command's environment, so there is no learning platform to enroll on")
	}
	tokenURL := cfg.UniversityTokenURL
	if tokenURL == "" {
		provider, err := oidc.NewProvider(ctx, strings.TrimSuffix(cfg.OIDCIssuer, "/"))
		if err != nil {
			return nil, fmt.Errorf("discover the identity provider: %w", err)
		}
		tokenURL = provider.Endpoint().TokenURL
	}
	clientID, clientSecret := cfg.UniversityClientID, cfg.UniversityClientSecret
	if clientID == "" {
		clientID, clientSecret = cfg.EmberOPSClientID, cfg.EmberOPSClientSecret
	}
	client := emberops.New(emberops.Config{
		BaseURL: cfg.UniversityURL, HTTP: &http.Client{Timeout: 2 * time.Minute},
		Service: &emberops.ClientCredentials{TokenURL: tokenURL, ClientID: clientID, ClientSecret: clientSecret, Scope: cfg.EmberOPSAudience},
	})
	return university.NewFrappe(client), nil
}
