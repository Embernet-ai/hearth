package mauticsync_test

// A contact the block list covers goes to Mautic marked do not contact, and stays marked on every run; the person's own opt-out
// is never taken for the list's; and taking the entry off lifts only the list's mark.

import (
	"context"
	"log/slog"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/Embernet-ai/hearth/internal/blocklist"
	"github.com/Embernet-ai/hearth/internal/mautic"
	"github.com/Embernet-ai/hearth/internal/mauticsync"
	"github.com/Embernet-ai/hearth/internal/platform/pg"
)

type listOf struct{ entries []blocklist.Entry }

func (l *listOf) Active(context.Context, string) ([]blocklist.Entry, error) { return l.entries, nil }

func TestBlockedContactsGoToMauticMarkedAndComeOffWithTheEntry(t *testing.T) {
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
	org, who := uuid.NewString(), uuid.NewString()
	exec := func(q string, a ...any) {
		t.Helper()
		if _, err := pools.Web.Exec(ctx, q, a...); err != nil {
			t.Fatalf("setup: %v\n%s", err, q)
		}
	}
	exec(`INSERT INTO orgs (id, slug, name) VALUES ($1,$2,'Mautic Blocked')`, org, "mb-"+org[:8])
	exec(`INSERT INTO principals (id, org_id, kind, display_name) VALUES ($1,$2,'user','Owner')`, who, org)
	t.Cleanup(func() {
		for _, q := range []string{`SELECT audit_purge_org($1)`, `DELETE FROM mautic_sync_state WHERE org_id=$1`, `DELETE FROM mautic_links WHERE org_id=$1`, `DELETE FROM contacts WHERE org_id=$1`,
			`DELETE FROM companies WHERE org_id=$1`, `DELETE FROM outbox WHERE org_id=$1`, `DELETE FROM principals WHERE org_id=$1`, `DELETE FROM orgs WHERE id=$1`} {
			_, _ = pools.Web.Exec(context.Background(), q, org)
		}
	})
	mk := func(name, email string) string {
		id := uuid.NewString()
		exec(`INSERT INTO contacts (id, org_id, name, email, created_by) VALUES ($1,$2,$3,$4,$5)`, id, org, name, email, who)
		return id
	}
	tom, fine, optedOut := mk("Tom Sisk", "tom@ts-controls.com"), mk("Fine Person", "fine@example.org"), mk("Opted Out", "out@ts-controls.com")
	exec(`UPDATE contacts SET marketing_opt_out_at = now(), marketing_opt_out_reason = 'unsubscribed' WHERE id = $1`, optedOut)

	list := &listOf{entries: []blocklist.Entry{{ID: "c", Kind: blocklist.Company, Name: "TS Controls", Domain: "ts-controls.com",
		AddedByName: "Eric", AddedAt: time.Now(), Reason: "per Eric 2026-12-03"}}}
	f := newFake()
	s := mauticsync.New(pools.Web, f, org).WithBlocks(list)
	run := func() *mauticsync.Report {
		t.Helper()
		rep, err := s.Run(ctx, mauticsync.Options{Write: true})
		if err != nil || rep.Failed() {
			t.Fatalf("run: %v failed=%v", err, rep.Failed())
		}
		return rep
	}
	mid := func(id string) int64 {
		var m int64
		if err := pools.Web.QueryRow(ctx, `SELECT mautic_id FROM mautic_links WHERE contact_id=$1`, id).Scan(&m); err != nil {
			t.Fatalf("link of %s: %v", id, err)
		}
		return m
	}

	run()
	if _, held := f.dnc[mid(tom)]; !held || !strings.HasPrefix(f.comments[mid(tom)], mautic.BlockComment) || !strings.Contains(f.comments[mid(tom)], "Eric") {
		t.Errorf("Tom is not marked by the list: dnc=%v comment=%q", f.dnc[mid(tom)], f.comments[mid(tom)])
	}
	if _, held := f.dnc[mid(fine)]; held {
		t.Error("an unrelated contact was marked do not contact")
	}
	// Every run keeps it, and the list's mark is not read back as the person opting out.
	run()
	if _, held := f.dnc[mid(tom)]; !held {
		t.Error("the mark did not survive a second run")
	}
	var optOut *time.Time
	if err := pools.Web.QueryRow(ctx, `SELECT marketing_opt_out_at FROM contacts WHERE id=$1`, tom).Scan(&optOut); err != nil || optOut != nil {
		t.Errorf("the list's mark became Tom's own opt-out in Hearth: %v %v", optOut, err)
	}
	// A mark Mautic lost is put back.
	delete(f.dnc, mid(tom))
	run()
	if _, held := f.dnc[mid(tom)]; !held {
		t.Error("a mark Mautic lost was not put back")
	}

	// The entry comes off: Tom's mark is lifted, the person who opted out keeps theirs.
	list.entries = nil
	rep := run()
	if _, held := f.dnc[mid(tom)]; held {
		t.Errorf("the list's mark stayed on Tom after the entry came off: %+v", rep.Actions)
	}
	if _, held := f.dnc[mid(optedOut)]; !held {
		t.Error("the person's own opt-out was lifted with the list's")
	}
}
