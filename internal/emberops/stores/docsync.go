package stores

import (
	"context"
	"errors"
	"fmt"

	"github.com/Embernet-ai/hearth/internal/core"
	"github.com/Embernet-ai/hearth/internal/docs"
	"github.com/Embernet-ai/hearth/internal/jobs"
)

// PushKind is the queue job that sends one document to EmberOPS again.
const PushKind = "emberops.push"

// Enqueuer is the part of the job queue the copy to EmberOPS needs.
type Enqueuer interface {
	Enqueue(ctx context.Context, s jobs.Spec) (int64, error)
}

type pushJob struct {
	DocID string `json:"doc_id"`
}

// maxParentDepth stops a parent loop from walking forever.
const maxParentDepth = 50

// pushSoft copies a saved document into EmberOPS. Hearth's own save is already
// done and is what the person asked for, so a copy EmberOPS does not take is not
// a failed save: it is queued and sent again until it lands. Without a queue
// (the migration command, tests) the failure is only logged.
func (s *Docs) pushSoft(ctx context.Context, orgID string, actor *core.Subjects, d *docs.Document) {
	err := s.push(ctx, orgID, actor, d)
	if err == nil {
		return
	}
	s.log().Warn("emberops: the copy did not land, queued to send again", "id", d.ID, "error", err)
	s.requeue(ctx, orgID, d.ID)
}

func (s *Docs) pushByIDSoft(ctx context.Context, orgID string, actor core.Subjects, id string) {
	d, err := s.Store.Get(ctx, orgID, actor, id)
	if err != nil {
		s.log().Warn("emberops: could not read a saved document to copy it", "id", id, "error", err)
		s.requeue(ctx, orgID, id)
		return
	}
	s.pushSoft(ctx, orgID, &actor, d)
}

func (s *Docs) requeue(ctx context.Context, orgID, id string) {
	if s.Retry == nil {
		return
	}
	// A cancelled request must not stop the retry from being recorded.
	if _, err := s.Retry.Enqueue(context.WithoutCancel(ctx), jobs.Spec{
		OrgID: orgID, Kind: PushKind, Payload: pushJob{DocID: id}, UniqueKey: id, MaxAttempts: 12,
	}); err != nil {
		s.log().Error("emberops: could not queue a copy to send again", "id", id, "error", err)
	}
}

// pushParents sends every ancestor of d EmberOPS may lack, root first, so the
// reference the child carries resolves.
func (s *Docs) pushParents(ctx context.Context, orgID string, d *docs.Document) error {
	var chain []*docs.Document
	seen := map[string]bool{d.ID: true}
	cur := d
	for cur.ParentID != nil && len(chain) < maxParentDepth {
		pid := *cur.ParentID
		if seen[pid] {
			break
		}
		seen[pid] = true
		p, err := s.Store.GetAsSystem(ctx, orgID, pid)
		if err != nil {
			return fmt.Errorf("read parent %s: %w", pid, err)
		}
		chain = append(chain, p)
		cur = p
	}
	for i := len(chain) - 1; i >= 0; i-- {
		if err := s.pushOne(ctx, orgID, chain[i]); err != nil {
			return err
		}
	}
	return nil
}

// pushOne is push for a parent that has to exist already; its own parent was
// sent just before it.
func (s *Docs) pushOne(ctx context.Context, orgID string, d *docs.Document) error {
	return s.push(ctx, orgID, nil, d)
}

// RetryPush is the queue handler: it reads the document as it is now and sends
// it, so a retry never carries a stale copy. A document gone from Hearth has
// nothing left to send.
func (s *Docs) RetryPush(ctx context.Context, j *jobs.Job) error {
	var p pushJob
	if err := j.Decode(&p); err != nil {
		return nil // a payload that cannot be read never will be; do not retry it
	}
	d, err := s.Store.GetAsSystem(ctx, j.OrgID, p.DocID)
	if err != nil {
		if errors.Is(err, docs.ErrNotFound) {
			return nil
		}
		return err
	}
	return s.push(ctx, j.OrgID, nil, d)
}

// PushBody sends a document to EmberOps as the editor left it. The editor's edits go to Hearth one at a time and are not sent to
// EmberOps as they happen, so EmberOps' copy of the body lags until something sends it; the web layer calls this a few seconds after the last
// edit. A copy EmberOps does not take is queued to be sent again (pushSoft), so an EmberOps that is down loses nothing: Hearth's body is the
// one that is read, and the queue catches EmberOps up when it is back. Only documents go: sheets and slides have no EmberOps copy of a body.
func (s *Docs) PushBody(ctx context.Context, orgID string, actor core.Subjects, id string) {
	d, err := s.Store.Get(ctx, orgID, actor, id)
	if err != nil {
		s.log().Warn("emberops: could not read an edited document to copy it", "id", id, "error", err)
		s.requeue(ctx, orgID, id)
		return
	}
	if d.Kind != docs.KindDoc {
		return
	}
	s.pushSoft(ctx, orgID, &actor, d)
}
