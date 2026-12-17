package pg_test

// A database at the version live was at when 2.52.0 shipped (everything applied up to 98) takes the newer migrations in order, and one
// with a lower number missing applies it instead of refusing to start.

import (
	"context"
	"database/sql"
	"net/url"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/jackc/pgx/v5/stdlib"
	"github.com/pressly/goose/v3"

	"github.com/Embernet-ai/hearth/internal/platform/pg"
	"github.com/Embernet-ai/hearth/migrations"
)

func TestAMigrationBelowTheDatabaseVersionIsApplied(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 4*time.Minute)
	defer cancel()
	admin, err := pgxpool.New(ctx, dsn(t))
	if err != nil {
		t.Fatal(err)
	}
	defer admin.Close()
	name := "mig_" + uuid.NewString()[:8]
	if _, err := admin.Exec(ctx, "CREATE DATABASE "+name); err != nil {
		t.Skipf("cannot create a database: %v", err)
	}
	defer func() { _, _ = admin.Exec(context.Background(), "DROP DATABASE IF EXISTS "+name+" WITH (FORCE)") }()
	u, _ := url.Parse(dsn(t))
	u.Path = "/" + name

	pools, err := pg.Open(ctx, pg.DefaultOptions(u.String()))
	if err != nil {
		t.Fatal(err)
	}
	defer pools.Close()
	if err := pg.Migrate(ctx, pools, discardLogger()); err != nil {
		t.Fatalf("fresh migrate: %v", err)
	}

	cfg, err := pgxpool.ParseConfig(u.String())
	if err != nil {
		t.Fatal(err)
	}
	db := sql.OpenDB(stdlib.GetConnector(*cfg.ConnConfig))
	defer db.Close()
	goose.SetBaseFS(migrations.FS)

	// Back to where live was: everything up to 98 applied, nothing above. The release must take it from there.
	if err := goose.DownToContext(ctx, db, migrations.Dir, 98); err != nil {
		t.Fatalf("back to 98: %v", err)
	}
	if v, _ := goose.GetDBVersionContext(ctx, db); v != 98 {
		t.Fatalf("at %d, want 98", v)
	}
	if err := pg.Migrate(ctx, pools, discardLogger()); err != nil {
		t.Fatalf("migrating from 98: %v", err)
	}
	var cols int
	q := `SELECT count(*) FROM information_schema.columns WHERE table_name='channels' AND column_name IN ('kind','department_id','company')`
	if err := db.QueryRowContext(ctx, q).Scan(&cols); err != nil || cols != 3 {
		t.Fatalf("the department and direct message columns are not there: %d %v", cols, err)
	}

	// A database that already ran these under their 2.52.0 numbers (96 and 97) meets them again as 99 and 100, and must take them quietly.
	// Anything numbered above 100 is undone first, so this step is about 99 and 100 alone and a later migration cannot change it.
	if err := goose.DownToContext(ctx, db, migrations.Dir, 100); err != nil {
		t.Fatalf("back to 100: %v", err)
	}
	if _, err := db.ExecContext(ctx, `DELETE FROM goose_db_version WHERE version_id IN (99, 100)`); err != nil {
		t.Fatal(err)
	}
	if _, err := db.ExecContext(ctx, `UPDATE spaces SET is_department = false`); err != nil {
		t.Fatal(err)
	}
	if err := pg.Migrate(ctx, pools, discardLogger()); err != nil {
		t.Fatalf("running them again after 2.52.0 already had: %v", err)
	}
	var marked int
	if err := db.QueryRowContext(ctx, `SELECT count(*) FROM spaces WHERE is_department`).Scan(&marked); err != nil || marked != 0 {
		t.Fatalf("a second run marked departments an admin had unmarked: %d %v", marked, err)
	}

	// A lower number missing while a higher one is applied, as a release built beside another leaves it. The higher number is far above
	// any real one, so the next migration written cannot land on it.
	if err := goose.DownToContext(ctx, db, migrations.Dir, 98); err != nil {
		t.Fatal(err)
	}
	if _, err := db.ExecContext(ctx, `INSERT INTO goose_db_version (version_id, is_applied) VALUES (9000, true)`); err != nil {
		t.Fatal(err)
	}
	if err := pg.Migrate(ctx, pools, discardLogger()); err != nil {
		t.Fatalf("a missing lower migration stopped the upgrade: %v", err)
	}
	if err := db.QueryRowContext(ctx, q).Scan(&cols); err != nil || cols != 3 {
		t.Fatalf("the missing migrations were not applied: %d %v", cols, err)
	}
}
