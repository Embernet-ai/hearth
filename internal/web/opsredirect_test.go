package web

import (
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestPlantAddressesOpenEmberOpsWhereItIs(t *testing.T) {
	cases := []struct {
		name   string
		target func(*http.Request) string
		url    string
		want   string
	}{
		{"plant", opsFixed(opsPaths["/plant"]), "/plant", "https://ops.example/app/asset-tree"},
		{"parts", opsFixed(opsPaths["/parts"]), "/parts", "https://ops.example/app/item"},
		{"scan", opsFixed(opsPaths["/scan"]), "/scan?code=CV-003", "https://ops.example/app/asset-scan"},
		{"service history keeps the customer", opsService, "/reports/service?space=abc-1", "https://ops.example/app/service-history?space=abc-1"},
		{"service history alone", opsService, "/reports/service", "https://ops.example/app/service-history"},
		{"canvas list", opsCanvas, "/canvas", "https://ops.example/app/plant-canvas"},
	}
	for _, c := range cases {
		s := &Server{kbBase: "https://ops.example"}
		rec := httptest.NewRecorder()
		s.toOps(c.target)(rec, httptest.NewRequest("GET", c.url, nil))
		if rec.Code != http.StatusFound || rec.Header().Get("Location") != c.want {
			t.Errorf("%s: got %d %q, want 302 %q", c.name, rec.Code, rec.Header().Get("Location"), c.want)
		}
	}
	// A write to a removed plant form lands on the Maintenance workspace.
	s := &Server{kbBase: "https://ops.example"}
	rec := httptest.NewRecorder()
	s.toOps(opsMoved)(rec, httptest.NewRequest("POST", "/parts", nil))
	if rec.Header().Get("Location") != "https://ops.example/app/maintenance" {
		t.Errorf("a plant write went to %q", rec.Header().Get("Location"))
	}
	// The list of a moved kind redirects, the list of anything else does not.
	rec = httptest.NewRecorder()
	if !s.opsListRedirect(rec, httptest.NewRequest("GET", "/documents?kind=work_order", nil), "work_order") || rec.Header().Get("Location") != "https://ops.example/app/maintenance-work-order" {
		t.Errorf("work order list: %q", rec.Header().Get("Location"))
	}
	if s.opsListRedirect(httptest.NewRecorder(), httptest.NewRequest("GET", "/tasks", nil), "task") {
		t.Error("tasks stay in Hearth")
	}
}

func TestNewPlantRecordsAndPurchaseOrdersOpenEmberOps(t *testing.T) {
	s := &Server{kbBase: "https://ops.example"}
	for kind, want := range map[string]string{
		"work_order": "https://ops.example/app/maintenance-work-order/new", "asset": "https://ops.example/app/asset/new",
		"purchase_order": "https://ops.example/app/purchase-order/new"} {
		rec := httptest.NewRecorder()
		if !s.opsNewRedirect(rec, httptest.NewRequest("GET", "/documents/new?kind="+kind, nil), kind) || rec.Header().Get("Location") != want {
			t.Errorf("%s: %q, want %q", kind, rec.Header().Get("Location"), want)
		}
	}
	if s.opsNewRedirect(httptest.NewRecorder(), httptest.NewRequest("GET", "/documents/new?kind=task", nil), "task") {
		t.Error("a task form stays in Hearth")
	}
	rec := httptest.NewRecorder()
	if !s.opsListRedirect(rec, httptest.NewRequest("GET", "/purchase-orders", nil), "purchase_order") || rec.Header().Get("Location") != "https://ops.example/app/purchase-order" {
		t.Errorf("purchase order list: %q", rec.Header().Get("Location"))
	}
}
