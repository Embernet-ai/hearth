package keycheck_test

import (
	"context"
	"crypto/rand"
	"errors"
	"log/slog"
	"os"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/Embernet-ai/hearth/internal/platform/keycheck"
	"github.com/Embernet-ai/hearth/internal/platform/pg"
	"github.com/Embernet-ai/hearth/internal/platform/pg/pgtest"
	"github.com/Embernet-ai/hearth/internal/platform/secret"
)

func newBox(t *testing.T) *secret.Box {
	t.Helper()
	k := make([]byte, secret.KeyBytes)
	if _, err := rand.Read(k); err != nil {
		t.Fatal(err)
	}
	b, err := secret.New(k)
	if err != nil {
		t.Fatal(err)
	}
	return b
}

// db gives each test a database of its own: the canary is one row per installation, so tests must not share one.
func db(t *testing.T, name string) *pgxpool.Pool {
	t.Helper()
	dsn := pgtest.Database(t, "hearth_test_keycheck_"+name)
	ctx := context.Background()
	pools, err := pg.Open(ctx, pg.DefaultOptions(dsn))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(pools.Close)
	if err := pg.Migrate(ctx, pools, slog.New(slog.NewTextHandler(os.Stderr, &slog.HandlerOptions{Level: slog.LevelError}))); err != nil {
		t.Fatal(err)
	}
	return pools.Web
}

func canaries(t *testing.T, d *pgxpool.Pool) int {
	t.Helper()
	var n int
	if err := d.QueryRow(context.Background(), `SELECT count(*) FROM encryption_canary`).Scan(&n); err != nil {
		t.Fatal(err)
	}
	return n
}

// An installation that already sealed something (the push key is made on first start) before the canary existed.
func sealAnExistingValue(t *testing.T, d *pgxpool.Pool, box *secret.Box) {
	t.Helper()
	sealed, err := box.Seal([]byte("-----BEGIN PRIVATE KEY-----\nx\n-----END PRIVATE KEY-----\n"), "push_vapid")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := d.Exec(context.Background(), `INSERT INTO push_vapid (id, key_pem, sealed) VALUES (1, $1, true)`, sealed); err != nil {
		t.Fatal(err)
	}
}

func TestAFirstStartSealsTheCanaryAndLaterStartsOpenIt(t *testing.T) {
	d, ctx, box := db(t, "first"), context.Background(), newBox(t)
	if err := keycheck.Check(ctx, d, box); err != nil {
		t.Fatalf("a first start with nothing sealed must start: %v", err)
	}
	if canaries(t, d) != 1 {
		t.Fatal("the first start must seal the canary")
	}
	if err := keycheck.Check(ctx, d, box); err != nil {
		t.Fatalf("a restart with the same key must start: %v", err)
	}
}

func TestAnUpgradeWithDataAndTheRightKeyStartsAndGetsItsCanary(t *testing.T) {
	d, ctx, box := db(t, "upgrade"), context.Background(), newBox(t)
	sealAnExistingValue(t, d, box)
	if err := keycheck.Check(ctx, d, box); err != nil {
		t.Fatalf("a healthy install must never be locked out on upgrade: %v", err)
	}
	if canaries(t, d) != 1 {
		t.Fatal("the canary is made because an existing sealed value opened with the key")
	}
}

func TestAnUpgradeWithDataAndTheWrongKeyStopsAndMakesNoCanary(t *testing.T) {
	d, ctx := db(t, "wrongupgrade"), context.Background()
	sealAnExistingValue(t, d, newBox(t))
	err := keycheck.Check(ctx, d, newBox(t))
	if !errors.Is(err, keycheck.ErrKeyMismatch) || !strings.Contains(err.Error(), "Restore the key") {
		t.Fatalf("a key that opens nothing already sealed must stop with what to restore: %v", err)
	}
	if canaries(t, d) != 0 {
		t.Fatal("no canary may be sealed under the wrong key")
	}
}

func TestALostKeyWithTheDataPresentStops(t *testing.T) {
	d, ctx, box := db(t, "lost"), context.Background(), newBox(t)
	if err := keycheck.Check(ctx, d, box); err != nil {
		t.Fatal(err)
	}
	err := keycheck.Check(ctx, d, newBox(t)) // the key was lost and a new one made, the database kept
	if !errors.Is(err, keycheck.ErrKeyMismatch) || !strings.Contains(err.Error(), "Restore the key") {
		t.Fatalf("a new key over a database sealed with the old one must stop: %v", err)
	}
	if err := keycheck.Check(ctx, d, box); err != nil {
		t.Fatalf("with the original key restored it starts again: %v", err)
	}
}

func TestNoKeyConfiguredIsLeftAlone(t *testing.T) {
	d, ctx := db(t, "nokey"), context.Background()
	if err := keycheck.Check(ctx, d, nil); err != nil {
		t.Fatalf("no key means what needs one stays off, as before: %v", err)
	}
	if canaries(t, d) != 0 {
		t.Fatal("no canary without a key")
	}
}
