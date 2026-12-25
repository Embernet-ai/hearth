package main

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"log/slog"
	"os"
	"strings"
	"testing"

	"github.com/google/uuid"

	"github.com/Embernet-ai/hearth/internal/platform/pg"
)

// channel-remove shows what it would do and changes nothing without -apply, then archives (keeping every message) with one
// audit row naming the admin and the reason, and a short id that matches more than one channel is refused.
func TestChannelRemoveDryRunThenArchive(t *testing.T) {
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
	org, admin, ch := uuid.NewString(), uuid.NewString(), uuid.NewString()
	exec := func(q string, a ...any) {
		t.Helper()
		if _, err := db.Exec(ctx, q, a...); err != nil {
			t.Fatalf("%s: %v", q, err)
		}
	}
	exec(`INSERT INTO orgs (id, slug, name) VALUES ($1,$2,'Chan Remove Test')`, org, "cr-"+org[:8])
	exec(`INSERT INTO principals (id, org_id, kind, display_name) VALUES ($1,$2,'user','Admin')`, admin, org)
	exec(`INSERT INTO channels (id, org_id, slug, name, visibility, created_by) VALUES ($1,$2,$3,'proof','private',$4)`, ch, org, "proof-"+ch[:8], admin)
	t.Cleanup(func() {
		for _, q := range []string{`SELECT audit_purge_org($1)`, `DELETE FROM channels WHERE org_id=$1`, `DELETE FROM principals WHERE org_id=$1`, `DELETE FROM orgs WHERE id=$1`} {
			_, _ = db.Exec(context.Background(), q, org)
		}
	})
	archived := func() bool {
		var b bool
		if err := db.QueryRow(ctx, `SELECT archived_at IS NOT NULL FROM channels WHERE id=$1`, ch).Scan(&b); err != nil {
			t.Fatal(err)
		}
		return b
	}
	audits := func() int {
		var n int
		_ = db.QueryRow(ctx, `SELECT count(*) FROM audit_log WHERE org_id=$1 AND action='channel.archive'`, org).Scan(&n)
		return n
	}

	if err := removeChannel(ctx, pools, org, admin, ch, "proof cleanup", false); err != nil {
		t.Fatal(err)
	}
	if archived() || audits() != 0 {
		t.Fatal("a dry run changed something")
	}
	if err := removeChannel(ctx, pools, org, admin, "zzzz", "x", true); err == nil || !strings.Contains(err.Error(), "exactly one") {
		t.Fatalf("an id that matches nothing was accepted: %v", err)
	}
	if err := removeChannel(ctx, pools, org, admin, ch[:8], "proof cleanup", true); err != nil {
		t.Fatal(err)
	}
	if !archived() || audits() != 1 {
		t.Fatalf("archived=%v audits=%d, want archived with one audit row", archived(), audits())
	}
	if err := removeChannel(ctx, pools, org, admin, ch, "again", true); err == nil {
		t.Fatal("an archived channel was archived twice")
	}
}

