package mcpserver_test

import (
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"net/url"
	"testing"
	"time"

	"github.com/Embernet-ai/hearth/internal/auth"
	"github.com/Embernet-ai/hearth/internal/core"
	"github.com/Embernet-ai/hearth/internal/hubassert"
	"github.com/Embernet-ai/hearth/internal/mcpserver"
)

type hubPeople struct {
	err          error
	issuer, subj string
}

func (p *hubPeople) ResolveFederated(_ context.Context, issuer, subject string) (string, string, string, error) {
	p.issuer, p.subj = issuer, subject
	return "person-1", "org-1", "Eric", p.err
}

type failSubjects struct{ called bool }

func (s *failSubjects) SubjectsFor(context.Context, string, string) (core.Subjects, error) {
	s.called = true
	return core.Subjects{}, errors.New("stop here: admission passed")
}

// The Hub's assertion is a third way in. These prove the doors it has: a role gate, the same account lookup a Vord
// access token goes through, and 503 (not 401, not "not provisioned") when something Hearth depends on is down.
func TestTheHubAssertionIsAdmittedLikeAVordToken(t *testing.T) {
	pub, priv, _ := ed25519.GenerateKey(rand.Reader)
	b64 := base64.RawURLEncoding
	keys := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_ = json.NewEncoder(w).Encode(map[string]any{"keys": []map[string]string{{"kty": "OKP", "crv": "Ed25519", "kid": "k", "x": b64.EncodeToString(pub)}}})
	}))
	defer keys.Close()
	ver, err := hubassert.New(hubassert.Options{JWKSURL: keys.URL, Audience: "hearth"})
	if err != nil {
		t.Fatal(err)
	}
	assertion := func(roles []string, aud string) string {
		seg := func(v any) string { b, _ := json.Marshal(v); return b64.EncodeToString(b) }
		now := time.Now()
		in := seg(map[string]string{"alg": "EdDSA", "kid": "k", "typ": hubassert.Typ}) + "." + seg(map[string]any{
			"iss": hubassert.Issuer, "aud": aud, "sub": "vord-sub-1", "email": "eric@fireballz.ai", "roles": roles,
			"iat": now.Unix(), "exp": now.Add(40 * time.Second).Unix(), "jti": "j"})
		return in + "." + b64.EncodeToString(ed25519.Sign(priv, []byte(in)))
	}
	pubURL, _ := url.Parse("https://hearth.example")
	serve := func(p *hubPeople, s *failSubjects, token string) *httptest.ResponseRecorder {
		srv := mcpserver.New(mcpserver.Options{
			Log: slog.New(slog.NewTextHandler(io.Discard, nil)), PublicURL: pubURL, Issuer: "https://vord.example/realms/x",
			RequiredRole: "fireball-staff", Assertion: ver, People: p, Subjects: s,
		})
		req := httptest.NewRequest("POST", mcpserver.Path, nil)
		req.Header.Set("Authorization", "Bearer "+token)
		rec := httptest.NewRecorder()
		srv.Handlers()[mcpserver.Path].ServeHTTP(rec, req)
		return rec
	}

	p, s := &hubPeople{}, &failSubjects{}
	if rec := serve(p, s, assertion([]string{"staff"}, "hearth")); rec.Code != http.StatusInternalServerError || !s.called {
		t.Fatalf("a staff assertion should reach the subject lookup, got %d called=%v", rec.Code, s.called)
	}
	if p.issuer != "https://vord.example/realms/x" || p.subj != "vord-sub-1" {
		t.Fatalf("the account is looked up under the Vord issuer and subject, got %q %q", p.issuer, p.subj)
	}
	p, s = &hubPeople{}, &failSubjects{}
	if rec := serve(p, s, assertion([]string{"sales-rep"}, "hearth")); rec.Code != http.StatusForbidden || p.subj != "" {
		t.Fatalf("no staff role: %d, and the account must not be looked up (%q)", rec.Code, p.subj)
	}
	if rec := serve(&hubPeople{}, &failSubjects{}, assertion([]string{"staff"}, "sales")); rec.Code != http.StatusUnauthorized {
		t.Fatalf("an assertion for another module answered %d, want 401", rec.Code)
	}
	if rec := serve(&hubPeople{err: auth.ErrNotBound}, &failSubjects{}, assertion([]string{"staff"}, "hearth")); rec.Code != http.StatusForbidden {
		t.Fatalf("no Hearth account answered %d, want 403", rec.Code)
	}
	rec := serve(&hubPeople{err: errors.New("connection refused")}, &failSubjects{}, assertion([]string{"staff"}, "hearth"))
	if rec.Code != http.StatusServiceUnavailable || rec.Header().Get("Retry-After") == "" {
		t.Fatalf("an outage answered %d, want 503 with Retry-After", rec.Code)
	}
	keys.Close()
	ver2, _ := hubassert.New(hubassert.Options{JWKSURL: keys.URL, Audience: "hearth"})
	srv := mcpserver.New(mcpserver.Options{Log: slog.New(slog.NewTextHandler(io.Discard, nil)), PublicURL: pubURL, Assertion: ver2})
	req := httptest.NewRequest("POST", mcpserver.Path, nil)
	req.Header.Set("Authorization", "Bearer "+assertion([]string{"staff"}, "hearth"))
	r2 := httptest.NewRecorder()
	srv.Handlers()[mcpserver.Path].ServeHTTP(r2, req)
	if r2.Code != http.StatusServiceUnavailable {
		t.Fatalf("the Hub's keys being unreachable answered %d, want 503", r2.Code)
	}
}
