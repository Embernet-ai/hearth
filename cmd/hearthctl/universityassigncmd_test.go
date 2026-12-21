package main

import (
	"bytes"
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/Embernet-ai/hearth/internal/university"
)

type uniRun struct {
	assigner, found bool
	held            map[string]bool
	assigned        []university.AssignInput
	assignErr       error
	results         []university.Result
}

func (r *uniRun) deps() uniAssignDeps {
	return uniAssignDeps{
		isAssigner: func(context.Context, string, string) (bool, error) { return r.assigner, nil },
		course: func(context.Context, string) (string, bool, error) {
			return "EmberCORE for Sales Engineers", r.found, nil
		},
		open: func(_ context.Context, _, person, _ string) (bool, error) { return r.held[person], nil },
		assign: func(_ context.Context, in university.AssignInput) ([]university.Result, error) {
			r.assigned = append(r.assigned, in)
			return r.results, r.assignErr
		},
	}
}

var jeff = []uniPerson{{ID: "p1", Label: "jeff@fireballz.ai"}}

func TestUniversityAssignDryRunWritesNothing(t *testing.T) {
	r := &uniRun{assigner: true, found: true}
	var out bytes.Buffer
	if err := assignCourse(context.Background(), r.deps(), "o", "a", "patrick@fireballz.ai", jeff, "embercore-sales-engineer-track", nil, false, &out); err != nil {
		t.Fatal(err)
	}
	if len(r.assigned) != 0 {
		t.Fatal("a dry run assigned")
	}
	if !strings.Contains(out.String(), "would assign") || !strings.Contains(out.String(), "-apply") {
		t.Errorf("a dry run should say what it would do: %q", out.String())
	}
}

func TestUniversityAssignApplyAssignsFromTheNamedAssigner(t *testing.T) {
	r := &uniRun{assigner: true, found: true, results: []university.Result{{PersonID: "p1"}}}
	due := time.Date(2027, 1, 4, 23, 59, 0, 0, time.UTC)
	var out bytes.Buffer
	if err := assignCourse(context.Background(), r.deps(), "o", "patrick-id", "patrick@fireballz.ai", jeff, "embercore-sales-engineer-track", &due, true, &out); err != nil {
		t.Fatal(err)
	}
	if len(r.assigned) != 1 {
		t.Fatalf("want one assignment, got %d", len(r.assigned))
	}
	in := r.assigned[0]
	if in.AssignerID != "patrick-id" || in.OrgID != "o" || in.Course != "embercore-sales-engineer-track" || in.CourseTitle != "EmberCORE for Sales Engineers" || in.DueAt == nil || !in.DueAt.Equal(due) || len(in.People) != 1 || in.People[0] != "p1" {
		t.Errorf("wrong assignment: %+v", in)
	}
	if !strings.Contains(out.String(), "assigned") || !strings.Contains(out.String(), "due 2027-01-04") {
		t.Errorf("output: %q", out.String())
	}
}

func TestUniversityAssignRefusesANonAssigner(t *testing.T) {
	r := &uniRun{assigner: false, found: true}
	err := assignCourse(context.Background(), r.deps(), "o", "a", "x@fireballz.ai", jeff, "c", nil, true, &bytes.Buffer{})
	if err == nil || !strings.Contains(err.Error(), "not an assigner") || len(r.assigned) != 0 {
		t.Fatalf("a non-assigner must be refused before anything is written: %v", err)
	}
}

func TestUniversityAssignRefusesAnUnknownCourse(t *testing.T) {
	r := &uniRun{assigner: true, found: false}
	err := assignCourse(context.Background(), r.deps(), "o", "a", "p", jeff, "nope", nil, true, &bytes.Buffer{})
	if err == nil || !strings.Contains(err.Error(), "no course") || len(r.assigned) != 0 {
		t.Fatalf("an unknown course must be refused: %v", err)
	}
}

func TestUniversityAssignLeavesAnOpenCourseAlone(t *testing.T) {
	r := &uniRun{assigner: true, found: true, held: map[string]bool{"p1": true}}
	var out bytes.Buffer
	if err := assignCourse(context.Background(), r.deps(), "o", "a", "p", jeff, "c", nil, true, &out); err != nil {
		t.Fatal(err)
	}
	if len(r.assigned) != 0 || !strings.Contains(out.String(), "left alone") {
		t.Errorf("a person holding it open must be skipped: assigned %d, %q", len(r.assigned), out.String())
	}
}

func TestUniversityAssignSkipsHoldersButAssignsTheRest(t *testing.T) {
	r := &uniRun{assigner: true, found: true, held: map[string]bool{"p1": true}, results: []university.Result{{PersonID: "p2"}}}
	both := []uniPerson{{ID: "p1", Label: "a@x"}, {ID: "p2", Label: "b@x"}}
	if err := assignCourse(context.Background(), r.deps(), "o", "a", "p", both, "c", nil, true, &bytes.Buffer{}); err != nil {
		t.Fatal(err)
	}
	if len(r.assigned) != 1 || len(r.assigned[0].People) != 1 || r.assigned[0].People[0] != "p2" {
		t.Errorf("only the person without it should be assigned: %+v", r.assigned)
	}
}

func TestUniversityAssignReportsAPersonWhoFailed(t *testing.T) {
	r := &uniRun{assigner: true, found: true, results: []university.Result{{PersonID: "p1", Err: errors.New("task failed")}}}
	err := assignCourse(context.Background(), r.deps(), "o", "a", "p", jeff, "c", nil, true, &bytes.Buffer{})
	if err == nil || !strings.Contains(err.Error(), "jeff@fireballz.ai") {
		t.Fatalf("a failed person must fail the run and be named: %v", err)
	}
}

func TestParseDueIsTheEndOfThatDay(t *testing.T) {
	loc := time.FixedZone("EST", -5*3600)
	d, err := parseDue("2027-01-04", loc)
	if err != nil || d == nil || d.Format("2006-01-02 15:04") != "2027-01-04 23:59" {
		t.Fatalf("got %v %v", d, err)
	}
	if d, err := parseDue("", loc); d != nil || err != nil {
		t.Fatal("an empty day is no due date")
	}
	if _, err := parseDue("tomorrow", loc); err == nil {
		t.Fatal("a bad day must be refused")
	}
}
