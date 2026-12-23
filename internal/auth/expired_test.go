package auth

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"testing"

	"github.com/Embernet-ai/hearth/internal/emberops"
)

// failing is a handler that makes an EmberOPS call that cannot get a token and
// then answers with the given status, as a page handler does.
func failing(tokenErr error, status int) (http.Handler, func(*emberops.AuthWatch)) {
	var watch *emberops.AuthWatch
	h := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if tokenErr != nil {
			c := emberops.New(emberops.Config{BaseURL: &url.URL{Scheme: "http", Host: "127.0.0.1:1"}})
			_, _ = c.Get(r.Context(), "Task", "x")
		}
		http.Error(w, "could not load", status)
	})
	return h, func(w *emberops.AuthWatch) { watch = w; _ = watch }
}

type badSource struct{ err error }

func (b badSource) Token(context.Context) (string, error) { return "", b.err }

func serve(t *testing.T, tokenErr error, status int, req *http.Request) *httptest.ResponseRecorder {
	t.Helper()
	s := &Service{}
	h, _ := failing(tokenErr, status)
	rec := httptest.NewRecorder()
	ctx := req.Context()
	if tokenErr != nil {
		ctx = emberops.WithUser(ctx, badSource{tokenErr})
	}
	ctx, watch := emberops.WithAuthWatch(ctx)
	req = req.WithContext(ctx)
	h.ServeHTTP(&expiryWriter{ResponseWriter: rec, s: s, r: req, watch: watch}, req)
	return rec
}

func TestExpiredSessionRedirectsToLoginKeepingTheReturnURL(t *testing.T) {
	for _, e := range []error{ErrTokenExpired, ErrNoUserToken, fmt.Errorf("wrapped: %w", ErrTokenExpired)} {
		rec := serve(t, e, 500, httptest.NewRequest("GET", "/tasks?status=open", nil))
		if rec.Code != http.StatusSeeOther {
			t.Fatalf("%v: status %d, want 303", e, rec.Code)
		}
		if got := rec.Header().Get("Location"); got != "/login?next=%2Ftasks%3Fstatus%3Dopen" {
			t.Fatalf("%v: Location %q", e, got)
		}
		if rec.Body.Len() != 0 {
			t.Fatalf("the failed page leaked: %q", rec.Body.String())
		}
	}
}

func TestExpiredSessionAnswersJSONAPIWith401(t *testing.T) {
	rec := serve(t, ErrTokenExpired, 500, httptest.NewRequest("GET", "/api/v1/documents", nil))
	if rec.Code != http.StatusUnauthorized || rec.Header().Get("Content-Type") != "application/json" {
		t.Fatalf("got %d %q", rec.Code, rec.Header().Get("Content-Type"))
	}
}

// The interface fetches every page with Accept: application/json. A 401 with a JSON body was drawn as if it were the
// page, so a person whose Vord session had ended got a broken report and no way back. A page fetch is sent to sign-in
// with the page it wanted, as a browser is.
func TestExpiredSessionOnAPageFetchGoesToSignInAndBack(t *testing.T) {
	req := httptest.NewRequest("GET", "/reports/time?format=xlsx&from=2026-11-01", nil)
	req.Header.Set("Accept", "application/json")
	rec := serve(t, ErrTokenExpired, 401, req)
	if rec.Code != http.StatusSeeOther {
		t.Fatalf("status %d, want 303", rec.Code)
	}
	if got := rec.Header().Get("Location"); got != "/login?next=%2Freports%2Ftime%3Fformat%3Dxlsx%26from%3D2026-11-01" {
		t.Fatalf("Location %q", got)
	}
	if rec.Body.Len() != 0 {
		t.Fatalf("a body was sent: %q", rec.Body.String())
	}
}

func TestOtherFailuresAreLeftAlone(t *testing.T) {
	rec := serve(t, errors.New("vord is down"), 500, httptest.NewRequest("GET", "/tasks", nil))
	if rec.Code != 500 || rec.Body.Len() == 0 {
		t.Fatalf("an unrelated failure was rewritten: %d", rec.Code)
	}
	rec = serve(t, nil, 404, httptest.NewRequest("GET", "/nope", nil))
	if rec.Code != 404 {
		t.Fatalf("got %d", rec.Code)
	}
}

