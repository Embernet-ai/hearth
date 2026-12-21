package crm_test

import (
	"context"
	"errors"
	"testing"

	"github.com/Embernet-ai/hearth/internal/core"
	"github.com/Embernet-ai/hearth/internal/crm"
)

// A company that was archived with a live deal, a person, a site and a follow-up still pointing at it (the Gowan duplicate) is folded by
// an explicit MergeExact: everything live moves to the survivor and the loser stays archived. The Duplicates page's Merge still treats an
// already archived record as a stale page and changes nothing.
func TestAnArchivedCompanyThatStillHoldsRecordsIsFoldedWhenNamed(t *testing.T) {
	f := setup(t)
	f.deskCleanup(t)
	f.salesTeam(t)
	t.Cleanup(func() { _, _ = f.pools.Web.Exec(context.Background(), `DELETE FROM crm_merges WHERE org_id=$1`, f.org) })
	ctx := context.Background()
	alice, bob := f.subj(t, f.alice), f.subj(t, f.bob)
	keep, err := f.svc.CreateCompany(ctx, f.org, alice, crm.Company{Name: "Gowan Milling, LLC", Kind: crm.KindCustomer})
	if err != nil {
		t.Fatal(err)
	}
	dupe, err := f.svc.CreateCompany(ctx, f.org, alice, crm.Company{AllowDuplicate: true, Name: "ZZ DUPLICATE - DELETE ME"})
	if err != nil {
		t.Fatal(err)
	}
	for _, c := range []*crm.Company{keep, dupe} {
		f.svc.Share(ctx, f.org, alice, c.Ref())
	}
	person, _ := f.svc.CreateContact(ctx, f.org, alice, crm.Contact{Name: "At Gowan", Email: "p@gowan.example", CompanyID: &dupe.ID})
	f.svc.Share(ctx, f.org, alice, person.Ref())
	deal, err := f.svc.CreateDeal(ctx, f.org, alice, crm.Deal{Name: "Gowan", CompanyID: &dupe.ID})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := f.svc.SaveSite(ctx, f.org, alice, crm.Site{CompanyID: dupe.ID, Name: "Mill"}); err != nil {
		t.Fatal(err)
	}
	// The duplicate is archived first, the way it was live, with all of that still pointing at it.
	if _, err := f.pools.Web.Exec(ctx, `UPDATE companies SET deleted_at = now() - interval '30 days' WHERE id = $1`, dupe.ID); err != nil {
		t.Fatal(err)
	}
	var archivedAt0 string
	f.pools.Web.QueryRow(ctx, `SELECT deleted_at::text FROM companies WHERE id=$1`, dupe.ID).Scan(&archivedAt0)

	// The page's merge treats it as already done and moves nothing.
	if err := f.svc.Merge(ctx, f.org, bob, core.EntityCompany, keep.ID, []string{dupe.ID}); err != nil {
		t.Fatalf("page merge: %v", err)
	}
	if dd, _ := f.svc.GetDeal(ctx, f.org, bob, deal.ID); dd.CompanyID == nil || *dd.CompanyID != dupe.ID {
		t.Fatalf("the page merge moved the deal to %v, want it untouched", dd.CompanyID)
	}

	res, err := f.svc.MergeExact(ctx, f.org, bob, core.EntityCompany, keep.ID, []string{dupe.ID})
	if err != nil {
		t.Fatalf("exact merge: %v", err)
	}
	if res.Moved["deals"] != 1 || res.Moved["contacts"] != 1 || res.Moved["company_sites"] != 1 || res.Total() < 3 {
		t.Errorf("moved = %v, want the deal, the person and the site", res.Moved)
	}
	if dd, _ := f.svc.GetDeal(ctx, f.org, bob, deal.ID); dd.CompanyID == nil || *dd.CompanyID != keep.ID {
		t.Errorf("the deal is still at %v", dd.CompanyID)
	}
	if ct, _ := f.svc.GetContact(ctx, f.org, bob, person.ID); ct.CompanyID == nil || *ct.CompanyID != keep.ID {
		t.Errorf("the person is still at %v", ct.CompanyID)
	}
	if sites, _ := f.svc.Sites(ctx, f.org, bob, keep.ID); len(sites) != 1 {
		t.Errorf("survivor has %d sites, want the 1 that moved", len(sites))
	}
	// Nothing is hard-deleted and the loser stays archived, with its original archive time.
	var archivedAt1 string
	if err := f.pools.Web.QueryRow(ctx, `SELECT deleted_at::text FROM companies WHERE id=$1`, dupe.ID).Scan(&archivedAt1); err != nil || archivedAt1 != archivedAt0 {
		t.Errorf("loser archived at %q (%v), want it kept archived at %q", archivedAt1, err, archivedAt0)
	}
	// A second run finds nothing left to move.
	again, err := f.svc.MergeExact(ctx, f.org, bob, core.EntityCompany, keep.ID, []string{dupe.ID})
	if err != nil || again.Total() != 0 {
		t.Errorf("second fold = %v (%v), want nothing moved", again.Moved, err)
	}
	// A record that does not exist is still refused.
	if _, err := f.svc.MergeExact(ctx, f.org, bob, core.EntityCompany, keep.ID, []string{"6f1c1d0a-0000-4000-8000-000000000001"}); !errors.Is(err, crm.ErrNotFound) {
		t.Errorf("unknown loser: got %v, want ErrNotFound", err)
	}
}

// The same for a contact archived while it still holds a deal.
func TestAnArchivedContactThatStillHoldsADealIsFoldedWhenNamed(t *testing.T) {
	f := setup(t)
	f.deskCleanup(t)
	f.salesTeam(t)
	t.Cleanup(func() { _, _ = f.pools.Web.Exec(context.Background(), `DELETE FROM crm_merges WHERE org_id=$1`, f.org) })
	ctx := context.Background()
	alice, bob := f.subj(t, f.alice), f.subj(t, f.bob)
	keep, _ := f.svc.CreateContact(ctx, f.org, alice, crm.Contact{Name: "Dana Whitfield", Email: "dana@x.example"})
	dupe, err := f.svc.CreateContact(ctx, f.org, alice, crm.Contact{AllowDuplicate: true, Name: "dana whitfield", Email: "dana.w@x.example"})
	if err != nil {
		t.Fatal(err)
	}
	for _, c := range []*crm.Contact{keep, dupe} {
		f.svc.Share(ctx, f.org, alice, c.Ref())
	}
	deal, _ := f.svc.CreateDeal(ctx, f.org, alice, crm.Deal{Name: "Dana's deal", ContactID: &dupe.ID})
	if _, err := f.pools.Web.Exec(ctx, `UPDATE contacts SET deleted_at = now() WHERE id = $1`, dupe.ID); err != nil {
		t.Fatal(err)
	}
	res, err := f.svc.MergeExact(ctx, f.org, bob, core.EntityContact, keep.ID, []string{dupe.ID})
	if err != nil || res.Moved["deals"] != 1 {
		t.Fatalf("exact merge = %v (%v), want the deal moved", res.Moved, err)
	}
	if dd, _ := f.svc.GetDeal(ctx, f.org, bob, deal.ID); dd.ContactID == nil || *dd.ContactID != keep.ID {
		t.Errorf("the deal is still at %v", dd.ContactID)
	}
}
