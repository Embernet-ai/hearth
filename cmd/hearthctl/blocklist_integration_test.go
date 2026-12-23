package main

import (
	"context"
	"errors"
	"log/slog"
	"os"
	"testing"

	"github.com/google/uuid"

	"github.com/Embernet-ai/hearth/internal/auth"
	"github.com/Embernet-ai/hearth/internal/authz"
	"github.com/Embernet-ai/hearth/internal/blocklist"
	"github.com/Embernet-ai/hearth/internal/platform/pg"
)

// An admin adds and removes entries from the command line and the audit rows name that admin; somebody who is not an admin is refused.
func TestBlocklistCommandIsAuditedAsTheAdminAndRefusesEverybodyElse(t *testing.T) {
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
	org, owner, plain := uuid.NewString(), uuid.NewString(), uuid.NewString()
	exec := func(q string, a ...any) {
		t.Helper()
		if _, err := db.Exec(ctx, q, a...); err != nil {
			t.Fatalf("%s: %v", q, err)
		}
	}
	exec(`INSERT INTO orgs (id, slug, name) VALUES ($1,$2,'Blocklist Ctl')`, org, "bc-"+org[:8])
	exec(`INSERT INTO principals (id, org_id, kind, display_name, created_at) VALUES ($1,$2,'user','Patrick', now() - interval '1 day')`, owner, org)
	exec(`INSERT INTO principals (id, org_id, kind, display_name) VALUES ($1,$2,'user','Plain')`, plain, org)
	t.Cleanup(func() {
		for _, q := range []string{`SELECT audit_purge_org($1)`, `DELETE FROM blocklist_entries WHERE org_id=$1`, `DELETE FROM capability_grants WHERE org_id=$1`, `DELETE FROM principals WHERE org_id=$1`, `DELETE FROM orgs WHERE id=$1`} {
			_, _ = db.Exec(context.Background(), q, org)
		}
	})
	svc := blocklist.New(db, auth.New(db, authz.New(db), false))

	if err := blocklistDo(ctx, svc, org, plain, []string{"add", "-kind", "company", "-name", "TS Controls", "-domain", "ts-controls.com"}); !errors.Is(err, blocklist.ErrNotAdmin) {
		t.Fatalf("a non-admin added: %v", err)
	}
	if err := blocklistDo(ctx, svc, org, owner, []string{"add", "-kind", "company", "-name", "TS Controls", "-domain", "ts-controls.com", "-reason", "per Eric 2026-12-03, relayed by Patrick"}); err != nil {
		t.Fatal(err)
	}
	list, _ := svc.Active(ctx, org)
	if len(list) != 1 || list[0].AddedByName != "Patrick" || list[0].Reason != "per Eric 2026-12-03, relayed by Patrick" {
		t.Fatalf("entries = %+v", list)
	}
	var actor string
	if err := db.QueryRow(ctx, `SELECT actor_id::text FROM audit_log WHERE org_id=$1 AND action='blocklist.add'`, org).Scan(&actor); err != nil || actor != owner {
		t.Fatalf("audit actor = %q %v, want the admin", actor, err)
	}
	if err := blocklistDo(ctx, svc, org, owner, []string{"list"}); err != nil {
		t.Fatal(err)
	}
	if err := blocklistDo(ctx, svc, org, owner, []string{"remove", "-id", list[0].ID}); err != nil {
		t.Fatal(err)
	}
	if err := blocklistDo(ctx, svc, org, owner, []string{"nope"}); err == nil {
		t.Fatal("an unknown subcommand was accepted")
	}
}

// A capability a suspended account left behind can be taken back from the command
// line: revoking finds the person whatever their status.
func TestCapabilityRevokeFindsASuspendedPerson(t *testing.T) {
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
	org, gone := uuid.NewString(), uuid.NewString()
	exec := func(q string, a ...any) {
		t.Helper()
		if _, err := db.Exec(ctx, q, a...); err != nil {
			t.Fatalf("%s: %v", q, err)
		}
	}
	exec(`INSERT INTO orgs (id, slug, name) VALUES ($1,$2,'Cap Ctl')`, org, "cc-"+org[:8])
	exec(`INSERT INTO principals (id, org_id, kind, display_name, status) VALUES ($1,$2,'user','Gone','suspended')`, gone, org)
	exec(`INSERT INTO user_identities (principal_id, issuer, subject, email) VALUES ($1,'t',$2,'gone-cap@example.com')`, gone, gone)
	t.Cleanup(func() {
		for _, q := range []string{`DELETE FROM capability_grants WHERE org_id=$1`, `DELETE FROM principals WHERE org_id=$1`, `DELETE FROM orgs WHERE id=$1`} {
			_, _ = db.Exec(context.Background(), q, org)
		}
	})
	if _, err := personByEmail(ctx, db, org, "gone-cap@example.com"); err == nil {
		t.Fatal("the active-only lookup found a suspended person")
	}
	got, err := personByEmailAnyStatus(ctx, db, org, "gone-cap@example.com")
	if err != nil || got != gone {
		t.Fatalf("lookup of a suspended person = %q %v", got, err)
	}
	// Two suspended accounts share the email: the lookup lands on the one still holding a capability.
	twin := uuid.NewString()
	exec(`INSERT INTO principals (id, org_id, kind, display_name, status, created_at) VALUES ($1,$2,'user','Twin','suspended', now() + interval '1 hour')`, twin, org)
	exec(`INSERT INTO user_identities (principal_id, issuer, subject, email) VALUES ($1,'t',$2,'gone-cap@example.com')`, twin, twin)
	exec(`INSERT INTO capability_grants (org_id, principal_id, capability, granted_by) VALUES ($1,$2,'finance',$2)`, org, twin)
	if got, err := personByEmailAnyStatus(ctx, db, org, "gone-cap@example.com"); err != nil || got != twin {
		t.Fatalf("lookup with two suspended accounts = %q %v, want the one holding a capability", got, err)
	}
}
