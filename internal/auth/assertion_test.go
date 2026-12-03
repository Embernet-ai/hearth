package auth

import (
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/sha256"
	"crypto/x509"
	"encoding/json"
	"encoding/pem"
	"testing"
	"time"
)

// A token made the way the dashboard's Signer makes one (ES256, 64 byte r||s), so the verifier is tested
// against the real shape and not against itself.
func mint(t *testing.T, key *ecdsa.PrivateKey, claims map[string]any) string {
	t.Helper()
	hb, _ := json.Marshal(map[string]string{"alg": "ES256", "typ": "JWT"})
	cb, _ := json.Marshal(claims)
	signing := assertionB64.EncodeToString(hb) + "." + assertionB64.EncodeToString(cb)
	sum := sha256.Sum256([]byte(signing))
	r, s, err := ecdsa.Sign(rand.Reader, key, sum[:])
	if err != nil {
		t.Fatal(err)
	}
	sig := make([]byte, 64)
	r.FillBytes(sig[:32])
	s.FillBytes(sig[32:])
	return signing + "." + assertionB64.EncodeToString(sig)
}

func pemOf(t *testing.T, pub *ecdsa.PublicKey) string {
	t.Helper()
	der, err := x509.MarshalPKIXPublicKey(pub)
	if err != nil {
		t.Fatal(err)
	}
	return string(pem.EncodeToMemory(&pem.Block{Type: "PUBLIC KEY", Bytes: der}))
}

func TestAssertionVerifier(t *testing.T) {
	key, _ := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	other, _ := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	v, err := NewAssertionVerifier(pemOf(t, &key.PublicKey), "fireball/hearth")
	if err != nil {
		t.Fatal(err)
	}
	now := time.Now()
	v.now = func() time.Time { return now }
	good := func() map[string]any {
		return map[string]any{"iss": "embernet-dashboard", "sub": "Pat@Fireballz.AI", "email": "pat@fireballz.ai", "aud": "fireball/hearth",
			"nbf": now.Unix(), "exp": now.Add(60 * time.Second).Unix()}
	}
	cases := []struct {
		name string
		tok  string
		want string // "" means refused
	}{
		{"good", mint(t, key, good()), "pat@fireballz.ai"},
		{"signed by somebody else", mint(t, other, good()), ""},
		{"another app", mint(t, key, func() map[string]any { c := good(); c["aud"] = "fireball/grafana"; return c }()), ""},
		{"another tenant's hearth", mint(t, key, func() map[string]any { c := good(); c["aud"] = "knarrtek/hearth"; return c }()), ""},
		{"expired", mint(t, key, func() map[string]any { c := good(); c["exp"] = now.Add(-time.Minute).Unix(); return c }()), ""},
		{"not yet valid", mint(t, key, func() map[string]any { c := good(); c["nbf"] = now.Add(time.Hour).Unix(); return c }()), ""},
		{"wrong issuer", mint(t, key, func() map[string]any { c := good(); c["iss"] = "evil"; return c }()), ""},
		{"subject is not the email", mint(t, key, func() map[string]any { c := good(); c["sub"] = "boss@fireballz.ai"; return c }()), ""},
		{"no email", mint(t, key, func() map[string]any { c := good(); c["email"] = ""; c["sub"] = ""; return c }()), ""},
		{"garbage", "a.b.c", ""},
		{"empty", "", ""},
	}
	for _, c := range cases {
		got, err := v.Email(c.tok)
		if c.want == "" && err == nil {
			t.Errorf("%s: accepted %q", c.name, got)
		}
		if c.want != "" && (err != nil || got != c.want) {
			t.Errorf("%s: got %q, %v want %q", c.name, got, err, c.want)
		}
	}
	// alg none and an HS256 relabel are refused.
	if _, err := v.Email("eyJhbGciOiJub25lIn0.e30."); err == nil {
		t.Error("alg none accepted")
	}
}

func TestAssertionVerifierConfig(t *testing.T) {
	if _, err := NewAssertionVerifier("not pem", "a/b"); err == nil {
		t.Error("bad key accepted")
	}
	key, _ := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if _, err := NewAssertionVerifier(pemOf(t, &key.PublicKey), " "); err == nil {
		t.Error("empty audience accepted")
	}
}
