package web

import (
	"context"
	"net/http/httptest"
	"testing"
	"time"
)

// A page the proxy gave up on must not cancel the call to the model, or a cold model never finishes loading.
func TestTheModelCallOutlivesTheRequestThatAskedForIt(t *testing.T) {
	rc, cancel := context.WithCancel(context.Background())
	r := httptest.NewRequest("POST", "/settings/assistant/test", nil).WithContext(rc)
	ctx, stop := aiCallContext(r)
	defer stop()
	cancel()
	if err := ctx.Err(); err != nil {
		t.Fatalf("the call was cancelled with its request: %v", err)
	}
	if dl, ok := ctx.Deadline(); !ok || time.Until(dl) < 4*time.Minute {
		t.Fatalf("the call has no five minute bound: %v %v", dl, ok)
	}
}
