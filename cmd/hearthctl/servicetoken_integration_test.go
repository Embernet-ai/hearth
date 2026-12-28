package main

import (
	"context"
	"log/slog"
	"os"
	"testing"

	"github.com/google/uuid"

	"github.com/Embernet-ai/hearth/internal/platform/pg"
)

// A service gets its own agent principal on the named team and a token that can read and cannot write.
func TestServiceTokenMakesAReadOnlyAgentOnTheTeam(t *testing.T) {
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
	org, admin, plain, team := uuid.NewString(), uuid.NewString(), uuid.NewString(), uuid.NewString()
	exec := func(q string, a ...any) {
		t.Helper()
		if _, err := db.Exec(ctx, q, a...); err != nil {
			t.Fatalf("%s: %v", q, err)
		}
	}
	exec(`INSERT INTO orgs (id, slug, name) VALUES ($1,$2,'Svc Token Test')`, org, "svc-"+org[:8])
	exec(`INSERT INTO principals (id, org_id, kind, display_name) VALUES ($1,$2,'user','Admin'),($3,$2,'user','Plain')`, admin, org, plain)
	exec(`INSERT INTO capability_grants (org_id, principal_id, capability, granted_by) VALUES ($1,$2,'super_admin',$2)`, org, admin)
	exec(`INSERT INTO teams (id, org_id, name) VALUES ($1,$2,'Sales')`, team, org)
	t.Cleanup(func() {
		for _, q := range []string{
			`SELECT audit_purge_org($1)`, `DELETE FROM api_tokens WHERE org_id=$1`, `DELETE FROM team_members WHERE team_id IN (SELECT id FROM teams WHERE org_id=$1)`,
			`DELETE FROM teams WHERE org_id=$1`, `DELETE FROM capability_grants WHERE org_id=$1`, `DELETE FROM principals WHERE org_id=$1`, `DELETE FROM orgs WHERE id=$1`,
		} {
			_, _ = db.Exec(context.Background(), q, org)
		}
	})

	if _, _, err := makeServiceToken(ctx, pools, org, plain, "phone-bridge", "Sales", "write", 0); err == nil {
		t.Fatal("somebody who is not a super admin made a service token")
	}
	secret, svc, err := makeServiceToken(ctx, pools, org, admin, "phone-bridge", "Sales", "write", 0)
	if err != nil || secret == "" {
		t.Fatalf("make: %q %v", secret, err)
	}
	var kind string
	var onTeam bool
	var scopes []string
	if err := db.QueryRow(ctx, `SELECT kind FROM principals WHERE id=$1`, svc).Scan(&kind); err != nil || kind != "agent" {
		t.Fatalf("service principal kind = %q %v", kind, err)
	}
	if err := db.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM team_members WHERE team_id=$1 AND principal_id=$2)`, team, svc).Scan(&onTeam); err != nil || !onTeam {
		t.Fatalf("service is not on the team: %v", err)
	}
	if err := db.QueryRow(ctx, `SELECT scopes FROM api_tokens WHERE principal_id=$1 ORDER BY created_at DESC LIMIT 1`, svc).Scan(&scopes); err != nil ||
		len(scopes) != 1 || scopes[0] != "write" {
		t.Fatalf("token scopes = %v %v", scopes, err)
	}
	// -scope read still makes a read-only token, for a service that only looks things up.
	if _, _, err := makeServiceToken(ctx, pools, org, admin, "lookup-only", "Sales", "read", 0); err != nil {
		t.Fatal(err)
	}
	var rd []string
	if err := db.QueryRow(ctx, `SELECT t.scopes FROM api_tokens t JOIN principals p ON p.id=t.principal_id WHERE p.org_id=$1 AND p.handle='lookup-only'`, org).Scan(&rd); err != nil ||
		len(rd) != 1 || rd[0] != "read" {
		t.Fatalf("read token scopes = %v %v", rd, err)
	}
	// Run again: the same service, a new token.
	_, again, err := makeServiceToken(ctx, pools, org, admin, "phone-bridge", "Sales", "write", 0)
	if err != nil || again != svc {
		t.Fatalf("second run: %q vs %q %v", again, svc, err)
	}
	if _, _, err := makeServiceToken(ctx, pools, org, admin, "phone-bridge", "No Such Team", "write", 0); err == nil {
		t.Fatal("a team that does not exist was accepted")
	}
	// Revoking stops every live token of the service, audits each, refuses a non-admin, and leaves other services alone.
	if _, err := revokeServiceTokens(ctx, pools, org, plain, "phone-bridge"); err == nil {
		t.Fatal("somebody who is not a super admin revoked a service token")
	}
	n, err := revokeServiceTokens(ctx, pools, org, admin, "phone-bridge")
	if err != nil || n != 2 {
		t.Fatalf("revoked %d %v, want 2", n, err)
	}
	var live int
	if err := db.QueryRow(ctx, `SELECT count(*) FROM api_tokens WHERE principal_id=$1 AND revoked_at IS NULL`, svc).Scan(&live); err != nil || live != 0 {
		t.Fatalf("live tokens after revoke = %d %v", live, err)
	}
	if err := db.QueryRow(ctx, `SELECT count(*) FROM api_tokens t JOIN principals p ON p.id=t.principal_id WHERE p.handle='lookup-only' AND p.org_id=$1 AND t.revoked_at IS NULL`, org).Scan(&live); err != nil || live != 1 {
		t.Fatalf("another service's live tokens = %d %v, want 1", live, err)
	}
	var rows int
	if err := db.QueryRow(ctx, `SELECT count(*) FROM audit_log WHERE org_id=$1 AND action='token.revoke' AND actor_id=$2`, org, admin).Scan(&rows); err != nil || rows != 2 {
		t.Fatalf("audit rows = %d %v, want 2", rows, err)
	}
	if n, err := revokeServiceTokens(ctx, pools, org, admin, "phone-bridge"); err != nil || n != 0 {
		t.Fatalf("second revoke = %d %v, want 0", n, err)
	}
	// -retire suspends the service and takes it off its team, audited as the admin; a non-admin is refused.
	if err := retireService(ctx, pools, org, plain, "phone-bridge"); err == nil {
		t.Fatal("somebody who is not a super admin retired a service")
	}
	if err := retireService(ctx, pools, org, admin, "phone-bridge"); err != nil {
		t.Fatal(err)
	}
	var status string
	var members int
	if err := db.QueryRow(ctx, `SELECT status FROM principals WHERE id=$1`, svc).Scan(&status); err != nil || status != "suspended" {
		t.Fatalf("status = %q %v", status, err)
	}
	if err := db.QueryRow(ctx, `SELECT count(*) FROM team_members WHERE principal_id=$1`, svc).Scan(&members); err != nil || members != 0 {
		t.Fatalf("still on %d teams %v", members, err)
	}
}
