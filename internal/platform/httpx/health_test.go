package httpx_test

import (
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/Embernet-ai/hearth/internal/platform/httpx"
)

func readBody(t *testing.T, h http.Handler, path string) (int, map[string]any) {
	t.Helper()
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, path, nil))
	var body map[string]any
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatalf("%s: %v", path, err)
	}
	return rec.Code, body
}

func up() error   { return nil }
func down() error { return errors.New("object store unreachable") }

func health(postgres, files func() error) http.Handler {
	return httpx.Health(
		httpx.Check{Name: "postgres", Probe: func(*http.Request) error { return postgres() }},
		httpx.Check{Name: "object-store", Optional: true, Probe: func(*http.Request) error { return files() }},
	)
}

func TestReadyWithTheFileStoreDownAndAlertStillFires(t *testing.T) {
	h := health(up, down)

	code, body := readBody(t, h, "/readyz")
	if code != http.StatusOK || body["status"] != "ok" {
		t.Fatalf("/readyz with only the file store down: want 200 ok, got %d %v", code, body)
	}
	// The outage is named, never hidden.
	if checks := body["checks"].(map[string]any); checks["object-store"] == "ok" {
		t.Fatalf("/readyz must still report the object store as down: %v", checks)
	}
	if d, _ := body["degraded"].([]any); len(d) != 1 || d[0] != "object-store" {
		t.Fatalf("/readyz degraded list: %v", body["degraded"])
	}

	// What an alert reads fails while the file store is away.
	code, body = readBody(t, h, "/readyz/full")
	if code != http.StatusServiceUnavailable || body["status"] != "degraded" {
		t.Fatalf("/readyz/full with the file store down: want 503 degraded, got %d %v", code, body)
	}
}

func TestNotReadyWhenWhatTheAppNeedsIsDown(t *testing.T) {
	for _, path := range []string{"/readyz", "/readyz/full"} {
		if code, _ := readBody(t, health(down, up), path); code != http.StatusServiceUnavailable {
			t.Fatalf("%s with Postgres down: want 503, got %d", path, code)
		}
	}
}

func TestEverythingUpIsReadyAndFullyHealthy(t *testing.T) {
	for _, path := range []string{"/readyz", "/readyz/full"} {
		code, body := readBody(t, health(up, up), path)
		if code != http.StatusOK || body["status"] != "ok" || body["degraded"] != nil {
			t.Fatalf("%s: want 200 ok, got %d %v", path, code, body)
		}
	}
}

func TestReadinessFollowsTheStoreBackWithNoRestart(t *testing.T) {
	away := true
	h := health(up, func() error {
		if away {
			return down()
		}
		return nil
	})
	if code, _ := readBody(t, h, "/readyz/full"); code != http.StatusServiceUnavailable {
		t.Fatalf("while away: want 503, got %d", code)
	}
	away = false
	if code, body := readBody(t, h, "/readyz/full"); code != http.StatusOK || body["degraded"] != nil {
		t.Fatalf("after it returns: want 200 clean, got %d %v", code, body)
	}
}
