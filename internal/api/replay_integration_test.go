package api_test

// An idempotent replay never makes a second document because a read failed. On 2026-12-28 Sentry filed 255 duplicate tasks:
// the replay forgot the external id whenever the document read returned any error, and the read turned every failure,
// a database blip included, into "not found".

import (
	"bytes"
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"

	"github.com/google/uuid"

	"github.com/Embernet-ai/hearth/internal/api"
	"github.com/Embernet-ai/hearth/internal/core"
	"github.com/Embernet-ai/hearth/internal/docs"
	"github.com/Embernet-ai/hearth/internal/timelog"
)

// flakyAz is the real authorizer until fail is set, then every access check fails the way a dropped connection does.
type flakyAz struct {
	docs.Authorizer
	fail atomic.Bool
}

func (a *flakyAz) Require(ctx context.Context, s core.Subjects, ref core.Ref, l core.AccessLevel) error {
	if a.fail.Load() {
		return errors.New("authz: members only: connection reset by peer")
	}
	return a.Authorizer.Require(ctx, s, ref, l)
}

func TestReplayKeepsItsRefOnATransientFailure(t *testing.T) {
	f := setup(t)
	flaky := &flakyAz{Authorizer: f.az}
	d := docs.New(f.pools.Web, flaky)
	svc := api.New(f.pools.Web, f.az, d).WithTime(timelog.New(f.pools.Web, f.az))
	h := svc.Routes()
	tok := f.token(t, f.alice, api.ScopeWrite)
	post := func(tok string) *httptest.ResponseRecorder {
		req := httptest.NewRequest(http.MethodPost, "/v1/documents", bytes.NewReader(mustJSON(t, map[string]any{
			"kind": "task", "title": "Replay me", "external_id": "S-1", "source": "sentry"})))
		req.Header.Set("Authorization", "Bearer "+tok)
		req.Header.Set("Content-Type", "application/json")
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		return rec
	}
	count := func() (docsN, refs int) {
		ctx := context.Background()
		_ = f.pools.Web.QueryRow(ctx, `SELECT count(*) FROM documents WHERE org_id=$1 AND title='Replay me'`, f.org).Scan(&docsN)
		_ = f.pools.Web.QueryRow(ctx, `SELECT count(*) FROM external_refs WHERE org_id=$1 AND source='sentry'`, f.org).Scan(&refs)
		return
	}
	if rec := post(tok); rec.Code != http.StatusCreated {
		t.Fatalf("first create: %d %s", rec.Code, rec.Body)
	}

	// A transient failure on the replay: a retryable error, the ref kept, no second document.
	flaky.fail.Store(true)
	for i := 0; i < 3; i++ {
		if rec := post(tok); rec.Code != http.StatusServiceUnavailable {
			t.Fatalf("replay during a failure: %d %s, want 503", rec.Code, rec.Body)
		}
	}
	flaky.fail.Store(false)
	if n, r := count(); n != 1 || r != 1 {
		t.Fatalf("after failures: %d documents, %d refs, want 1 and 1", n, r)
	}
	// The retry lands on the same document.
	if rec := post(tok); rec.Code != http.StatusOK || rec.Header().Get("Idempotent-Replay") != "true" {
		t.Fatalf("retry: %d %s, want the replay", rec.Code, rec.Body)
	}

	// A caller who may not see the document is refused, never handed a duplicate, and the ref survives.
	if rec := post(f.token(t, f.bob, api.ScopeWrite)); rec.Code != http.StatusForbidden {
		t.Fatalf("a caller without access: %d %s, want 403", rec.Code, rec.Body)
	}
	if n, r := count(); n != 1 || r != 1 {
		t.Fatalf("after a refused replay: %d documents, %d refs, want 1 and 1", n, r)
	}
}

// Get still hides a document from somebody who may not view it, and no longer calls a failed check "not found".
func TestGetSeparatesDeniedFromFailed(t *testing.T) {
	f := setup(t)
	flaky := &flakyAz{Authorizer: f.az}
	d := docs.New(f.pools.Web, flaky)
	ctx := context.Background()
	made, err := d.Create(ctx, f.org, f.subj(t, f.alice), docs.CreateParams{Kind: "task", Title: "Seen", Task: &docs.TaskFields{Status: docs.StatusTodo}})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := d.Get(ctx, f.org, f.subj(t, f.bob), made.ID); !errors.Is(err, docs.ErrNotFound) {
		t.Fatalf("denied: %v, want ErrNotFound", err)
	}
	if _, err := d.Get(ctx, f.org, f.subj(t, f.alice), uuid.NewString()); !errors.Is(err, docs.ErrNotFound) {
		t.Fatalf("missing: %v, want ErrNotFound", err)
	}
	flaky.fail.Store(true)
	if _, err := d.Get(ctx, f.org, f.subj(t, f.alice), made.ID); err == nil || errors.Is(err, docs.ErrNotFound) {
		t.Fatalf("failed check: %v, want an error that is not ErrNotFound", err)
	}
}
