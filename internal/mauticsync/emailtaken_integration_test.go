package mauticsync_test

// Mautic keeps one contact per address. A Hearth contact whose address was changed to one another Mautic contact already holds got a 422 on
// every run, and one such record failed the whole scheduled sync for good. The person now joins the contact that holds the address.

import (
	"context"
	"log/slog"
	"os"
	"strings"
	"testing"

	"github.com/google/uuid"

	"github.com/Embernet-ai/hearth/internal/mautic"
	"github.com/Embernet-ai/hearth/internal/mauticsync"
	"github.com/Embernet-ai/hearth/internal/platform/pg"
)

// unique answers an edit like the real Mautic: a 422 when the address on the edit belongs to a different contact.
type unique struct{ *fake }

func (u unique) UpsertContact(ctx context.Context, id int64, fl mautic.Fields) (int64, error) {
	if e, _ := fl["email"].(string); id != 0 && e != "" {
		u.fake.mu.Lock()
		got, held := u.fake.byEmail[strings.ToLower(e)]
		u.fake.mu.Unlock()
		if held && got != id {
			return 0, &mautic.APIError{Status: 422, Method: "PATCH", Path: "/contacts/edit", Body: `{"errors":[{"code":422,"message":"email: This field must be unique.","details":{"email":["This field must be unique."]}}]}`}
		}
	}
	return u.fake.UpsertContact(ctx, id, fl)
}

func TestAnAddressAnotherMauticContactHoldsDoesNotFailTheSync(t *testing.T) {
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
	org, who, cid := uuid.NewString(), uuid.NewString(), uuid.NewString()
	exec := func(q string, a ...any) {
		t.Helper()
		if _, err := pools.Web.Exec(ctx, q, a...); err != nil {
			t.Fatalf("setup: %v\n%s", err, q)
		}
	}
	exec(`INSERT INTO orgs (id, slug, name) VALUES ($1,$2,'Mautic Taken')`, org, "mt-"+org[:8])
	exec(`INSERT INTO principals (id, org_id, kind, display_name) VALUES ($1,$2,'user','Owner')`, who, org)
	t.Cleanup(func() {
		for _, q := range []string{`SELECT audit_purge_org($1)`, `DELETE FROM mautic_sync_state WHERE org_id=$1`, `DELETE FROM contacts WHERE org_id=$1`,
			`DELETE FROM outbox WHERE org_id=$1`, `DELETE FROM principals WHERE org_id=$1`, `DELETE FROM orgs WHERE id=$1`} {
			_, _ = pools.Web.Exec(context.Background(), q, org)
		}
	})
	exec(`INSERT INTO contacts (id, org_id, name, email, created_by) VALUES ($1,$2,'Christian Mariscal','old@example.test',$3)`, cid, org, who)
	f := newFake()
	s := mauticsync.New(pools.Web, unique{f}, org)
	if rep, err := s.Run(ctx, mauticsync.Options{Write: true}); err != nil || rep.Failed() {
		t.Fatalf("first run: %v", err)
	}
	// A second Mautic contact for the same person, made by a form, holds the address the Hearth record is now changed to.
	other, err := f.UpsertContact(ctx, 0, mautic.Fields{"email": "new@example.test"})
	if err != nil {
		t.Fatal(err)
	}
	exec(`UPDATE contacts SET email='new@example.test' WHERE id=$1`, cid)
	rep, err := s.Run(ctx, mauticsync.Options{Write: true})
	if err != nil || rep.Failed() {
		t.Fatalf("a contact whose address Mautic's other contact holds failed the run: %v, failed=%v", err, rep != nil && rep.Failed())
	}
	var got int64
	if err := pools.Web.QueryRow(ctx, `SELECT mautic_id FROM mautic_links WHERE contact_id=$1`, cid).Scan(&got); err != nil {
		t.Fatal(err)
	}
	if got != other {
		t.Errorf("the contact is linked to Mautic %d, want the one that holds the address, %d", got, other)
	}
	// A second Hearth record of the same person asks for the address that contact now owns: it is a duplicate, left out with the reason, and
	// the run does not fail (it used to end on a unique violation of the link).
	dup := uuid.NewString()
	exec(`INSERT INTO contacts (id, org_id, name, email, created_by) VALUES ($1,$2,'Chris Mariscal','dup@example.test',$3)`, dup, org, who)
	if rep, err := s.Run(ctx, mauticsync.Options{Write: true}); err != nil || rep.Failed() {
		t.Fatalf("run with the duplicate: %v", err)
	}
	exec(`UPDATE contacts SET email='new@example.test ' WHERE id=$1`, dup)
	rep, err = s.Run(ctx, mauticsync.Options{Write: true})
	if err != nil || rep.Failed() {
		t.Fatalf("a duplicate record failed the run: %v", err)
	}
	if rep.Count("contact", "skip") == 0 {
		t.Errorf("the duplicate was not reported as skipped: %+v", rep)
	}
	var still int64
	if err := pools.Web.QueryRow(ctx, `SELECT mautic_id FROM mautic_links WHERE contact_id=$1`, cid).Scan(&still); err != nil || still != other {
		t.Errorf("the first contact's link moved: %d %v", still, err)
	}
}
