package web

import (
	"context"
	"sync"
	"time"

	"github.com/Embernet-ai/hearth/internal/core"
)

// bodyPusher is a document store that can copy an edited document to another system (EmberOps keeps a copy of every document's body).
type bodyPusher interface {
	PushBody(ctx context.Context, orgID string, actor core.Subjects, id string)
}

// bodyPushDelay is how long a document is left alone after its last edit before its copy is sent: a person typing makes an edit every
// moment, and one copy a few seconds after they stop is what EmberOps needs.
const bodyPushDelay = 4 * time.Second

// debouncedPush runs one push per document after the edits to it go quiet. Every edit moves the push back; a document edited by two people
// is pushed once, as the last of them.
type debouncedPush struct {
	delay time.Duration
	push  func(orgID string, actor core.Subjects, docID string)
	mu    sync.Mutex
	due   map[string]*time.Timer
}

func newDebouncedPush(delay time.Duration, push func(orgID string, actor core.Subjects, docID string)) *debouncedPush {
	return &debouncedPush{delay: delay, push: push, due: map[string]*time.Timer{}}
}

// Edited notes an edit to the document.
func (d *debouncedPush) Edited(orgID string, actor core.Subjects, docID string) {
	d.mu.Lock()
	defer d.mu.Unlock()
	if t, ok := d.due[docID]; ok {
		t.Stop()
	}
	d.due[docID] = time.AfterFunc(d.delay, func() {
		d.mu.Lock()
		delete(d.due, docID)
		d.mu.Unlock()
		d.push(orgID, actor, docID)
	})
}

// Pending is how many documents are waiting for their copy to go.
func (d *debouncedPush) Pending() int {
	d.mu.Lock()
	defer d.mu.Unlock()
	return len(d.due)
}

// noteEdited tells the store that keeps the other copy that this document was just edited. It does nothing when the store has no other copy.
func (s *Server) noteEdited(orgID string, actor core.Subjects, docID string) {
	p, ok := s.docs.(bodyPusher)
	if !ok {
		return
	}
	s.pushOnce.Do(func() {
		s.bodyPush = newDebouncedPush(bodyPushDelay, func(orgID string, actor core.Subjects, docID string) {
			p.PushBody(context.WithoutCancel(context.Background()), orgID, actor, docID)
		})
	})
	s.bodyPush.Edited(orgID, actor, docID)
}
