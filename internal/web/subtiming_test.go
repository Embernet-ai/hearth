package web

import (
	"context"
	"strings"
	"testing"
	"time"
)

func TestEachDashboardReadIsNamedInServerTiming(t *testing.T) {
	ctx, st := withSubTimes(context.Background())
	timeRead(ctx, "d-calendar", func() { time.Sleep(5 * time.Millisecond) })
	timeRead(ctx, "s-hours", func() {})
	h := st.header()
	if !strings.Contains(h, "d-calendar;dur=") || !strings.Contains(h, "s-hours;dur=") {
		t.Fatalf("header = %q", h)
	}
	// With no collector a read just runs.
	ran := false
	timeRead(context.Background(), "x", func() { ran = true })
	if !ran {
		t.Fatal("read did not run")
	}
}
