package crmsync_test

// A run that is stopped at its deadline keeps its place: the next run takes up where it stopped and does not go over the same people again. Before this, a run
// that needed longer than its deadline began at the first company every hour and stopped at the same place every hour (hearth-crm-sync, 2026-12-31: three
// runs in a row stopped in the people of the Leads).

import (
	"context"
	"log/slog"
	"net/url"
	"os"
	"sync"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/Embernet-ai/hearth/internal/crmsync"
	"github.com/Embernet-ai/hearth/internal/emberops"
	"github.com/Embernet-ai/hearth/internal/emberops/fake"
	"github.com/Embernet-ai/hearth/internal/platform/pg"
)

// countingOps counts how many times each Contact is read from EmberOps, and ends the run (as its deadline would) after stopAfter reads.
type countingOps struct {
	crmsync.Ops
	mu        sync.Mutex
	reads     map[string]int
	stopAfter int
	stop      context.CancelFunc
}

func (c *countingOps) GetByHearthID(ctx context.Context, doctype, id string) (emberops.Row, error) {
	if doctype == "Contact" {
		c.mu.Lock()
		c.reads[id]++
		n := 0
		for _, v := range c.reads {
			n += v
		}
		stop := c.stopAfter > 0 && n >= c.stopAfter && c.stop != nil
		c.mu.Unlock()
		if stop {
			c.stop()
		}
	}
	return c.Ops.GetByHearthID(ctx, doctype, id)
}

func placeFixture(t *testing.T, people int) (ctx context.Context, exec func(string, ...any), org string, contacts []string, ops *emberops.Client, db *pgxpool.Pool, f *fake.Frappe, count func(string) int) {
	t.Helper()
	dsn := os.Getenv("TEST_DATABASE_URL")
	if dsn == "" {
		t.Skip("TEST_DATABASE_URL not set")
	}
	ctx = context.Background()
	pools, err := pg.Open(ctx, pg.DefaultOptions(dsn))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(pools.Close)
	db = pools.Web
	log := slog.New(slog.NewTextHandler(os.Stderr, &slog.HandlerOptions{Level: slog.LevelError}))
	if err := pg.Migrate(ctx, pools, log); err != nil {
		t.Fatal(err)
	}
	org = uuid.NewString()
	who := uuid.NewString()
	exec = func(q string, a ...any) {
		t.Helper()
		if _, err := pools.Web.Exec(ctx, q, a...); err != nil {
			t.Fatalf("setup: %v", err)
		}
	}
	exec(`INSERT INTO orgs (id, slug, name) VALUES ($1,$2,'Place Test')`, org, "pl-"+org[:8])
	exec(`INSERT INTO principals (id, org_id, kind, display_name) VALUES ($1,$2,'user','Sync')`, who, org)
	t.Cleanup(func() {
		for _, q := range []string{`SELECT audit_purge_org($1)`, `DELETE FROM crm_sync_state WHERE org_id=$1`, `DELETE FROM contacts WHERE org_id=$1`,
			`DELETE FROM companies WHERE org_id=$1`, `DELETE FROM outbox WHERE org_id=$1`,
			`DELETE FROM principals WHERE org_id=$1`, `DELETE FROM orgs WHERE id=$1`} {
			_, _ = pools.Web.Exec(context.Background(), q, org)
		}
	})
	exec(`INSERT INTO company_types (id, org_id, key, label, erp_role, position) VALUES (gen_random_uuid(), $1, 'prospect', 'Prospect', '', 1)`, org)
	for i := 0; i < people; i++ {
		co, ct := uuid.NewString(), uuid.NewString()
		exec(`INSERT INTO companies (id, org_id, name, domain, kind, created_by) VALUES ($1,$2,$3,$4,'',$5)`, co, org, "Prospect "+string(rune('A'+i)), "p"+string(rune('a'+i))+".example", who)
		exec(`INSERT INTO company_type_links SELECT $1, id FROM company_types WHERE org_id=$2 AND key='prospect'`, co, org)
		exec(`INSERT INTO contacts (id, org_id, company_id, name, email, created_by) VALUES ($1,$2,$3,$4,$5,$6)`, ct, org, co, "Person "+string(rune('A'+i)), "x"+string(rune('a'+i))+"@p.example", who)
		contacts = append(contacts, ct)
	}
	f = fake.New(map[string]string{"svc": "svc@example.com"})
	t.Cleanup(f.Close)
	u, _ := url.Parse(f.URL)
	ops = emberops.New(emberops.Config{BaseURL: u, Service: emberops.StaticToken("svc")})
	count = func(q string) int {
		var n int
		if err := pools.Web.QueryRow(ctx, q, org).Scan(&n); err != nil {
			t.Fatalf("count: %v", err)
		}
		return n
	}
	return
}

