package tasks_test

import (
	"context"
	"log/slog"
	"os"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/Embernet-ai/hearth/internal/authz"
	"github.com/Embernet-ai/hearth/internal/core"
	"github.com/Embernet-ai/hearth/internal/docs"
	"github.com/Embernet-ai/hearth/internal/platform/pg"
	"github.com/Embernet-ai/hearth/internal/tasks"
)

type fx struct {
	t     *testing.T
	pools *pg.Pools
	svc   *docs.Service
	bulk  *tasks.Service
	org   string
	alice string
	dave  string
	as    core.Subjects
}

func setup(t *testing.T) *fx {
	t.Helper()
	dsn := os.Getenv("TEST_DATABASE_URL")
	if dsn == "" {
		t.Skip("TEST_DATABASE_URL not set")
	}
	ctx := context.Background()
	pools, err := pg.Open(ctx, pg.DefaultOptions(dsn))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(pools.Close)
	if err := pg.Migrate(ctx, pools, slog.New(slog.NewTextHandler(os.Stderr, &slog.HandlerOptions{Level: slog.LevelError}))); err != nil {
		t.Fatal(err)
	}
	az := authz.New(pools.Web)
	svc := docs.New(pools.Web, az)
	f := &fx{t: t, pools: pools, svc: svc, bulk: tasks.New(pools.Web, svc, nil, nil, nil, az), org: uuid.NewString(), alice: uuid.NewString(), dave: uuid.NewString()}
	exec := func(q string, a ...any) {
		if _, err := pools.Web.Exec(ctx, q, a...); err != nil {
			t.Fatal(err)
		}
	}
	exec(`INSERT INTO orgs (id, slug, name) VALUES ($1,$2,'Bulk Test')`, f.org, "bulk-"+f.org[:8])
	exec(`INSERT INTO principals (id, org_id, kind, display_name) VALUES ($1,$2,'user','Alice')`, f.alice, f.org)
	exec(`INSERT INTO principals (id, org_id, kind, display_name) VALUES ($1,$2,'user','Dave')`, f.dave, f.org)
	t.Cleanup(func() {
		for _, q := range []string{
			`SELECT audit_purge_org($1)`,
			`DELETE FROM task_bulk_batches WHERE org_id=$1`,
			`DELETE FROM messages WHERE org_id=$1`,
			`DELETE FROM task_tag_links WHERE tag_id IN (SELECT id FROM task_tags WHERE org_id=$1)`,
			`DELETE FROM task_tags WHERE org_id=$1`,
			`DELETE FROM checklist_items WHERE document_id IN (SELECT id FROM documents WHERE org_id=$1)`,
			`DELETE FROM entity_links WHERE org_id=$1`,
			`DELETE FROM outbox WHERE org_id=$1`,
			`DELETE FROM grants WHERE org_id=$1`,
			`DELETE FROM document_versions WHERE document_id IN (SELECT id FROM documents WHERE org_id=$1)`,
			`DELETE FROM task_fields WHERE document_id IN (SELECT id FROM documents WHERE org_id=$1)`,
			`DELETE FROM documents WHERE org_id=$1`,
			`DELETE FROM principals WHERE org_id=$1`,
			`DELETE FROM orgs WHERE id=$1`,
		} {
			_, _ = pools.Web.Exec(context.Background(), q, f.org)
		}
	})
	s, err := az.SubjectsFor(ctx, f.org, f.alice)
	if err != nil {
		t.Fatal(err)
	}
	f.as = s
	return f
}

func (f *fx) task(title, status string) string {
	f.t.Helper()
	d, err := f.svc.Create(context.Background(), f.org, f.as, docs.CreateParams{Kind: docs.KindTask, Title: title, Task: &docs.TaskFields{Status: status}})
	if err != nil {
		f.t.Fatal(err)
	}
	return d.ID
}

func (f *fx) times(id string) (status string, started, completed *time.Time) {
	f.t.Helper()
	if err := f.pools.Web.QueryRow(context.Background(), `SELECT status, started_at, completed_at FROM task_fields WHERE document_id=$1`, id).Scan(&status, &started, &completed); err != nil {
		f.t.Fatal(err)
	}
	return
}

func ptr[T any](v T) *T { return &v }

