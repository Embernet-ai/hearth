package stores_test

import (
	"context"
	"net/http"
	"net/http/httptest"
	"net/url"
	"testing"
	"time"

	"github.com/Embernet-ai/hearth/internal/core"
	"github.com/Embernet-ai/hearth/internal/docs"
	"github.com/Embernet-ai/hearth/internal/emberops"
	"github.com/Embernet-ai/hearth/internal/emberops/stores"
)

// A create does not wait out a hung EmberOPS. On 2026-12-28 every call timed out, and each create held its caller for the client's
// 30 seconds per try. Now the copy has stores.CreateTimeout, the row is undone, and the caller can retry at once. The server below
// holds every call for 9 seconds, longer than the deadline, and the create must be back well before that.
func TestDocsCreateGivesUpOnAHungEmberOPS(t *testing.T) {
	hold := 9 * time.Second
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		select {
		case <-r.Context().Done():
		case <-time.After(hold):
		}
	}))
	defer srv.Close()
	u, _ := url.Parse(srv.URL)
	c := emberops.New(emberops.Config{BaseURL: u, Service: emberops.StaticToken("svc-tok")})
	pg := newSpine()
	s := &stores.Docs{Store: pg, Base: stores.Base{C: c}, Dir: stores.Directory{C: c}}

	start := time.Now()
	ctx := emberops.WithUser(context.Background(), emberops.StaticToken("ann-tok"))
	_, err := s.Create(ctx, org, core.Subjects{{Kind: core.SubjectPrincipal, ID: ann}}, docs.CreateParams{Kind: docs.KindTask, Title: "x"})
	took := time.Since(start)
	if err == nil {
		t.Fatal("expected the create to fail while EmberOPS hangs")
	}
	if took > stores.CreateTimeout+2*time.Second {
		t.Fatalf("create held its caller for %s, deadline is %s", took, stores.CreateTimeout)
	}
	if len(pg.deleted) != 1 || len(pg.rows) != 0 {
		t.Fatalf("spine row left behind: deleted=%v rows=%v", pg.deleted, pg.rows)
	}
}
