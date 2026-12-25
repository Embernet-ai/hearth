package scripting

import (
	"context"
	"errors"
	"runtime"
	"sync"
)

// ErrBusy is the answer to a custom function call when the person already has more waiting than the server will hold.
var ErrBusy = errors.New("scripting: too many custom function calls are waiting, try again in a moment")

// gate decides when a custom function call may run. A sheet full of =MYFUNC(...) cells sends hundreds of calls at once, and each one is a script runtime, so
// without a rule one person's one big sheet would hold every runtime the server has while everyone else's cells sat on Loading. The rule: only so many run at
// once on the server, each person has a share of those (a few), and the calls that have to wait wait in a line of their own, one line per person, served in
// turn. A person with 1,000 calls waiting is served one call at a time, round and round with everyone else who is waiting, so a small sheet is not stuck behind a
// large one. A person's line is bounded, and past it a call is refused at once instead of holding memory.
type gate struct {
	mu       sync.Mutex
	max      int // runs at once, the whole server
	maxPer   int // runs at once, one person
	maxQueue int // waiting calls, one person
	running  int
	per      map[string]int
	waiting  map[string][]*waiter
	ring     []string // people with a line, in the order they are served; the next to serve is at the front
}

type waiter struct {
	ch      chan struct{}
	granted bool
}

func newGate(max, maxPer, maxQueue int) *gate {
	return &gate{max: max, maxPer: maxPer, maxQueue: maxQueue, per: map[string]int{}, waiting: map[string][]*waiter{}}
}

// defaultGate sizes the gate to the machine: two runs a core, between four and sixteen, and a quarter of them (one to three) for one person.
func defaultGate() *gate {
	n := min(max(runtime.NumCPU()*2, 4), 16)
	return newGate(n, min(max(n/4, 1), 3), 1000)
}

// acquire waits for the person's turn and returns the function that gives the place back. It returns when the context ends, or at once with ErrBusy if the
// person's line is full.
func (g *gate) acquire(ctx context.Context, person string) (func(), error) {
	g.mu.Lock()
	if len(g.waiting[person]) == 0 && g.running < g.max && g.per[person] < g.maxPer {
		g.running++
		g.per[person]++
		g.mu.Unlock()
		return g.releaser(person), nil
	}
	if len(g.waiting[person]) >= g.maxQueue {
		g.mu.Unlock()
		return nil, ErrBusy
	}
	w := &waiter{ch: make(chan struct{})}
	if len(g.waiting[person]) == 0 {
		g.ring = append(g.ring, person)
	}
	g.waiting[person] = append(g.waiting[person], w)
	g.mu.Unlock()
	select {
	case <-w.ch:
		return g.releaser(person), nil
	case <-ctx.Done():
		g.mu.Lock()
		if w.granted { // the place came as the context ended: hand it on
			g.mu.Unlock()
			g.releaser(person)()
			return nil, ctx.Err()
		}
		g.drop(person, w)
		g.mu.Unlock()
		return nil, ctx.Err()
	}
}

func (g *gate) releaser(person string) func() {
	var once sync.Once
	return func() {
		once.Do(func() {
			g.mu.Lock()
			g.running--
			if g.per[person]--; g.per[person] <= 0 {
				delete(g.per, person)
			}
			g.dispatch()
			g.mu.Unlock()
		})
	}
}

// drop takes a waiter out of its line (the lock is held).
func (g *gate) drop(person string, w *waiter) {
	q := g.waiting[person]
	for i, x := range q {
		if x == w {
			g.waiting[person] = append(q[:i], q[i+1:]...)
			break
		}
	}
	if len(g.waiting[person]) == 0 {
		g.forget(person)
	}
}

func (g *gate) forget(person string) {
	delete(g.waiting, person)
	for i, p := range g.ring {
		if p == person {
			g.ring = append(g.ring[:i], g.ring[i+1:]...)
			break
		}
	}
}

// dispatch gives free places to waiting people, one call each in turn (the lock is held).
func (g *gate) dispatch() {
	for g.running < g.max {
		picked := -1
		for i, p := range g.ring {
			if g.per[p] < g.maxPer {
				picked = i
				break
			}
		}
		if picked < 0 {
			return
		}
		p := g.ring[picked]
		w := g.waiting[p][0]
		g.waiting[p] = g.waiting[p][1:]
		g.ring = append(g.ring[:picked], g.ring[picked+1:]...)
		if len(g.waiting[p]) > 0 {
			g.ring = append(g.ring, p) // to the back of the turn
		} else {
			delete(g.waiting, p)
		}
		g.running++
		g.per[p]++
		w.granted = true
		close(w.ch)
	}
}

// load says how busy the gate is: runs now and calls waiting.
func (g *gate) load() (running, waiting int) {
	g.mu.Lock()
	defer g.mu.Unlock()
	for _, q := range g.waiting {
		waiting += len(q)
	}
	return g.running, waiting
}
