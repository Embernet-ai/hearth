package meetings

import (
	"strings"
	"testing"
	"time"
)

var testCfg = Config{URL: "wss://meet.example.com", APIURL: "http://livekit:7880", APIKey: "APIkey123", APISecret: strings.Repeat("s", 40)}

func TestAJoinTokenNamesOneRoomAndOnePerson(t *testing.T) {
	now := time.Unix(1_800_000_000, 0)
	tok, err := testCfg.JoinToken("room-a", "person-1", "Pat", false, now, 10*time.Minute)
	if err != nil {
		t.Fatal(err)
	}
	c, err := testCfg.Verify(tok, now)
	if err != nil {
		t.Fatal(err)
	}
	v := c["video"].(map[string]any)
	if c["iss"] != "APIkey123" || c["sub"] != "person-1" || v["room"] != "room-a" || v["roomJoin"] != true {
		t.Fatalf("claims: %v", c)
	}
	if v["roomAdmin"] != nil {
		t.Fatalf("a guest is not a host: %v", v)
	}
}

func TestTheHostMayAdministerTheRoom(t *testing.T) {
	now := time.Now()
	tok, _ := testCfg.JoinToken("r", "p", "P", true, now, time.Minute)
	c, _ := testCfg.Verify(tok, now)
	if c["video"].(map[string]any)["roomAdmin"] != true {
		t.Fatal("the host has the admin grant")
	}
}

func TestAnotherSecretCannotForgeOrVerify(t *testing.T) {
	now := time.Now()
	tok, _ := testCfg.JoinToken("r", "p", "P", false, now, time.Minute)
	other := testCfg
	other.APISecret = strings.Repeat("x", 40)
	if _, err := other.Verify(tok, now); err == nil {
		t.Fatal("a token signed with one secret must not verify with another")
	}
}

func TestAnExpiredTokenIsRefused(t *testing.T) {
	now := time.Now()
	tok, _ := testCfg.JoinToken("r", "p", "P", false, now, time.Minute)
	if _, err := testCfg.Verify(tok, now.Add(2*time.Minute)); err == nil {
		t.Fatal("expired")
	}
}

func TestNoServerNoToken(t *testing.T) {
	if _, err := (Config{}).JoinToken("r", "p", "P", false, time.Now(), time.Minute); err == nil {
		t.Fatal("meetings off must not mint")
	}
	short := testCfg
	short.APISecret = "short"
	if short.On() {
		t.Fatal("a short secret is not accepted")
	}
}

func TestABreakoutRoomHasItsOwnNameAndToken(t *testing.T) {
	if got := BreakoutRoom("abc123", 3); got != "abc123-b3" {
		t.Fatalf("room name %q", got)
	}
	now := time.Unix(1_800_000_000, 0)
	tok, _ := testCfg.JoinToken(BreakoutRoom("abc123", 2), "person-1", "Pat", false, now, time.Minute)
	c, err := testCfg.Verify(tok, now)
	if err != nil || c["video"].(map[string]any)["room"] != "abc123-b2" {
		t.Fatalf("breakout token: %v %v", c, err)
	}
}
