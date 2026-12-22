package assistant

import (
	"bytes"
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
)

// whisper-server-reply.json is the body a real whisper.cpp server (the one in the phone namespace, v1.9.5) answered for its jfk.wav sample.
func TestTranscribeAsksAWhisperServerAtItsOwnAddress(t *testing.T) {
	reply, err := os.ReadFile("testdata/whisper-server-reply.json")
	if err != nil {
		t.Fatal(err)
	}
	var gotPath, gotName string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotPath = r.URL.Path
		if err := r.ParseMultipartForm(1 << 20); err != nil {
			t.Errorf("not multipart: %v", err)
		}
		if _, h, err := r.FormFile("file"); err == nil {
			gotName = h.Filename
		}
		if r.FormValue("response_format") != "json" {
			t.Errorf("response_format %q", r.FormValue("response_format"))
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write(reply)
	}))
	defer srv.Close()
	c := New(Config{BaseURL: srv.URL + "/v1", Model: "m", TranscribeModel: "whisper", TranscribeURL: srv.URL + "/inference"})
	text, err := c.Transcribe(context.Background(), bytes.Repeat([]byte("RIFF"), 100), "audio.wav")
	if err != nil {
		t.Fatal(err)
	}
	want := "And so, my fellow Americans, ask not what your country can do for you. Ask what you can do for your country."
	if text != want {
		t.Errorf("text %q", text)
	}
	if gotPath != "/inference" || gotName != "audio.wav" {
		t.Errorf("path %q file %q", gotPath, gotName)
	}
}

func TestTranscribeKeepsTheMediaServerPathWhenNoAddressIsSet(t *testing.T) {
	var gotPath string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotPath = r.URL.Path
		_, _ = io.WriteString(w, `{"text":"hello"}`)
	}))
	defer srv.Close()
	c := New(Config{BaseURL: srv.URL + "/v1", Model: "m", TranscribeModel: "whisper-small"})
	if text, err := c.Transcribe(context.Background(), bytes.Repeat([]byte("a"), 100), ""); err != nil || text != "hello" {
		t.Fatalf("%q %v", text, err)
	}
	if !strings.HasSuffix(gotPath, "/audio/transcriptions") {
		t.Errorf("path %q", gotPath)
	}
}

func TestCleanTranscriptDropsSilenceMarkers(t *testing.T) {
	for in, want := range map[string]string{" [BLANK_AUDIO]\n": "", " Hello there. [MUSIC]": "Hello there.", "  two   words\n": "two words"} {
		if got := cleanTranscript(in); got != want {
			t.Errorf("%q -> %q, want %q", in, got, want)
		}
	}
}
