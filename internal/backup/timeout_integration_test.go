package backup_test

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/Embernet-ai/hearth/internal/backup"
	"github.com/Embernet-ai/hearth/internal/platform/pg"
	"github.com/Embernet-ai/hearth/internal/platform/pg/pgtest"
)

// A backup reads every table on a connection from the web pool, and that pool cuts any statement at a few seconds. The copy
// of the files table crossed the limit as attachments came in and every backup failed with "canceling statement due to
// statement timeout" (the nightly one and the Jobs taken before an import). The backup's own transaction lifts the limit.
func TestABackupTransactionIsNotCutByTheWebStatementTimeout(t *testing.T) {
	dsn := pgtest.Database(t, "hearth_test_backup_timeout")
	ctx := context.Background()
	opts := pg.DefaultOptions(dsn)
	opts.WebStatementTimeout = 100 * time.Millisecond
	pools, err := pg.Open(ctx, opts)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(pools.Close)

	begin := func() pgx.Tx {
		tx, err := pools.Web.BeginTx(ctx, pgx.TxOptions{IsoLevel: pgx.RepeatableRead, AccessMode: pgx.ReadOnly})
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = tx.Rollback(context.Background()) })
		return tx
	}
	slow := `SELECT pg_sleep(0.6)`

	if _, err := begin().Exec(ctx, slow); err == nil || !strings.Contains(err.Error(), "statement timeout") {
		t.Fatalf("the web pool should cut a slow statement at its limit, got %v", err)
	}
	tx := begin()
	if err := backup.NoStatementTimeout(ctx, tx); err != nil {
		t.Fatal(err)
	}
	if _, err := tx.Exec(ctx, slow); err != nil {
		t.Fatalf("a backup transaction must not be cut by the web pool's limit: %v", err)
	}
}
