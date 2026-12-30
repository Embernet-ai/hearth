package main

import (
	"context"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func TestCRMDeadline(t *testing.T) {
	t.Setenv("CRM_SYNC_DEADLINE", "")
	if d, err := crmDeadline(); err != nil || d != crmDefaultDeadline {
		t.Fatalf("default: %v %v", d, err)
	}
	t.Setenv("CRM_SYNC_DEADLINE", "20m")
	if d, err := crmDeadline(); err != nil || d != 20*time.Minute {
		t.Fatalf("set: %v %v", d, err)
	}
	for _, bad := range []string{"soon", "0s", "-5m"} {
		t.Setenv("CRM_SYNC_DEADLINE", bad)
		if _, err := crmDeadline(); err == nil {
			t.Fatalf("%q was accepted", bad)
		}
	}
}

func TestCRMCallURL(t *testing.T) {
	t.Setenv("CRM_SYNC_EMBEROPS_INTERNAL_URL", "")
	if u, err := crmCallURL(); u != nil || err != nil {
		t.Fatalf("empty: %v %v", u, err)
	}
	t.Setenv("CRM_SYNC_EMBEROPS_INTERNAL_URL", "http://emberops-web.emberops-next.svc:8000/")
	if u, err := crmCallURL(); err != nil || u.Host != "emberops-web.emberops-next.svc:8000" {
		t.Fatalf("set: %v %v", u, err)
	}
	t.Setenv("CRM_SYNC_EMBEROPS_INTERNAL_URL", "emberops-web")
	if _, err := crmCallURL(); err == nil {
		t.Fatal("a bare host was accepted")
	}
}

func TestCRMStoppedNamesTheStep(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), time.Nanosecond)
	defer cancel()
	<-ctx.Done()
	var step atomic.Value
	step.Store("people of leads")
	err := crmStopped(ctx, time.Minute, &step, ctx.Err())
	if err == nil || !strings.Contains(err.Error(), `during "people of leads"`) {
		t.Fatalf("got %v", err)
	}
	live := context.Background()
	if err := crmStopped(live, time.Minute, &step, context.Canceled); err != context.Canceled {
		t.Fatalf("a live context changed the error: %v", err)
	}
}
