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

// team-add shows what it would do and changes nothing without -apply, then adds with one audit row naming the admin and reads it
// back; adding twice changes nothing; team-remove takes the person off with its own audit row; a plain account is refused.
func TestTeamAddAndRemove(t *testing.T) {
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
	org, admin, plain, person, team := uuid.NewString(), uuid.NewString(), uuid.NewString(), uuid.NewString(), uuid.NewString()
	exec := func(q string, a ...any) {
		t.Helper()
		if _, err := db.Exec(ctx, q, a...); err != nil {
			t.Fatalf("%s: %v", q, err)
		}
	}
	exec(`INSERT INTO orgs (id, slug, name) VALUES ($1,$2,'Team Add Test')`, org, "ta-"+org[:8])
	exec(`INSERT INTO principals (id, org_id, kind, display_name) VALUES ($1,$2,'user','Admin'),($3,$2,'user','Plain'),($4,$2,'user','Person')`, admin, org, plain, person)
	exec(`INSERT INTO local_credentials (principal_id, org_id, email, password_hash) VALUES ($1,$2,'admin@x.test',''),($3,$2,'plain@x.test',''),($4,$2,'person@x.test','')`, admin, org, plain, person)
	exec(`INSERT INTO capability_grants (org_id, principal_id, capability, granted_by) VALUES ($1,$2,'super_admin',$2)`, org, admin)
	exec(`INSERT INTO teams (id, org_id, name) VALUES ($1,$2,'White Team')`, team, org)
	t.Cleanup(func() {
		for _, q := range []string{`SELECT audit_purge_org($1)`, `DELETE FROM team_members WHERE team_id IN (SELECT id FROM teams WHERE org_id=$1)`, `DELETE FROM teams WHERE org_id=$1`,
			`DELETE FROM capability_grants WHERE org_id=$1`, `DELETE FROM local_credentials WHERE org_id=$1`, `DELETE FROM principals WHERE org_id=$1`, `DELETE FROM orgs WHERE id=$1`} {
			_, _ = db.Exec(context.Background(), q, org)
		}
	})
	on := func() bool {
		var b bool
		_ = db.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM team_members WHERE team_id=$1 AND principal_id=$2)`, team, person).Scan(&b)
		return b
	}
	audits := func(action string) int {
		var n int
		_ = db.QueryRow(ctx, `SELECT count(*) FROM audit_log WHERE org_id=$1 AND action=$2 AND actor_id=$3`, org, action, admin).Scan(&n)
		return n
	}
	run := func(actor string, add, apply bool) (string, error) {
		var out bytes.Buffer
		err := teamMembersDo(ctx, pools, org, actor, "white team", []string{"person@x.test"}, add, apply, &out)
		return out.String(), err
	}

	if _, err := run(plain, true, true); err == nil || on() {
		t.Fatal("a plain account changed a team")
	}
	if out, err := run(admin, true, false); err != nil || on() || !strings.Contains(out, "would add") {
		t.Fatalf("dry run: %q %v on=%v", out, err, on())
	}
	if out, err := run(admin, true, true); err != nil || !on() || !strings.Contains(out, "read back") || audits("team.member.add") != 1 {
		t.Fatalf("add: %q %v on=%v audits=%d", out, err, on(), audits("team.member.add"))
	}
	if out, err := run(admin, true, true); err != nil || !strings.Contains(out, "already on") || audits("team.member.add") != 1 {
		t.Fatalf("add twice: %q %v audits=%d", out, err, audits("team.member.add"))
	}
	if out, err := run(admin, false, true); err != nil || on() || audits("team.member.remove") != 1 {
		t.Fatalf("remove: %q %v on=%v audits=%d", out, err, on(), audits("team.member.remove"))
	}
	var out bytes.Buffer
	if err := teamMembersDo(ctx, pools, org, admin, "No Such Team", []string{"person@x.test"}, true, true, &out); err == nil {
		t.Fatal("a missing team was accepted")
	}
}
