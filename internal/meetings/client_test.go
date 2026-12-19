package meetings

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

// A stand-in for the LiveKit API's wire shape: the path, the bearer token we signed, and the JSON we send.
func TestRecordingAndDialInSpeakTheServersApi(t *testing.T) {
	var paths []string
	var bodies []map[string]any
	var toks []string
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		paths = append(paths, r.URL.Path)
		toks = append(toks, strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer "))
		var b map[string]any
		_ = json.NewDecoder(r.Body).Decode(&b)
		bodies = append(bodies, b)
		_, _ = w.Write([]byte(`{"egressId":"EG_1"}`))
	}))
	defer ts.Close()
	cfg := testCfg
	cfg.APIURL = ts.URL
	c := newClient(cfg)
	now := time.Now()
	ctx := t.Context()
	id, err := c.startRecording(ctx, "room-a", "hearth/o/room-a.mp4", now)
	if err != nil || id != "EG_1" {
		t.Fatalf("start: %v %q", err, id)
	}
	if err := c.stopRecording(ctx, "EG_1", now); err != nil {
		t.Fatal(err)
	}
	if err := c.dialInRule(ctx, "room-a", "123456", now); err != nil {
		t.Fatal(err)
	}
	want := []string{"/twirp/livekit.Egress/StartRoomCompositeEgress", "/twirp/livekit.Egress/StopEgress", "/twirp/livekit.SIP/CreateSIPDispatchRule"}
	for i, p := range want {
		if paths[i] != p {
			t.Fatalf("path %d: %s", i, paths[i])
		}
		if _, err := cfg.Verify(toks[i], now); err != nil {
			t.Fatalf("token %d: %v", i, err)
		}
	}
	c0, _ := cfg.Verify(toks[0], now)
	if c0["video"].(map[string]any)["roomRecord"] != true {
		t.Fatal("recording needs roomRecord")
	}
	c2, _ := cfg.Verify(toks[2], now)
	if c2["sip"].(map[string]any)["admin"] != true {
		t.Fatal("dial-in needs sip admin")
	}
	if bodies[0]["roomName"] != "room-a" || bodies[2]["rule"].(map[string]any)["dispatchRuleDirect"].(map[string]any)["pin"] != "123456" {
		t.Fatalf("bodies: %v", bodies)
	}
}
