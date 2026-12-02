package web

// The Archive page against a real Postgres: it lists what a person could restore, with who removed it and when, restoring
// needs the rights removing needed, and a restored record is back where it was.

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"

	"github.com/Embernet-ai/hearth/internal/audit"
	"github.com/Embernet-ai/hearth/internal/crm"
	"github.com/Embernet-ai/hearth/internal/docs"
	"github.com/Embernet-ai/hearth/internal/realtime"
)

type archiveEnv struct {
	Page struct {
		Flash         string
		ArchiveGroups []ArchiveGroup
	}
}

func (f *deskFx) archive(as string) archiveEnv {
	f.t.Helper()
	w := f.do(as, "GET", "/archive", nil)
	if w.Code != http.StatusOK {
		f.t.Fatalf("GET /archive as %s = %d: %s", as, w.Code, w.Body.String())
	}
	var env archiveEnv
	if err := json.Unmarshal(w.Body.Bytes(), &env); err != nil {
		f.t.Fatal(err)
	}
	return env
}

func (e archiveEnv) item(title, name string) *ArchiveItem {
	for _, g := range e.Page.ArchiveGroups {
		if g.Title != title {
			continue
		}
		for i := range g.Items {
			if g.Items[i].Name == name {
				return &g.Items[i]
			}
		}
	}
	return nil
}

func TestTheArchiveListsWhatWasRemovedAndRestoresIt(t *testing.T) {
	f := newDeskFx(t)
	ctx := context.Background()
	f.srv.audit = audit.New(f.pool)
	f.mux.HandleFunc("GET /archive", f.srv.getArchive)
	f.mux.HandleFunc("POST /archive/restore", f.srv.postArchiveRestore)

	doc, err := f.srv.docs.Create(ctx, f.org, f.subj(f.member), docs.CreateParams{Kind: docs.KindWorkOrder, Title: "Belt swap", Task: &docs.TaskFields{Status: docs.StatusTodo}})
	if err != nil {
		t.Fatal(err)
	}
	if err := f.srv.docs.Delete(ctx, f.org, f.subj(f.member), doc.ID); err != nil {
		t.Fatal(err)
	}
	if err := f.srv.sales.DeleteDeal(ctx, f.org, f.subj(f.member), f.deal); err != nil {
		t.Fatal(err)
	}

	got := f.archive(f.member)
	d := got.item("Deals", "Desk deal")
	w := got.item("Documents and work", "Belt swap")
	if d == nil || w == nil {
		t.Fatalf("the archive does not list the deal and the work order: %+v", got.Page.ArchiveGroups)
	}
	for _, it := range []*ArchiveItem{d, w} {
		if it.By != "Mia" || it.At == "" {
			t.Errorf("%s: archived by %q at %q, want Mia and a time", it.Name, it.By, it.At)
		}
	}
	if w.Label != "Work order" || d.Kind != "deal" || w.Kind != "document" {
		t.Errorf("kinds: %+v %+v", d, w)
	}

	// An outsider is shown nothing of it, and cannot restore it.
	if out := f.archive(f.out); len(out.Page.ArchiveGroups) != 0 {
		t.Errorf("an outsider sees the archive: %+v", out.Page.ArchiveGroups)
	}
	for _, c := range []struct{ kind, id string }{{"deal", f.deal}, {"document", doc.ID}} {
		r := f.do(f.out, "POST", "/archive/restore", url.Values{"kind": {c.kind}, "id": {c.id}})
		if r.Code != http.StatusSeeOther {
			t.Fatalf("restore as an outsider = %d", r.Code)
		}
		if loc, _ := url.Parse(r.Header().Get("Location")); loc.Query().Get("notice") == "Restored." {
			t.Errorf("an outsider restored a %s", c.kind)
		}
	}
	if _, err := f.srv.sales.GetDeal(ctx, f.org, f.subj(f.member), f.deal); err == nil {
		t.Fatal("the outsider's restore brought the deal back")
	}

	// The person with the rights restores both, and each reads again.
	for _, c := range []struct{ kind, id string }{{"deal", f.deal}, {"document", doc.ID}} {
		r := f.do(f.member, "POST", "/archive/restore", url.Values{"kind": {c.kind}, "id": {c.id}})
		if loc, _ := url.Parse(r.Header().Get("Location")); r.Code != http.StatusSeeOther || loc.Path != "/archive" || loc.Query().Get("notice") != "Restored." {
			t.Fatalf("restore %s = %d %s", c.kind, r.Code, r.Header().Get("Location"))
		}
	}
	if _, err := f.srv.sales.GetDeal(ctx, f.org, f.subj(f.member), f.deal); err != nil {
		t.Errorf("a restored deal does not read: %v", err)
	}
	if _, err := f.srv.docs.Get(ctx, f.org, f.subj(f.member), doc.ID); err != nil {
		t.Errorf("a restored work order does not read: %v", err)
	}
	if left := f.archive(f.member); left.item("Deals", "Desk deal") != nil || left.item("Documents and work", "Belt swap") != nil {
		t.Errorf("restored records are still in the archive: %+v", left.Page.ArchiveGroups)
	}
	// Restoring what is not archived, and what is not a kind, are both refused cleanly.
	if r := f.do(f.member, "POST", "/archive/restore", url.Values{"kind": {"deal"}, "id": {f.deal}}); r.Code != http.StatusSeeOther {
		t.Errorf("restoring a deal that is not archived = %d", r.Code)
	}
	if r := f.do(f.member, "POST", "/archive/restore", url.Values{"kind": {"banana"}, "id": {f.deal}}); r.Code != http.StatusNotFound {
		t.Errorf("restoring a kind that does not exist = %d", r.Code)
	}
}

