package crmsync

// A whole run begins by asking EmberOps one question. When it does not answer the run ends within seconds, keeps its place, and says so, instead of
// spending its whole deadline waiting on a site that is away (2026-12-31 10:17Z: EmberOps was being moved, the run sat 35 minutes in a list read that
// could not be answered). A known outage must not page anyone, so the command exits cleanly for it; one that goes on for more than three hours is a
// failure again, so it shows up.

import (
	"context"
	"fmt"
	"time"
)

// opsProbeTimeout is how long the one question may take.
const opsProbeTimeout = 20 * time.Second

// opsDownLong is how long EmberOps may have been away, run after run, before the outage stops being quiet.
var opsDownLong = 3 * time.Hour

const opsDownKey = "ops-down-since"

// OpsDownError says EmberOps did not answer at the start of a run, since when it has been away, and why.
type OpsDownError struct {
	Since time.Time
	Cause error
}

func (e *OpsDownError) Error() string {
	return fmt.Sprintf("crmsync: EmberOps is not answering (away since %s, %s): nothing was done and the saved place is kept: %v",
		e.Since.UTC().Format("15:04Z"), time.Since(e.Since).Round(time.Minute), e.Cause)
}

func (e *OpsDownError) Unwrap() error { return e.Cause }

// Long is whether EmberOps has been away for more than three hours across the runs that noticed.
func (e *OpsDownError) Long() bool { return time.Since(e.Since) > opsDownLong }

// checkOps asks EmberOps for the size of one list. It returns nil when EmberOps answers (and forgets any outage it had noted), and an *OpsDownError when it
// does not, noting the time of the first run that found it away.
func (s *Syncer) checkOps(ctx context.Context) error {
	pc, cancel := context.WithTimeout(ctx, opsProbeTimeout)
	defer cancel()
	if _, err := s.ops.Count(pc, "Contact", nil); err != nil {
		return &OpsDownError{Since: s.noteOpsDown(ctx), Cause: err}
	}
	c, cancel2 := context.WithTimeout(context.WithoutCancel(ctx), 10*time.Second)
	defer cancel2()
	_, _ = s.db.Exec(c, `DELETE FROM crm_sync_state WHERE org_id=$1 AND key=$2`, s.org, opsDownKey)
	return nil
}

// noteOpsDown writes down when EmberOps was first found away, keeping the earliest time, and returns it.
func (s *Syncer) noteOpsDown(ctx context.Context) time.Time {
	c, cancel := context.WithTimeout(context.WithoutCancel(ctx), 10*time.Second)
	defer cancel()
	now := time.Now().UTC()
	var v string
	err := s.db.QueryRow(c, `INSERT INTO crm_sync_state (org_id, key, value, updated_at) VALUES ($1,$2,$3, now())
		ON CONFLICT (org_id, key) DO UPDATE SET updated_at = now() RETURNING value`, s.org, opsDownKey, now.Format(time.RFC3339)).Scan(&v)
	if err != nil {
		return now
	}
	if t, err := time.Parse(time.RFC3339, v); err == nil {
		return t
	}
	return now
}
