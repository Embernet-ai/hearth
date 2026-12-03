package blocklist_test

// The block list against a real Postgres: who may change it, the audit rows, and that a contact, company or deal made
// after an entry, by an import or by hand, is covered by it with nothing dropped.

import (
	"context"
	"errors"
	"log/slog"
	"os"
	"strings"
	"testing"

	"github.com/google/uuid"

	"github.com/Embernet-ai/hearth/internal/authz"
	"github.com/Embernet-ai/hearth/internal/blocklist"
	"github.com/Embernet-ai/hearth/internal/core"
	"github.com/Embernet-ai/hearth/internal/crm"
	"github.com/Embernet-ai/hearth/internal/platform/pg"
)

type admins map[string]bool

func (a admins) IsAdmin(_ context.Context, _, who string) (bool, error) { return a[who], nil }

type fx struct {
	svc          *blocklist.Service
	crm          *crm.Service
	pools        *pg.Pools
	az           *authz.Service
	org          string
	eric, nobody string
}

func setup(t *testing.T) *fx {
	t.Helper()
	dsn := os.Getenv("TEST_DATABASE_URL")
	if dsn == "" {
		t.Skip("TEST_DATABASE_URL not set")
	}
	ctx := context.Background()
	pools, err := pg.Open(ctx, pg.DefaultOptions(dsn))
	if err != nil {
		t.Fatalf("open: %v", err)
	}
	t.Cleanup(pools.Close)
	log := slog.New(slog.NewTextHandler(os.Stderr, &slog.HandlerOptions{Level: slog.LevelError}))
	if err := pg.Migrate(ctx, pools, log); err != nil {
		t.Fatalf("migrate: %v", err)
	}
	f := &fx{pools: pools, org: uuid.NewString(), eric: uuid.NewString(), nobody: uuid.NewString()}
	f.az = authz.New(pools.Web)
	f.svc = blocklist.New(pools.Web, admins{f.eric: true})
	f.crm = crm.New(pools.Web, f.az)
	exec := func(sql string, args ...any) {
		t.Helper()
		if _, err := pools.Web.Exec(ctx, sql, args...); err != nil {
			t.Fatalf("setup: %v", err)
		}
	}
	exec(`INSERT INTO orgs (id, slug, name) VALUES ($1,$2,'Block Test')`, f.org, "bl-"+f.org[:8])
	exec(`INSERT INTO principals (id, org_id, kind, display_name) VALUES ($1,$2,'user','Eric')`, f.eric, f.org)
	exec(`INSERT INTO principals (id, org_id, kind, display_name) VALUES ($1,$2,'user','Nobody')`, f.nobody, f.org)
	t.Cleanup(func() {
		for _, q := range []string{
			`SELECT audit_purge_org($1)`,
			`DELETE FROM deals WHERE org_id=$1`,
			`DELETE FROM contacts WHERE org_id=$1`,
			`DELETE FROM companies WHERE org_id=$1`,
			`DELETE FROM entity_links WHERE org_id=$1`,
			`DELETE FROM outbox WHERE org_id=$1`,
			`DELETE FROM grants WHERE org_id=$1`,
			`DELETE FROM blocklist_entries WHERE org_id=$1`,
			`DELETE FROM principals WHERE org_id=$1`,
			`DELETE FROM orgs WHERE id=$1`,
		} {
			_, _ = pools.Web.Exec(context.Background(), q, f.org)
		}
	})
	return f
}

func (f *fx) subj(t *testing.T) core.Subjects {
	t.Helper()
	s, err := f.az.SubjectsFor(context.Background(), f.org, f.eric)
	if err != nil {
		t.Fatalf("subjects: %v", err)
	}
	return s
}

func (f *fx) auditCount(t *testing.T, action string) int {
	t.Helper()
	var n int
	if err := f.pools.Web.QueryRow(context.Background(), `SELECT count(*) FROM audit_log WHERE org_id=$1 AND action=$2`, f.org, action).Scan(&n); err != nil {
		t.Fatal(err)
	}
	return n
}

