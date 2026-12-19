package meetings

import (
	"context"
	"net/http"
	"net/url"
	"os"
	"strings"
	"testing"
	"time"
)

// Against a real LiveKit server: HEARTH_TEST_LIVEKIT is its http address, HEARTH_TEST_LIVEKIT_KEY and _SECRET are its key pair. It proves
// the server accepts what Hearth signs: the API takes the admin token, and the signal socket upgrades for a join token and refuses a
// token signed with another secret.
func TestARealLiveKitServerAcceptsOurTokens(t *testing.T) {
	base := os.Getenv("HEARTH_TEST_LIVEKIT")
	if base == "" {
		t.Skip("HEARTH_TEST_LIVEKIT not set")
	}
	cfg := Config{URL: strings.Replace(base, "http", "ws", 1), APIURL: base, APIKey: os.Getenv("HEARTH_TEST_LIVEKIT_KEY"), APISecret: os.Getenv("HEARTH_TEST_LIVEKIT_SECRET")}
	if !cfg.On() {
		t.Fatal("the test key pair is not a usable config")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	c := newClient(cfg)
	now := time.Now()

	// The API: a signed admin token is read, so deleting a room that is not there is "not found", never "unauthenticated".
	err := c.deleteRoom(ctx, "hearth-proof-no-such-room", now)
	if err != nil && (strings.Contains(strings.ToLower(err.Error()), "unauthenticated") || strings.Contains(err.Error(), " 401")) {
		t.Fatalf("the server refused our token: %v", err)
	}
	other := cfg
	other.APISecret = strings.Repeat("z", 40)
	if err := newClient(other).deleteRoom(ctx, "hearth-proof-no-such-room", now); err == nil || !(strings.Contains(strings.ToLower(err.Error()), "unauthenticated") || strings.Contains(err.Error(), " 401")) {
		t.Fatalf("a token with another secret must be refused: %v", err)
	}

	upgrade := func(tok string) int {
		u := base + "/rtc?access_token=" + url.QueryEscape(tok) + "&protocol=15&sdk=go&auto_subscribe=1"
		req, _ := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
		req.Header.Set("Connection", "Upgrade")
		req.Header.Set("Upgrade", "websocket")
		req.Header.Set("Sec-WebSocket-Version", "13")
		req.Header.Set("Sec-WebSocket-Key", "dGhlIHNhbXBsZSBub25jZQ==")
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		resp.Body.Close()
		return resp.StatusCode
	}
	for _, who := range []string{"proof-user-1", "proof-user-2"} {
		tok, _ := cfg.JoinToken("hearth-proof-room", who, who, who == "proof-user-1", now, time.Minute)
		if code := upgrade(tok); code != http.StatusSwitchingProtocols {
			t.Fatalf("%s: the signal socket answered %d, want 101", who, code)
		}
	}
	bad, _ := other.JoinToken("hearth-proof-room", "intruder", "x", false, now, time.Minute)
	if code := upgrade(bad); code != http.StatusUnauthorized {
		t.Fatalf("a forged token answered %d, want 401", code)
	}
}
