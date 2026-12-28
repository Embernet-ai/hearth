package emberops_test

import (
	"context"
	"net/http"
	"net/http/httptest"
	"net/url"
	"testing"

	"github.com/Embernet-ai/hearth/internal/emberops"
)

// Calls go to the in-cluster Service when CallURL is set, and carry the public host so EmberOPS picks the same site, while BaseURL
// stays the public address that links a person follows are built from (rule in-cluster-calls-stay-in-cluster).
func TestCallURLKeepsCallsInTheCluster(t *testing.T) {
	var host, site, path string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		host, site, path = r.Host, r.Header.Get("X-Frappe-Site-Name"), r.URL.Path
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"message":{}}`))
	}))
	defer srv.Close()
	call, _ := url.Parse(srv.URL)
	public, _ := url.Parse("https://ops.example.invalid")
	c := emberops.New(emberops.Config{BaseURL: public, CallURL: call, Service: emberops.StaticToken("svc-tok")})

	_ = c.Call(context.Background(), "emberops_hearth.api.upsert", map[string]any{"doctype": "Task"}, nil)
	if path != "/api/method/emberops_hearth.api.upsert" {
		t.Fatalf("the call did not reach the in-cluster service, path=%q", path)
	}
	if host != "ops.example.invalid" || site != "ops.example.invalid" {
		t.Fatalf("host=%q site=%q, want the public site name on both", host, site)
	}
	if c.BaseURL().String() != "https://ops.example.invalid" {
		t.Fatalf("BaseURL = %s, links must keep the public address", c.BaseURL())
	}
}
