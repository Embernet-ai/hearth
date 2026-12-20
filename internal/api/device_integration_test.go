package api_test

import (
	"context"
	"crypto/sha256"
	"encoding/base64"
	"errors"
	"strings"
	"testing"

	"github.com/Embernet-ai/hearth/internal/api"
)

func pkce() (verifier, challenge string) {
	verifier = strings.Repeat("v", 43)
	sum := sha256.Sum256([]byte(verifier))
	return verifier, base64.RawURLEncoding.EncodeToString(sum[:])
}

// The app's sign-in: a code works once, only with the verifier it was made for, and what it returns is a device token that
// the person sees in their phones and can revoke.
func TestAppSignInCodeBecomesARevocableDeviceToken(t *testing.T) {
	f := setup(t)
	ctx := context.Background()
	t.Cleanup(func() {
		_, _ = f.pools.Web.Exec(context.Background(), `DELETE FROM app_sign_in_codes WHERE org_id=$1`, f.org)
	})
	verifier, challenge := pkce()

	code, err := f.svc.IssueAppCode(ctx, f.org, f.alice, challenge)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := f.svc.ExchangeAppCode(ctx, code, strings.Repeat("x", 43), "Pixel"); !errors.Is(err, api.ErrNoToken) {
		t.Fatalf("a wrong verifier = %v, want no token", err)
	}
	// The wrong verifier spent the code: a thief who guessed once has nothing to retry with.
	if _, err := f.svc.ExchangeAppCode(ctx, code, verifier, "Pixel"); !errors.Is(err, api.ErrNoToken) {
		t.Fatalf("a spent code = %v, want no token", err)
	}

	code, _ = f.svc.IssueAppCode(ctx, f.org, f.alice, challenge)
	tok, err := f.svc.ExchangeAppCode(ctx, code, verifier, "Pixel")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := f.svc.ExchangeAppCode(ctx, code, verifier, "Pixel"); !errors.Is(err, api.ErrNoToken) {
		t.Fatalf("a code used twice = %v, want no token", err)
	}
	c, err := f.svc.Authenticate(ctx, "Bearer "+tok.Secret)
	if err != nil || c.PrincipalID != f.alice || !c.Can(api.ScopeWrite) {
		t.Fatalf("device token authenticates as %+v, %v", c, err)
	}
	ds, err := f.svc.Devices(ctx, f.org, f.alice)
	if err != nil || len(ds) != 1 || ds[0].Name != "Phone: Pixel" {
		t.Fatalf("devices = %+v, %v", ds, err)
	}
	if err := f.svc.RevokeDevice(ctx, f.org, f.bob, ds[0].ID); !errors.Is(err, api.ErrNotFound) {
		t.Fatalf("bob revoking alice's phone = %v, want not found", err)
	}
	if err := f.svc.RevokeDevice(ctx, f.org, f.alice, ds[0].ID); err != nil {
		t.Fatal(err)
	}
	if _, err := f.svc.Authenticate(ctx, "Bearer "+tok.Secret); !errors.Is(err, api.ErrNoToken) {
		t.Fatalf("a revoked phone still signs in: %v", err)
	}
}
