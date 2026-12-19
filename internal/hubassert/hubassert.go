// Package hubassert verifies the signed assertion the Fireball Hub sends to a module it calls for a person
// (docs/specs/identity-assertion.md in Fireball-Red-Team/fireball-mcp-platform).
//
// The Hub verifies the person's Vord token, applies its policy, and then calls Hearth's /mcp with its own
// short-lived assertion as the bearer: a compact JWS, typ fb-assert+jwt, signed ML-DSA-87 (EdDSA as the
// fallback), issuer fireball-hub, audience hearth, valid for at most 60 seconds. This package checks that and
// returns who it names. It knows nothing about Hearth accounts or rights: it turns a signed string into a Vord
// subject and stops, the same line internal/platform/tokens draws for a Vord access token.
//
// There is no replay cache. One tool call is several HTTP requests to /mcp (initialize, tools/list, tools/call)
// that carry the same assertion, so a seen-once rule would refuse the second. The 60 second lifetime and the
// cluster-internal path are the bound, as they are for HotLoop and EmberOPS.
package hubassert

import (
	"context"
	"crypto/ed25519"
	"crypto/tls"
	"crypto/x509"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"strings"
	"sync"
	"time"

	"github.com/cloudflare/circl/sign/mldsa/mldsa87"
)

const (
	// Typ is the JWS type of a Hub assertion.
	Typ = "fb-assert+jwt"
	// Issuer is the iss of every assertion.
	Issuer = "fireball-hub"
	// AlgEdDSA and AlgMLDSA87 are the two signatures the Hub uses.
	AlgEdDSA   = "EdDSA"
	AlgMLDSA87 = "ML-DSA-87"
	// MaxTTL is the longest an assertion may live.
	MaxTTL = 60 * time.Second
	skew   = 30 * time.Second
)

var b64 = base64.RawURLEncoding

// ErrInvalid is what a caller sees for every failure; the reason is only ever logged by the caller at debug.
var ErrInvalid = errors.New("hubassert: invalid assertion")

// ErrUnavailable means the Hub's signing keys could not be fetched. It is not a verdict on the token.
var ErrUnavailable = errors.New("hubassert: the Hub's signing keys could not be fetched")

// Claims is the part of the assertion Hearth uses.
type Claims struct {
	Issuer   string   `json:"iss"`
	Audience string   `json:"aud"`
	Subject  string   `json:"sub"`
	Email    string   `json:"email"`
	Name     string   `json:"name"`
	Roles    []string `json:"roles"`
	Req      string   `json:"req"`
	Tool     string   `json:"tool"`
	Ability  string   `json:"ability"`
	ActingAs string   `json:"acting_as"`
	IssuedAt int64    `json:"iat"`
	Expires  int64    `json:"exp"`
	JTI      string   `json:"jti"`
}

// HasRole reports whether the assertion carries a Fireball role (the Hub strips the fireball- prefix).
func (c *Claims) HasRole(role string) bool {
	role = strings.TrimPrefix(strings.TrimSpace(role), "fireball-")
	for _, r := range c.Roles {
		if strings.TrimPrefix(r, "fireball-") == role {
			return true
		}
	}
	return false
}

type jwk struct {
	Kty string `json:"kty"`
	Kid string `json:"kid"`
	Crv string `json:"crv"`
	X   string `json:"x"`
	Alg string `json:"alg"`
	Pub string `json:"pub"`
}

type key struct {
	ed ed25519.PublicKey
	pq *mldsa87.PublicKey
}

// Options configure a Verifier.
type Options struct {
	// JWKSURL is the Hub core's key set, http://fbcore.fireball-mcp.svc.cluster.local:8081/.well-known/fb-assert-jwks.json.
	JWKSURL string
	// Audience is this module's name in the Hub, hearth.
	Audience string
	HTTP     *http.Client
	Now      func() time.Time
	// CacheTTL is how long the key set is trusted; an unknown kid refetches it at most every five seconds.
	CacheTTL time.Duration
}

// Verifier checks assertions.
type Verifier struct {
	o         Options
	mu        sync.Mutex
	keys      map[string]key
	fetchedAt time.Time
	lastTry   time.Time
}

// New builds a verifier.
func New(o Options) (*Verifier, error) {
	if strings.TrimSpace(o.JWKSURL) == "" || strings.TrimSpace(o.Audience) == "" {
		return nil, errors.New("hubassert: a JWKS URL and an audience are both needed")
	}
	if o.HTTP == nil {
		o.HTTP = &http.Client{Timeout: 5 * time.Second}
	}
	if o.Now == nil {
		o.Now = time.Now
	}
	if o.CacheTTL == 0 {
		o.CacheTTL = 10 * time.Minute
	}
	return &Verifier{o: o}, nil
}

// Looks reports whether a bearer token has the shape of a Hub assertion (a compact JWS whose header says so),
// so the caller can pick this path before trying a Vord access token. It checks nothing cryptographic.
func Looks(token string) bool {
	parts := strings.Split(token, ".")
	if len(parts) != 3 {
		return false
	}
	hb, err := b64.DecodeString(parts[0])
	if err != nil {
		return false
	}
	var h struct {
		Typ string `json:"typ"`
	}
	return json.Unmarshal(hb, &h) == nil && h.Typ == Typ
}

