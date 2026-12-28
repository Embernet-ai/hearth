package main

import (
	"bytes"
	"context"
	"log/slog"
	"os"
	"strings"
	"testing"

	"github.com/google/uuid"

	"github.com/Embernet-ai/hearth/internal/platform/pg"
)

// person-contractor shows what it would do and changes nothing without apply, then sets the flag through the audited call with one
// audit row and reads it back, and clears it the same way. Somebody who is not an admin is refused.
func TestPersonContractorDryRunThenSetAndClear(t *testing.T) {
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
	if err := pg.Migrate(ctx, pools, slog.New(slog.NewTextHandler(os.Stderr, &slog.HandlerOptions{Level: slog.LevelError}))); err != nil {
		t.Fatal(err)
	}
	db := pools.Web
	org, admin, plain, target := uuid.NewString(), uuid.NewString(), uuid.NewString(), uuid.NewString()
	exec := func(q string, a ...any) {
		t.Helper()
		if _, err := db.Exec(ctx, q, a...); err != nil {
			t.Fatalf("%s: %v", q, err)
		}
	}
	exec(`INSERT INTO orgs (id, slug, name) VALUES ($1,$2,'Contractor Cmd')`, org, "pc-"+org[:8])
	for i, p := range [][2]string{{admin, "Admin"}, {plain, "Plain"}, {target, "Target"}} {
		exec(`INSERT INTO principals (id, org_id, kind, display_name, created_at) VALUES ($1,$2,'user',$3, now() + ($4 || ' seconds')::interval)`, p[0], org, p[1], string(rune('0'+i)))
	}
	exec(`INSERT INTO capability_grants (org_id, principal_id, capability, granted_by) VALUES ($1,$2,'super_admin',$2)`, org, admin)
	t.Cleanup(func() {
		for _, q := range []string{`SELECT audit_purge_org($1)`, `DELETE FROM capability_grants WHERE org_id=$1`, `DELETE FROM principals WHERE org_id=$1`, `DELETE FROM orgs WHERE id=$1`} {
			_, _ = db.Exec(context.Background(), q, org)
		}
	})
	flag := func() bool {
		var c bool
		if err := db.QueryRow(ctx, `SELECT contractor FROM principals WHERE id=$1`, target).Scan(&c); err != nil {
			t.Fatal(err)
		}
		return c
	}
	audits := func() int {
		var n int
		_ = db.QueryRow(ctx, `SELECT count(*) FROM audit_log WHERE org_id=$1 AND action='person.contractor'`, org).Scan(&n)
		return n
	}
	var out bytes.Buffer
	if err := setPersonContractor(ctx, pools, org, admin, target, true, false, &out); err != nil || flag() || audits() != 0 || !strings.Contains(out.String(), "would set") {
		t.Fatalf("a dry run changed something or said nothing: flag=%v audits=%d out=%q err=%v", flag(), audits(), out.String(), err)
	}
	if err := setPersonContractor(ctx, pools, org, plain, target, true, true, &out); err == nil || flag() {
		t.Fatalf("a plain account made somebody a contractor: %v", err)
	}
	out.Reset()
	if err := setPersonContractor(ctx, pools, org, admin, target, true, true, &out); err != nil || !flag() || audits() != 1 || !strings.Contains(out.String(), "read back") {
		t.Fatalf("on: flag=%v audits=%d out=%q err=%v", flag(), audits(), out.String(), err)
	}
	if err := setPersonContractor(ctx, pools, org, admin, target, false, true, &out); err != nil || flag() || audits() != 2 {
		t.Fatalf("off: flag=%v audits=%d err=%v", flag(), audits(), err)
	}
}
