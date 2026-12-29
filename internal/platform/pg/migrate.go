package pg

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"time"

	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/jackc/pgx/v5/stdlib"
	"github.com/pressly/goose/v3"

	"github.com/Embernet-ai/hearth/migrations"
)

// migrationLockKey is the advisory lock every replica contends for before
// migrating. The value is arbitrary but must never change: two versions of the
// binary taking different locks would migrate concurrently, which is the exact
// thing this prevents.
const migrationLockKey int64 = 8_022_026_001

// Migrate applies all pending migrations while holding an advisory lock, so
// exactly one replica does it during a rolling deploy.
//
// A replica that loses the race does not fail. It waits, then VERIFIES the
// schema is current, because "another instance is handling it" is not evidence
// that it succeeded, and a binary running against a schema older than it expects
// fails later, further away, and much more confusingly.
func Migrate(ctx context.Context, pools *Pools, log *slog.Logger) error {
	goose.SetBaseFS(migrations.FS)
	goose.SetLogger(gooseLogger{log: log})
	if err := goose.SetDialect("postgres"); err != nil {
		return fmt.Errorf("set goose dialect: %w", err)
	}

	// goose wants a database/sql handle. It is built from the web pool's own connection configuration, so there is one DSN and
	// no second one to drift, but with its own session settings: the web pool's 15 second statement timeout is a limit for an
	// HTTP request, and it also cut a migration that was only waiting for a lock (2.56.104, 2026-12-29: ALTER TABLE principals
	// waited on a backup's read lock and the pod crash looped). A migration waits briefly for a lock and tries again instead
	// (see applyWithLockRetry), and a statement that is really working may take as long as the bound below.
	cc := pools.Web.Config().ConnConfig.Copy()
	if cc.RuntimeParams == nil {
		cc.RuntimeParams = map[string]string{}
	}
	cc.RuntimeParams["lock_timeout"] = fmt.Sprintf("%d", migrationLockTimeout.Milliseconds())
	cc.RuntimeParams["statement_timeout"] = fmt.Sprintf("%d", migrationStatementTimeout.Milliseconds())
	cc.RuntimeParams["application_name"] = "hearth-migrate"
	db := stdlib.OpenDB(*cc)
	defer db.Close()

	// BLOCKING lock, deliberately. Every replica waits here; exactly one does
	// the work and the rest find the schema already current when their turn
	// comes. Trying once and giving up lets a replica observe a half-migrated
	// schema and fail, which during a rolling deploy is a crash loop that
	// resolves only by luck of timing. Found by running two migrations
	// concurrently in the test suite.
	err := pools.WithAdvisoryLockWait(ctx, migrationLockKey, migrationLockWait,
		func(ctx context.Context, _ *pgxpool.Conn) error {
			before, err := goose.GetDBVersionContext(ctx, db)
			if err != nil {
				return fmt.Errorf("read schema version: %w", err)
			}
			// A migration numbered below the database's version is applied, not refused: two releases that were built side by side took the
			// same number range, and the second one to ship must not stop an upgrade (2.52.0 did, 2026-12-17).
			if err := applyWithLockRetry(ctx, pools, db, log); err != nil {
				return fmt.Errorf("apply migrations: %w", err)
			}
			after, err := goose.GetDBVersionContext(ctx, db)
			if err != nil {
				return fmt.Errorf("read schema version after migrating: %w", err)
			}
			switch {
			case after == before:
				log.Info("schema already current", "version", after)
			default:
				log.Info("schema migrated", "from", before, "to", after)
			}
			return nil
		})
	if err != nil {
		return err
	}

	// Verify regardless of who did the work. Applying migrations is not the
	// same claim as the schema being what this binary needs.
	return VerifyCurrent(ctx, db)
}

// migrationLockWait bounds how long a replica waits for whoever is migrating.
// Generous, because a large migration on a real database is slow, but finite,
// because a pod that hangs forever is harder to diagnose than one that exits.
//
// It also bounds the lock retries below, so a migration that keeps losing to a long backup gives up after this long, not never.
const migrationLockWait = 10 * time.Minute

// migrationLockTimeout is how long one migration statement waits for a table lock before giving up and trying again. It is short on
// purpose: an ALTER TABLE queued for ACCESS EXCLUSIVE blocks every later reader of that table, the serving pod's sign-ins included, for as
// long as it waits, so a long wait turns a slow backup into an outage of the old release.
var migrationLockTimeout = 3 * time.Second

