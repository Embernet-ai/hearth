package mauticsync_test

// A new Hearth contact whose address Mautic already holds under another Hearth contact must not fail the scheduled sync with a unique
// violation of mautic_links_mautic_idx. When the holder is archived the link moves to the live contact; when the holder is live the new
// one is left out with the reason (two proof customers failed every hourly run that way on 2026-12-22).

import (
	"context"
	"log/slog"
	"os"
	"testing"

	"github.com/google/uuid"

	"github.com/Embernet-ai/hearth/internal/mauticsync"
	"github.com/Embernet-ai/hearth/internal/platform/pg"
)

func TestANewContactForAnAddressMauticAlreadyLinkedDoesNotFailTheSync(t *testing.T) {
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
	org, who, first, second, third := uuid.NewString(), uuid.NewString(), uuid.NewString(), uuid.NewString(), uuid.NewString()
	exec := func(q string, a ...any) {
		t.Helper()
		if _, err := pools.Web.Exec(ctx, q, a...); err != nil {
			t.Fatalf("setup: %v\n%s", err, q)
		}
	}
	exec(`INSERT INTO orgs (id, slug, name) VALUES ($1,$2,'Mautic Held')`, org, "mh-"+org[:8])
	exec(`INSERT INTO principals (id, org_id, kind, display_name) VALUES ($1,$2,'user','Owner')`, who, org)
	t.Cleanup(func() {
		for _, q := range []string{`SELECT audit_purge_org($1)`, `DELETE FROM mautic_sync_state WHERE org_id=$1`, `DELETE FROM contacts WHERE org_id=$1`,
			`DELETE FROM outbox WHERE org_id=$1`, `DELETE FROM principals WHERE org_id=$1`, `DELETE FROM orgs WHERE id=$1`} {
			_, _ = pools.Web.Exec(context.Background(), q, org)
		}
	})
	exec(`INSERT INTO contacts (id, org_id, name, email, created_by) VALUES ($1,$2,'EO Proof Customer A','a@example.test',$3)`, first, org, who)
	s := mauticsync.New(pools.Web, newFake(), org)
	if rep, err := s.Run(ctx, mauticsync.Options{Write: true}); err != nil || rep.Failed() {
		t.Fatalf("first run: %v", err)
	}
	// The first record is archived and a new one is made for the same address, as a second proof run does.
	exec(`UPDATE contacts SET deleted_at=now() WHERE id=$1`, first)
	exec(`INSERT INTO contacts (id, org_id, name, email, created_by) VALUES ($1,$2,'EO Proof Customer A','a@example.test',$3)`, second, org, who)
	rep, err := s.Run(ctx, mauticsync.Options{Write: true})
	if err != nil || rep.Failed() {
		t.Fatalf("a new contact for an archived contact's address failed the run: %v", err)
	}
	var holder string
	if err := pools.Web.QueryRow(ctx, `SELECT contact_id::text FROM mautic_links WHERE org_id=$1`, org).Scan(&holder); err != nil || holder != second {
		t.Errorf("the link should have moved to the live contact: %q %v", holder, err)
	}
	// A third, live, contact with the same address is a duplicate: left out with the reason, the run does not fail, the link stays. Hearth's
	// own index (contacts_email_idx, live rows only, lower(email)) refuses a second live row for one address, so production gets here by a
	// trailing space or the like, which Mautic reads as the same address.
	exec(`INSERT INTO contacts (id, org_id, name, email, created_by) VALUES ($1,$2,'EO Proof Customer A again','a@example.test ',$3)`, third, org, who)
	rep, err = s.Run(ctx, mauticsync.Options{Write: true})
	if err != nil || rep.Failed() {
		t.Fatalf("a live duplicate failed the run: %v", err)
	}
	if rep.Count("contact", "skip") == 0 {
		t.Errorf("the live duplicate was not reported as skipped: %+v", rep)
	}
	if err := pools.Web.QueryRow(ctx, `SELECT contact_id::text FROM mautic_links WHERE org_id=$1`, org).Scan(&holder); err != nil || holder != second {
		t.Errorf("the live holder's link moved: %q %v", holder, err)
	}
}
