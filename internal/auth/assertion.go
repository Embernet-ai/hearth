package auth

import (
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/sha256"
	"crypto/x509"
	"encoding/base64"
	"encoding/json"
	"encoding/pem"
	"errors"
	"fmt"
	"math/big"
	"net/http"
	"strings"
	"time"
)

// The dashboard's signed assertion, the way every app inside EmberCORE signs a person in.
//
// An operator opens Hearth in a frame inside the dashboard, on the app host (an address under
// apps.embernet.ai, the same site as the dashboard). The dashboard already knows who they are,
// so its app proxy puts a short-lived ES256 token on each request it forwards, in
// X-Embernet-Assertion, and strips any copy a browser sent. This verifies that token with the
// dashboard's public key and starts an ordinary Hearth session for the person it names, so the
// frame opens signed in with no card and no trip to the identity provider (which would end in
// a page that refuses to be framed).
//
// It is only ever a way to start a session for a person who already has an active Hearth
// account. It creates no account, grants nothing, and a token for the wrong app, an expired
// one or one signed by anyone else is ignored, and the request carries on exactly as it would
// have without it (the sign-in page).

// AssertionHeader is the request header the dashboard's app proxy sets.
const AssertionHeader = "X-Embernet-Assertion"

const (
	assertionIssuer = "embernet-dashboard"
	assertionLeeway = 5 * time.Second
)

var assertionB64 = base64.RawURLEncoding

// AssertionVerifier checks the dashboard's assertions for one app.
type AssertionVerifier struct {
	pub      *ecdsa.PublicKey
	audience string
	now      func() time.Time
}

// NewAssertionVerifier reads the dashboard's PKIX P-256 public key (PEM) and the audience
// (tenant/service) a token must be made for.
func NewAssertionVerifier(publicKeyPEM, audience string) (*AssertionVerifier, error) {
	blk, _ := pem.Decode([]byte(strings.TrimSpace(publicKeyPEM)))
	if blk == nil {
		return nil, errors.New("auth: the assertion public key is not PEM")
	}
	k, err := x509.ParsePKIXPublicKey(blk.Bytes)
	if err != nil {
		return nil, fmt.Errorf("auth: assertion public key: %w", err)
	}
	pub, ok := k.(*ecdsa.PublicKey)
	if !ok || pub.Curve != elliptic.P256() {
		return nil, errors.New("auth: the assertion public key is not ECDSA P-256")
	}
	if strings.TrimSpace(audience) == "" {
		return nil, errors.New("auth: an assertion audience is required")
	}
	return &AssertionVerifier{pub: pub, audience: strings.TrimSpace(audience), now: time.Now}, nil
}

var errAssertion = errors.New("auth: assertion refused")

// Email verifies token and returns the lower-cased address it names.
func (v *AssertionVerifier) Email(token string) (string, error) {
	parts := strings.Split(token, ".")
	if len(parts) != 3 {
		return "", errAssertion
	}
	hb, err := assertionB64.DecodeString(parts[0])
	if err != nil {
		return "", errAssertion
	}
	var h struct {
		Alg string `json:"alg"`
	}
	if json.Unmarshal(hb, &h) != nil || h.Alg != "ES256" {
		return "", errAssertion
	}
	sig, err := assertionB64.DecodeString(parts[2])
	if err != nil || len(sig) != 64 {
		return "", errAssertion
	}
	sum := sha256.Sum256([]byte(parts[0] + "." + parts[1]))
	if !ecdsa.Verify(v.pub, sum[:], new(big.Int).SetBytes(sig[:32]), new(big.Int).SetBytes(sig[32:])) {
		return "", errAssertion
	}
	bb, err := assertionB64.DecodeString(parts[1])
	if err != nil {
		return "", errAssertion
	}
	var c struct {
		Issuer    string `json:"iss"`
		Subject   string `json:"sub"`
		Email     string `json:"email"`
		Audience  string `json:"aud"`
		NotBefore int64  `json:"nbf"`
		Expires   int64  `json:"exp"`
	}
	if json.Unmarshal(bb, &c) != nil || c.Issuer != assertionIssuer || c.Audience != v.audience {
		return "", errAssertion
	}
	now := v.now()
	if now.Add(assertionLeeway).Unix() < c.NotBefore || now.Add(-assertionLeeway).Unix() >= c.Expires {
		return "", errAssertion
	}
	email := strings.ToLower(strings.TrimSpace(c.Email))
	if email == "" || !strings.EqualFold(email, strings.TrimSpace(c.Subject)) {
		return "", errAssertion
	}
	return email, nil
}

// accountForEmail is the active person account that signed in here with this address, if any. Contractor accounts are
// never signed in this way: a customer's guest is always a contractor account (principals_guest_is_contractor), and the
// dashboard only sends an assertion for Fireball staff, so a guest can neither get one nor be started by one. An assertion
// finds an account that exists; it never makes one.
func (s *Service) accountForEmail(ctx context.Context, email string) (orgID, principalID string, err error) {
	err = s.db.QueryRow(ctx, `
		SELECT p.org_id::text, p.id::text
		FROM user_identities ui
		JOIN principals p ON p.id = ui.principal_id
		WHERE lower(ui.email) = $1 AND p.kind = 'user' AND p.status = 'active'
		  AND NOT p.contractor
		ORDER BY ui.updated_at DESC
		LIMIT 1`, email).Scan(&orgID, &principalID)
	return orgID, principalID, err
}

// AssertionLogin starts a session from the dashboard's assertion when the request has none.
// Anything it cannot use it ignores, so a bad or missing token changes nothing.
func (s *Service) AssertionLogin(v *AssertionVerifier, next http.Handler) http.Handler {
	if v == nil {
		return next
	}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		tok := r.Header.Get(AssertionHeader)
		if tok == "" {
			next.ServeHTTP(w, r)
			return
		}
		// Whatever happens, the token never reaches the pages behind this.
		r.Header.Del(AssertionHeader)
		email, err := v.Email(tok)
		if err != nil {
			next.ServeHTTP(w, r)
			return
		}
		orgID, principalID, err := s.accountForEmail(r.Context(), email)
		if err != nil {
			// No account for this address (or the store blinked): the sign-in page decides, as it always did.
			next.ServeHTTP(w, r)
			return
		}
		// Already signed in as this very person: nothing to do. A cookie for somebody else on this browser
		// is replaced, so the frame is always the person the dashboard says it is.
		if id, rerr := s.resolve(r.Context(), r); rerr == nil && id.PrincipalID == principalID {
			next.ServeHTTP(w, r)
			return
		}
		if err := s.Create(r.Context(), w, r, orgID, principalID); err != nil {
			next.ServeHTTP(w, r)
			return
		}
		if r.Method == http.MethodGet || r.Method == http.MethodHead {
			// The browser has to send the new cookie: same address again.
			http.Redirect(w, r, r.URL.RequestURI(), http.StatusSeeOther)
			return
		}
		next.ServeHTTP(w, r)
	})
}
