package main

// A purchase order made through the stores the live server uses (real Postgres under the EmberOps stores, against a fake Frappe that
// refuses an order with no Supplier as the live site does): without a supplier it is refused and leaves nothing behind, with one it is
// saved with that Supplier.

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/google/uuid"

	"github.com/Embernet-ai/hearth/internal/crm"
	"github.com/Embernet-ai/hearth/internal/docs"
)

func TestAPurchaseOrderIsSavedInEmberOpsWithItsSupplier(t *testing.T) {
	fx := newRemoveFx(t)
	ctx := context.Background()
	fx.f.RejectNew = func(doctype string, vals map[string]any) string {
		if doctype == "Purchase Order" && (vals["supplier"] == nil || vals["supplier"] == "") {
			return "MandatoryError: Error: Value missing for Purchase Order: Supplier"
		}
		return ""
	}
	co, err := crm.New(fx.db, fx.az).CreateCompany(ctx, fx.org, fx.actor, crm.Company{Name: "Grainger " + uuid.NewString()[:6], Kind: "vendor"})
	if err != nil {
		t.Fatal(err)
	}
	// The Supplier the CRM sync made for it, which EmberOps resolves the order's supplier to.
	fx.f.Put("Supplier", map[string]any{"name": "SUP-1", "hearth_id": co.ID, "supplier_name": co.Name})

	if _, err := fx.set.Docs.Create(ctx, fx.org, fx.actor, docs.CreateParams{Kind: docs.KindPurchaseOrder, Title: "Belts without a supplier"}); err == nil || !strings.Contains(err.Error(), "Supplier") {
		t.Fatalf("an order with no supplier: %v", err)
	}
	if n := len(fx.f.All("Purchase Order")); n != 0 {
		t.Fatalf("a refused order left %d in EmberOps", n)
	}

	d, err := fx.set.Docs.Create(ctx, fx.org, fx.actor, docs.CreateParams{Kind: docs.KindPurchaseOrder, Title: "Belts with a supplier", SupplierID: co.ID})
	if err != nil {
		t.Fatalf("an order with a supplier: %v", err)
	}
	rows := fx.f.All("Purchase Order")
	if len(rows) != 1 || rows[0]["supplier"] != "SUP-1" {
		t.Fatalf("the order in EmberOps: %v", rows)
	}
	// And a later save of it (a title change) keeps the supplier, read from the link.
	title := "Belts, renamed"
	if _, err := fx.set.Docs.Update(ctx, fx.org, fx.actor, d.ID, docs.UpdateParams{Title: &title, ExpectedVersion: d.Version}); err != nil {
		t.Fatal(err)
	}
	if rows := fx.f.All("Purchase Order"); len(rows) != 1 || rows[0]["supplier"] != "SUP-1" {
		t.Fatalf("after an update: %v", rows)
	}
	// A supplier that does not exist is refused before anything is made.
	if _, err := fx.set.Docs.Create(ctx, fx.org, fx.actor, docs.CreateParams{Kind: docs.KindPurchaseOrder, Title: "x", SupplierID: uuid.NewString()}); err == nil {
		t.Fatal("an order for a company that does not exist was made")
	}
}

// A supplier the person picks must save. EmberOps's US compliance pack will not make a Supplier without a tax id, so a company with one
// gets its Supplier made when the order is saved (the CRM sync may not have reached it, or it has no supplier type yet), and one without
// is refused before anything is written, saying what to do.
func TestAPurchaseOrderMakesItsSupplierOnDemandAndRefusesACompanyWithNoTaxID(t *testing.T) {
	fx := newRemoveFx(t)
	ctx := context.Background()
	fx.f.RejectNew = func(doctype string, vals map[string]any) string {
		switch doctype {
		case "Purchase Order":
			if vals["supplier"] == nil || vals["supplier"] == "" {
				return "MandatoryError: Error: Value missing for Purchase Order: Supplier"
			}
		case "Supplier":
			if vals["us_ein"] == nil || vals["us_ein"] == "" {
				return "Compliance pack USPack requires the following fields on Supplier: us_ein"
			}
		}
		return ""
	}
	svc := crm.New(fx.db, fx.az)
	withEIN, err := svc.CreateCompany(ctx, fx.org, fx.actor, crm.Company{Name: "Motion " + uuid.NewString()[:6], Kind: "vendor"})
	if err != nil {
		t.Fatal(err)
	}
	noEIN, err := svc.CreateCompany(ctx, fx.org, fx.actor, crm.Company{Name: "Bolt Barn " + uuid.NewString()[:6], Kind: "vendor"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := fx.db.Exec(ctx, `UPDATE companies SET tax_id='12-3456789' WHERE id=$1`, withEIN.ID); err != nil {
		t.Fatal(err)
	}

	// Neither has a Supplier in EmberOps. The one with no tax id is refused, with what to do, and nothing is left anywhere.
	_, err = fx.set.Docs.Create(ctx, fx.org, fx.actor, docs.CreateParams{Kind: docs.KindPurchaseOrder, Title: "Bolts", SupplierID: noEIN.ID})
	if !errors.Is(err, docs.ErrSupplier) || !strings.Contains(err.Error(), "no tax ID") || !strings.Contains(err.Error(), noEIN.Name) {
		t.Fatalf("a supplier with no tax id: %v", err)
	}
	if n := len(fx.f.All("Supplier")) + len(fx.f.All("Purchase Order")); n != 0 {
		t.Fatalf("a refused order left %d records in EmberOps", n)
	}

	// The one with a tax id: its Supplier is made, with the tax id and as the Hearth company's own, and the order is saved against it.
	if _, err := fx.set.Docs.Create(ctx, fx.org, fx.actor, docs.CreateParams{Kind: docs.KindPurchaseOrder, Title: "Belts", SupplierID: withEIN.ID}); err != nil {
		t.Fatalf("a supplier with a tax id: %v", err)
	}
	sups := fx.f.All("Supplier")
	if len(sups) != 1 || sups[0]["us_ein"] != "12-3456789" || sups[0]["hearth_id"] != strings.ToLower(withEIN.ID) {
		t.Fatalf("the Supplier made on demand: %v", sups)
	}
	pos := fx.f.All("Purchase Order")
	if len(pos) != 1 || pos[0]["supplier"] != sups[0]["name"] {
		t.Fatalf("the order is not against that Supplier: %v (supplier %v)", pos, sups[0]["name"])
	}
	// A second order for the same company reuses the Supplier.
	if _, err := fx.set.Docs.Create(ctx, fx.org, fx.actor, docs.CreateParams{Kind: docs.KindPurchaseOrder, Title: "More belts", SupplierID: withEIN.ID}); err != nil {
		t.Fatal(err)
	}
	if n := len(fx.f.All("Supplier")); n != 1 {
		t.Fatalf("a second order made another Supplier: %d", n)
	}
}
