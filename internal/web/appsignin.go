package web

// The native phone app's sign-in. The app opens GET /app/login in a Custom Tab with a PKCE challenge and state; the person signs in
// the way they do on the web (Vord, or a local account), /app/finish hands the browser back to the app with a one-time code, and
// POST /app/exchange trades the code and the app's verifier for a device token. The app holds no identity-provider secret and no
// new identity-provider client exists: this is the sign-in Hearth already runs.

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/Embernet-ai/hearth/internal/api"
	"github.com/Embernet-ai/hearth/internal/auth"
)

const (
	appRedirect    = "ai.embernet.hearth://signin"
	appLoginCookie = "hearth_app_login"
)

// getAppLogin starts the app's sign-in. It keeps the challenge and state across the sign-in round trip and sends the browser to the
// normal sign-in with /app/finish as where to land.
func (s *Server) getAppLogin(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	challenge, state := q.Get("challenge"), q.Get("state")
	if len(challenge) < 43 || len(challenge) > 128 || state == "" || len(state) > 128 || strings.ContainsAny(challenge+state, "&?# \r\n") {
		s.fail(w, r, http.StatusBadRequest, "the app's sign-in request is not valid")
		return
	}
	http.SetCookie(w, &http.Cookie{Name: appLoginCookie, Value: url.QueryEscape(challenge + " " + state), Path: "/", MaxAge: 600,
		HttpOnly: true, Secure: r.TLS != nil || r.Header.Get("X-Forwarded-Proto") == "https", SameSite: http.SameSiteLaxMode})
	to := "/login?next=" + url.QueryEscape("/app/finish")
	if s.oidc != nil {
		to = "/login/sso?next=" + url.QueryEscape("/app/finish")
	}
	if auth.From(r.Context()) != nil {
		to = "/app/finish"
	}
	http.Redirect(w, r, to, http.StatusSeeOther)
}

// getAppFinish runs signed in: it makes the one-time code and returns the browser to the app.
func (s *Server) getAppFinish(w http.ResponseWriter, r *http.Request) {
	id := auth.From(r.Context())
	c, err := r.Cookie(appLoginCookie)
	if err != nil {
		s.fail(w, r, http.StatusBadRequest, "this sign-in did not start in the app")
		return
	}
	http.SetCookie(w, &http.Cookie{Name: appLoginCookie, Value: "", Path: "/", MaxAge: -1, HttpOnly: true})
	v, _ := url.QueryUnescape(c.Value)
	challenge, state, ok := strings.Cut(v, " ")
	if !ok {
		s.fail(w, r, http.StatusBadRequest, "this sign-in did not start in the app")
		return
	}
	if id.Guest {
		http.Redirect(w, r, appRedirect+"?error="+url.QueryEscape("A guest account uses Hearth in the browser.")+"&state="+url.QueryEscape(state), http.StatusSeeOther)
		return
	}
	code, err := s.api.IssueAppCode(r.Context(), id.OrgID, id.PrincipalID, challenge)
	if err != nil {
		s.log.ErrorContext(r.Context(), "app sign-in code", "error", err)
		s.fail(w, r, http.StatusInternalServerError, "could not finish signing in the app")
		return
	}
	http.Redirect(w, r, appRedirect+"?code="+url.QueryEscape(code)+"&state="+url.QueryEscape(state), http.StatusSeeOther)
}

type appExchangeReq struct {
	Code     string `json:"code"`
	Verifier string `json:"verifier"`
	Device   string `json:"device"`
}

// postAppExchange trades a code for a device token. It needs no session: the code and the verifier are the proof.
func (s *Server) postAppExchange(w http.ResponseWriter, r *http.Request) {
	var req appExchangeReq
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 4096)).Decode(&req); err != nil {
		s.writeJSON(w, http.StatusBadRequest, map[string]string{"error": "malformed request"})
		return
	}
	t, err := s.api.ExchangeAppCode(r.Context(), req.Code, req.Verifier, req.Device)
	if err != nil {
		if errors.Is(err, api.ErrNoToken) {
			s.writeJSON(w, http.StatusUnauthorized, map[string]string{"error": "that sign-in has expired, sign in again"})
			return
		}
		s.log.ErrorContext(r.Context(), "app exchange", "error", err)
		s.writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "could not sign in"})
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	s.writeJSON(w, http.StatusOK, map[string]any{"token": t.Secret, "person_id": t.PrincipalID, "org_id": t.OrgID})
}

