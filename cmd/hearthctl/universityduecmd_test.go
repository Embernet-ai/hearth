package main

import (
	"bytes"
	"context"
	"strings"
	"testing"
	"time"
)

type dueRun struct {
	assigner, open bool
	cur            *time.Time
	moved          int
}

func (r *dueRun) deps() uniDueDeps {
	return uniDueDeps{
		isAssigner: func(context.Context, string, string) (bool, error) { return r.assigner, nil },
		current:    func(context.Context, string, string, string) (bool, *time.Time, error) { return r.open, r.cur, nil },
		move: func(context.Context, string, string, string, string, *time.Time) (bool, error) {
			r.moved++
			return true, nil
		},
	}
}

func day(s string) *time.Time {
	t, _ := time.Parse("2006-01-02", s)
	return &t
}

func TestUniversityDueDryRunWritesNothing(t *testing.T) {
	r := &dueRun{assigner: true, open: true, cur: day("2027-01-18")}
	var out bytes.Buffer
	if err := moveDue(context.Background(), r.deps(), "o", "a", "p", jeff, "c", day("2027-01-29"), false, &out); err != nil {
		t.Fatal(err)
	}
	if r.moved != 0 || !strings.Contains(out.String(), "would move") || !strings.Contains(out.String(), "-apply") {
		t.Errorf("dry run: moved %d, %q", r.moved, out.String())
	}
}

func TestUniversityDueApplyMovesOnce(t *testing.T) {
	r := &dueRun{assigner: true, open: true, cur: day("2027-01-18")}
	var out bytes.Buffer
	if err := moveDue(context.Background(), r.deps(), "o", "a", "p", jeff, "c", day("2027-01-29"), true, &out); err != nil {
		t.Fatal(err)
	}
	if r.moved != 1 || !strings.Contains(out.String(), "moved c") {
		t.Errorf("apply: moved %d, %q", r.moved, out.String())
	}
}

func TestUniversityDueLeavesASetDateAlone(t *testing.T) {
	r := &dueRun{assigner: true, open: true, cur: day("2027-01-29")}
	if err := moveDue(context.Background(), r.deps(), "o", "a", "p", jeff, "c", day("2027-01-29"), true, &bytes.Buffer{}); err != nil || r.moved != 0 {
		t.Fatalf("moved %d err %v", r.moved, err)
	}
}

func TestUniversityDueRefusesANonAssignerAndAMissingAssignment(t *testing.T) {
	r := &dueRun{assigner: false, open: true}
	if err := moveDue(context.Background(), r.deps(), "o", "a", "p", jeff, "c", day("2027-01-29"), true, &bytes.Buffer{}); err == nil || r.moved != 0 {
		t.Fatalf("non-assigner: %v moved %d", err, r.moved)
	}
	r = &dueRun{assigner: true, open: false}
	if err := moveDue(context.Background(), r.deps(), "o", "a", "p", jeff, "c", day("2027-01-29"), true, &bytes.Buffer{}); err == nil || !strings.Contains(err.Error(), "no open assignment") {
		t.Fatalf("missing assignment: %v", err)
	}
}
