package notify

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/Embernet-ai/hearth/internal/core"
	"github.com/Embernet-ai/hearth/internal/jobs"
)

// handleNoteReminders tells people their notes' reminders have come due. Each reminder is claimed in one statement that marks it told (or, for a
// repeating one, moves it to the next time after now), so two sweeps, or a restart, never tell anybody twice. It runs every minute.
func (f *Fanout) handleNoteReminders(ctx context.Context, j *jobs.Job) error {
	rows, err := f.db.Query(ctx, `
		UPDATE quick_notes SET
		    reminder_notified_at = CASE WHEN repeat = '' THEN now() ELSE NULL END,
		    reminder_at = CASE repeat
		        WHEN 'daily'   THEN reminder_at + (floor(extract(epoch FROM now() - reminder_at) / 86400) + 1) * interval '1 day'
		        WHEN 'weekly'  THEN reminder_at + (floor(extract(epoch FROM now() - reminder_at) / 604800) + 1) * interval '7 days'
		        WHEN 'monthly' THEN reminder_at + (floor(extract(epoch FROM now() - reminder_at) / 2592000) + 1) * interval '1 month'
		        ELSE reminder_at END
		WHERE org_id = $1 AND reminder_at <= now() AND reminder_notified_at IS NULL AND deleted_at IS NULL AND archived_at IS NULL
		RETURNING id::text, owner_id::text, title, body, kind, extract(epoch FROM reminder_at)::bigint`, j.OrgID)
	if err != nil {
		return fmt.Errorf("notify: note reminders: %w", err)
	}
	type due struct {
		id, owner, title, body, kind string
		at                           int64
	}
	var list []due
	for rows.Next() {
		var d due
		if err := rows.Scan(&d.id, &d.owner, &d.title, &d.body, &d.kind, &d.at); err != nil {
			rows.Close()
			return fmt.Errorf("notify: scan note reminder: %w", err)
		}
		list = append(list, d)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return err
	}
	for _, d := range list {
		name := strings.TrimSpace(d.title)
		if name == "" {
			name = strings.TrimSpace(strings.SplitN(d.body, "\n", 2)[0])
		}
		name = strings.TrimSpace(strings.TrimPrefix(strings.TrimPrefix(name, "[ ]"), "[x]"))
		if r := []rune(name); len(r) > 80 {
			name = string(r[:80]) + "..."
		}
		if name == "" {
			name = "your note"
		}
		if _, err := f.svc.Deliver(ctx, Delivery{
			OrgID: j.OrgID, PrincipalID: d.owner, Reason: ReasonNote, Ref: core.Ref{Type: core.EntityQuickNote, ID: d.id},
			Title: "Reminder: " + name, DedupeKey: fmt.Sprintf("noterem:%s:%d", d.id, d.at),
		}); err != nil {
			return err
		}
	}
	_, err = f.queue.Enqueue(ctx, jobs.Spec{OrgID: j.OrgID, Kind: KindNoteReminders, UniqueKey: "note_reminder_sweep", RunAfter: time.Now().Add(time.Minute)})
	return err
}
