package crm_test

// Relationship types on people, and the filter every list shares, against a real Postgres: a person's own types, a filter that also
// reads their company's, deals and follow-ups read through the company and person they are about, the bulk change, the search box,
// and who may change what.

import (
	"context"
	"errors"
	"testing"

	"github.com/Embernet-ai/hearth/internal/core"
	"github.com/Embernet-ai/hearth/internal/crm"
)

func TestRelationshipTypesFilterEveryList(t *testing.T) {
	f := setup(t)
	f.salesCleanup(t)
	f.deskCleanup(t)
	f.salesTeam(t)
	ctx := context.Background()
	alice, bob := f.subj(t, f.alice), f.subj(t, f.bob)

	// The starting list has the six the CRM asks for, and Customer is the word for a client.
	types, err := f.svc.Types(ctx, f.org, false)
	if err != nil {
		t.Fatal(err)
	}
	have := map[string]string{}
	for _, ty := range types {
		have[ty.Key] = ty.Label
	}
	for key, label := range map[string]string{"client": "Customer", "prospect": "Prospect", "vendor": "Vendor", "partner": "Partner", "reseller": "Reseller or channel", "contractor": "Contractor"} {
		if have[key] != label {
			t.Errorf("type %s = %q, want %q (have %v)", key, have[key], label, have)
		}
	}

	vendorCo, _ := f.svc.CreateCompany(ctx, f.org, alice, crm.Company{Name: "Parts Supply Inc", Domain: "parts.example"})
	custCo, _ := f.svc.CreateCompany(ctx, f.org, alice, crm.Company{Name: "Buyer Works", Domain: "buyer.example"})
	if err := f.svc.SetCompanyLabels(ctx, f.org, alice, vendorCo.ID, &[]string{"vendor"}, nil); err != nil {
		t.Fatal(err)
	}
	if err := f.svc.SetCompanyLabels(ctx, f.org, alice, custCo.ID, &[]string{"client"}, nil); err != nil {
		t.Fatal(err)
	}
	vc := vendorCo.ID
	cc := custCo.ID
	atVendor, _ := f.svc.CreateContact(ctx, f.org, alice, crm.Contact{Name: "Vera Vendor", Email: "vera@parts.example", CompanyID: &vc})
	atCust, _ := f.svc.CreateContact(ctx, f.org, alice, crm.Contact{Name: "Carl Customer", Email: "carl@buyer.example", CompanyID: &cc})
	solo, _ := f.svc.CreateContact(ctx, f.org, alice, crm.Contact{Name: "Pat Partner", Email: "pat@free.example"})
	plain, _ := f.svc.CreateContact(ctx, f.org, alice, crm.Contact{Name: "Nobody Typed", Email: "none@free.example"})
	for _, c := range []*crm.Contact{atVendor, atCust, solo, plain} {
		if err := f.svc.Share(ctx, f.org, alice, c.Ref()); err != nil {
			t.Fatal(err)
		}
	}

	// A person carries their own types, any number, from the same list.
	if err := f.svc.SetContactTypes(ctx, f.org, alice, solo.ID, []string{"partner", "reseller"}); err != nil {
		t.Fatal(err)
	}
	own, err := f.svc.ContactTypes(ctx, f.org, alice, solo.ID)
	if err != nil || len(own) != 2 {
		t.Fatalf("own types = %v %v", own, err)
	}
	if err := f.svc.SetContactTypes(ctx, f.org, alice, solo.ID, []string{"not_a_type"}); !errors.Is(err, crm.ErrInvalid) {
		t.Fatalf("an unknown type: %v", err)
	}
	if err := f.svc.SetContactTypes(ctx, f.org, bob, plain.ID, []string{"vendor"}); err != nil {
		t.Fatalf("bob is on the sales team and may type a shared contact: %v", err)
	}
	if err := f.svc.SetContactTypes(ctx, f.org, bob, plain.ID, nil); err != nil {
		t.Fatal(err)
	}

	names := func(rows []*crm.ContactRow) map[string]bool {
		m := map[string]bool{}
		for _, r := range rows {
			m[r.Name] = true
		}
		return m
	}
	list := func(typ string) map[string]bool {
		rows, _, err := f.svc.ContactsPage(ctx, f.org, alice, crm.ListQuery{Type: typ, Limit: 50})
		if err != nil {
			t.Fatalf("contacts type %q: %v", typ, err)
		}
		return names(rows)
	}
	// Contacts: own types, and the company's, and "none".
	if got := list("vendor"); len(got) != 1 || !got["Vera Vendor"] {
		t.Errorf("vendors = %v", got)
	}
	if got := list("client"); len(got) != 1 || !got["Carl Customer"] {
		t.Errorf("customers = %v", got)
	}
	if got := list("reseller"); len(got) != 1 || !got["Pat Partner"] {
		t.Errorf("resellers = %v", got)
	}
	if got := list("none"); len(got) != 1 || !got["Nobody Typed"] {
		t.Errorf("no type = %v", got)
	}
	if got := list(""); len(got) != 4 {
		t.Errorf("all = %v", got)
	}
	// The row says which types are the person's own and which are their company's.
	rows, _, _ := f.svc.ContactsPage(ctx, f.org, alice, crm.ListQuery{Type: "vendor", Limit: 50})
	if len(rows) != 1 || len(rows[0].TypeLabels) != 0 || len(rows[0].CompanyTypeLabels) != 1 || rows[0].CompanyTypeLabels[0] != "Vendor" {
		t.Errorf("badges on the vendor's person = %+v", rows)
	}

	// Search reads a type's label.
	rows, _, _ = f.svc.ContactsPage(ctx, f.org, alice, crm.ListQuery{Search: "reseller", Limit: 50})
	if len(rows) != 1 || rows[0].Name != "Pat Partner" {
		t.Errorf("searching reseller found %d", len(rows))
	}
	cos, _, _ := f.svc.CompaniesPage(ctx, f.org, alice, crm.ListQuery{Search: "vendor", Limit: 50})
	if len(cos) != 1 || cos[0].Name != "Parts Supply Inc" {
		t.Errorf("searching vendor found %d companies", len(cos))
	}

	// Deals and follow-ups read through the company and the person they are about.
	dv, err := f.svc.CreateDeal(ctx, f.org, alice, crm.Deal{Name: "Bracket order", CompanyID: &vc})
	if err != nil {
		t.Fatal(err)
	}
	dc, err := f.svc.CreateDeal(ctx, f.org, alice, crm.Deal{Name: "Line upgrade", CompanyID: &cc})
	if err != nil {
		t.Fatal(err)
	}
	for _, d := range []*crm.Deal{dv, dc} {
		if err := f.svc.Share(ctx, f.org, alice, d.Ref()); err != nil {
			t.Fatal(err)
		}
	}
	deals, total, err := f.svc.Deals(ctx, f.org, alice, crm.ListQuery{Type: "vendor", Limit: 50})
	if err != nil || total != 1 || deals[0].Name != "Bracket order" {
		t.Errorf("vendor deals = %d %v", total, err)
	}
	if _, total, _ = f.svc.Deals(ctx, f.org, alice, crm.ListQuery{Type: "none", Limit: 50}); total != 0 {
		t.Errorf("deals with no type = %d", total)
	}
	if _, err := f.svc.AddFollowup(ctx, f.org, alice, crm.FollowupParams{Title: "Ask for a quote", Target: dv.Ref()}); err != nil {
		t.Fatal(err)
	}
	if _, err := f.svc.AddFollowup(ctx, f.org, alice, crm.FollowupParams{Title: "Call Pat", Target: solo.Ref()}); err != nil {
		t.Fatal(err)
	}
	fus, total, err := f.svc.Followups(ctx, f.org, alice, crm.FollowupQuery{Type: "vendor", Limit: 50})
	if err != nil || total != 1 || fus[0].Title != "Ask for a quote" {
		t.Errorf("vendor follow-ups = %d %v", total, err)
	}
	if _, total, _ = f.svc.Followups(ctx, f.org, alice, crm.FollowupQuery{Type: "partner", Limit: 50}); total != 1 {
		t.Errorf("partner follow-ups = %d", total)
	}

	// The bulk change adds and removes a type on people, and companies, and is refused on deals.
	res, err := f.svc.BulkApply(ctx, f.org, alice, crm.BulkSpec{Type: core.EntityContact, IDs: []string{plain.ID, atCust.ID}, AddType: "vendor"})
	if err != nil || res.Done != 2 {
		t.Fatalf("bulk add: %+v %v", res, err)
	}
	if got := list("vendor"); len(got) != 3 {
		t.Errorf("vendors after the bulk add = %v", got)
	}
	if _, err := f.svc.BulkApply(ctx, f.org, alice, crm.BulkSpec{Type: core.EntityContact, IDs: []string{plain.ID}, RemoveType: "vendor"}); err != nil {
		t.Fatal(err)
	}
	if got := list("vendor"); len(got) != 2 || got["Nobody Typed"] {
		t.Errorf("vendors after the bulk remove = %v", got)
	}
	if _, err := f.svc.BulkApply(ctx, f.org, alice, crm.BulkSpec{Type: core.EntityDeal, IDs: []string{dv.ID}, AddType: "vendor"}); !errors.Is(err, crm.ErrInvalid) {
		t.Errorf("a type on a deal: %v", err)
	}
	if _, err := f.svc.BulkApply(ctx, f.org, alice, crm.BulkSpec{Type: core.EntityCompany, IDs: []string{custCo.ID}, AddType: "vendor"}); err != nil {
		t.Fatal(err)
	}
	if l, _ := f.svc.CompanyLabels(ctx, f.org, alice, custCo.ID); len(l.Types) != 2 {
		t.Errorf("a customer that is also a vendor has %v", l.Keys())
	}

	// The counts behind the chips.
	counts, err := f.svc.TypeCounts(ctx, f.org, alice)
	if err != nil {
		t.Fatal(err)
	}
	for _, c := range counts {
		if c.Type.Key == "vendor" && (c.Companies != 2 || c.Contacts != 2) {
			t.Errorf("vendor counts = %d companies, %d people", c.Companies, c.Contacts)
		}
	}

	// An archived type stays on a person who has it and cannot be added to anyone else.
	for _, ty := range types {
		if ty.Key == "partner" {
			ty.Archived = true
			if _, err := f.svc.SaveType(ctx, f.org, ty); err != nil {
				t.Fatal(err)
			}
		}
	}
	if err := f.svc.SetContactTypes(ctx, f.org, alice, solo.ID, []string{"partner", "reseller"}); err != nil {
		t.Errorf("keeping an archived type: %v", err)
	}
	if err := f.svc.SetContactTypes(ctx, f.org, alice, plain.ID, []string{"partner"}); !errors.Is(err, crm.ErrInvalid) {
		t.Errorf("adding an archived type: %v", err)
	}
}
