package university

import (
	"context"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"

	"github.com/Embernet-ai/hearth/internal/emberops"
)

type staticToken struct{}

func (staticToken) Token(context.Context) (string, error) { return "t", nil }

func frappeAt(t *testing.T, h http.HandlerFunc) *Frappe {
	t.Helper()
	srv := httptest.NewServer(h)
	t.Cleanup(srv.Close)
	u, _ := url.Parse(srv.URL)
	return NewFrappe(emberops.New(emberops.Config{BaseURL: u, Service: staticToken{}}))
}

var twoPairs = []Pair{{User: "a@fireballz.ai", Course: RequiredCourse}, {User: "B@fireballz.ai", Course: RequiredCourse}}

// A refused read (the 403 PermissionError EmberOps gave on 2026-12-21) is an error, never an empty list of people who finished.
func TestAForbiddenProgressReadIsAFailedRead(t *testing.T) {
	f := frappeAt(t, func(w http.ResponseWriter, _ *http.Request) {
		http.Error(w, `{"exc_type":"PermissionError"}`, http.StatusForbidden)
	})
	if got, err := f.Status(context.Background(), twoPairs); err == nil {
		t.Fatalf("a refused read answered %v with no error", got)
	}
}

// An empty or short answer is a failed read too, so nobody who finished is put on the roster because the platform said nothing about them.
func TestAShortProgressAnswerIsAFailedRead(t *testing.T) {
	for name, body := range map[string]string{
		"null":  `{"message":null}`,
		"empty": `{"message":[]}`,
		"one":   `{"message":[{"user":"a@fireballz.ai","course":"` + RequiredCourse + `","completed":true}]}`,
	} {
		f := frappeAt(t, func(w http.ResponseWriter, _ *http.Request) { _, _ = w.Write([]byte(body)) })
		if got, err := f.Status(context.Background(), twoPairs); err == nil {
			t.Errorf("%s: a short answer %v was taken as the truth", name, got)
		} else if !strings.Contains(err.Error(), "read progress") {
			t.Errorf("%s: error %q does not name the failed read", name, err)
		}
	}
}

// A full answer is read as given, and the user's case does not matter.
func TestAFullProgressAnswerIsRead(t *testing.T) {
	f := frappeAt(t, func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte(`{"message":[{"user":"a@fireballz.ai","course":"` + RequiredCourse + `","completed":true},{"user":"b@fireballz.ai","course":"` + RequiredCourse + `","completed":false}]}`))
	})
	got, err := f.Status(context.Background(), twoPairs)
	if err != nil || len(got) != 2 || !got[0].Completed || got[1].Completed {
		t.Fatalf("got %v, %v", got, err)
	}
}
