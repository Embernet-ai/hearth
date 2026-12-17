package crmsync_test

// The Customer and Vendor types, brought in from what EmberOps already holds: marked on the company each record belongs to, made
// where there is none, added only (a second run is silent), and checked by a count that reads both sides.

import (
	"strings"
	"testing"
)

func (x *syncFixture) hasType(company, key string) bool {
	var has bool
	_ = x.pools.Web.QueryRow(x.ctx, `SELECT EXISTS (SELECT 1 FROM company_type_links l JOIN company_types t ON t.id=l.type_id
		WHERE l.company_id=$1 AND t.key=$2)`, company, key).Scan(&has)
	return has
}

func TestBackfillMarksWhatEmberOpsHoldsAndOnlyEverAdds(t *testing.T) {
	x := newSyncFixture(t)
	vendor := x.mkCo("Old Supplier Inc", "os.example")              // in Hearth, untyped; EmberOps has it as a Supplier
	buyer := x.mkCo("Old Buyer Co", "ob.example")                   // same, as a Customer
	both := x.mkCo("Both Ways LLC", "bw.example", "client")         // already a customer, also a Supplier in EmberOps
	prospect := x.mkCo("Just A Prospect", "jp.example", "prospect") // not in EmberOps at all: must stay as it is
	x.f.Put("Supplier", map[string]any{"name": "Old Supplier Inc", "disabled": 0})
	x.f.Put("Customer", map[string]any{"name": "Old Buyer Co", "disabled": 0})
	x.f.Put("Supplier", map[string]any{"name": "Both Ways LLC", "disabled": 0})
	x.f.Put("Customer", map[string]any{"name": "Walk In Co", "disabled": 0}) // no Hearth company at all
	x.f.Put("Customer", map[string]any{"name": "Switched Off Co", "disabled": 1})

	// Dry run: says what it would do and does nothing.
	rep, err := x.sync.BackfillTypes(x.ctx, testMaker{x}, false)
	if err != nil || rep.Failed() {
		t.Fatalf("dry run: %v %+v", err, rep.Actions)
	}
	if x.hasType(vendor, "vendor") || x.hasType(buyer, "client") {
		t.Fatal("a dry run changed a company")
	}
	if rep.Count("", "would add type") != 3 || rep.Count("", "would create company") != 1 {
		t.Errorf("dry run found %d to add and %d to make: %+v", rep.Count("", "would add type"), rep.Count("", "would create company"), rep.Actions)
	}
	chk, err := x.sync.VerifyTypes(x.ctx)
	if err != nil || chk.OK() {
		t.Fatalf("verify before: %+v %v", chk, err)
	}

	rep, err = x.sync.BackfillTypes(x.ctx, testMaker{x}, true)
	if err != nil || rep.Failed() {
		t.Fatalf("write: %v %+v", err, rep.Actions)
	}
	if !x.hasType(vendor, "vendor") || !x.hasType(buyer, "client") || !x.hasType(both, "vendor") || !x.hasType(both, "client") {
		t.Errorf("types missing: vendor=%v buyer=%v bothV=%v bothC=%v", x.hasType(vendor, "vendor"), x.hasType(buyer, "client"), x.hasType(both, "vendor"), x.hasType(both, "client"))
	}
	if x.hasType(prospect, "vendor") || x.hasType(prospect, "client") || !x.hasType(prospect, "prospect") {
		t.Error("a company EmberOps does not hold was changed")
	}
	var made int
	_ = x.pools.Web.QueryRow(x.ctx, `SELECT count(*) FROM companies WHERE org_id=$1 AND name IN ('Walk In Co','Switched Off Co')`, x.org).Scan(&made)
	if made != 1 {
		t.Errorf("made %d companies from the Customers with none, want 1 (a disabled one is left)", made)
	}

	// Idempotent: a second run adds nothing, and the check passes and counts.
	rep, err = x.sync.BackfillTypes(x.ctx, testMaker{x}, true)
	if err != nil || rep.Failed() || rep.Count("", "add type")+rep.Count("", "create company") != 0 {
		t.Errorf("a second run did something: %v %+v", err, rep.Actions)
	}
	chk, err = x.sync.VerifyTypes(x.ctx)
	if err != nil || !chk.OK() {
		t.Fatalf("verify after: %+v %v", chk, err)
	}
	if chk.Parties["customer"] != 2 || chk.Parties["supplier"] != 2 || chk.Typed["customer"] != 2 || chk.Typed["supplier"] != 2 {
		t.Errorf("counts = %+v", chk)
	}
}

func TestAVendorSetInHearthBecomesASupplierAndAnEinIsAsked(t *testing.T) {
	x := newSyncFixture(t)
	withEin := x.mkCo("Parts Maker Inc", "pm.example", "vendor")
	noEin := x.mkCo("No Tax Id Inc", "nt.example", "vendor")
	x.exec(`UPDATE companies SET tax_id='12-3456789' WHERE id=$1`, withEin)
	rep, err := x.sync.Run(x.ctx, opts())
	if err != nil || rep.Failed() {
		t.Fatalf("run: %v %+v", err, rep.Actions)
	}
	if s := byHearth(t, x, "Supplier", withEin); s["us_ein"] != "12-3456789" {
		t.Errorf("Supplier = %v", s)
	}
	var asked bool
	for _, a := range rep.Actions {
		if a.ID == noEin && strings.Contains(a.Verb, "EIN") {
			asked = true
		}
	}
	if !asked {
		t.Errorf("a vendor with no tax id was not reported as needing one: %+v", rep.Actions)
	}
}