func TestPostIsNotReturnedTo(t *testing.T) {
	rec := serve(t, ErrTokenExpired, 500, httptest.NewRequest("POST", "/tasks", nil))
	if got := rec.Header().Get("Location"); got != "/login" {
		t.Fatalf("Location %q, want a bare /login for a POST", got)
	}
}

// Found live 2026-12-03: Patrick's Vord session had ended, every EmberOPS read behind his home page failed, the handler swallowed
// the errors and answered 200, and he saw an empty page with nothing he follows. A 200 on top of an ended Vord session goes to
// sign-in with the page he wanted, and the session is ended.
func TestAPageThatAnswers200OnADeadVordSessionGoesToSignIn(t *testing.T) {
	rec := serve(t, ErrTokenExpired, 200, httptest.NewRequest("GET", "/", nil))
	if rec.Code != http.StatusSeeOther || rec.Header().Get("Location") != "/login?next=%2F" {
		t.Fatalf("got %d %q, want 303 to /login", rec.Code, rec.Header().Get("Location"))
	}
	if rec.Body.Len() != 0 {
		t.Fatalf("the empty page leaked: %q", rec.Body.String())
	}
}

// A session that never had a Vord token (the in-dashboard sign-in, a local password) is not an ended one, and a write is never
// replaced: neither is sent to sign-in on a 200.
func TestA200IsLeftAloneWithNoVordTokenOrOnAWrite(t *testing.T) {
	if rec := serve(t, ErrNoUserToken, 200, httptest.NewRequest("GET", "/", nil)); rec.Code != http.StatusOK {
		t.Fatalf("no Vord token: got %d, want 200", rec.Code)
	}
	if rec := serve(t, ErrTokenExpired, 200, httptest.NewRequest("POST", "/tasks", nil)); rec.Code != http.StatusOK {
		t.Fatalf("a POST: got %d, want 200", rec.Code)
	}
}

// wrapOnly is a middleware writer: it unwraps to the real one and has no Flush of its own, as the access log and metrics writers do.
type wrapOnly struct{ http.ResponseWriter }

func (w wrapOnly) Unwrap() http.ResponseWriter { return w.ResponseWriter }

// An event stream behind the expiry writer must still reach the client at once: a flush goes down the wrapped writers to the real one.
func TestFlushReachesTheClientThroughWrappedWriters(t *testing.T) {
	rec := httptest.NewRecorder()
	req := httptest.NewRequest("GET", "/events", nil)
	ctx, watch := emberops.WithAuthWatch(req.Context())
	e := &expiryWriter{ResponseWriter: wrapOnly{rec}, s: &Service{}, r: req.WithContext(ctx), watch: watch}
	_, _ = e.Write([]byte("event: message\n\n"))
	if err := http.NewResponseController(e).Flush(); err != nil {
		t.Fatalf("flush: %v", err)
	}
	if !rec.Flushed {
		t.Fatal("the flush never reached the real writer, so a live event would sit in the buffer")
	}
}

// Found live 2026-12-23: a closed proof document's page kept calling presence every 4 seconds with no session. The redirect to
// the sign-in page was followed by fetch and read as a page, so nothing ever told the person or stopped the calls.
func TestLiveEditingCallsAnswer401NotARedirect(t *testing.T) {
	next := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { t.Fatal("reached the handler with no session") })
	for _, p := range []string{"/collab/abc/presence", "/collab/abc/open", "/collab/abc/ops?since=3"} {
		rec := httptest.NewRecorder()
		Require(next).ServeHTTP(rec, httptest.NewRequest("POST", p, nil))
		if rec.Code != http.StatusUnauthorized {
			t.Fatalf("%s: status %d, want 401", p, rec.Code)
		}
		if rec.Header().Get("Location") != "" || rec.Header().Get("Content-Type") != "application/json" {
			t.Fatalf("%s: headers %v", p, rec.Header())
		}
	}
	rec := httptest.NewRecorder()
	Require(next).ServeHTTP(rec, httptest.NewRequest("GET", "/tasks", nil))
	if rec.Code != http.StatusSeeOther {
		t.Fatalf("a page still redirects: %d", rec.Code)
	}
}

func TestEndedVordSessionOnALiveEditingCallAnswers401(t *testing.T) {
	rec := serve(t, ErrTokenExpired, 500, httptest.NewRequest("POST", "/collab/abc/presence", nil))
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("status %d, want 401", rec.Code)
	}
}
