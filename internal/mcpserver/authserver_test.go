package mcpserver_test

import (
	"net/http"
	"net/http/httptest"
	"net/url"
	"testing"

	"github.com/Embernet-ai/hearth/internal/mcpserver"
)

// A client on the 2025-03-26 MCP spec asks the MCP host itself for the authorization server (Grok, bead 67930b). It gets the issuer's own
// document, not Hearth's sign-in page. No database: the door needs none to answer discovery.
func TestAuthorizationServerMetadataPointsAtTheIssuer(t *testing.T) {
	pub, _ := url.Parse("https://hearth.example.com")
	const issuer = "https://vord.example.com/id/realms/fireball"
	mux := http.NewServeMux()
	for p, h := range mcpserver.New(mcpserver.Options{PublicURL: pub, Issuer: issuer}).Handlers() {
		mux.Handle(p, h)
	}
	srv := httptest.NewServer(mux)
	defer srv.Close()
	client := &http.Client{CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	for path, name := range map[string]string{
		"/.well-known/oauth-authorization-server":     "oauth-authorization-server",
		"/.well-known/oauth-authorization-server/mcp": "oauth-authorization-server",
		"/.well-known/openid-configuration":           "openid-configuration",
		"/.well-known/openid-configuration/mcp":       "openid-configuration",
	} {
		req, _ := http.NewRequest(http.MethodGet, srv.URL+path, nil)
		req.Header.Set("Origin", "https://grok.com")
		resp, err := client.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		resp.Body.Close()
		if want := issuer + "/.well-known/" + name; resp.StatusCode != http.StatusTemporaryRedirect || resp.Header.Get("Location") != want {
			t.Errorf("%s: %d, location %q, want %q", path, resp.StatusCode, resp.Header.Get("Location"), want)
		}
	}
}
