package auth

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"
)

type okResolver struct{}

func (okResolver) Resolve(ctx context.Context, h string) (string, string, bool, error) {
	return "o", "p", true, nil
}

// A token reaches the calendar but cannot make a calendar feed address or a CalDAV app password, which would outlive it.
func TestBearerCannotMintLongerLivedCredentials(t *testing.T) {
	s := &Service{}
	reached := map[string]bool{}
	next := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { reached[r.URL.Path] = true })
	h := s.BearerLogin(okResolver{}, []string{"/calendar"}, next)
	for _, p := range []string{"/calendar/feed", "/calendar/dav", "/calendar/dav/abc/remove"} {
		req := httptest.NewRequest("POST", p, nil)
		req.Header.Set("Authorization", "Bearer hearth_api_x")
		rr := httptest.NewRecorder()
		h.ServeHTTP(rr, req)
		// no identity was made from the token: the request falls through to the cookie session, which has none
		if !reached[p] {
			t.Fatalf("%s must fall through to the cookie session", p)
		}
	}
}
