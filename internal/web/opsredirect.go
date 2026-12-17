package web

// The plant belongs to EmberOps. On an install that has EmberOps, every old Hearth address for it (the asset tree, assets, work
// orders, maintenance plans, parts, line diagrams, scan and labels, service history) opens the matching EmberOps page, and a work
// order or asset record opens its record there once ops_moves says where it went. An install with no EmberOps has nowhere to send
// the visitor, so it keeps what it has.

import (
	"net/http"
	"net/url"
)

// opsPaths is the EmberOps Desk address for each Hearth plant page.
var opsPaths = map[string]string{
	"/work-orders": "/app/maintenance-work-order",
	"/assets":      "/app/asset",
	"/plant":       "/app/asset-tree",
	"/maintenance": "/app/maintenance-plan",
	"/parts":       "/app/item",
	"/canvas":      "/app/plant-canvas",
	"/scan":        "/app/asset-scan",
}

// opsDoctypeSlug is the Desk route of the doctype a Hearth document kind became.
var opsDoctypeSlug = map[string]string{"Maintenance Work Order": "maintenance-work-order", "Asset": "asset"}

// toOps wraps a plant page: with EmberOps present the visitor is sent to target (computed from the request), otherwise the page runs.
func (s *Server) toOps(target func(r *http.Request) string, h http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if s.kbBase != "" {
			if t := target(r); t != "" {
				http.Redirect(w, r, s.kbBase+t, http.StatusFound)
				return
			}
		}
		h(w, r)
	}
}

func opsFixed(path string) func(*http.Request) string {
	return func(*http.Request) string { return path }
}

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

// opsListRedirect sends a document list filtered to work orders or assets to the EmberOps list.
func (s *Server) opsListRedirect(w http.ResponseWriter, r *http.Request, kind string) bool {
	if s.kbBase == "" {
		return false
	}
	switch kind {
	case "work_order":
		http.Redirect(w, r, s.kbBase+opsPaths["/work-orders"], http.StatusFound)
		return true
	case "asset":
		http.Redirect(w, r, s.kbBase+opsPaths["/assets"], http.StatusFound)
		return true
	}
	return false
}

// opsRedirect sends an old link to a work order or asset that moved to EmberOps to the record it became.
func (s *Server) opsRedirect(w http.ResponseWriter, r *http.Request, docID string) bool {
	if s.kbBase == "" || s.searchDB == nil {
		return false
	}
	var dt, name string
	if err := s.searchDB.QueryRow(r.Context(), `SELECT doctype, name FROM ops_moves WHERE document_id::text = $1`, docID).Scan(&dt, &name); err != nil {
		return false
	}
	slug, ok := opsDoctypeSlug[dt]
	if !ok {
		return false
	}
	http.Redirect(w, r, s.kbBase+"/app/"+slug+"/"+url.PathEscape(name), http.StatusFound)
	return true
}