func TestARunStoppedAtItsDeadlineIsTakenUpWhereItStopped(t *testing.T) {
	ctx, _, org, contacts, ops, db, _, count := placeFixture(t, 12)
	counting := &countingOps{Ops: ops, reads: map[string]int{}, stopAfter: 5}

	// Run 1 is stopped, as its deadline would stop it, once five people have been looked at.
	runCtx, cancel := context.WithCancel(ctx)
	counting.stop = cancel
	s := crmsync.New(db, counting, org)
	if _, err := s.Run(runCtx, crmsync.Options{Write: true, Prospects: true}); err == nil {
		t.Fatal("a run stopped by its deadline must say so")
	}
	if n := count(`SELECT count(*) FROM crm_sync_state WHERE org_id=$1`); n != 1 {
		t.Fatalf("a stopped run must write down its place: %d rows", n)
	}

	// Run 2 has all the time it needs and takes up where run 1 stopped.
	counting.stopAfter = 0
	s2 := crmsync.New(db, counting, org)
	rep, err := s2.Run(ctx, crmsync.Options{Write: true, Prospects: true})
	if err != nil || rep.Failed() {
		t.Fatalf("run 2: %v %+v", err, rep.Actions)
	}
	// Every person reached EmberOps, and nobody was gone over again except the one the stop cut off in the middle (read, not yet sent), which is taken up
	// again so it is not lost. Before the fix the second run began at the first company and read the first five people a second time.
	total := 0
	for i, id := range contacts {
		total += counting.reads[id]
		if _, err := counting.Ops.GetByHearthID(ctx, "Contact", id); err != nil {
			t.Errorf("person %d never reached EmberOps: %v", i, err)
		}
	}
	// the check above read each person once more through the wrapper's inner Ops, which is not counted
	if total > len(contacts)+1 {
		t.Errorf("%d reads of %d people across both runs: the second run went over the first run's people again (want at most %d)", total, len(contacts), len(contacts)+1)
	}
	if n := count(`SELECT count(*) FROM crm_sync_state WHERE org_id=$1`); n != 0 {
		t.Fatalf("a run that gets to the end drops its place: %d rows left", n)
	}
}

func TestAPlaceTooOldIsNotUsed(t *testing.T) {
	ctx, exec, org, contacts, ops, db, _, count := placeFixture(t, 6)
	counting := &countingOps{Ops: ops, reads: map[string]int{}, stopAfter: 3}
	runCtx, cancel := context.WithCancel(ctx)
	counting.stop = cancel
	if _, err := crmsync.New(db, counting, org).Run(runCtx, crmsync.Options{Write: true, Prospects: true}); err == nil {
		t.Fatal("run 1 must stop")
	}
	// The place is a day old: whatever has changed since, the run goes through everything.
	exec(`UPDATE crm_sync_state SET updated_at = now() - interval '1 day' WHERE org_id=$1`, org)
	counting.stopAfter = 0
	if _, err := crmsync.New(db, counting, org).Run(ctx, crmsync.Options{Write: true, Prospects: true}); err != nil {
		t.Fatal(err)
	}
	if counting.reads[contacts[0]] != 2 {
		t.Fatalf("an old place must be ignored, so the first person is read again: %d reads", counting.reads[contacts[0]])
	}
	if n := count(`SELECT count(*) FROM crm_sync_state WHERE org_id=$1`); n != 0 {
		t.Fatalf("%d rows left", n)
	}
}