// The New purchase order form asks for a supplier from the same list the assistant's tool uses, and where the order is saved in EmberOps
// (which refuses one with no Supplier) it will not take the form without one.
func TestTheNewPurchaseOrderFormTakesASupplier(t *testing.T) {
	f := newDeskFx(t)
	ctx := context.Background()
	f.srv.hub = realtime.NewHub(f.srv.log)
	f.mux.HandleFunc("GET /documents/new", f.srv.newDocument)
	f.mux.HandleFunc("POST /documents", f.srv.createDocument)
	vendor, err := f.srv.crm.CreateCompany(ctx, f.org, f.subj(f.admin), crm.Company{Name: "Grainger " + f.org[:6], Kind: "vendor"})
	if err != nil {
		t.Fatal(err)
	}
	customer, err := f.srv.crm.CreateCompany(ctx, f.org, f.subj(f.admin), crm.Company{Name: "Buyer " + f.org[:6], Kind: "customer"})
	if err != nil {
		t.Fatal(err)
	}

	w := f.do(f.admin, "GET", "/documents/new?kind=purchase_order", nil)
	var env struct {
		Page struct {
			SupplierRequired bool
			Suppliers        []SupplierChoice
		}
	}
	if err := json.Unmarshal(w.Body.Bytes(), &env); err != nil || w.Code != http.StatusOK {
		t.Fatalf("form = %d %s", w.Code, w.Body.String())
	}
	var names []string
	for _, s := range env.Page.Suppliers {
		names = append(names, s.Name)
	}
	if len(env.Page.Suppliers) == 1 && !env.Page.Suppliers[0].NoTaxID {
		t.Errorf("a company with no tax id is not flagged: EmberOps will not make a supplier of it")
	}
	if !env.Page.SupplierRequired || len(env.Page.Suppliers) != 1 || env.Page.Suppliers[0].ID != vendor.ID {
		t.Errorf("required %v, suppliers %v (want only the vendor, and required on the EmberOps back end)", env.Page.SupplierRequired, names)
	}
	if w := f.do(f.admin, "GET", "/documents/new?kind=task", nil); strings.Contains(w.Body.String(), `"Suppliers":[{`) {
		t.Errorf("a task form lists suppliers")
	}

	post := func(supplier string) *httptest.ResponseRecorder {
		form := url.Values{"kind": {"purchase_order"}, "title": {"Belts"}}
		if supplier != "" {
			form.Set("supplier", supplier)
		}
		return f.do(f.admin, "POST", "/documents", form)
	}
	if w := post(""); w.Code != http.StatusBadRequest {
		t.Errorf("no supplier = %d, want 400", w.Code)
	}
	if w := post(customer.ID); w.Code != http.StatusBadRequest {
		t.Errorf("a customer as the supplier = %d, want 400", w.Code)
	}
	if w := post("00000000-0000-0000-0000-000000000000"); w.Code != http.StatusBadRequest {
		t.Errorf("a company that does not exist = %d, want 400", w.Code)
	}
	w = post(vendor.ID)
	if w.Code != http.StatusSeeOther {
		t.Fatalf("with a supplier = %d: %s", w.Code, w.Body.String())
	}
	id := strings.TrimPrefix(w.Header().Get("Location"), "/documents/")
	if got, err := f.srv.docs.LinkedCompany(ctx, f.org, id); err != nil || got != vendor.ID {
		t.Errorf("the order's supplier is %q (%v), want the vendor", got, err)
	}
}
