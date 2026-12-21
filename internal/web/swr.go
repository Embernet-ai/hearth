package web

// A small stale-while-revalidate cache for the slow parts of the dashboard.
//
// The dashboard's numbers come from EmberOps timesheets, a count per tile, the sales pipeline, Mautic, Postiz and
// GitHub. Read one after another on every visit they took 3 to 20 seconds, and the interface keeps the page you left
// on the screen until the new one arrives, so going back to the dashboard looked like a click that did nothing
// (Patrick, 2026-12-18). A value is now read once, shared by everybody asking for the same thing at the same
// moment, and kept: inside the fresh window it is returned as it is, past it the old value is returned at once while
// one refresh runs in the background, and the caller learns that it was old so the page can ask again in a moment.
// Only a first read, or one older than maxAge, waits for the real answer.

import (
	"context"
	"sync"
	"time"
)

type swrEntry[T any] struct {
	val  T
	at   time.Time
	err  error         // why the last load failed, until one succeeds
	busy chan struct{} // closed when the refresh in flight ends; nil when none
}

type swr[K comparable, T any] struct {
	mu     sync.Mutex
	m      map[K]*swrEntry[T]
	fresh  time.Duration // returned as is, no refresh
	maxAge time.Duration // older than this waits for a real read
	grace  time.Duration // how long a stale read waits for its refresh before returning the old value
	bg     time.Duration // the bound on a refresh that nobody is waiting for
}

func newSWR[K comparable, T any](fresh, maxAge, grace, bg time.Duration) *swr[K, T] {
	return &swr[K, T]{m: map[K]*swrEntry[T]{}, fresh: fresh, maxAge: maxAge, grace: grace, bg: bg}
}

// get returns the value for key, loading it with load when it is missing or old. stale is true when the value
// returned is older than the fresh window, so a refresh is under way. A load that fails is not kept, and while
// an old value exists its caller keeps getting that value rather than the error.
func (c *swr[K, T]) get(ctx context.Context, key K, load func(context.Context) (T, error)) (v T, stale bool, err error) {
	c.mu.Lock()
	e := c.m[key]
	if e == nil {
		e = &swrEntry[T]{}
		c.m[key] = e
	}
	have := !e.at.IsZero()
	age := time.Since(e.at)
	if have && age < c.fresh {
		v = e.val
		c.mu.Unlock()
		return v, false, nil
	}
	busy := e.busy
	if busy == nil {
		busy = make(chan struct{})
		e.busy = busy
		// The refresh outlives this request, so it is cut off by its own bound, never by the caller going away.
		bctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), c.bg)
		go func() {
			defer cancel()
			nv, lerr := load(bctx)
			c.mu.Lock()
			if lerr == nil {
				e.val, e.at, e.err = nv, time.Now(), nil
			} else {
				e.err = lerr
			}
			e.busy = nil
			c.mu.Unlock()
			close(busy)
		}()
	}
	c.mu.Unlock()

	wait := c.maxAge
	if have && age < c.maxAge {
		wait = c.grace
	}
	timer := time.NewTimer(wait)
	defer timer.Stop()
	select {
	case <-busy:
	case <-timer.C:
	case <-ctx.Done():
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if e.at.IsZero() {
		if e.err != nil {
			return v, false, e.err
		}
		if ctx.Err() != nil {
			return v, false, ctx.Err()
		}
		return v, false, errSWRLoad
	}
	return e.val, time.Since(e.at) >= c.fresh, nil
}

type swrError string

func (e swrError) Error() string { return string(e) }

const errSWRLoad = swrError("the value could not be read")

// forget drops everything: for tests, and for a write that changes what the page would show (a decision on time off), so the
// person who made the change never sees their own old answer.
func (c *swr[K, T]) forget() {
	c.mu.Lock()
	clear(c.m)
	c.mu.Unlock()
}