// Only an admin changes the list, every add and remove is in the audit log, and a removed entry stays in the history.
func TestOnlyAnAdminChangesTheListAndEveryChangeIsAudited(t *testing.T) {
	f := setup(t)
	ctx := context.Background()
	in := blocklist.Input{Kind: blocklist.Person, Name: "Tom Sisk", Email: "Tom@TS-Controls.com", Reason: "per Eric 2026-12-03"}

	if _, err := f.svc.Add(ctx, f.org, f.nobody, in); !errors.Is(err, blocklist.ErrNotAdmin) {
		t.Fatalf("a person who is not an admin added somebody: %v", err)
	}
	e, err := f.svc.Add(ctx, f.org, f.eric, in)
	if err != nil {
		t.Fatalf("add: %v", err)
	}
	if e.Email != "tom@ts-controls.com" || e.AddedByName != "Eric" || e.Reason != "per Eric 2026-12-03" {
		t.Errorf("entry = %+v", e)
	}
	if _, err := f.svc.Add(ctx, f.org, f.eric, in); !errors.Is(err, blocklist.ErrExists) {
		t.Errorf("the same address twice: %v", err)
	}
	if err := f.svc.Remove(ctx, f.org, f.nobody, e.ID); !errors.Is(err, blocklist.ErrNotAdmin) {
		t.Fatalf("a person who is not an admin removed somebody: %v", err)
	}
	if got := f.auditCount(t, "blocklist.add"); got != 1 {
		t.Errorf("add audit rows = %d, want 1 (the refused ones write none)", got)
	}

	if err := f.svc.Remove(ctx, f.org, f.eric, e.ID); err != nil {
		t.Fatalf("remove: %v", err)
	}
	if err := f.svc.Remove(ctx, f.org, f.eric, e.ID); !errors.Is(err, blocklist.ErrNotFound) {
		t.Errorf("removing twice: %v", err)
	}
	if got := f.auditCount(t, "blocklist.remove"); got != 1 {
		t.Errorf("remove audit rows = %d, want 1", got)
	}
	active, _ := f.svc.Active(ctx, f.org)
	all, _ := f.svc.List(ctx, f.org, true)
	if len(active) != 0 || len(all) != 1 || all[0].RemovedByName != "Eric" || all[0].Active() {
		t.Errorf("active %d, all %+v: a removed entry should leave the lists and stay in the history", len(active), all)
	}
	if err := f.svc.CheckEmails(ctx, f.org, "tom@ts-controls.com"); err != nil {
		t.Errorf("a removed entry still blocks: %v", err)
	}
	// The same address can be blocked again once the old entry is off.
	if _, err := f.svc.Add(ctx, f.org, f.eric, in); err != nil {
		t.Errorf("block again: %v", err)
	}
}

// A contact, company or deal that matches is blocked whether it was there first or made after, and none is dropped.
func TestWhatMatchesIsBlockedOnceAndForLater(t *testing.T) {
	f := setup(t)
	ctx := context.Background()
	sub := f.subj(t)

	before, err := f.crm.CreateContact(ctx, f.org, sub, crm.Contact{Name: "Dana Early", Email: "dana@ts-controls.com"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := f.svc.Add(ctx, f.org, f.eric, blocklist.Input{Kind: blocklist.Company, Name: "TS Controls", Domain: "ts-controls.com", Reason: "per Eric 2026-12-03"}); err != nil {
		t.Fatal(err)
	}
	if _, err := f.svc.Add(ctx, f.org, f.eric, blocklist.Input{Kind: blocklist.Person, Name: "Pat Direct", Email: "pat@gmail.com"}); err != nil {
		t.Fatal(err)
	}

	// Made after the entry, the way an import or a person would: by address, by company, and by a second address.
	after, _ := f.crm.CreateContact(ctx, f.org, sub, crm.Contact{Name: "Sam Late", Email: "sam@mail.ts-controls.com"})
	co, err := f.crm.CreateCompany(ctx, f.org, sub, crm.Company{Name: "TS Controls Inc.", Domain: ""})
	if err != nil {
		t.Fatal(err)
	}
	named, _ := f.crm.CreateContact(ctx, f.org, sub, crm.Contact{Name: "No Address", Email: "", CompanyID: &co.ID})
	second, _ := f.crm.CreateContact(ctx, f.org, sub, crm.Contact{Name: "Pat Two", Email: "pat.work@other.com"})
	if _, err := f.pools.Web.Exec(ctx, `UPDATE contacts SET extra_emails = ARRAY['pat@gmail.com'] WHERE id = $1`, second.ID); err != nil {
		t.Fatal(err)
	}
	clean, _ := f.crm.CreateContact(ctx, f.org, sub, crm.Contact{Name: "Fine Person", Email: "fine@example.org"})

	for name, c := range map[string]*crm.Contact{"before": before, "after": after, "by company name": named, "by extra address": second} {
		e, err := f.svc.ForContact(ctx, f.org, c.ID)
		if err != nil || e == nil {
			t.Errorf("%s: contact %s is not blocked (%v, %v)", name, c.Name, e, err)
		}
	}
	if e, _ := f.svc.ForContact(ctx, f.org, clean.ID); e != nil {
		t.Errorf("an unrelated contact is blocked by %+v", e)
	}
	if e, err := f.svc.ForCompany(ctx, f.org, co.ID); err != nil || e == nil {
		t.Errorf("the company TS Controls Inc. is not blocked by its name: %v %v", e, err)
	}

	deal, err := f.crm.CreateDeal(ctx, f.org, sub, crm.Deal{Name: "Panel retrofit", CompanyID: &co.ID})
	if err != nil {
		t.Fatal(err)
	}
	if e, _ := f.svc.ForDeal(ctx, f.org, deal.ID); e == nil || !strings.Contains(e.Covers(), "TS Controls") {
		t.Errorf("the deal of a blocked company is not blocked: %+v", e)
	}
	other, _ := f.crm.CreateDeal(ctx, f.org, sub, crm.Deal{Name: "Fine deal"})
	if e, _ := f.svc.ForDeal(ctx, f.org, other.ID); e != nil {
		t.Errorf("a deal with nobody blocked on it is blocked by %+v", e)
	}

	// Nothing was dropped: every contact is still there.
	var n int
	if err := f.pools.Web.QueryRow(ctx, `SELECT count(*) FROM contacts WHERE org_id=$1 AND deleted_at IS NULL`, f.org).Scan(&n); err != nil || n != 5 {
		t.Errorf("contacts = %d (%v), want all 5 kept", n, err)
	}
}
