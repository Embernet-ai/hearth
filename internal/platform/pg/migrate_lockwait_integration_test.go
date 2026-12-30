package pg_test

// 2.56.104 never came up: its migration ALTERed principals while a backup session still held a read lock on it, the web pool's 15 second
// statement timeout counted the lock wait, and the pod crash looped on "canceling statement due to statement timeout" with the old release
// still serving. A migration now waits briefly for a lock and tries again, and a replica waiting its turn for the migration lock is not cut at
// 15 seconds either. Both tests hold the lock longer than 15 seconds, which is what killed the old code.

import (
	"context"
	"database/sql"
	"net/url"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/jackc/pgx/v5/stdlib"
	"github.com/pressly/goose/v3"

	"github.com/Embernet-ai/hearth/internal/platform/pg"
	"github.com/Embernet-ai/hearth/migrations"
)

// lockHold is longer than the 15 second web statement timeout that used to end the migration.
const lockHold = 18 * time.Second

// freshDB makes a database of its own, fully migrated, and returns its DSN, a pool on it and a plain handle for goose.
func freshDB(t *testing.T, ctx context.Context) (*pg.Pools, *sql.DB, *pgxpool.Pool) {
	t.Helper()
	admin, err := pgxpool.New(ctx, dsn(t))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(admin.Close)
	name := "lw_" + uuid.NewString()[:8]
	if _, err := admin.Exec(ctx, "CREATE DATABASE "+name); err != nil {
		t.Skipf("cannot create a database: %v", err)
	}
	t.Cleanup(func() { _, _ = admin.Exec(context.Background(), "DROP DATABASE IF EXISTS "+name+" WITH (FORCE)") })
	u, _ := url.Parse(dsn(t))
	u.Path = "/" + name

	pools, err := pg.Open(ctx, pg.DefaultOptions(u.String()))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(pools.Close)
	if err := pg.Migrate(ctx, pools, discardLogger()); err != nil {
		t.Fatalf("fresh migrate: %v", err)
	}
	cfg, err := pgxpool.ParseConfig(u.String())
	if err != nil {
		t.Fatal(err)
	}
	db := sql.OpenDB(stdlib.GetConnector(*cfg.ConnConfig))
	t.Cleanup(func() { _ = db.Close() })
	goose.SetBaseFS(migrations.FS)
	return pools, db, pools.Jobs
}

func TestAMigrationWaitsOutALongReadLockAndThenApplies(t *testing.T) {
	// Not parallel: goose keeps its base filesystem and dialect in package globals, and Migrate and freshDB write them while another
	// test's goose.Up reads them, which the race detector reports (CI run 52754732787).
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Minute)
	defer cancel()
	pools, db, holder := freshDB(t, ctx)

	// Put the schema back one step, to just before the store reviewer column, as live was.
	if err := goose.DownToContext(ctx, db, migrations.Dir, 176); err != nil {
		t.Fatalf("back to 176: %v", err)
	}

	// A backup's read: a transaction that has touched principals and stays open.
	tx, err := holder.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := tx.Exec(ctx, `LOCK TABLE principals IN ACCESS SHARE MODE`); err != nil {
		t.Fatal(err)
	}
	released := make(chan struct{})
	go func() {
		time.Sleep(lockHold)
		_ = tx.Rollback(context.Background())
		close(released)
	}()

	// Readers of principals (the serving release) must not be stuck behind the waiting ALTER for anything near the old 15 seconds.
	var wg sync.WaitGroup
	var mu sync.Mutex
	var slowest time.Duration
	stop := make(chan struct{})
	wg.Add(1)
	go func() {
		defer wg.Done()
		for {
			select {
			case <-stop:
				return
			default:
			}
			start := time.Now()
			rctx, rcancel := context.WithTimeout(ctx, 20*time.Second)
			var n int
			_ = pools.Jobs.QueryRow(rctx, `SELECT count(*) FROM principals`).Scan(&n)
			rcancel()
			d := time.Since(start)
			mu.Lock()
			if d > slowest {
				slowest = d
			}
			mu.Unlock()
			time.Sleep(100 * time.Millisecond)
		}
	}()

	if err := pg.Migrate(ctx, pools, discardLogger()); err != nil {
		t.Fatalf("a read lock held for %s stopped the migration: %v", lockHold, err)
	}
	close(stop)
	wg.Wait()
	<-released

	var has bool
	if err := db.QueryRowContext(ctx, `SELECT EXISTS (SELECT 1 FROM information_schema.columns WHERE table_name='principals' AND column_name='reviewer')`).Scan(&has); err != nil || !has {
		t.Fatalf("principals.reviewer is not there after migrating: %v %v", has, err)
	}
	mu.Lock()
	defer mu.Unlock()
	if slowest > 6*time.Second {
		t.Fatalf("a reader of principals was held up for %s by the waiting migration", slowest)
	}
}

func TestAReplicaWaitingForTheMigrationLockIsNotCutAtTheStatementTimeout(t *testing.T) {
	// Not parallel: goose keeps its base filesystem and dialect in package globals, and Migrate and freshDB write them while another
	// test's goose.Up reads them, which the race detector reports (CI run 52754732787).
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Minute)
	defer cancel()
	pools, db, holder := freshDB(t, ctx)
	if err := goose.DownToContext(ctx, db, migrations.Dir, 176); err != nil {
		t.Fatalf("back to 176: %v", err)
	}

	// Another replica is migrating: it holds the migration advisory lock (the key is the one Migrate takes).
	const migrationLockKey int64 = 8_022_026_001
	conn, err := holder.Acquire(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := conn.Exec(ctx, "SELECT pg_advisory_lock($1)", migrationLockKey); err != nil {
		t.Fatal(err)
	}
	go func() {
		time.Sleep(lockHold)
		_, _ = conn.Exec(context.Background(), "SELECT pg_advisory_unlock($1)", migrationLockKey)
		conn.Release()
	}()

	if err := pg.Migrate(ctx, pools, discardLogger()); err != nil {
		t.Fatalf("waiting %s for the migration lock failed: %v", lockHold, err)
	}
	var has bool
	if err := db.QueryRowContext(ctx, `SELECT EXISTS (SELECT 1 FROM information_schema.columns WHERE table_name='principals' AND column_name='reviewer')`).Scan(&has); err != nil || !has {
		t.Fatalf("principals.reviewer is not there after migrating: %v %v", has, err)
	}
	// The pool connection the wait used goes back with the web statement timeout on it.
	var st string
	if err := pools.Web.QueryRow(ctx, `SHOW statement_timeout`).Scan(&st); err != nil || st != "15s" {
		t.Fatalf("a web connection came back with statement_timeout %q (%v), want 15s", st, err)
	}
}
