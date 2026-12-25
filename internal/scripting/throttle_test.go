package scripting

import (
	"context"
	"errors"
	"sync"
	"testing"
	"time"
)

func mustAcquire(t *testing.T, g *gate, person string) func() {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	rel, err := g.acquire(ctx, person)
	if err != nil {
		t.Fatal(err)
	}
	return rel
}

// startWaiter asks for a place from a goroutine and reports when it is granted.
func startWaiter(g *gate, person string) chan func() {
	got := make(chan func(), 1)
	go func() {
		rel, err := g.acquire(context.Background(), person)
		if err == nil {
			got <- rel
		}
	}()
	return got
}

func waitFor(t *testing.T, g *gate, waiting int) {
	t.Helper()
	for i := 0; i < 200; i++ {
		if _, w := g.load(); w == waiting {
			return
		}
		time.Sleep(5 * time.Millisecond)
	}
	_, w := g.load()
	t.Fatalf("waiting %d, want %d", w, waiting)
}

// One person with a long line does not hold the places against a person with one call: the places go round.
func TestAGateServesPeopleInTurn(t *testing.T) {
	g := newGate(2, 2, 100)
	a1, a2 := mustAcquire(t, g, "alice"), mustAcquire(t, g, "alice")
	var aWaits []chan func()
	for i := 0; i < 5; i++ {
		aWaits = append(aWaits, startWaiter(g, "alice"))
		waitFor(t, g, i+1)
	}
	b := startWaiter(g, "bob")
	waitFor(t, g, 6)
	recv := func(c chan func(), what string) func() {
		select {
		case r := <-c:
			return r
		case <-time.After(2 * time.Second):
			t.Fatalf("%s was never served", what)
			return nil
		}
	}
	a1() // one place free: Alice queued first, so she is served first
	relA := recv(aWaits[0], "alice's first waiting call")
	relA() // she gives it straight back: Bob is next, ahead of her other four
	recv(b, "bob behind alice's line")()
	a2()
	for i := 1; i < 5; i++ {
		select {
		case r := <-aWaits[i]:
			r()
		case <-time.After(2 * time.Second):
			t.Fatalf("alice's call %d was never served", i)
		}
	}
	if r, w := g.load(); r != 0 || w != 0 {
		t.Fatalf("the gate is not empty: %d running %d waiting", r, w)
	}
}

// A person never holds more than their share, even when the server has places free.
func TestAGateCapsOnePerson(t *testing.T) {
	g := newGate(4, 1, 10)
	a1 := mustAcquire(t, g, "alice")
	a2 := startWaiter(g, "alice")
	waitFor(t, g, 1)
	b := mustAcquire(t, g, "bob") // bob is not held by alice's cap
	select {
	case <-a2:
		t.Fatal("alice ran two at once under a cap of one")
	case <-time.After(50 * time.Millisecond):
	}
	a1()
	select {
	case r := <-a2:
		r()
	case <-time.After(2 * time.Second):
		t.Fatal("alice's second call never ran")
	}
	b()
}

func TestAGateRefusesAFullLineAndForgetsTheCancelled(t *testing.T) {
	g := newGate(1, 1, 2)
	hold := mustAcquire(t, g, "alice")
	ctx, cancel := context.WithCancel(context.Background())
	var wg sync.WaitGroup
	for i := 0; i < 2; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if _, err := g.acquire(ctx, "alice"); !errors.Is(err, context.Canceled) {
				t.Errorf("a cancelled wait: %v", err)
			}
		}()
		waitFor(t, g, i+1)
	}
	if _, err := g.acquire(context.Background(), "alice"); !errors.Is(err, ErrBusy) {
		t.Fatalf("a full line: %v", err)
	}
	cancel() // the waiters give up: their places in the line are gone
	wg.Wait()
	waitFor(t, g, 0)
	hold()
	if r, w := g.load(); r != 0 || w != 0 {
		t.Fatalf("the gate is not empty: %d running %d waiting", r, w)
	}
	bob := mustAcquire(t, g, "bob")
	bob()
}
