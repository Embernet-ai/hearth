package web

import (
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestLeadingSlashesCollapseWithA308AndKeepTheQuery(t *testing.T) {
	h := CollapseLeadingSlashes(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(204) }))
	for _, c := range []struct{ in, want string }{{"//", "/"}, {"///x", "/x"}, {"//tasks?a=1&b=2", "/tasks?a=1&b=2"}} {
		w := httptest.NewRecorder()
		r := httptest.NewRequest(http.MethodGet, "/", nil)
		r.URL.Path = c.in
		r.URL.RawQuery = ""
		if i := indexQ(c.in); i >= 0 {
			r.URL.Path, r.URL.RawQuery = c.in[:i], c.in[i+1:]
		}
		h.ServeHTTP(w, r)
		if w.Code != 308 || w.Header().Get("Location") != c.want {
			t.Errorf("%s: %d %q, want 308 %q", c.in, w.Code, w.Header().Get("Location"), c.want)
		}
	}
	w := httptest.NewRecorder()
	h.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/tasks", nil))
	if w.Code != 204 {
		t.Errorf("a clean path must pass through, got %d", w.Code)
	}
}

func indexQ(s string) int {
	for i := range s {
		if s[i] == '?' {
			return i
		}
	}
	return -1
}

func TestMovedFromNextNeverSendsToAProtocolRelativeAddress(t *testing.T) {
	w := get(http.HandlerFunc(movedFromNext), http.MethodGet, "/next//evil.example/x")
	if loc := w.Header().Get("Location"); len(loc) > 1 && loc[:2] == "//" {
		t.Errorf("redirect to %q", loc)
	}
}
