package auth

import (
	"errors"
	"net/http"
	"net/url"
	"strings"

	"github.com/Embernet-ai/hearth/internal/emberops"
)

// With the EmberOPS back end a request can fail because the Vord session
// behind the Hearth session has ended (ErrTokenExpired), or because the Hearth
// session never had a Vord token (ErrNoUserToken). Handlers turn every error
// into a status code, so the cause is gone by the time the response is
// written. expiryWriter watches for the failure and, when the handler is about
// to answer with an error status, replaces that answer: a browser is sent to
// /login with the page it wanted as ?next=, an HTMX request is told to
// redirect, and the JSON API answers 401. The Hearth session is ended as well,
// otherwise /login would see a signed-in person and send them straight back.
type expiryWriter struct {
	http.ResponseWriter
	s     *Service
	r     *http.Request
	watch *emberops.AuthWatch
	took  bool // the answer was replaced
	sent  bool
}

func (e *expiryWriter) expired() bool {
	err := e.watch.Err()
	return errors.Is(err, ErrTokenExpired) || errors.Is(err, ErrNoUserToken)
}

// ended is the one failure that makes a 200 page a lie: the Vord session behind this Hearth session is over, so everything
// EmberOPS holds (home, follows, calendar, hours, documents) read as empty while the page still answered 200. A session that
// never had a Vord token (ErrNoUserToken: the in-dashboard sign-in, a local password) is not this, and keeps its pages.
func (e *expiryWriter) ended() bool {
	return errors.Is(e.watch.Err(), ErrTokenExpired) && (e.r.Method == http.MethodGet || e.r.Method == http.MethodHead)
}

func (e *expiryWriter) WriteHeader(code int) {
	if e.sent {
		return
	}
	e.sent = true
	// A page a person reads that answered 200 on top of a dead Vord session is sent to sign in as well, never shown empty
	// (found live 2026-12-03: Patrick's home page, follows and calendar all rendered blank with a 200).
	if (code >= 400 && e.expired()) || (code >= 200 && code < 300 && e.ended()) {
		e.took = true
		e.replace()
		return
	}
	e.ResponseWriter.WriteHeader(code)
}

func (e *expiryWriter) Write(b []byte) (int, error) {
	if !e.sent {
		e.WriteHeader(http.StatusOK)
	}
	if e.took {
		return len(b), nil
	}
	return e.ResponseWriter.Write(b)
}

// Flush goes through http.ResponseController, which walks the Unwrap chain. A direct http.Flusher assertion on the writer underneath
// fails when the access log or the metrics middleware wraps it, and then every flush was silently dropped: the event stream sat in
// the buffer and a message reached the other person only when the buffer filled or the request ended (found live 2026-12-21, chat lag).
func (e *expiryWriter) Flush() { _ = e.FlushError() }

func (e *expiryWriter) FlushError() error {
	if e.took {
		return nil
	}
	return http.NewResponseController(e.ResponseWriter).Flush()
}

func (e *expiryWriter) Unwrap() http.ResponseWriter { return e.ResponseWriter }

func (e *expiryWriter) replace() {
	h := e.ResponseWriter.Header()
	for k := range h {
		if strings.EqualFold(k, "Set-Cookie") {
			continue
		}
		h.Del(k)
	}
	_ = e.s.Destroy(e.r.Context(), e.ResponseWriter, e.r)
	to := "/login"
	if next := returnTo(e.r); next != "" {
		to += "?next=" + url.QueryEscape(next)
	}
	switch {
	case machinePath(e.r.URL.Path):
		h.Set("Content-Type", "application/json")
		e.ResponseWriter.WriteHeader(http.StatusUnauthorized)
		_, _ = e.ResponseWriter.Write([]byte(`{"error":"your sign-in has ended; sign in again"}` + "\n"))
	default:
		h.Set("Location", to)
		e.ResponseWriter.WriteHeader(http.StatusSeeOther)
	}
}

// machinePath is a route a script on an open page calls, never one a person navigates to: the machine API and the live
// editing calls (open, ops, presence). A redirect there is followed by fetch to the sign-in page, which answers 200 with HTML,
// so the script saw a page where it wanted data and kept calling every few seconds with nobody told (found live 2026-12-23:
// two closed proof documents answered 303 then /login every 4 seconds for hours). These answer 401 with a JSON body instead.
func machinePath(path string) bool {
	return strings.HasPrefix(path, "/api/") || strings.HasPrefix(path, "/collab/")
}

// wantsJSON is kept for the callers that decide by Accept. The expired-session answer no longer uses it: the interface
// fetches its pages with an Accept of application/json, and a 401 with a JSON body there was drawn as page data, so a
// person whose sign-in had ended saw a broken page or a dead download. Only the machine API answers 401 now; everything
// else is sent to sign-in with the page they wanted, and the fetch follows the redirect to the sign-in page.
func wantsJSON(r *http.Request) bool {
	return strings.HasPrefix(r.URL.Path, "/api/") ||
		strings.Contains(r.Header.Get("Accept"), "application/json")
}