// postAppSignOut signs this phone out. The token in the request is the one revoked.
func (s *Server) postAppSignOut(w http.ResponseWriter, r *http.Request) {
	id := auth.From(r.Context())
	if id.DeviceToken == "" {
		s.writeJSON(w, http.StatusBadRequest, map[string]string{"error": "this is not a phone sign-in"})
		return
	}
	if err := s.api.RevokeSelf(r.Context(), id.DeviceToken); err != nil {
		s.writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "could not sign out"})
		return
	}
	s.writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

// getAppDevices lists the signed-in person's phones; postAppDeviceRevoke signs one out (Settings uses both).
func (s *Server) getAppDevices(w http.ResponseWriter, r *http.Request) {
	id := auth.From(r.Context())
	ds, err := s.api.Devices(r.Context(), id.OrgID, id.PrincipalID)
	if err != nil {
		s.writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "could not read your phones"})
		return
	}
	type row struct {
		ID         string  `json:"id"`
		Name       string  `json:"name"`
		SignedIn   string  `json:"signed_in"`
		LastUsedAt *string `json:"last_used,omitempty"`
		This       bool    `json:"this"`
	}
	out := make([]row, 0, len(ds))
	for _, d := range ds {
		x := row{ID: d.ID, Name: d.Name, SignedIn: d.CreatedAt.UTC().Format("2006-01-02T15:04:05Z"), This: d.ID == id.DeviceToken}
		if d.LastUsedAt != nil {
			v := d.LastUsedAt.UTC().Format("2006-01-02T15:04:05Z")
			x.LastUsedAt = &v
		}
		out = append(out, x)
	}
	s.writeJSON(w, http.StatusOK, map[string]any{"devices": out})
}

func (s *Server) postAppDeviceRevoke(w http.ResponseWriter, r *http.Request) {
	id := auth.From(r.Context())
	if err := s.api.RevokeDevice(r.Context(), id.OrgID, id.PrincipalID, r.PathValue("id")); err != nil {
		if errors.Is(err, api.ErrNotFound) {
			s.writeJSON(w, http.StatusNotFound, map[string]string{"error": "no such phone"})
			return
		}
		s.writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "could not sign that phone out"})
		return
	}
	s.writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

// getAppStream is the phone app's own notification stream (server-sent events). The app holds it in a foreground service. It starts
// from the id the app last saw (after=, or Last-Event-ID), or from now for a new phone, so nothing is delivered twice and a sleeping
// phone reads what it missed. Quiet hours and the person's chosen kinds were applied before an event was written.
func (s *Server) getAppStream(w http.ResponseWriter, r *http.Request) {
	if s.pushOff(w) {
		return
	}
	id := auth.From(r.Context())
	after, haveAfter := int64(0), false
	for _, v := range []string{r.URL.Query().Get("after"), r.Header.Get("Last-Event-ID")} {
		if n, err := strconv.ParseInt(strings.TrimSpace(v), 10, 64); err == nil && n >= 0 {
			after, haveAfter = n, true
			break
		}
	}
	if !haveAfter {
		head, err := s.push.StreamHead(r.Context(), id.PrincipalID)
		if err != nil {
			s.writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "could not open the stream"})
			return
		}
		after = head
	}
	h := w.Header()
	h.Set("Content-Type", "text/event-stream")
	h.Set("Cache-Control", "no-cache")
	h.Set("X-Accel-Buffering", "no")
	w.WriteHeader(http.StatusOK)
	rc := http.NewResponseController(w)
	_ = rc.SetWriteDeadline(time.Time{})
	fmt.Fprintf(w, "retry: 5000\nevent: ready\ndata: {\"after\":%d}\n\n", after)
	if rc.Flush() != nil {
		return
	}
	poll := time.NewTicker(2 * time.Second)
	defer poll.Stop()
	quiet := time.NewTicker(20 * time.Second)
	defer quiet.Stop()
	for {
		select {
		case <-r.Context().Done():
			return
		case <-quiet.C:
			fmt.Fprint(w, ": keep-alive\n\n")
			if rc.Flush() != nil {
				return
			}
		case <-poll.C:
			evs, err := s.push.StreamSince(r.Context(), id.PrincipalID, after)
			if err != nil {
				continue
			}
			for _, e := range evs {
				b, _ := json.Marshal(e)
				fmt.Fprintf(w, "id: %d\nevent: notify\ndata: %s\n\n", e.ID, b)
				after = e.ID
			}
			if len(evs) > 0 && rc.Flush() != nil {
				return
			}
		}
	}
}
