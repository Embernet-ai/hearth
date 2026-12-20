package hubassert

import (
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"encoding/json"
	"encoding/pem"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/cloudflare/circl/sign/mldsa/mldsa87"
)

type fixture struct {
	srv   *httptest.Server
	edPub ed25519.PublicKey
	edKey ed25519.PrivateKey
	pqPub *mldsa87.PublicKey
	pqKey *mldsa87.PrivateKey
	hits  int
	down  bool
}

func newFixture(t *testing.T) *fixture {
	t.Helper()
	f := &fixture{}
	f.edPub, f.edKey, _ = ed25519.GenerateKey(rand.Reader)
	f.pqPub, f.pqKey, _ = mldsa87.GenerateKey(rand.Reader)
	f.srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		f.hits++
		if f.down {
			http.Error(w, "down", http.StatusServiceUnavailable)
			return
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"keys": []map[string]string{
			{"kty": "OKP", "crv": "Ed25519", "kid": "ed1", "x": b64.EncodeToString(f.edPub)},
			{"kty": "AKP", "alg": "ML-DSA-87", "kid": "pq1", "pub": b64.EncodeToString(f.pqPub.Bytes())},
		}})
	}))
	t.Cleanup(f.srv.Close)
	return f
}

func (f *fixture) sign(t *testing.T, alg, typ string, c map[string]any) string {
	t.Helper()
	kid := "ed1"
	if alg == AlgMLDSA87 {
		kid = "pq1"
	}
	hb, _ := json.Marshal(map[string]string{"alg": alg, "kid": kid, "typ": typ})
	pb, _ := json.Marshal(c)
	input := b64.EncodeToString(hb) + "." + b64.EncodeToString(pb)
	var sig []byte
	if alg == AlgMLDSA87 {
		sig = make([]byte, mldsa87.SignatureSize)
		if err := mldsa87.SignTo(f.pqKey, []byte(input), nil, true, sig); err != nil {
			t.Fatal(err)
		}
	} else {
		sig = ed25519.Sign(f.edKey, []byte(input))
	}
	return input + "." + b64.EncodeToString(sig)
}

func claims(now time.Time, over map[string]any) map[string]any {
	c := map[string]any{"iss": Issuer, "aud": "hearth", "sub": "061ff97c-345d-414f-b7aa-09bddf2884a1", "email": "eric@fireballz.ai",
		"name": "Eric", "roles": []string{"staff", "sales-rep"}, "iat": now.Unix(), "exp": now.Add(50 * time.Second).Unix(), "jti": "j1"}
	for k, v := range over {
		c[k] = v
	}
	return c
}

func TestVerify(t *testing.T) {
	f := newFixture(t)
	now := time.Now()
	v, err := New(Options{JWKSURL: f.srv.URL, Audience: "hearth", Now: func() time.Time { return now }})
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	for _, alg := range []string{AlgMLDSA87, AlgEdDSA} {
		c, err := v.Verify(ctx, f.sign(t, alg, Typ, claims(now, nil)))
		if err != nil {
			t.Fatalf("%s: %v", alg, err)
		}
		if c.Subject != "061ff97c-345d-414f-b7aa-09bddf2884a1" || !c.HasRole("staff") || !c.HasRole("fireball-staff") || c.HasRole("admin") {
			t.Fatalf("%s: claims %+v", alg, c)
		}
	}
	// The same assertion is accepted again: one tool call is several requests that carry it.
	tok := f.sign(t, AlgMLDSA87, Typ, claims(now, nil))
	for i := 0; i < 3; i++ {
		if _, err := v.Verify(ctx, tok); err != nil {
			t.Fatalf("repeat %d: %v", i, err)
		}
	}

	bad := map[string]string{
		"wrong audience":    f.sign(t, AlgMLDSA87, Typ, claims(now, map[string]any{"aud": "sales"})),
		"wrong issuer":      f.sign(t, AlgMLDSA87, Typ, claims(now, map[string]any{"iss": "someone"})),
		"expired":           f.sign(t, AlgMLDSA87, Typ, claims(now, map[string]any{"iat": now.Add(-5 * time.Minute).Unix(), "exp": now.Add(-4 * time.Minute).Unix()})),
		"future":            f.sign(t, AlgMLDSA87, Typ, claims(now, map[string]any{"iat": now.Add(5 * time.Minute).Unix(), "exp": now.Add(5*time.Minute + 30*time.Second).Unix()})),
		"too long":          f.sign(t, AlgMLDSA87, Typ, claims(now, map[string]any{"exp": now.Add(10 * time.Minute).Unix()})),
		"no sub":            f.sign(t, AlgMLDSA87, Typ, claims(now, map[string]any{"sub": ""})),
		"wrong typ":         f.sign(t, AlgMLDSA87, "JWT", claims(now, nil)),
		"junk":              "a.b.c",
		"not a jws":         "hearth_agent_abc",
		"none alg":          b64.EncodeToString([]byte(`{"alg":"none","typ":"fb-assert+jwt","kid":"ed1"}`)) + "." + b64.EncodeToString([]byte(`{}`)) + ".",
		"edited payload":    "",
		"signature swapped": "",
	}
	good := f.sign(t, AlgMLDSA87, Typ, claims(now, nil))
	gp := strings.Split(good, ".")
	other := strings.Split(f.sign(t, AlgMLDSA87, Typ, claims(now, map[string]any{"sub": "someone-else"})), ".")
	bad["edited payload"] = gp[0] + "." + other[1] + "." + gp[2]
	bad["signature swapped"] = gp[0] + "." + gp[1] + "." + other[2]
	for name, tok := range bad {
		if _, err := v.Verify(ctx, tok); !errors.Is(err, ErrInvalid) {
			t.Errorf("%s: want ErrInvalid, got %v", name, err)
		}
	}
}

