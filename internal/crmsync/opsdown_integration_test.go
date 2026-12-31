package crmsync_test

// A whole run that finds EmberOps away ends within seconds, does nothing, keeps its place, and says since when; away for more than three hours it is a
// failure that shows. EmberOps was moved on 2026-12-31 and the 10:17Z run sat 35 minutes waiting on a list that could not be answered.

import (
	"context"
	"errors"
	"sync/atomic"
	"testing"
	"time"

	"github.com/Embernet-ai/hearth/internal/crmsync"
	"github.com/Embernet-ai/hearth/internal/emberops"
)

// awayOps does not answer: every call fails, and the calls are counted.
type awayOps struct {
	crmsync.Ops
	calls atomic.Int64
	away  atomic.Bool
}

func (a *awayOps) Count(ctx context.Context, doctype string, f []emberops.Filter) (int, error) {
	a.calls.Add(1)
	if a.away.Load() {
		return 0, errors.New("503 service unavailable")
	}
	return a.Ops.Count(ctx, doctype, f)
}

func (a *awayOps) GetByHearthID(ctx context.Context, doctype, id string) (emberops.Row, error) {
	a.calls.Add(1)
	return a.Ops.GetByHearthID(ctx, doctype, id)
}

func TestARunThatFindsEmberOpsAwayEndsAtOnceAndKeepsItsPlace(t *testing.T) {
	ctx, exec, org, _, ops, db, _, count := placeFixture(t, 6)
	exec(`INSERT INTO crm_sync_state (org_id, key, value) VALUES ($1, 'place', 'leads|00000000-0000-0000-0000-000000000001')`, org)
	a := &awayOps{Ops: ops}
	a.away.Store(true)

	start := time.Now()
	_, err := crmsync.New(db, a, org).Run(ctx, crmsync.Options{Write: true, Prospects: true})
	var down *crmsync.OpsDownError
	if !errors.As(err, &down) {
		t.Fatalf("want an OpsDownError, got %v", err)
	}
	if time.Since(start) > 10*time.Second {
		t.Fatalf("the run took %s to find EmberOps away", time.Since(start))
	}
	if down.Long() {
		t.Fatal("a first run that finds EmberOps away is not a long outage")
	}
	if n := a.calls.Load(); n != 1 {
		t.Fatalf("%d calls to EmberOps, want only the one question", n)
	}
	if n := count(`SELECT count(*) FROM crm_sync_state WHERE org_id=$1 AND key='place'`); n != 1 {
		t.Fatalf("the saved place was not kept: %d rows", n)
	}
	if n := count(`SELECT count(*) FROM crm_sync_state WHERE org_id=$1 AND key='ops-down-since'`); n != 1 {
		t.Fatalf("the outage was not written down: %d rows", n)
	}

	// Away for more than three hours across the runs: the same answer, now a long outage, and the first time is kept.
	exec(`UPDATE crm_sync_state SET value = to_char(now() - interval '4 hours', 'YYYY-MM-DD"T"HH24:MI:SS"Z"') WHERE org_id=$1 AND key='ops-down-since'`, org)
	_, err = crmsync.New(db, a, org).Run(ctx, crmsync.Options{Write: true, Prospects: true})
	if !errors.As(err, &down) || !down.Long() {
		t.Fatalf("an outage of four hours must be long: %v", err)
	}

	// EmberOps answers again: the run goes on from its place and forgets the outage.
	a.away.Store(false)
	rep, err := crmsync.New(db, a, org).Run(ctx, crmsync.Options{Write: true, Prospects: true})
	if err != nil || rep.Failed() {
		t.Fatalf("run after EmberOps came back: %v %+v", err, rep.Actions)
	}
	if n := count(`SELECT count(*) FROM crm_sync_state WHERE org_id=$1 AND key='ops-down-since'`); n != 0 {
		t.Fatalf("the outage note was not cleared: %d rows", n)
	}
}
