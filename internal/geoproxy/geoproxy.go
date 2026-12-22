// Package geoproxy sends map requests from Hearth to the EmberNet geo service in the cluster (Embernet-ai/geo): Protomaps
// tiles, Noto Sans label fonts, Photon address search and time zone lookup. Browsers reach it through /geo/... and the phone
// through /v1/geo/..., so neither ever calls an outside map server and the map works over Flux and offline. The service is
// found at HEARTH_GEO_URL, which is http://geo.geo.svc in the cluster. Without one the routes answer 503 and the location form
// keeps its typed coordinates.
package geoproxy

import (
	"io"
	"net/http"
	"os"
	"strings"
	"time"
)

var client = &http.Client{Timeout: 12 * time.Second}

// URL is where the geo service is.
func URL() string {
	if v := strings.TrimSpace(os.Getenv("HEARTH_GEO_URL")); v != "" {
		return strings.TrimRight(v, "/")
	}
	return "http://geo.geo.svc"
}

// Pass sends a GET to the geo service and copies the answer back.
func Pass(w http.ResponseWriter, r *http.Request, path string) {
	req, err := http.NewRequestWithContext(r.Context(), http.MethodGet, URL()+path, nil)
	if err != nil {
		http.Error(w, "the map is not available", http.StatusServiceUnavailable)
		return
	}
	resp, err := client.Do(req)
	if err != nil {
		http.Error(w, "the map is not available", http.StatusServiceUnavailable)
		return
	}
	defer resp.Body.Close()
	for _, h := range []string{"Content-Type", "Content-Encoding", "Cache-Control"} {
		if v := resp.Header.Get(h); v != "" {
			w.Header().Set(h, v)
		}
	}
	w.WriteHeader(resp.StatusCode)
	_, _ = io.Copy(w, io.LimitReader(resp.Body, 32<<20))
}

// Tile, Glyphs and Query are the handlers both surfaces mount.
func Tile(w http.ResponseWriter, r *http.Request) {
	Pass(w, r, "/v1/tiles/"+r.PathValue("z")+"/"+r.PathValue("x")+"/"+r.PathValue("file"))
}

func Glyphs(w http.ResponseWriter, r *http.Request) {
	Pass(w, r, "/v1/glyphs/"+r.PathValue("stack")+"/"+r.PathValue("file"))
}

func Query(path string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) { Pass(w, r, path+"?"+r.URL.RawQuery) }
}
