package main

// A purchase order made through the stores the live server uses (real Postgres under the EmberOps stores, against a fake Frappe that
// refuses an order with no Supplier as the live site does): without a supplier it is refused and leaves nothing behind, with one it is
// saved with that Supplier.

import (
	"context"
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
