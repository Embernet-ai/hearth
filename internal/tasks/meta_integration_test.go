package tasks_test

import (
	"context"
	"testing"

	"github.com/Embernet-ai/hearth/internal/docs"
	"github.com/Embernet-ai/hearth/internal/tasks"
)

func TestTagsTypeStartEstimateRoundTrip(t *testing.T) {
	f := setup(t)
	ctx := context.Background()
	id := f.task("Tune the oven", docs.StatusTodo)
	res, err := f.bulk.Apply(ctx, f.org, f.as, []string{id}, tasks.Op{Type: ptr("milestone"), StartOn: ptr("2026-12-30"), Estimate: ptr(90), TagsAdd: []string{"Safety", "Line 3"}})
	if err != nil || res.Applied != 1 || len(res.Skipped) != 0 {
		t.Fatalf("apply: %+v %v", res, err)
	}
	m, _ := f.bulk.Of(ctx, f.org, []string{id})
	got := m[id]
	if got.Type != "milestone" || got.StartOn == nil || *got.StartOn != "2026-12-30" || got.Estimate == nil || *got.Estimate != 90 || len(got.Tags) != 2 {
		t.Fatalf("meta: %+v", got)
	}
	if _, err := f.bulk.Undo(ctx, f.org, f.as, res.Batch); err != nil {
		t.Fatal(err)
	}
	m, _ = f.bulk.Of(ctx, f.org, []string{id})
	got = m[id]
	if got.Type != "task" || got.StartOn != nil || got.Estimate != nil || len(got.Tags) != 0 {
		t.Fatalf("after undo: %+v", got)
	}
}

func TestMergeMovesEverythingAndUndoGivesItBack(t *testing.T) {
	f := setup(t)
	ctx := context.Background()
	keep, gone := f.task("Keep", docs.StatusTodo), f.task("Fold in", docs.StatusTodo)
	kid, err := f.svc.Create(ctx, f.org, f.as, docs.CreateParams{Kind: docs.KindTask, Title: "Child", ParentID: &gone, Task: &docs.TaskFields{Status: docs.StatusTodo}})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := f.bulk.Apply(ctx, f.org, f.as, []string{gone}, tasks.Op{TagsAdd: []string{"Urgent"}}); err != nil {
		t.Fatal(err)
	}
	res, err := f.bulk.Apply(ctx, f.org, f.as, []string{keep, gone}, tasks.Op{MergeInto: &keep})
	if err != nil || res.Applied != 1 {
		t.Fatalf("merge: %+v %v", res, err)
	}
	if _, err := f.svc.Get(ctx, f.org, f.as, gone); err == nil {
		t.Fatal("the merged task should be archived")
	}
	if c, _ := f.svc.Get(ctx, f.org, f.as, kid.ID); c == nil || c.ParentID == nil || *c.ParentID != keep {
		t.Fatalf("child did not move: %+v", c)
	}
	if m, _ := f.bulk.Of(ctx, f.org, []string{keep}); len(m[keep].Tags) != 1 {
		t.Fatalf("tags did not move: %+v", m[keep])
	}
	if _, err := f.bulk.Undo(ctx, f.org, f.as, res.Batch); err != nil {
		t.Fatal(err)
	}
	if c, _ := f.svc.Get(ctx, f.org, f.as, kid.ID); c == nil || c.ParentID == nil || *c.ParentID != gone {
		t.Fatalf("child did not return: %+v", c)
	}
	if _, err := f.svc.Get(ctx, f.org, f.as, gone); err != nil {
		t.Fatalf("source did not come back: %v", err)
	}
	if m, _ := f.bulk.Of(ctx, f.org, []string{keep}); len(m[keep].Tags) != 0 {
		t.Fatalf("merged tag stayed: %+v", m[keep])
	}
}

func TestDuplicateWithSubtasksAndUndo(t *testing.T) {
	f := setup(t)
	ctx := context.Background()
	id := f.task("Parent", docs.StatusTodo)
	if _, err := f.svc.Create(ctx, f.org, f.as, docs.CreateParams{Kind: docs.KindTask, Title: "Sub", ParentID: &id, Task: &docs.TaskFields{Status: docs.StatusTodo}}); err != nil {
		t.Fatal(err)
	}
	res, err := f.bulk.Apply(ctx, f.org, f.as, []string{id}, tasks.Op{Duplicate: true, Copy: tasks.CopyOptions{Subtasks: true}})
	if err != nil || len(res.Created) != 1 {
		t.Fatalf("dup: %+v %v", res, err)
	}
	kids, _ := f.svc.Children(ctx, f.org, f.as, res.Created[0])
	if len(kids) != 1 {
		t.Fatalf("copy has %d subtasks, want 1", len(kids))
	}
	if _, err := f.bulk.Undo(ctx, f.org, f.as, res.Batch); err != nil {
		t.Fatal(err)
	}
	if _, err := f.svc.Get(ctx, f.org, f.as, res.Created[0]); err == nil {
		t.Fatal("the copy should be archived by undo")
	}
}
