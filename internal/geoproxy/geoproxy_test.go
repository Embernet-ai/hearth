package geoproxy

import (
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestGeoPassCopiesTheAnswerAndSaysWhenTheServiceIsDown(t *testing.T) {
	up := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v1/search" || r.URL.Query().Get("q") != "1 main st" {
			t.Errorf("the geo service was asked for %s", r.URL.String())
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"results":[]}`))
	}))
	defer up.Close()
	t.Setenv("HEARTH_GEO_URL", up.URL)
	rec := httptest.NewRecorder()
	Query("/v1/search")(rec, httptest.NewRequest("GET", "/geo/search?q=1+main+st", nil))
	if rec.Code != 200 || rec.Header().Get("Content-Type") != "application/json" || rec.Body.String() != `{"results":[]}` {
		t.Fatalf("the answer was not passed on: %d %q", rec.Code, rec.Body.String())
	}
	up.Close()
	rec = httptest.NewRecorder()
	Query("/v1/search")(rec, httptest.NewRequest("GET", "/geo/search?q=x", nil))
	if rec.Code != http.StatusServiceUnavailable {
		t.Fatalf("a dead geo service should answer 503, got %d", rec.Code)
	}
}
