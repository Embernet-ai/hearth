package api_test

// The editors take the API token: a desktop client sends it as a bearer on /write, /sheets, /slides and /collab and acts as the
// token's owner, with the same permission subjects a cookie session would get.

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/Embernet-ai/hearth/internal/api"
	"github.com/Embernet-ai/hearth/internal/auth"
)

func TestTheEditorsTakeABearerToken(t *testing.T) {
	f := setup(t)
	read := f.token(t, f.alice, api.ScopeRead)
	write := f.token(t, f.alice, api.ScopeWrite)

	var seen *auth.Identity
	inner := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		seen = auth.From(r.Context())
		w.WriteHeader(http.StatusNoContent)
	})
	h := auth.New(f.pools.Web, f.az, false).BearerLogin(f.svc, []string{"/write/", "/collab/"}, inner)

	do := func(method, path, token string) int {
		seen = nil
		r := httptest.NewRequest(method, path, nil)
		if token != "" {
			r.Header.Set("Authorization", "Bearer "+token)
		}
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		return w.Code
	}

	if c := do("GET", "/write/x", read); c != http.StatusNoContent || seen == nil || seen.PrincipalID != f.alice || seen.OrgID != f.org || seen.DisplayName != "Alice" || len(seen.Subjects) == 0 {
		t.Errorf("a read token on an editor path: %d, identity %+v", c, seen)
	}
	if c := do("POST", "/collab/x/ops", read); c != http.StatusForbidden || seen != nil {
		t.Errorf("a read token posting: %d, want 403 and nothing behind it", c)
	}
	if c := do("POST", "/collab/x/ops", write); c != http.StatusNoContent || seen == nil || seen.PrincipalID != f.alice {
		t.Errorf("a write token posting: %d", c)
	}
	if c := do("GET", "/write/x", "not-a-token"); c != http.StatusUnauthorized || seen != nil {
		t.Errorf("a bad token: %d, want 401", c)
	}
	if c := do("GET", "/inbox", read); c != http.StatusNoContent || seen != nil {
		t.Errorf("a bearer on another path must pass through unsigned: %d, identity %+v", c, seen)
	}
	if c := do("GET", "/write/x", ""); c != http.StatusNoContent || seen != nil {
		t.Errorf("no header goes on to the cookie chain: %d", c)
	}
}

// Halyard reads the person's time zone with its API token and reports its computer's zone once: a read token reads it, a write token
// writes it, and a read token that tries to write is refused before the handler.
func TestTheTimeZoneTakesABearerToken(t *testing.T) {
	f := setup(t)
	read := f.token(t, f.alice, api.ScopeRead)
	write := f.token(t, f.alice, api.ScopeWrite)
	var seen *auth.Identity
	inner := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		seen = auth.From(r.Context())
		w.WriteHeader(http.StatusOK)
	})
	h := auth.New(f.pools.Web, f.az, false).BearerLogin(f.svc, []string{"/app/zone", "/settings/timezone"}, inner)
	do := func(method, path, token string) int {
		seen = nil
		r := httptest.NewRequest(method, path, nil)
		r.Header.Set("Authorization", "Bearer "+token)
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		return w.Code
	}
	for _, path := range []string{"/app/zone", "/settings/timezone"} {
		if c := do("GET", path, read); c != http.StatusOK || seen == nil || seen.PrincipalID != f.alice {
			t.Errorf("GET %s with a read token: %d, identity %+v", path, c, seen)
		}
		if c := do("POST", path, read); c != http.StatusForbidden || seen != nil {
			t.Errorf("POST %s with a read token: %d, want 403 and nothing behind it", path, c)
		}
		if c := do("POST", path, write); c != http.StatusOK || seen == nil || seen.PrincipalID != f.alice {
			t.Errorf("POST %s with a write token: %d", path, c)
		}
	}
}
