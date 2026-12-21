package notify_test

import (
	"context"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/Embernet-ai/hearth/internal/jobs"
	"github.com/Embernet-ai/hearth/internal/notify"
)

// A note's reminder that has come due tells its owner once and links to the note; a repeating one moves on to its next time and is not told again at once.
func TestANoteReminderNotifiesItsOwnerOnce(t *testing.T) {
	f := setup(t)
	ctx := context.Background()
	once, daily := uuid.NewString(), uuid.NewString()
	for id, rep := range map[string]string{once: "", daily: "daily"} {
		if _, err := f.pools.Web.Exec(ctx, `INSERT INTO quick_notes (id, org_id, owner_id, title, body, reminder_at, repeat) VALUES ($1,$2,$3,$4,'x', now() - interval '5 minutes', $5)`,
			id, f.org, f.alice, "Call the supplier "+rep, rep); err != nil {
			t.Fatal(err)
		}
	}
	t.Cleanup(func() {
		_, _ = f.pools.Web.Exec(context.Background(), `DELETE FROM quick_notes WHERE org_id=$1`, f.org)
	})
	for i := 0; i < 2; i++ {
		if _, err := f.queue.Enqueue(ctx, jobs.Spec{OrgID: f.org, Kind: notify.KindNoteReminders, UniqueKey: "note_reminder_sweep"}); err != nil {
			t.Fatal(err)
		}
		job, err := f.queue.Claim(ctx, "test", []string{notify.KindNoteReminders})
		if err != nil {
			t.Fatalf("claim: %v", err)
		}
		if err := f.worker.RunOne(ctx, job); err != nil {
			t.Fatalf("run: %v", err)
		}
		_ = f.queue.Complete(ctx, job.ID)
		_, _ = f.pools.Jobs.Exec(ctx, `UPDATE jobs SET run_after = now() WHERE kind = $1`, notify.KindNoteReminders)
	}
	got, err := f.svc.Inbox(ctx, f.alice, false, 20)
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 2 {
		t.Fatalf("alice has %d reminders after two sweeps, want 2", len(got))
	}
	for _, n := range got {
		if n.Href() != "/notes?note="+once && n.Href() != "/notes?note="+daily {
			t.Errorf("a reminder links to %q", n.Href())
		}
	}
	var next time.Time
	if err := f.pools.Web.QueryRow(ctx, `SELECT reminder_at FROM quick_notes WHERE id=$1`, daily).Scan(&next); err != nil || !next.After(time.Now()) {
		t.Fatalf("the repeating reminder did not move on: %v %v", next, err)
	}
}
