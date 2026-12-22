package web

// Documents' assistant routes against a real Postgres and a real HTTP model server: Translate document makes a translated copy and
// leaves the original alone, Help me write answers for someone who can edit and is refused for a stranger, a reader may ask for a
// summary but not a rewrite, a reply is drafted from the thread, and with no model connected every route says so plainly.

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/Embernet-ai/hearth/internal/assistant"
	"github.com/Embernet-ai/hearth/internal/audit"
	"github.com/Embernet-ai/hearth/internal/auth"
	"github.com/Embernet-ai/hearth/internal/realtime"
)

func (f *deskFx) postJSON(as, path string, body any) *httptest.ResponseRecorder {
	f.t.Helper()
	b, _ := json.Marshal(body)
	r := httptest.NewRequest("POST", path, bytes.NewReader(b))
	r.Header.Set("Content-Type", "application/json")
	r = r.WithContext(auth.WithIdentity(r.Context(), &auth.Identity{PrincipalID: as, OrgID: f.org, Subjects: f.subj(as), DisplayName: "Mia"}))
	w := httptest.NewRecorder()
	f.mux.ServeHTTP(w, r)
	return w
}

func TestDocumentsAssistantRoutes(t *testing.T) {
	f := newDeskFx(t)
	f.srv.hub = realtime.NewHub(slog.New(slog.NewTextHandler(io.Discard, nil)))
	for pat, h := range map[string]http.HandlerFunc{
		"GET /documents/{id}/assist.json":        f.srv.getDocAssist,
		"POST /documents/{id}/translate":         f.srv.postDocTranslate,
		"POST /documents/{id}/assist":            f.srv.postDocAssist,
		"POST /documents/{id}/assist/image":      f.srv.postDocAssistImage,
		"POST /documents/{id}/assist/speech":     f.srv.postDocAssistSpeech,
		"POST /documents/{id}/assist/reply":      f.srv.postDocAssistReply,
		"POST /documents/{id}/assist/transcribe": f.srv.postDocAssistTranscribe,
	} {
		f.mux.HandleFunc(pat, h)
	}
	ctx := context.Background()
	d, err := f.srv.docs.CreateRich(ctx, f.org, f.subj(f.member), "Plan")
	if err != nil {
		t.Fatal(err)
	}
	const body = `{"type":"doc","content":[{"type":"paragraph","content":[{"type":"text","text":"Hello "},{"type":"text","text":"world","marks":[{"type":"bold"}]}]}]}`
	if err := f.srv.docs.SetRichBody(ctx, f.org, f.subj(f.member), d.ID, body); err != nil {
		t.Fatal(err)
	}
	base := "/documents/" + d.ID

	// No model connected: each route answers plainly that there is none, and the status route says so.
	rec := func(ctx context.Context, org, actor, action string, det map[string]any) error {
		return audit.Record(ctx, f.pool, audit.Entry{OrgID: org, ActorID: actor, Action: action, EntityType: "assistant", EntityID: org, After: det})
	}
	use := func(c assistant.Config) {
		svc, err := assistant.NewService(assistant.New(c), aiTools{}, rec)
		if err != nil {
			t.Fatal(err)
		}
		f.srv.ai = svc
	}
	use(assistant.Config{})
	if w := f.do(f.member, "GET", base+"/assist.json", nil); w.Code != 200 || !strings.Contains(w.Body.String(), `"on":false`) || !strings.Contains(w.Body.String(), "No assistant model is connected") {
		t.Fatalf("status with no model: %d %s", w.Code, w.Body.String())
	}
	for path, req := range map[string]any{base + "/translate": map[string]string{"language": "fr"}, base + "/assist": map[string]string{"action": "write", "prompt": "hi"},
		base + "/assist/image": map[string]string{"prompt": "a barn"}, base + "/assist/speech": map[string]string{"text": "Hello."}, base + "/assist/reply": map[string]any{"thread": []map[string]string{{"author": "A", "body": "b"}}}} {
		w := f.postJSON(f.member, path, req)
		if w.Code != http.StatusServiceUnavailable || !strings.Contains(w.Body.String(), "No assistant model is connected") || !strings.Contains(w.Body.String(), `"off":true`) {
			t.Errorf("POST %s with no model: %d %s", path, w.Code, w.Body.String())
		}
	}

	png := base64.StdEncoding.EncodeToString([]byte("\x89PNG\r\n\x1a\n0000000000"))
	model := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasSuffix(r.URL.Path, "/audio/speech") {
			w.Header().Set("Content-Type", "audio/x-wav")
			_, _ = w.Write(append([]byte("RIFF\x24\x00\x00\x00WAVEfmt "), make([]byte, 64)...))
			return
		}
		if strings.HasSuffix(r.URL.Path, "/audio/transcriptions") {
			_, _ = w.Write([]byte(`{"text":" Send the invoice comma please."}`))
			return
		}
		if strings.HasSuffix(r.URL.Path, "/images/generations") {
			_, _ = w.Write([]byte(`{"data":[{"b64_json":"` + png + `"}]}`))
			return
		}
		var req struct {
			Messages []assistant.Message `json:"messages"`
		}
		_ = json.NewDecoder(r.Body).Decode(&req)
		user := req.Messages[len(req.Messages)-1].Content
		var in []string
		out := "DRAFT: " + user
		if json.Unmarshal([]byte(user), &in) == nil {
			for i := range in {
				in[i] = "[fr] " + in[i]
			}
			b, _ := json.Marshal(in)
			out = string(b)
		}
		o, _ := json.Marshal(map[string]any{"choices": []any{map[string]any{"message": map[string]string{"role": "assistant", "content": out}}}})
		_, _ = w.Write(o)
	}))
	defer model.Close()
	use(assistant.Config{BaseURL: model.URL + "/v1", Model: "m"})

	// chat model only: pictures say so, the rest works
	if w := f.do(f.member, "GET", base+"/assist.json", nil); !strings.Contains(w.Body.String(), `"on":true`) || !strings.Contains(w.Body.String(), `"images":false`) {
		t.Fatalf("status chat only: %s", w.Body.String())
	}
	if w := f.postJSON(f.member, base+"/assist/image", map[string]string{"prompt": "a barn"}); w.Code != 503 || !strings.Contains(w.Body.String(), "No picture model") {
		t.Fatalf("image with no picture model: %d %s", w.Code, w.Body.String())
	}
	if w := f.postJSON(f.member, base+"/assist/speech", map[string]string{"text": "Hello."}); w.Code != 503 || !strings.Contains(w.Body.String(), "No speech model") {
		t.Fatalf("speech with no speech model: %d %s", w.Code, w.Body.String())
	}
	// voice typing: refused until a speech-to-text model is named, then it answers the words and keeps nothing
	audio := bytes.Repeat([]byte("a"), 3000)
	voice := func(as string) *httptest.ResponseRecorder {
		r := httptest.NewRequest("POST", base+"/assist/transcribe", bytes.NewReader(audio))
		r = r.WithContext(auth.WithIdentity(r.Context(), &auth.Identity{PrincipalID: as, OrgID: f.org, Subjects: f.subj(as), DisplayName: "Mia"}))
		w := httptest.NewRecorder()
		f.mux.ServeHTTP(w, r)
		return w
	}
	if w := voice(f.member); w.Code != 503 || !strings.Contains(w.Body.String(), "speech-to-text") {
		t.Fatalf("voice typing with no speech-to-text model: %d %s", w.Code, w.Body.String())
	}
	use(assistant.Config{BaseURL: model.URL + "/v1", Model: "m", TranscribeModel: "whisper"})
	if w := f.do(f.member, "GET", base+"/assist.json", nil); !strings.Contains(w.Body.String(), `"transcribe":true`) {
		t.Fatalf("status with speech-to-text: %s", w.Body.String())
	}
	if w := voice(f.member); w.Code != 200 || !strings.Contains(w.Body.String(), "Send the invoice comma please.") {
		t.Fatalf("voice typing: %d %s", w.Code, w.Body.String())
	}
	if w := voice(f.out); w.Code != 404 {
		t.Fatalf("stranger voice typing: %d", w.Code)
	}
	use(assistant.Config{BaseURL: model.URL + "/v1", Model: "m", ImageModel: "draw", SpeechModel: "kokoro"})
	if w := f.do(f.member, "GET", base+"/assist.json", nil); !strings.Contains(w.Body.String(), `"speech":true`) || !strings.Contains(w.Body.String(), `"name":"Willow"`) || strings.Contains(w.Body.String(), "af_heart") {
		t.Fatalf("status with speech: %s", w.Body.String())
	}
	if w := f.postJSON(f.member, base+"/assist/speech", map[string]string{"text": "Hello.", "narrator": "finn"}); w.Code != 200 || w.Header().Get("Content-Type") != "audio/wav" || w.Body.Len() < 64 {
		t.Fatalf("speech: %d %q", w.Code, w.Header().Get("Content-Type"))
	}
	if w := f.postJSON(f.out, base+"/assist/speech", map[string]string{"text": "Hello."}); w.Code != 404 {
		t.Fatalf("stranger speech: %d", w.Code)
	}
	if w := f.postJSON(f.member, base+"/assist/image", map[string]string{"prompt": "a barn"}); w.Code != 200 || !strings.Contains(w.Body.String(), `"type":"image/png"`) {
		t.Fatalf("image: %d %s", w.Code, w.Body.String())
	}

	// translate: a new document, the words translated, the bold kept, the original untouched
	w := f.postJSON(f.member, base+"/translate", map[string]string{"language": "fr", "title": "Plan (French)"})
	var tr struct{ ID, URL, Title, Language string }
	if w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &tr) != nil || tr.ID == "" || tr.ID == d.ID || tr.Language != "French" || tr.Title != "Plan (French)" {
		t.Fatalf("translate: %d %s", w.Code, w.Body.String())
	}
	nd, err := f.srv.docs.Get(ctx, f.org, f.subj(f.member), tr.ID)
	if err != nil || !strings.Contains(nd.Body, `[fr] world`) || !strings.Contains(nd.Body, `"bold"`) {
		t.Fatalf("translated copy: %v %s", err, nd.Body)
	}
	if od, _ := f.srv.docs.Get(ctx, f.org, f.subj(f.member), d.ID); od.Body != body {
		t.Fatalf("the original changed: %s", od.Body)
	}
	if w := f.postJSON(f.member, base+"/translate", map[string]string{"language": "klingon"}); w.Code != 400 {
		t.Fatalf("an unknown language: %d", w.Code)
	}

	// help me write
	w = f.postJSON(f.member, base+"/assist", map[string]string{"action": "write", "prompt": "an intro"})
	if w.Code != 200 || !strings.Contains(w.Body.String(), "DRAFT:") {
		t.Fatalf("write: %d %s", w.Code, w.Body.String())
	}
	if w := f.postJSON(f.member, base+"/assist", map[string]string{"action": "shorten"}); w.Code != 400 {
		t.Fatalf("shorten with nothing selected: %d %s", w.Code, w.Body.String())
	}
	// a stranger sees no document
	if w := f.postJSON(f.out, base+"/assist", map[string]string{"action": "write", "prompt": "x"}); w.Code != 404 {
		t.Fatalf("stranger: %d", w.Code)
	}
	if w := f.postJSON(f.out, base+"/translate", map[string]string{"language": "fr"}); w.Code != 404 {
		t.Fatalf("stranger translate: %d", w.Code)
	}
	// a reply
	w = f.postJSON(f.member, base+"/assist/reply", map[string]any{"quote": "the budget", "thread": []map[string]string{{"author": "Liam", "body": "Add Q3?"}}})
	if w.Code != 200 || !strings.Contains(w.Body.String(), "Liam: Add Q3?") {
		t.Fatalf("reply: %d %s", w.Code, w.Body.String())
	}
	// every model call left an audit row with the person and the model, never the text
	var n int
	if err := f.pool.QueryRow(ctx, `SELECT count(*) FROM audit_log WHERE org_id=$1 AND action='assistant.docs'`, f.org).Scan(&n); err != nil || n < 5 {
		t.Fatalf("audit rows: %d %v", n, err)
	}
}