// person-suspend finds an account by principal id when its sign-in identity is
// gone (the case after a throwaway's identity was deleted), so suspending it needs
// no SQL. Nothing changes without apply, one unknown id stops the whole run, and a
// principal of another organisation is not found.
func TestPersonSuspendFindsAnAccountByPrincipalID(t *testing.T) {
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
	org, other := uuid.NewString(), uuid.NewString()
	admin, one, two, stranger := uuid.NewString(), uuid.NewString(), uuid.NewString(), uuid.NewString()
	exec := func(q string, a ...any) {
		t.Helper()
		if _, err := db.Exec(ctx, q, a...); err != nil {
			t.Fatalf("%s: %v", q, err)
		}
	}
	exec(`INSERT INTO orgs (id, slug, name) VALUES ($1,$2,'Suspend A')`, org, "sa-"+org[:8])
	exec(`INSERT INTO orgs (id, slug, name) VALUES ($1,$2,'Suspend B')`, other, "sb-"+other[:8])
	// The admin is the earliest person, so the owner: the others are not.
	for i, p := range [][2]string{{admin, "Admin"}, {one, "One"}, {two, "Two"}} {
		exec(`INSERT INTO principals (id, org_id, kind, display_name, created_at) VALUES ($1,$2,'user',$3, now() + ($4 || ' seconds')::interval)`,
			p[0], org, p[1], fmt.Sprint(i))
	}
	exec(`INSERT INTO principals (id, org_id, kind, display_name) VALUES ($1,$2,'user','Stranger')`, stranger, other)
	exec(`INSERT INTO local_credentials (principal_id, org_id, email, password_hash) VALUES ($1,$2,$3,'x')`, admin, org, "admin-"+org[:8]+"@example.test")
	exec(`INSERT INTO capability_grants (org_id, principal_id, capability, granted_by) VALUES ($1,$2,'super_admin',$2)`, org, admin)
	t.Cleanup(func() {
		for _, q := range []string{`SELECT audit_purge_org($1)`, `DELETE FROM sessions WHERE org_id=$1`, `DELETE FROM capability_grants WHERE org_id=$1`,
			`DELETE FROM local_credentials WHERE org_id=$1`, `DELETE FROM principals WHERE org_id=$1`, `DELETE FROM orgs WHERE id=$1`} {
			_, _ = db.Exec(context.Background(), q, org)
		}
		for _, q := range []string{`DELETE FROM principals WHERE org_id=$1`, `DELETE FROM orgs WHERE id=$1`} {
			_, _ = db.Exec(context.Background(), q, other)
		}
	})
	status := func(id string) string {
		var s string
		if err := db.QueryRow(ctx, `SELECT status FROM principals WHERE id=$1`, id).Scan(&s); err != nil {
			t.Fatal(err)
		}
		return s
	}

	// Dry run: named, not changed.
	var out bytes.Buffer
	if n, err := suspendPeople(ctx, pools, org, admin, nil, []string{one}, false, &out); err != nil || n != 1 || status(one) != "active" {
		t.Fatalf("dry run: n=%d err=%v status=%s", n, err, status(one))
	}
	if !strings.Contains(out.String(), "would suspend") || !strings.Contains(out.String(), one) {
		t.Errorf("dry run output = %q", out.String())
	}
	// An unknown id, and another organisation's, stop the run before anything changes.
	for _, bad := range []string{uuid.NewString(), stranger, "not-a-uuid"} {
		if _, err := suspendPeople(ctx, pools, org, admin, nil, []string{one, bad}, true, io.Discard); err == nil {
			t.Errorf("%s: no error", bad)
		}
		if status(one) != "active" {
			t.Fatalf("a refused run changed %s", one)
		}
	}
	if status(stranger) != "active" {
		t.Error("another organisation's principal was touched")
	}
	// Apply by id, both accounts, with no sign-in identity anywhere.
	if n, err := suspendPeople(ctx, pools, org, admin, nil, []string{one, two}, true, io.Discard); err != nil || n != 2 {
		t.Fatalf("apply: n=%d err=%v", n, err)
	}
	if status(one) != "suspended" || status(two) != "suspended" {
		t.Errorf("statuses = %s, %s", status(one), status(two))
	}
	var audits int
	_ = db.QueryRow(ctx, `SELECT count(*) FROM audit_log WHERE org_id=$1 AND action='person.status'`, org).Scan(&audits)
	if audits != 2 {
		t.Errorf("%d audit rows, want one each", audits)
	}
	// An account already suspended is not an active person any more.
	if _, err := suspendPeople(ctx, pools, org, admin, nil, []string{one}, true, io.Discard); err == nil {
		t.Error("suspended an account twice")
	}
}

// person-suspend takes an agent out the way the Agents page does, with the same person.status audit row a person's suspension writes,
// and only for an admin. The first live use of it on the seeding agent of the schedule proof was refused and ended as a hand edit in the
// database.
func TestPersonSuspendCanSuspendAnAgentWithTheSameAuditRow(t *testing.T) {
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
	org, admin, plain, agent, team := uuid.NewString(), uuid.NewString(), uuid.NewString(), uuid.NewString(), uuid.NewString()
	exec := func(q string, a ...any) {
		t.Helper()
		if _, err := db.Exec(ctx, q, a...); err != nil {
			t.Fatalf("%s: %v", q, err)
		}
	}
	exec(`INSERT INTO orgs (id, slug, name) VALUES ($1,$2,'Agent Suspend Test')`, org, "as-"+org[:8])
	exec(`INSERT INTO principals (id, org_id, kind, display_name) VALUES ($1,$2,'user','Admin'), ($3,$2,'user','Plain'), ($4,$2,'agent','seed-agent')`, admin, org, plain, agent)
	// The owner is the oldest principal, and one INSERT stamps every row with the same time, so which of the three was the owner
	// came down to the order of random ids and the non-admin was the owner one run in three. The admin is made older.
	exec(`UPDATE principals SET created_at = now() - interval '1 day' WHERE id = $1`, admin)
	exec(`INSERT INTO capability_grants (org_id, principal_id, capability, granted_by) VALUES ($1,$2,'super_admin',$2)`, org, admin)
	exec(`INSERT INTO teams (id, org_id, name) VALUES ($1,$2,'Sales')`, team, org)
	exec(`INSERT INTO team_members (team_id, principal_id) VALUES ($1,$2)`, team, agent)
	t.Cleanup(func() {
		for _, q := range []string{`SELECT audit_purge_org($1)`, `DELETE FROM team_members WHERE team_id=$1`, `DELETE FROM teams WHERE org_id=$1`, `DELETE FROM capability_grants WHERE org_id=$1`, `DELETE FROM principals WHERE org_id=$1`, `DELETE FROM orgs WHERE id=$1`} {
			a := org
			if strings.Contains(q, "team_id") {
				a = team
			}
			_, _ = db.Exec(context.Background(), q, a)
		}
	})
	status := func() string {
		var s string
		if err := db.QueryRow(ctx, `SELECT status FROM principals WHERE id=$1`, agent).Scan(&s); err != nil {
			t.Fatal(err)
		}
		return s
	}
	var out bytes.Buffer
	// A dry run names the agent and changes nothing.
	if n, err := suspendPeople(ctx, pools, org, admin, nil, []string{agent}, false, &out); err != nil || n != 1 || status() != "active" {
		t.Fatalf("dry run: %d %v, status %s", n, err, status())
	}
	if !strings.Contains(out.String(), "would suspend") || !strings.Contains(out.String(), "teams: Sales") {
		t.Fatalf("dry run output: %q", out.String())
	}
	// Somebody who is not an admin cannot, and nothing changes.
	if _, err := suspendPeople(ctx, pools, org, plain, nil, []string{agent}, true, io.Discard); err == nil || status() != "active" {
		t.Fatalf("a non-admin suspended an agent: %v, status %s", err, status())
	}
	if n, err := suspendPeople(ctx, pools, org, admin, nil, []string{agent}, true, io.Discard); err != nil || n != 1 {
		t.Fatalf("suspend: %d %v", n, err)
	}
	if status() != "suspended" {
		t.Fatalf("the agent is %s", status())
	}
	var members, audits int
	_ = db.QueryRow(ctx, `SELECT count(*) FROM team_members WHERE principal_id=$1`, agent).Scan(&members)
	var actor, after string
	if err := db.QueryRow(ctx, `SELECT count(*) OVER (), actor_id::text, after::text FROM audit_log WHERE org_id=$1 AND action='person.status' AND entity_id=$2`, org, agent).Scan(&audits, &actor, &after); err != nil {
		t.Fatalf("no person.status audit row for the agent: %v", err)
	}
	if members != 0 || audits != 1 || actor != admin || !strings.Contains(after, "suspended") || !strings.Contains(after, "Sales") {
		t.Fatalf("members %d, audit rows %d by %s, after %s", members, audits, actor, after)
	}
	// An agent that is already suspended is not an active account: the run stops and says so.
	if _, err := suspendPeople(ctx, pools, org, admin, nil, []string{agent}, true, io.Discard); err == nil {
		t.Fatal("suspending an agent twice was accepted")
	}
}

