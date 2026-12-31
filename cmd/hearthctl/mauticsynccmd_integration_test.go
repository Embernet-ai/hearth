package main

import (
	"context"
	"os"
	"testing"

	"github.com/Embernet-ai/hearth/internal/platform/pg"
)

// The Mautic sync runs on a pool with no statement timeout, so a slow disk slows the run and does not cancel one of its reads.
func TestMauticSyncPoolHasNoStatementTimeout(t *testing.T) {
	dsn := os.Getenv("TEST_DATABASE_URL")
	if dsn == "" {
		t.Skip("TEST_DATABASE_URL not set")
	}
	ctx := context.Background()
	pools, err := pg.Open(ctx, pg.DefaultOptions(dsn))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(pools.Close)
	var web, sync string
	if err := pools.Web.QueryRow(ctx, `SHOW statement_timeout`).Scan(&web); err != nil || web != "15s" {
		t.Fatalf("the web pool statement_timeout is %q (%v), want 15s", web, err)
	}
	if err := mauticSyncPool(pools).QueryRow(ctx, `SHOW statement_timeout`).Scan(&sync); err != nil || sync != "0" {
		t.Fatalf("the Mautic sync pool statement_timeout is %q (%v), want 0", sync, err)
	}
	// A read that outlasts the web limit finishes on the sync pool.
	var one int
	if err := mauticSyncPool(pools).QueryRow(ctx, `SELECT 1 FROM pg_sleep(16)`).Scan(&one); err != nil {
		t.Fatalf("a 16 s read on the sync pool failed: %v", err)
	}
}