// migrationStatementTimeout bounds one statement that has its lock and is working (a backfill, an index build).
var migrationStatementTimeout = 10 * time.Minute

// migrationRetryBackoff is the pause after the first lock timeout; it doubles to migrationRetryBackoffMax.
var (
	migrationRetryBackoff    = 500 * time.Millisecond
	migrationRetryBackoffMax = 10 * time.Second
)

// applyWithLockRetry runs goose until the schema is current, trying again when a statement lost a lock wait. Each migration runs in its own
// transaction, so a retry resumes at the migration that waited and repeats nothing. Any other error is returned at once. Each time it waits it
// logs who held the database open, so the reason is in the pod log and not only in pg_stat_activity.
func applyWithLockRetry(ctx context.Context, pools *Pools, db *sql.DB, log *slog.Logger) error {
	backoff := migrationRetryBackoff
	for attempt := 1; ; attempt++ {
		// A migration numbered below the database's version is applied, not refused: two releases that were built side by side took the
		// same number range, and the second one to ship must not stop an upgrade (2.52.0 did, 2026-12-17).
		err := goose.UpContext(ctx, db, migrations.Dir, goose.WithAllowMissing())
		if err == nil || !isLockTimeout(err) {
			return err
		}
		log.Warn("migration waited for a lock and will try again", "attempt", attempt, "retry_in", backoff.String(), "error", err.Error(), "open_transactions", describeOpenTransactions(ctx, pools))
		select {
		case <-ctx.Done():
			return fmt.Errorf("gave up waiting for a lock after %d tries: %w (last: %v)", attempt, ctx.Err(), err)
		case <-time.After(backoff):
		}
		if backoff *= 2; backoff > migrationRetryBackoffMax {
			backoff = migrationRetryBackoffMax
		}
	}
}

// isLockTimeout reports whether err is Postgres refusing to wait longer for a lock (55P03, lock_not_available).
func isLockTimeout(err error) bool {
	var pe *pgconn.PgError
	if errors.As(err, &pe) {
		return pe.Code == "55P03"
	}
	return strings.Contains(err.Error(), "SQLSTATE 55P03")
}

// describeOpenTransactions lists the sessions that have held a transaction open for more than half a minute, other than this one: the
// usual holder of a lock a migration waits on. Best effort; a failure to read it returns the reason and never fails the migration.
func describeOpenTransactions(ctx context.Context, pools *Pools) string {
	qctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
	defer cancel()
	rows, err := pools.Web.Query(qctx, `SELECT pid, application_name, state, (now() - xact_start)::text, left(regexp_replace(query, '\s+', ' ', 'g'), 80)
		FROM pg_stat_activity
		WHERE datname = current_database() AND pid <> pg_backend_pid() AND xact_start < now() - interval '30 seconds'
		ORDER BY xact_start LIMIT 5`)
	if err != nil {
		return "unreadable: " + err.Error()
	}
	defer rows.Close()
	var out []string
	for rows.Next() {
		var pid int32
		var app, state, age, q string
		if err := rows.Scan(&pid, &app, &state, &age, &q); err != nil {
			return "unreadable: " + err.Error()
		}
		out = append(out, fmt.Sprintf("pid %d app=%q state=%s open=%s query=%q", pid, app, state, age, q))
	}
	if len(out) == 0 {
		return "none"
	}
	return strings.Join(out, "; ")
}

// VerifyCurrent returns an error if the database schema is older than the
// migrations compiled into this binary.
func VerifyCurrent(ctx context.Context, db *sql.DB) error {
	collected, err := goose.CollectMigrations(migrations.Dir, 0, goose.MaxVersion)
	if err != nil {
		return fmt.Errorf("collect migrations: %w", err)
	}
	last, err := collected.Last()
	if err != nil {
		if errors.Is(err, goose.ErrNoNextVersion) {
			return nil // no migrations exist yet
		}
		return fmt.Errorf("read latest migration: %w", err)
	}
	current, err := goose.GetDBVersionContext(ctx, db)
	if err != nil {
		return fmt.Errorf("read schema version: %w", err)
	}
	if current < last.Version {
		return fmt.Errorf("schema is at version %d but this binary requires %d", current, last.Version)
	}
	return nil
}

type gooseLogger struct{ log *slog.Logger }

func (g gooseLogger) Printf(format string, v ...any) {
	g.log.Info(fmt.Sprintf(format, v...))
}

func (g gooseLogger) Fatalf(format string, v ...any) {
	g.log.Error(fmt.Sprintf(format, v...))
}
