package web

import (
	"context"
	"sync/atomic"
	"testing"
	"time"

	cal "github.com/Embernet-ai/hearth/internal/calendar"
)

// slowCal answers Between slowly after its first call, like the EmberOps back end did live (1 to 5 s, 2026-12-19).
type slowCal struct {
	cal.Store
	calls atomic.Int32
	delay time.Duration
}

func (c *slowCal) Between(ctx context.Context, org, me string, from, to time.Time) ([]cal.Entry, error) {
	if c.calls.Add(1) > 1 {
		select {
		case <-time.After(c.delay):
		case <-ctx.Done():
		}
	}
	return []cal.Entry{{Title: "kept"}}, nil
}

func TestDashboardCalendarComesFromTheKeptReadWhenTheBackEndIsSlow(t *testing.T) {
	s := &Server{}
	s.calendar = &slowCal{delay: 3 * time.Second}
	from := time.Now()
	to := from.Add(24 * time.Hour)
	if _, _, err := s.calendarCached(context.Background(), "o", "p", from, to); err != nil {
		t.Fatal(err)
	}
	t0 := time.Now()
	got, stale, err := s.calendarCached(context.Background(), "o", "p", from, to)
	if err != nil || len(got) != 1 || !stale {
		t.Fatalf("second visit = %v stale=%v err=%v, want the kept entries marked stale", got, stale, err)
	}
	if d := time.Since(t0); d > time.Second {
		t.Fatalf("second visit waited %s for a slow calendar, want it at once", d)
	}
}
