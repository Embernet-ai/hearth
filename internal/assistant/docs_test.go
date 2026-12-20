package assistant_test

import (
	"context"
	"encoding/base64"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/Embernet-ai/hearth/internal/agents"
	"github.com/Embernet-ai/hearth/internal/assistant"
)

type noTools struct{}

func (noTools) Tools(*agents.Caller) []agents.Tool { return nil }
func (noTools) CallTool(context.Context, *agents.Caller, string, map[string]any) (string, bool) {
	return "", true
}

// a real HTTP server standing in for the customer's model host: chat answers, pictures are drawn, and every call is counted
func TestDocumentsAskTheModelAndAuditEveryCall(t *testing.T) {
	png := base64.StdEncoding.EncodeToString([]byte("\x89PNG\r\n\x1a\n0000000000"))
	var chat, img int
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/v1/chat/completions":
			chat++
			_, _ = w.Write([]byte(`{"choices":[{"message":{"role":"assistant","content":"  Hola.  "}}],"usage":{"prompt_tokens":3,"completion_tokens":2}}`))
		case "/v1/images/generations":
			img++
			_, _ = w.Write([]byte(`{"data":[{"b64_json":"` + png + `"}]}`))
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()
	var rows []string
	audit := func(_ context.Context, org, actor, action string, d map[string]any) error {
		rows = append(rows, action+":"+d["purpose"].(string))
		if _, leaked := d["prompt"]; leaked {
			t.Error("the audit row carries the person's text")
		}
		return nil
	}
	svc, err := assistant.NewService(assistant.New(assistant.Config{BaseURL: srv.URL + "/v1", Model: "m", ImageModel: "draw"}), noTools{}, audit)
	if err != nil {
		t.Fatal(err)
	}
	out, err := svc.Complete(context.Background(), "o", "a", "translate", "sys", "user")
	if err != nil || out != "Hola." || chat != 1 {
		t.Fatalf("complete: %q %v %d", out, err, chat)
	}
	b, ct, err := svc.Draw(context.Background(), "o", "a", "a red barn")
	if err != nil || ct != "image/png" || len(b) == 0 || img != 1 {
		t.Fatalf("draw: %v %q %d", err, ct, img)
	}
	if strings.Join(rows, ",") != "assistant.docs:translate,assistant.docs:image" {
		t.Fatalf("audit rows: %v", rows)
	}
}

func TestWithNoModelDocumentsSaySoAndNeverReachOut(t *testing.T) {
	audit := func(context.Context, string, string, string, map[string]any) error { return nil }
	off, _ := assistant.NewService(assistant.New(assistant.Config{}), noTools{}, audit)
	if _, err := off.Complete(context.Background(), "o", "a", "x", "s", "u"); !errors.Is(err, assistant.ErrOff) {
		t.Fatalf("complete with no model: %v", err)
	}
	if _, _, err := off.Draw(context.Background(), "o", "a", "p"); !errors.Is(err, assistant.ErrOff) {
		t.Fatalf("draw with no model: %v", err)
	}
	chatOnly, _ := assistant.NewService(assistant.New(assistant.Config{BaseURL: "http://127.0.0.1:1/v1", Model: "m"}), noTools{}, audit)
	if _, _, err := chatOnly.Draw(context.Background(), "o", "a", "p"); !errors.Is(err, assistant.ErrNoImageModel) {
		t.Fatalf("draw with a chat model only: %v", err)
	}
	if chatOnly.ImageEnabled() || !chatOnly.Enabled() {
		t.Fatal("image or chat state wrong")
	}
}
