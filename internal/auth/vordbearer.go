package auth

// Halyard signs in with Vord and carries the person's Vord access token as a bearer, in place of a pasted Hearth API token. The token is
// checked the way every Vord token here is: the signature against the realm's keys, the audience Hearth asked for, then three more
// things: the client that obtained it is on the allowed list (Halyard), the person holds the fireball-staff realm role, and the Vord
// identity is linked to a Hearth account. Nothing else is trusted from the token, and a token for somebody with no Hearth account is
// refused rather than turned into one.

import (
	"context"
	"errors"
	"slices"
	"strings"

	"github.com/Embernet-ai/hearth/internal/platform/tokens"
)

// VordBearer resolves a Vord access token to the Hearth person it belongs to.
type VordBearer struct {
	Verifier     *tokens.Verifier
	Issuer       string
	AllowedAZP   []string
	RequiredRole string
	svc          *Service
}

// NewVordBearer makes the resolver.
func (s *Service) NewVordBearer(v *tokens.Verifier, issuer string, allowedAZP []string, requiredRole string) *VordBearer {
	return &VordBearer{Verifier: v, Issuer: strings.TrimSuffix(issuer, "/"), AllowedAZP: allowedAZP, RequiredRole: requiredRole, svc: s}
}

// UseVordBearer lets BearerLogin take a Vord access token as well as a Hearth API token.
func (s *Service) UseVordBearer(v *VordBearer) { s.vordBearer = v }

// Resolve implements the same contract as BearerResolver. A Vord token may write: the person signed in as themselves, and what they may do
// is what their Hearth grants allow, as it is in a browser.
func (v *VordBearer) Resolve(ctx context.Context, header string) (orgID, principalID string, canWrite bool, err error) {
	raw, err := tokens.BearerToken(header)
	if err != nil {
		return "", "", false, ErrNoBearer
	}
	claims, err := v.Verifier.Verify(ctx, raw)
	if errors.Is(err, tokens.ErrUnavailable) {
		return "", "", false, err
	}
	if err != nil {
		return "", "", false, ErrNoBearer
	}
	if !slices.Contains(v.AllowedAZP, claims.ClientID) || !claims.HasRealmRole(v.RequiredRole) {
		return "", "", false, ErrNoBearer
	}
	principal, org, _, err := v.svc.ResolveFederated(ctx, v.Issuer, claims.Subject)
	if errors.Is(err, ErrNotBound) {
		return "", "", false, ErrNoBearer
	}
	if err != nil {
		return "", "", false, err
	}
	// The role in a token that was just verified is the freshest word there is: keep it, so "staff" follows the role the person holds now.
	_ = v.svc.RecordStaffRole(ctx, principal, claims.HasRealmRole(StaffRole))
	return org, principal, true, nil
}
