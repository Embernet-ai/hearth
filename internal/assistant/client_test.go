package assistant_test

// The client against a real model server. HEARTH_TEST_OLLAMA is its OpenAI-compatible root, for example
// http://127.0.0.1:11435/v1, and HEARTH_TEST_OLLAMA_MODEL a model it holds. The refusals that need no server run always.

import (
	"context"
	"errors"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/Embernet-ai/hearth/internal/assistant"
)

func TestAnAssistantWithNoEndpointIsOffAndRefusesBadOnes(t *testing.T) {
	if err := (assistant.Config{}).Validate(); !errors.Is(err, assistant.ErrOff) {
		t.Fatalf("empty config: %v", err)
	}
	if (assistant.Config{BaseURL: "http://x"}).Enabled() {
		t.Fatal("a base URL with no model is enabled")
	}
	for _, bad := range []string{"file:///etc/passwd", "ftp://x/v1", "not a url", "http://"} {
		if err := (assistant.Config{BaseURL: bad, Model: "m"}).Validate(); err == nil {
			t.Fatalf("%q was accepted", bad)
		}
	}
	if _, err := assistant.New(assistant.Config{}).Models(context.Background()); !errors.Is(err, assistant.ErrOff) {
		t.Fatalf("models with no endpoint: %v", err)
	}
}

func TestTheKeyIsSentAndARefusedKeyIsSaidPlainly(t *testing.T) {
	var got string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		got = r.Header.Get("Authorization")
		if got != "Bearer sekret" {
			http.Error(w, "no", http.StatusUnauthorized)
			return
		}
		_, _ = w.Write([]byte(`{"data":[{"id":"m1"}]}`))
	}))
	defer srv.Close()
	ids, err := assistant.New(assistant.Config{BaseURL: srv.URL + "/v1", Model: "m1", APIKey: "sekret"}).Models(context.Background())
	if err != nil || len(ids) != 1 || ids[0] != "m1" || got != "Bearer sekret" {
		t.Fatalf("with the key: %v %v %q", ids, err, got)
	}
	_, err = assistant.New(assistant.Config{BaseURL: srv.URL + "/v1", Model: "m1", APIKey: "wrong"}).Models(context.Background())
	if err == nil || !strings.Contains(err.Error(), "refused the API key") {
		t.Fatalf("a wrong key: %v", err)
	}
	if k := assistant.New(assistant.Config{BaseURL: srv.URL, Model: "m", APIKey: "sekret"}).Config().APIKey; k != "" {
		t.Fatal("the key is readable from the client's config")
	}
}

func real(t *testing.T) (*assistant.Client, string) {
	t.Helper()
	base, model := os.Getenv("HEARTH_TEST_OLLAMA"), os.Getenv("HEARTH_TEST_OLLAMA_MODEL")
	if base == "" || model == "" {
		t.Skip("HEARTH_TEST_OLLAMA and HEARTH_TEST_OLLAMA_MODEL not set")
	}
	return assistant.New(assistant.Config{BaseURL: base, Model: model, Timeout: 3 * time.Minute}), model
}

func TestTheClientAgainstARealModel(t *testing.T) {
	c, model := real(t)
	ctx := context.Background()
	res, err := c.Test(ctx)
	if err != nil {
		t.Fatalf("test: %v", err)
	}
	if res.Model != model || res.Reply == "" || res.Latency <= 0 || len(res.Models) == 0 {
		t.Fatalf("test result: %+v", res)
	}
	m, _, err := c.Chat(ctx, []assistant.Message{{Role: "user", Content: "Reply with the word pong."}}, nil)
	if err != nil || strings.TrimSpace(m.Content) == "" {
		t.Fatalf("chat: %+v %v", m, err)
	}
	var pieces int
	sm, err := c.ChatStream(ctx, []assistant.Message{{Role: "user", Content: "Count from one to five."}}, nil, func(string) { pieces++ })
	if err != nil || strings.TrimSpace(sm.Content) == "" || pieces < 2 {
		t.Fatalf("stream: %q pieces=%d %v", sm.Content, pieces, err)
	}
	bad := assistant.New(assistant.Config{BaseURL: os.Getenv("HEARTH_TEST_OLLAMA"), Model: "no-such-model-xyz"})
	if _, err := bad.Test(ctx); err == nil || !strings.Contains(err.Error(), "does not offer") {
		t.Fatalf("a model the server lacks: %v", err)
	}
}

func TestClientDialsThroughConfigDial(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{"data":[{"id":"m1"}]}`))
	}))
	defer srv.Close()
	dialed := 0
	c := assistant.New(assistant.Config{BaseURL: "http://model.flux.invalid:11434/v1", Model: "m1", Dial: func(ctx context.Context, network, _ string) (net.Conn, error) {
		dialed++
		return (&net.Dialer{}).DialContext(ctx, network, srv.Listener.Addr().String())
	}})
	got, err := c.Models(context.Background())
	if err != nil || len(got) != 1 || got[0] != "m1" {
		t.Fatalf("models over the custom dial: %v %v", got, err)
	}
	if dialed == 0 {
		t.Fatal("the custom dial was never used")
	}
}
