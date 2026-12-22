package web

import (
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestSiblingCORSOnlyOpensTheNamedSites(t *testing.T) {
	s := &Server{searchOrigins: []string{"https://help.fireballz.ai"}}
	h := s.siblingCORS(func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(http.StatusOK) })
	for origin, want := range map[string]string{"https://help.fireballz.ai": "https://help.fireballz.ai", "https://evil.example": "", "": ""} {
		r := httptest.NewRequest(http.MethodPost, "/search/ask", nil)
		if origin != "" {
			r.Header.Set("Origin", origin)
		}
		w := httptest.NewRecorder()
		h(w, r)
		if got := w.Header().Get("Access-Control-Allow-Origin"); got != want {
			t.Errorf("origin %q got %q, want %q", origin, got, want)
		}
		if want != "" && w.Header().Get("Access-Control-Allow-Credentials") != "true" {
			t.Errorf("origin %q: credentials not allowed", origin)
		}
	}
}
