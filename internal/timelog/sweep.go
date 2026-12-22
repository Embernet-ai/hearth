package timelog

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"
)

// SweepReason is the decision note on time the sweep approves.
const SweepReason = "Approved by the system: this person's time is approved automatically."

// sweepWindow is how far back the sweep looks for waiting time, and sweepAhead how
// far forward: a day logged ahead of itself is still theirs.
const (
	sweepWindow = 120 * 24 * time.Hour
	sweepAhead  = 3 * 24 * time.Hour
	sweepBatch  = 50
)

// SweepAutoApprove approves, by their own auto-approve setting, every finished
// waiting entry of everybody whose time approves itself. The entry paths already
// approve on the way in (Log, LogOwn, Stop); this is the one place that makes the
// rule true for every other way time arrives or comes back to waiting: an entry
// written straight into EmberOPS, one a manager sent back and the person fixed,
// one filed before the setting could be read. Time somebody sent back (decided)
// is never touched, and it returns how many entries it approved. Idempotent, so
// every replica may run it.
func SweepAutoApprove(ctx context.Context, db *pgxpool.Pool, store Store, now time.Time) (int, error) {
	rows, err := db.Query(ctx, `SELECT org_id::text, id::text FROM principals
		WHERE time_auto_approve_since IS NOT NULL AND status = 'active'`)
	if err != nil {
		return 0, fmt.Errorf("timelog: sweep: who: %w", err)
	}
	type who struct{ org, id string }
	var people []who
	for rows.Next() {
		var w who
		if err := rows.Scan(&w.org, &w.id); err != nil {
			rows.Close()
			return 0, err
		}
		people = append(people, w)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return 0, err
	}
	total := 0
	var firstErr error
	for _, w := range people {
		all, err := store.Mine(ctx, w.org, w.id, now.Add(-sweepWindow), now.Add(sweepAhead), false)
		if err != nil {
			if firstErr == nil {
				firstErr = fmt.Errorf("timelog: sweep: read %s: %w", w.id, err)
			}
			continue
		}
		var ids []string
		for _, e := range all {
			if _, perr := uuid.Parse(e.ID); perr != nil {
				continue // written straight into EmberOPS with no Hearth id; there is nothing to address it by
			}
			if e.EndedAt != nil && e.DecidedAt == nil && e.DeletedAt == nil {
				ids = append(ids, e.ID)
			}
		}
		for len(ids) > 0 {
			n := min(sweepBatch, len(ids))
			got, err := store.AutoApproveMany(ctx, w.org, w.id, ids[:n], SweepReason)
			switch {
			case errors.Is(err, ErrBatchRefused):
				// Another replica decided some of them first; the next pass reads what is left.
			case err != nil:
				if firstErr == nil {
					firstErr = fmt.Errorf("timelog: sweep: approve %s: %w", w.id, err)
				}
			}
			total += got
			ids = ids[n:]
		}
	}
	return total, firstErr
}
