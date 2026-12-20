package web

import (
	"net/http/httptest"
	"strings"
	"testing"
)

// The Notebook page is gone: its old address sends people to the search bar, carrying the question when there was one.
func TestTheOldNotebookAddressOpensTheSearchBar(t *testing.T) {
	s := newServer(t)
	s.Routes()
	for _, c := range []struct{ method, path, body, want string }{
		{"GET", "/notebook", "", "/?search="},
		{"GET", "/notebook?question=torque+check", "", "/?search=torque+check"},
		{"POST", "/notebook", "question=torque+check", "/?search=torque+check"},
	} {
		r := httptest.NewRequest(c.method, c.path, strings.NewReader(c.body))
		if c.body != "" {
			r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		}
		w := httptest.NewRecorder()
		s.authed.ServeHTTP(w, signedIn(r))
		if w.Code != 303 || w.Header().Get("Location") != c.want {
			t.Errorf("%s %s: %d to %q, want 303 to %q", c.method, c.path, w.Code, w.Header().Get("Location"), c.want)
		}
	}
}

// A deployment with no Notebook says so as data, so the search bar shows a sentence instead of an answer box that cannot work.
func TestTheSearchBarAnswerSaysItIsOffWithoutANotebook(t *testing.T) {
	s := newServer(t)
	s.Routes()
	for _, c := range []struct{ method, path string }{{"POST", "/search/ask"}, {"GET", "/search/asked"}} {
		r := httptest.NewRequest(c.method, c.path, strings.NewReader("q=what"))
		r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		w := httptest.NewRecorder()
		s.authed.ServeHTTP(w, signedIn(r))
		if w.Code != 200 || !strings.Contains(w.Body.String(), `"On":false`) {
			t.Errorf("%s %s: %d %s", c.method, c.path, w.Code, w.Body.String())
		}
	}
}