func (v *Verifier) refresh(ctx context.Context) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, v.o.JWKSURL, nil)
	if err != nil {
		return err
	}
	resp, err := v.o.HTTP.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("jwks: HTTP %d", resp.StatusCode)
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if err != nil {
		return err
	}
	var set struct {
		Keys []jwk `json:"keys"`
	}
	if err := json.Unmarshal(body, &set); err != nil {
		return err
	}
	ks := map[string]key{}
	for _, k := range set.Keys {
		switch {
		case k.Kty == "OKP" && k.Crv == "Ed25519":
			raw, err := b64.DecodeString(k.X)
			if err != nil || len(raw) != ed25519.PublicKeySize {
				return fmt.Errorf("jwks: bad key %q", k.Kid)
			}
			ks[k.Kid] = key{ed: ed25519.PublicKey(raw)}
		case k.Kty == "AKP" && k.Alg == AlgMLDSA87:
			raw, err := b64.DecodeString(k.Pub)
			var pub mldsa87.PublicKey
			if err != nil || pub.UnmarshalBinary(raw) != nil {
				return fmt.Errorf("jwks: bad key %q", k.Kid)
			}
			ks[k.Kid] = key{pq: &pub}
		}
	}
	v.keys, v.fetchedAt = ks, v.o.Now()
	return nil
}

func (v *Verifier) key(ctx context.Context, kid string) (key, error) {
	v.mu.Lock()
	defer v.mu.Unlock()
	now := v.o.Now()
	if v.keys == nil || now.Sub(v.fetchedAt) > v.o.CacheTTL {
		v.lastTry = now
		if err := v.refresh(ctx); err != nil && v.keys == nil {
			return key{}, fmt.Errorf("%w: %v", ErrUnavailable, err)
		}
	}
	if k, ok := v.keys[kid]; ok {
		return k, nil
	}
	if now.Sub(v.lastTry) >= 5*time.Second {
		v.lastTry = now
		if err := v.refresh(ctx); err != nil {
			return key{}, fmt.Errorf("%w: %v", ErrUnavailable, err)
		}
		if k, ok := v.keys[kid]; ok {
			return k, nil
		}
	}
	return key{}, errors.New("unknown kid")
}

// Verify checks a compact JWS and returns its claims. A failure is ErrInvalid (reason wrapped for the log) or
// ErrUnavailable.
func (v *Verifier) Verify(ctx context.Context, token string) (*Claims, error) {
	c, err := v.verify(ctx, token)
	if err == nil {
		return c, nil
	}
	if errors.Is(err, ErrUnavailable) {
		return nil, err
	}
	return nil, fmt.Errorf("%w: %v", ErrInvalid, err)
}

func (v *Verifier) verify(ctx context.Context, token string) (*Claims, error) {
	parts := strings.Split(token, ".")
	if len(parts) != 3 {
		return nil, errors.New("not a compact JWS")
	}
	hb, err := b64.DecodeString(parts[0])
	if err != nil {
		return nil, errors.New("bad header encoding")
	}
	var h struct {
		Alg string `json:"alg"`
		Kid string `json:"kid"`
		Typ string `json:"typ"`
	}
	if err := json.Unmarshal(hb, &h); err != nil {
		return nil, errors.New("bad header")
	}
	if h.Alg != AlgEdDSA && h.Alg != AlgMLDSA87 {
		return nil, fmt.Errorf("alg %q", h.Alg)
	}
	if h.Typ != Typ {
		return nil, fmt.Errorf("typ %q", h.Typ)
	}
	pub, err := v.key(ctx, h.Kid)
	if err != nil {
		return nil, err
	}
	sig, err := b64.DecodeString(parts[2])
	if err != nil {
		return nil, errors.New("bad signature")
	}
	input := []byte(parts[0] + "." + parts[1])
	switch h.Alg {
	case AlgMLDSA87:
		if pub.pq == nil || len(sig) != mldsa87.SignatureSize || !mldsa87.Verify(pub.pq, input, nil, sig) {
			return nil, errors.New("bad signature")
		}
	default:
		if pub.ed == nil || !ed25519.Verify(pub.ed, input, sig) {
			return nil, errors.New("bad signature")
		}
	}
	pb, err := b64.DecodeString(parts[1])
	if err != nil {
		return nil, errors.New("bad payload encoding")
	}
	var c Claims
	if err := json.Unmarshal(pb, &c); err != nil {
		return nil, errors.New("bad payload")
	}
	if c.Issuer != Issuer {
		return nil, fmt.Errorf("iss %q", c.Issuer)
	}
	if c.Audience != v.o.Audience {
		return nil, fmt.Errorf("aud %q", c.Audience)
	}
	if c.Expires == 0 || c.IssuedAt == 0 {
		return nil, errors.New("missing iat or exp")
	}
	if c.Expires-c.IssuedAt > int64(MaxTTL/time.Second) {
		return nil, errors.New("lifetime too long")
	}
	now := v.o.Now().Unix()
	if c.IssuedAt > now+int64(skew/time.Second) {
		return nil, errors.New("iat in the future")
	}
	if c.Expires+int64(skew/time.Second) < now {
		return nil, errors.New("expired")
	}
	if c.Subject == "" {
		return nil, errors.New("missing sub")
	}
	return &c, nil
}

// ClientWithCA is an HTTP client that trusts the system roots and the PEM CA in caFile, for a Hub core served by the cluster's own
// certificate authority. An empty caFile gives the plain client.
func ClientWithCA(caFile string) (*http.Client, error) {
	c := &http.Client{Timeout: 5 * time.Second}
	if strings.TrimSpace(caFile) == "" {
		return c, nil
	}
	pem, err := os.ReadFile(caFile)
	if err != nil {
		return nil, fmt.Errorf("hubassert: read CA file: %w", err)
	}
	pool, err := x509.SystemCertPool()
	if err != nil || pool == nil {
		pool = x509.NewCertPool()
	}
	if !pool.AppendCertsFromPEM(pem) {
		return nil, errors.New("hubassert: the CA file holds no certificate")
	}
	c.Transport = &http.Transport{TLSClientConfig: &tls.Config{RootCAs: pool, MinVersion: tls.VersionTLS12}}
	return c, nil
}