// Undoing a change to done puts the task back as it was: open, with no start and no completed time.
func TestUndoOfDoneRestoresTimestamps(t *testing.T) {
	f := setup(t)
	ctx := context.Background()
	id := f.task("Replace the guard", docs.StatusTodo)

	res, err := f.bulk.Apply(ctx, f.org, f.as, []string{id}, tasks.Op{Status: ptr(docs.StatusDone)})
	if err != nil || res.Applied != 1 || res.Batch == "" {
		t.Fatalf("apply: %+v %v", res, err)
	}
	if st, _, c := f.times(id); st != docs.StatusDone || c == nil {
		t.Fatalf("after apply: %s completed=%v", st, c)
	}
	if _, err := f.bulk.Undo(ctx, f.org, f.as, res.Batch); err != nil {
		t.Fatal(err)
	}
	st, started, completed := f.times(id)
	if st != docs.StatusTodo || started != nil || completed != nil {
		t.Fatalf("after undo: status=%s started=%v completed=%v", st, started, completed)
	}
	if _, err := f.bulk.Undo(ctx, f.org, f.as, res.Batch); err == nil {
		t.Fatal("a batch undoes once")
	}
}

// Undoing a reopen of a finished task gives back the original completed time, not a new one.
func TestUndoOfReopenKeepsOriginalCompletedTime(t *testing.T) {
	f := setup(t)
	ctx := context.Background()
	id := f.task("Order the encoder", docs.StatusTodo)
	when := time.Now().Add(-72 * time.Hour).UTC().Truncate(time.Second)
	if _, err := f.svc.Update(ctx, f.org, f.as, id, docs.UpdateParams{Task: &docs.TaskPatch{Status: ptr(docs.StatusDone), CompletedAt: &when}}); err != nil {
		t.Fatal(err)
	}
	res, err := f.bulk.Apply(ctx, f.org, f.as, []string{id}, tasks.Op{Status: ptr(docs.StatusTodo)})
	if err != nil || res.Applied != 1 {
		t.Fatalf("apply: %+v %v", res, err)
	}
	if _, _, c := f.times(id); c != nil {
		t.Fatalf("reopened task kept a completed time: %v", c)
	}
	if _, err := f.bulk.Undo(ctx, f.org, f.as, res.Batch); err != nil {
		t.Fatal(err)
	}
	st, _, c := f.times(id)
	if st != docs.StatusDone || c == nil || !c.Equal(when) {
		t.Fatalf("after undo: status=%s completed=%v want %v", st, c, when)
	}
}

// A task the person cannot see is skipped with a reason, and the rest still change; archive and undo round-trip.
func TestSkipsWhatYouCannotEditAndArchiveUndoes(t *testing.T) {
	f := setup(t)
	ctx := context.Background()
	mine := f.task("Mine", docs.StatusTodo)
	dave, err := f.svc.Create(ctx, f.org, mustSubjects(t, f, f.dave), docs.CreateParams{Kind: docs.KindTask, Title: "Dave's", Task: &docs.TaskFields{Status: docs.StatusTodo}})
	if err != nil {
		t.Fatal(err)
	}
	res, err := f.bulk.Apply(ctx, f.org, f.as, []string{mine, dave.ID}, tasks.Op{Priority: ptr(int16(3)), Archive: true})
	if err != nil {
		t.Fatal(err)
	}
	if res.Applied != 1 || len(res.Skipped) == 0 || res.Skipped[0].Reason == "" {
		t.Fatalf("want 1 applied and a skip with a reason: %+v", res)
	}
	if _, err := f.svc.Get(ctx, f.org, f.as, mine); err == nil {
		t.Fatal("archived task still readable")
	}
	if _, err := f.bulk.Undo(ctx, f.org, f.as, res.Batch); err != nil {
		t.Fatal(err)
	}
	d, err := f.svc.Get(ctx, f.org, f.as, mine)
	if err != nil || d.Task.Priority == 3 {
		t.Fatalf("undo: %v %+v", err, d)
	}
}

func mustSubjects(t *testing.T, f *fx, p string) core.Subjects {
	s, err := authz.New(f.pools.Web).SubjectsFor(context.Background(), f.org, p)
	if err != nil {
		t.Fatal(err)
	}
	return s
}
