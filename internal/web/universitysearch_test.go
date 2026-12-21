package web

import (
	"encoding/json"
	"net/http"
	"testing"
	"time"

	"github.com/Embernet-ai/hearth/internal/university"
)

func signedSearch(secret, email, query string, sent time.Time) ([]byte, string) {
	b, _ := json.Marshal(searchHookMessage{Email: email, Query: query, Sent: sent.Unix()})
	return b, signHex(secret, b)
}

func signHex(secret string, body []byte) string { return university.Sign(secret, body) }

func TestSignedSearchNamesThePersonTheQueryAndTheTime(t *testing.T) {
	now := time.Unix(1_800_000_000, 0)
	body, sig := signedSearch("s3cret", "ann@fireballz.ai", "q=zebra&page=1", now)
	email, q, st, _ := checkSearchHook("s3cret", body, sig, now.Add(5*time.Second))
	if st != 0 || email != "ann@fireballz.ai" || q != "q=zebra&page=1" {
		t.Fatalf("good message refused: %v %q %q", st, email, q)
	}
	// changing the person after signing is refused: the signature covers the body
	forged := []byte(string(body[:0]) + `{"email":"boss@fireballz.ai","query":"q=zebra&page=1","sent":` + jsonInt(now.Unix()) + `}`)
	if _, _, st, _ := checkSearchHook("s3cret", forged, sig, now); st != http.StatusUnauthorized {
		t.Fatalf("a message for another person got %d", st)
	}
	// wrong secret, no signature
	if _, _, st, _ := checkSearchHook("other", body, sig, now); st != http.StatusUnauthorized {
		t.Fatalf("wrong secret got %d", st)
	}
	if _, _, st, _ := checkSearchHook("s3cret", body, "", now); st != http.StatusUnauthorized {
		t.Fatalf("no signature got %d", st)
	}
	if _, _, st, _ := checkSearchHook("", body, sig, now); st != http.StatusUnauthorized {
		t.Fatalf("no configured secret got %d", st)
	}
}

func TestSignedSearchRefusesAReplayOlderThanAMinute(t *testing.T) {
	now := time.Unix(1_800_000_000, 0)
	body, sig := signedSearch("s3cret", "ann@fireballz.ai", "q=x", now)
	if _, _, st, _ := checkSearchHook("s3cret", body, sig, now.Add(59*time.Second)); st != 0 {
		t.Fatalf("a 59 second old message got %d", st)
	}
	if _, _, st, _ := checkSearchHook("s3cret", body, sig, now.Add(61*time.Second)); st != http.StatusBadRequest {
		t.Fatalf("a 61 second old message got %d", st)
	}
	if _, _, st, _ := checkSearchHook("s3cret", body, sig, now.Add(-61*time.Second)); st != http.StatusBadRequest {
		t.Fatalf("a message from the future got %d", st)
	}
	empty, esig := signedSearch("s3cret", "  ", "q=x", now)
	if _, _, st, _ := checkSearchHook("s3cret", empty, esig, now); st != http.StatusBadRequest {
		t.Fatalf("a message with no person got %d", st)
	}
}

func jsonInt(n int64) string { b, _ := json.Marshal(n); return string(b) }
