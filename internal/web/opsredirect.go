package web

// The plant belongs to EmberOps, on every install. Every old Hearth address for it (the asset tree, assets, work orders, maintenance
// plans, parts, line diagrams, scan and labels, service history) opens the matching EmberOps page where EmberOps is connected, and a
// work order or asset record opens its record there once ops_moves says where it went. Where EmberOps is not connected the address
// answers with a short page saying where plant and maintenance live. Hearth's own rows stay in its tables as the archive.

import (
	"net/http"
	"net/url"
)

// opsPaths is the EmberOps Desk address for each Hearth plant page.
var opsPaths = map[string]string{
	"/work-orders":     "/app/maintenance-work-order",
	"/purchase-orders": "/app/purchase-order",
	"/assets":          "/app/asset",
	"/plant":           "/app/asset-tree",
	"/maintenance":     "/app/maintenance-plan",
	"/parts":           "/app/item",
	"/canvas":          "/app/plant-canvas",
	"/scan":            "/app/asset-scan",
}

// opsDoctypeSlug is the Desk route of the doctype a Hearth document kind became.
var opsDoctypeSlug = map[string]string{"Maintenance Work Order": "maintenance-work-order", "Asset": "asset", "Purchase Order": "purchase-order"}

// emberOpsProduct is where a reader learns about EmberOps when this install is not connected to one.
const emberOpsProduct = "https://embernet.ai/emberops.html"

// movedToOps answers an old plant address: a redirect to the EmberOps page where it is connected, else the page that says where the
// plant went.
func (s *Server) movedToOps(w http.ResponseWriter, r *http.Request, target string) {
	if s.kbBase != "" {
		http.Redirect(w, r, s.opsEntry(target), http.StatusFound)
		return
	}
	w.Header().Set("X-Hearth-Reason", "plant and maintenance live in EmberOps")
	s.pageHeaders(w, r)
	w.WriteHeader(http.StatusGone)
	s.render(w, r, "error", page{Title: "Moved to EmberOps", Status: http.StatusGone,
		Message: "Plant, assets, work orders, maintenance, parts and service history live in EmberOps now. Hearth keeps the people and office work.",
		MovedTo: emberOpsProduct, MovedLabel: "About EmberOps"})
}

// opsEntry is the address that opens an EmberOps page for a person who may not be signed in there yet. EmberOps' own login page asks for a
// click on "Login with Vord"; its sign-in entry (emberops_vord.sso.start) sends a browser with a live Vord session through Vord and on to the
// page, and a person already signed in there straight to it, so the login page is never shown (live 2027-01-01: the old Wiki address and the
// Knowledge base landed on the login page for a staff member who held emberops-admin). path is a path on the EmberOps site.
func (s *Server) opsEntry(path string) string {
	return s.kbBase + "/api/method/emberops_vord.sso.start?redirect_to=" + url.QueryEscape(path)
}

// toOps is the handler of an old plant address.
func (s *Server) toOps(target func(r *http.Request) string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) { s.movedToOps(w, r, target(r)) }
}

func opsFixed(path string) func(*http.Request) string {
	return func(*http.Request) string { return path }
}

// opsMoved is the plant's own EmberOps front page: what a write to a removed plant form lands on.
func opsMoved(*http.Request) string { return "/app/maintenance" }

func opsCanvas(r *http.Request) string {
	if id := r.PathValue("id"); id != "" {
		return "/app/plant-canvas?canvas=" + url.QueryEscape(id)
	}
	return opsPaths["/canvas"]
}

func opsService(r *http.Request) string {
	if sp := r.URL.Query().Get("space"); sp != "" {
		return "/app/service-history?space=" + url.QueryEscape(sp)
	}
	return "/app/service-history"
}

// opsNewPaths is where a new work order, asset or purchase order is made.
var opsNewPaths = map[string]string{"work_order": "/app/maintenance-work-order/new", "asset": "/app/asset/new", "purchase_order": "/app/purchase-order/new"}

// opsNewRedirect sends a Hearth form for a new plant record to EmberOps' own.
func (s *Server) opsNewRedirect(w http.ResponseWriter, r *http.Request, kind string) bool {
	if p, ok := opsNewPaths[kind]; ok {
		s.movedToOps(w, r, p)
		return true
	}
	return false
}

// opsListRedirect sends a document list filtered to work orders or assets to the EmberOps list.
func (s *Server) opsListRedirect(w http.ResponseWriter, r *http.Request, kind string) bool {
	switch kind {
	case "work_order":
		s.movedToOps(w, r, opsPaths["/work-orders"])
		return true
	case "asset":
		s.movedToOps(w, r, opsPaths["/assets"])
		return true
	case "purchase_order":
		s.movedToOps(w, r, opsPaths["/purchase-orders"])
		return true
	}
	return false
}

// opsRedirect sends an old link to a work order or asset that moved to EmberOps to the record it became.
func (s *Server) opsRedirect(w http.ResponseWriter, r *http.Request, docID string) bool {
	if s.searchDB == nil {
		return false
	}
	var kind, dt, name string
	if err := s.searchDB.QueryRow(r.Context(), `SELECT d.kind, COALESCE(m.doctype,''), COALESCE(m.name,'') FROM documents d
		LEFT JOIN ops_moves m ON m.document_id = d.id WHERE d.id::text = $1`, docID).Scan(&kind, &dt, &name); err != nil {
		return false
	}
	if kind != "work_order" && kind != "asset" && kind != "purchase_order" {
		return false
	}
	if slug, ok := opsDoctypeSlug[dt]; ok && s.kbBase != "" {
		http.Redirect(w, r, s.opsEntry("/app/"+slug+"/"+url.PathEscape(name)), http.StatusFound)
		return true
	}
	// Moved but not yet recorded, or no EmberOps here: the record's list there, or the page that says where the plant went.
	list := opsPaths["/work-orders"]
	switch kind {
	case "asset":
		list = opsPaths["/assets"]
	case "purchase_order":
		list = opsPaths["/purchase-orders"]
	}
	s.movedToOps(w, r, list)
	return true
}
