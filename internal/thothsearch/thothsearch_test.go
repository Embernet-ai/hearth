package thothsearch

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/Embernet-ai/hearth/internal/emberops"
)

type tok string

func (t tok) Token(ctx context.Context) (string, error) { return string(t), nil }

func TestSearchAsksThothWithThePersonsOwnToken(t *testing.T) {
	var gotAuth, gotQ string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotAuth, gotQ = r.Header.Get("Authorization"), r.URL.Query().Get("q")
		w.Write([]byte(`{"hits":[{"type":"ticket","id":"1","title":"#1 jam","url":"` + "http://" + r.Host + `/tickets/1","updated":"2026-12-01T10:00:00Z"},
		 {"type":"ticket","id":"2","title":"evil","url":"https://evil.example/tickets/2"}]}`))
	}))
	defer srv.Close()
	c := New(srv.URL)
	hits, err := c.Search(emberops.WithUser(context.Background(), tok("abc")), "jam", 5)
	if err != nil {
		t.Fatal(err)
	}
	if gotAuth != "Bearer abc" || gotQ != "jam" {
		t.Fatalf("auth %q q %q", gotAuth, gotQ)
	}
	if len(hits) != 1 || hits[0].ID != "1" || hits[0].Updated.IsZero() {
		t.Fatalf("an address off the Thoth site must be dropped: %+v", hits)
	}
}

func TestNobodySignedInIsNeverAskedAsAService(t *testing.T) {
	called := false
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { called = true }))
	defer srv.Close()
	if _, err := New(srv.URL).Search(context.Background(), "jam", 5); err != emberops.ErrNoPerson || called {
		t.Fatalf("err %v called %v", err, called)
	}
}

func TestARefusedTokenIsUnavailableNotAnError(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(http.StatusUnauthorized) }))
	defer srv.Close()
	_, err := New(srv.URL).Search(emberops.WithUser(context.Background(), tok("x")), "jam", 5)
	if err == nil || !strings.Contains(err.Error(), "sign in again") {
		t.Fatalf("%v", err)
	}
}

func TestNoAddressIsNoClient(t *testing.T) {
	if New("") != nil || New("ftp://x") != nil {
		t.Fatal("a client for nothing")
	}
}
