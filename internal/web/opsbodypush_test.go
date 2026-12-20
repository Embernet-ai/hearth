package web

import (
	"sync"
	"testing"
	"time"

	"github.com/Embernet-ai/hearth/internal/core"
)

// A person typing makes an edit every moment: the copy goes once, after they stop, and each document has its own.
func TestEditsAreCopiedOnceAfterTheyGoQuiet(t *testing.T) {
	var mu sync.Mutex
	got := map[string]int{}
	d := newDebouncedPush(40*time.Millisecond, func(_ string, _ core.Subjects, docID string) {
		mu.Lock()
		got[docID]++
		mu.Unlock()
	})
	for i := 0; i < 8; i++ {
		d.Edited("org", nil, "doc-a")
		time.Sleep(5 * time.Millisecond)
	}
	d.Edited("org", nil, "doc-b")
	mu.Lock()
	if len(got) != 0 {
		t.Fatalf("a copy went while edits were still coming: %v", got)
	}
	mu.Unlock()
	if d.Pending() != 2 {
		t.Fatalf("pending %d, want 2", d.Pending())
	}
	time.Sleep(150 * time.Millisecond)
	mu.Lock()
	defer mu.Unlock()
	if got["doc-a"] != 1 || got["doc-b"] != 1 || d.Pending() != 0 {
		t.Fatalf("copies %v, pending %d; want one each", got, d.Pending())
	}
	// A later edit is copied again.
	d.Edited("org", nil, "doc-a")
	mu.Unlock()
	time.Sleep(120 * time.Millisecond)
	mu.Lock()
	if got["doc-a"] != 2 {
		t.Fatalf("a later edit was not copied: %v", got)
	}
}