// message-remove shows the count and changes nothing without -apply, then takes only that author's live messages out, keeps
// another person's, and writes one audit row.
func TestMessageRemoveTakesOneAuthorsMessages(t *testing.T) {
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
	org, admin, proof, other, ch := uuid.NewString(), uuid.NewString(), uuid.NewString(), uuid.NewString(), uuid.NewString()
	exec := func(q string, a ...any) {
		t.Helper()
		if _, err := db.Exec(ctx, q, a...); err != nil {
			t.Fatalf("%s: %v", q, err)
		}
	}
	exec(`INSERT INTO orgs (id, slug, name) VALUES ($1,$2,'Msg Remove Test')`, org, "mr-"+org[:8])
	for _, p := range []string{admin, proof, other} {
		exec(`INSERT INTO principals (id, org_id, kind, display_name) VALUES ($1,$2,'user','P')`, p, org)
	}
	exec(`INSERT INTO channels (id, org_id, slug, name, visibility, created_by) VALUES ($1,$2,$3,'proof','public',$4)`, ch, org, "mr-"+ch[:8], admin)
	for _, a := range []string{proof, proof, other} {
		exec(`INSERT INTO messages (id, org_id, channel_id, author_id, body) VALUES ($1,$2,$3,$4,'hi')`, uuid.NewString(), org, ch, a)
	}
	t.Cleanup(func() {
		for _, q := range []string{`SELECT audit_purge_org($1)`, `DELETE FROM messages WHERE org_id=$1`, `DELETE FROM channels WHERE org_id=$1`, `DELETE FROM principals WHERE org_id=$1`, `DELETE FROM orgs WHERE id=$1`} {
			_, _ = db.Exec(context.Background(), q, org)
		}
	})
	live := func(who string) int {
		var n int
		_ = db.QueryRow(ctx, `SELECT count(*) FROM messages WHERE org_id=$1 AND author_id=$2 AND deleted_at IS NULL`, org, who).Scan(&n)
		return n
	}
	if err := removeMessages(ctx, pools, org, admin, proof, "proof cleanup", false); err != nil {
		t.Fatal(err)
	}
	if live(proof) != 2 {
		t.Fatal("a dry run removed messages")
	}
	if err := removeMessages(ctx, pools, org, admin, proof, "proof cleanup", true); err != nil {
		t.Fatal(err)
	}
	if live(proof) != 0 || live(other) != 1 {
		t.Fatalf("proof live=%d other live=%d, want 0 and 1", live(proof), live(other))
	}
	var a int
	_ = db.QueryRow(ctx, `SELECT count(*) FROM audit_log WHERE org_id=$1 AND action='message.remove'`, org).Scan(&a)
	if a != 1 {
		t.Fatalf("audit rows %d, want 1", a)
	}
}
