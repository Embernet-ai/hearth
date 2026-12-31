package dav

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/Embernet-ai/hearth/internal/auth"
	"github.com/Embernet-ai/hearth/internal/core"
)

type fakeBearer struct {
	tokens map[string]struct {
		org, who string
		write    bool
	}
	down bool
}

func (f fakeBearer) Resolve(ctx context.Context, h string) (string, string, bool, error) {
	if f.down {
		return "", "", false, errors.New("database is away")
	}
	t, ok := f.tokens[h]
	if !ok {
		return "", "", false, auth.ErrNoBearer
	}
	return t.org, t.who, t.write, nil
}

type fakeSubjects struct{ asked *string }

func (f fakeSubjects) SubjectsFor(ctx context.Context, org, who string) (core.Subjects, error) {
	*f.asked = org + "/" + who
	return core.Subjects{}, nil
}

// The bearer sign-in on the calendar tree: a token acts as its owner and nothing more, a read token reads, and a revoked or unknown one is refused.
func TestBearerOnTheCalendarTree(t *testing.T) {
	asked := ""
	b := fakeBearer{tokens: map[string]struct {
		org, who string
		write    bool
	}{
		"Bearer hearth_api_write": {"o", "sam", true},
		"Bearer hearth_api_read":  {"o", "sam", false},
	}}
	s := New(nil, nil, nil, nil, nil, fakeSubjects{&asked}, slog.New(slog.NewTextHandler(io.Discard, nil))).WithBearer(b)
	reached := ""
	h := s.auth(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		reached = whoFrom(r.Context()).principal
		w.WriteHeader(207)
	}))
	do := func(method, header string) int {
		reached, asked = "", ""
		req := httptest.NewRequest(method, "/dav/cal/me/calendars/mine/", nil)
		if header != "" {
			req.Header.Set("Authorization", header)
		}
		rr := httptest.NewRecorder()
		h.ServeHTTP(rr, req)
		return rr.Code
	}
	if c := do("PROPFIND", "Bearer hearth_api_write"); c != 207 || reached != "sam" || asked != "o/sam" {
		t.Fatalf("a good token acts as its owner: %d %q %q", c, reached, asked)
	}
	if c := do("PUT", "Bearer hearth_api_write"); c != 207 {
		t.Fatalf("a write token may write: %d", c)
	}
	for _, m := range []string{"PUT", "DELETE", "PROPPATCH", "MKCOL", "MOVE", "COPY"} {
		if c := do(m, "Bearer hearth_api_read"); c != http.StatusForbidden || reached != "" {
			t.Fatalf("a read token must not %s: %d", m, c)
		}
	}
	for _, m := range []string{"PROPFIND", "REPORT", "GET", "OPTIONS"} {
		if c := do(m, "Bearer hearth_api_read"); c != 207 {
			t.Fatalf("a read token may %s: %d", m, c)
		}
	}
	// a revoked, expired or made-up token, and no header at all, never reach the calendar
	if c := do("PROPFIND", "Bearer hearth_api_revoked"); c != 401 || reached != "" {
		t.Fatalf("a token that is not valid is refused: %d", c)
	}
	if c := do("PROPFIND", ""); c != 401 || reached != "" {
		t.Fatalf("no sign in is refused: %d", c)
	}
	b.down = true
	s.bearer = b
	if c := do("PROPFIND", "Bearer hearth_api_write"); c != 503 || reached != "" {
		t.Fatalf("a store failure is a 503, never a pass: %d", c)
	}
	// with no bearer resolver, a bearer header is not a way in
	s.bearer = nil
	if c := do("PROPFIND", "Bearer hearth_api_write"); c != 401 {
		t.Fatalf("without the resolver a token is no sign in: %d", c)
	}
}
