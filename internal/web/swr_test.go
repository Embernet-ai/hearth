package web

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"sync/atomic"
	"testing"
	"time"

	"github.com/Embernet-ai/hearth/internal/auth"
	"github.com/Embernet-ai/hearth/internal/timelog"
)

// Live 2026-12-18: the dashboard read EmberOps, the sales pipeline, Mautic and GitHub one after another on every visit and
// took 3 to 20 seconds, so going back to it from another page looked like a click that did nothing.

func TestSWRReadsOnceFreshReturnsOldAtOnceAndRefreshesBehind(t *testing.T) {
	c := newSWR[string, int](50*time.Millisecond, time.Minute, 20*time.Millisecond, time.Second)
	var loads atomic.Int32
	slow := make(chan struct{})
	load := func(context.Context) (int, error) {
		n := int(loads.Add(1))
		if n > 1 {
			<-slow
		}
		return n, nil
	}
	ctx := context.Background()
	if v, stale, err := c.get(ctx, "k", load); err != nil || v != 1 || stale {
		t.Fatalf("first read = %d stale=%v err=%v", v, stale, err)
	}
	if v, stale, _ := c.get(ctx, "k", load); v != 1 || stale || loads.Load() != 1 {
		t.Fatalf("a fresh value read again = %d stale=%v after %d loads, want it kept", v, stale, loads.Load())
	}
	time.Sleep(60 * time.Millisecond)
	t0 := time.Now()
	v, stale, _ := c.get(ctx, "k", load)
	if v != 1 || !stale {
		t.Fatalf("an old value = %d stale=%v, want the old one marked stale", v, stale)
	}
	if time.Since(t0) > 500*time.Millisecond {
		t.Fatalf("an old value took %s, want it at once", time.Since(t0))
	}
	// A second visitor while the refresh is running joins it and starts no other.
	c.get(ctx, "k", load)
	if loads.Load() != 2 {
		t.Fatalf("%d loads while one refresh was running, want 2 in all", loads.Load())
	}
	close(slow)
	time.Sleep(30 * time.Millisecond)
	if v, stale, _ := c.get(ctx, "k", load); v != 2 || stale {
		t.Fatalf("after the refresh = %d stale=%v, want 2 fresh", v, stale)
	}
}

func TestSWRFailureIsReportedAndNeverKept(t *testing.T) {
	c := newSWR[string, int](time.Minute, time.Minute, 10*time.Millisecond, time.Second)
	boom := errors.New("boom")
	if _, _, err := c.get(context.Background(), "k", func(context.Context) (int, error) { return 0, boom }); !errors.Is(err, boom) {
		t.Fatalf("err = %v, want the load's own", err)
	}
	if v, _, err := c.get(context.Background(), "k", func(context.Context) (int, error) { return 7, nil }); err != nil || v != 7 {
		t.Fatalf("after a failure = %d, %v, want a fresh read", v, err)
	}
}

type slowHours struct {
	timelog.Store
	calls atomic.Int32
	wait  time.Duration
}

func (a *slowHours) PersonHours(context.Context, string, string, string, time.Time, time.Time, time.Time) (*timelog.PersonHours, error) {
	a.calls.Add(1)
	time.Sleep(a.wait)
	return &timelog.PersonHours{Target: 2400, Set: true, WeekTarget: 2400}, nil
}

func TestDashboardNumbersAreKeptBetweenVisits(t *testing.T) {
	h := &slowHours{wait: 200 * time.Millisecond}
	s := &Server{time: h, log: slog.New(slog.NewTextHandler(io.Discard, nil))}
	id := &auth.Identity{OrgID: "o", PrincipalID: "me"}
	t0 := time.Now()
	if p, _, status, _ := s.statsCached(context.Background(), id, "", false); p == nil || status != 0 {
		t.Fatalf("first visit: %v %d", p, status)
	}
	if time.Since(t0) < 200*time.Millisecond {
		t.Fatalf("first visit took %s, want the real read", time.Since(t0))
	}
	t1 := time.Now()
	for i := 0; i < 5; i++ {
		if p, stale, _, _ := s.statsCached(context.Background(), id, "", false); p == nil || stale {
			t.Fatalf("return visit %d: %v stale=%v", i, p, stale)
		}
	}
	if d := time.Since(t1); d > 100*time.Millisecond {
		t.Errorf("five return visits took %s, want them at once", d)
	}
	if n := h.calls.Load(); n != 1 {
		t.Errorf("hours read %d times for six visits, want once", n)
	}
	// Somebody else's numbers are their own read, never another person's kept panel.
	other := &auth.Identity{OrgID: "o", PrincipalID: "you"}
	s.statsCached(context.Background(), other, "", false)
	if n := h.calls.Load(); n != 2 {
		t.Errorf("hours read %d times after a second person, want 2", n)
	}
}
