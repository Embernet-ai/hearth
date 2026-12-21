package assistant_test

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"io"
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

// speech: a named narrator becomes the model's voice id, the media server may be a different address, and the audit row names the
// narrator and never the words
func TestSpeechReadsInANamedVoiceFromTheMediaServer(t *testing.T) {
	wav := append([]byte("RIFF\x24\x00\x00\x00WAVEfmt "), make([]byte, 64)...)
	var got struct{ Model, Input, Voice string }
	media := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v1/audio/speech" || r.Header.Get("Authorization") != "Bearer k" {
			http.NotFound(w, r)
			return
		}
		_ = json.NewDecoder(r.Body).Decode(&got)
		w.Header().Set("Content-Type", "audio/x-wav")
		_, _ = w.Write(wav)
	}))
	defer media.Close()
	var rows []map[string]any
	audit := func(_ context.Context, _, _, _ string, d map[string]any) error { rows = append(rows, d); return nil }
	svc, _ := assistant.NewService(assistant.New(assistant.Config{BaseURL: "http://127.0.0.1:1/v1", Model: "m", MediaBaseURL: media.URL + "/v1", SpeechModel: "kokoro", APIKey: "k"}), noTools{}, audit)
	if !svc.SpeechEnabled() {
		t.Fatal("speech should be on")
	}
	b, ct, err := svc.Speak(context.Background(), "o", "a", "Hello there.", "atlas")
	if err != nil || ct != "audio/wav" || len(b) != len(wav) {
		t.Fatalf("speak: %v %q %d", err, ct, len(b))
	}
	if got.Model != "kokoro" || got.Voice != "am_adam" || got.Input != "Hello there." {
		t.Fatalf("the model was asked: %+v", got)
	}
	if len(rows) != 1 || rows[0]["narrator"] != "atlas" || rows[0]["purpose"] != "speech" {
		t.Fatalf("audit: %v", rows)
	}
	if _, leaked := rows[0]["input"]; leaked {
		t.Fatal("the audit row carries the words")
	}
	if assistant.NarratorByID("nobody").ID != "willow" || len(assistant.Narrators) != 7 {
		t.Fatal("narrators wrong")
	}
	chatOnly, _ := assistant.NewService(assistant.New(assistant.Config{BaseURL: "http://127.0.0.1:1/v1", Model: "m"}), noTools{}, audit)
	if _, _, err := chatOnly.Speak(context.Background(), "o", "a", "x", ""); !errors.Is(err, assistant.ErrNoSpeechModel) {
		t.Fatalf("speak with no speech model: %v", err)
	}
	if _, _, err := svc.Speak(context.Background(), "o", "a", strings.Repeat("x", assistant.MaxSpeechChars+1), ""); err == nil {
		t.Fatal("an over-long text was read")
	}
}

// Captions: a short piece of audio goes to the model server's transcription route with the model's name, and the words come back.
func TestTranscribePostsAudioAndReadsTheWords(t *testing.T) {
	var gotModel, gotPath string
	var gotLen int
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotPath = r.URL.Path
		if err := r.ParseMultipartForm(1 << 20); err != nil {
			t.Error(err)
		}
		gotModel = r.FormValue("model")
		f, _, err := r.FormFile("file")
		if err == nil {
			b, _ := io.ReadAll(f)
			gotLen = len(b)
		}
		_, _ = w.Write([]byte(`{"text":" Hello from the plant floor. "}`))
	}))
	defer srv.Close()
	c := assistant.New(assistant.Config{BaseURL: srv.URL + "/v1", Model: "m", MediaBaseURL: srv.URL + "/v1", TranscribeModel: "whisper-x"})
	text, err := c.Transcribe(context.Background(), bytes.Repeat([]byte{1}, 200), "a.webm")
	if err != nil || text != "Hello from the plant floor." || gotModel != "whisper-x" || gotPath != "/v1/audio/transcriptions" || gotLen != 200 {
		t.Fatalf("%q %v | %s %s %d", text, err, gotModel, gotPath, gotLen)
	}
	if _, err := assistant.New(assistant.Config{BaseURL: srv.URL + "/v1", Model: "m"}).Transcribe(context.Background(), bytes.Repeat([]byte{1}, 200), "a.webm"); !errors.Is(err, assistant.ErrNoTranscribeModel) {
		t.Fatalf("no model set: %v", err)
	}
	if _, err := c.Transcribe(context.Background(), []byte{1}, "a.webm"); err == nil {
		t.Fatal("too little audio was sent on")
	}
}
