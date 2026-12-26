package auth

import (
	"context"
	"sync/atomic"
	"testing"
	"time"
)

// A first sign-in used to wait for the whole of OnSignIn, which on live Hearth is a call to EmberOPS with a 20 s timeout: with EmberOPS slow
// the callback answered in 21 s and the page the person landed on gave up ("Hearth took too long to answer").
func TestSignInDoesNotWaitOnASlowHook(t *testing.T) {
	var finished atomic.Bool
	o := &OIDC{SignInGrace: 100 * time.Millisecond, OnSignIn: func(ctx context.Context, _, _ string) {
		select {
		case <-time.After(600 * time.Millisecond):
			finished.Store(true)
		case <-ctx.Done():
		}
	}}
	reqCtx, cancel := context.WithCancel(context.Background())
	start := time.Now()
	o.runOnSignIn(reqCtx, "org", "person")
	if d := time.Since(start); d > 400*time.Millisecond {
		t.Fatalf("sign-in waited %v on the hook, want about the 100ms grace", d)
	}
	cancel() // the request ends; the hook must still finish its work
	deadline := time.Now().Add(3 * time.Second)
	for !finished.Load() {
		if time.Now().After(deadline) {
			t.Fatal("the hook did not finish after the sign-in went on")
		}
		time.Sleep(10 * time.Millisecond)
	}
}

// A quick hook is still done before the sign-in returns, so the first page finds what it made.
func TestSignInWaitsForAQuickHook(t *testing.T) {
	var ran atomic.Bool
	o := &OIDC{OnSignIn: func(context.Context, string, string) { time.Sleep(50 * time.Millisecond); ran.Store(true) }}
	o.runOnSignIn(context.Background(), "org", "person")
	if !ran.Load() {
		t.Fatal("a hook that answers inside the grace was not waited for")
	}
}
