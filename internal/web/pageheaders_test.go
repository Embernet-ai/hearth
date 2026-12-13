package web

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

// A handler that writes its own status and then renders a page has to say first that it is sending page data. The SSO callback
// did not: the interface asked for its data, was handed HTML, took that for a page that would not come as data, and reloaded the
// address, which failed the same way, about thirty times in five seconds.
func TestPageHeadersSayJSONBeforeTheStatusGoesOut(t *testing.T) {
	s := &Server{}
	for _, c := range []struct {
		accept string
		json   bool
	}{{"application/json", true}, {"text/html", false}} {
		r := httptest.NewRequest(http.MethodGet, "/auth/callback", nil)
		r.Header.Set("Accept", c.accept)
		w := httptest.NewRecorder()
		s.pageHeaders(w, r)
		w.WriteHeader(http.StatusUnauthorized)
		got := strings.HasPrefix(w.Header().Get("Content-Type"), "application/json")
		if got != c.json {
			t.Errorf("Accept %q: json content type %v, want %v (%q)", c.accept, got, c.json, w.Header().Get("Content-Type"))
		}
	}
}