func TestKeysUnavailableIsNotAVerdict(t *testing.T) {
	f := newFixture(t)
	f.down = true
	now := time.Now()
	v, _ := New(Options{JWKSURL: f.srv.URL, Audience: "hearth", Now: func() time.Time { return now }})
	_, err := v.Verify(context.Background(), f.sign(t, AlgEdDSA, Typ, claims(now, nil)))
	if !errors.Is(err, ErrUnavailable) || errors.Is(err, ErrInvalid) {
		t.Fatalf("want ErrUnavailable, got %v", err)
	}
	// Once the core answers, the same verifier recovers with no restart.
	f.down = false
	now = now.Add(10 * time.Second)
	if _, err := v.Verify(context.Background(), f.sign(t, AlgEdDSA, Typ, claims(now, nil))); err != nil {
		t.Fatalf("after recovery: %v", err)
	}
}

func TestLooks(t *testing.T) {
	f := newFixture(t)
	if !Looks(f.sign(t, AlgEdDSA, Typ, claims(time.Now(), nil))) {
		t.Fatal("an assertion should look like one")
	}
	vord := b64.EncodeToString([]byte(`{"alg":"RS256","typ":"JWT"}`)) + ".e30.sig"
	for _, s := range []string{vord, "hearth_agent_xyz", "", "a.b"} {
		if Looks(s) {
			t.Errorf("%q should not look like an assertion", s)
		}
	}
}

func TestNewNeedsBoth(t *testing.T) {
	if _, err := New(Options{Audience: "hearth"}); err == nil {
		t.Fatal("no JWKS URL should be refused")
	}
	if _, err := New(Options{JWKSURL: "http://x"}); err == nil {
		t.Fatal("no audience should be refused")
	}
}

func TestClientWithCATrustsAPrivateCAServerAndRefusesWithout(t *testing.T) {
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.Write([]byte("ok")) }))
	defer srv.Close()
	f := filepath.Join(t.TempDir(), "ca.pem")
	if err := os.WriteFile(f, pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: srv.Certificate().Raw}), 0o600); err != nil {
		t.Fatal(err)
	}
	c, err := ClientWithCA(f)
	if err != nil {
		t.Fatal(err)
	}
	if resp, err := c.Get(srv.URL); err != nil {
		t.Fatalf("with the CA: %v", err)
	} else {
		resp.Body.Close()
	}
	plain, _ := ClientWithCA("")
	if _, err := plain.Get(srv.URL); err == nil {
		t.Fatal("without the CA the private server was trusted")
	}
	if _, err := ClientWithCA(filepath.Join(t.TempDir(), "missing")); err == nil {
		t.Fatal("a missing CA file was accepted")
	}
}
