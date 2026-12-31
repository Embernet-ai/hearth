package main

import (
	"context"
	"os"
	"strings"
	"testing"

	"github.com/Embernet-ai/hearth/internal/platform/pg"
)

// Every command a CronJob runs, and the commands a person runs against the same data, reads and writes on the batch pool, never the web pool whose 15 s
// statement limit is for requests (hearth-crm-sync and mautic-sync, 2026-12-31: "canceling statement due to statement timeout" on a slow disk).
func TestScheduledCommandsDoNotUseTheWebPool(t *testing.T) {
	for _, f := range []string{"crmsynccmd.go", "ooosynccmd.go", "groupssynccmd.go", "nightly.go", "mauticsynccmd.go"} {
		b, err := os.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
		for i, line := range strings.Split(string(b), "\n") {
			if strings.Contains(line, "pools.Web") && !strings.HasPrefix(strings.TrimSpace(line), "//") {
				t.Errorf("%s:%d reads on the web pool: %s", f, i+1, strings.TrimSpace(line))
			}
		}
	}
}

func TestBatchPoolHasNoStatementTimeout(t *testing.T) {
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
	var got string
	if err := batchPool(pools).QueryRow(ctx, `SHOW statement_timeout`).Scan(&got); err != nil || got != "0" {
		t.Fatalf("the batch pool statement_timeout is %q (%v), want 0", got, err)
	}
}
