package assistant

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"mime/multipart"
	"net/http"
	"regexp"
	"strings"
	"time"
)

// ErrNoTranscribeModel is an assistant with no speech-to-text model set.
var ErrNoTranscribeModel = errors.New("no transcription model is connected: an admin names one the model server can transcribe with (assistant.transcribeModel in the chart)")

// TranscribeEnabled reports whether a speech-to-text model is set beside the chat model.
func (c Config) TranscribeEnabled() bool {
	return c.Enabled() && strings.TrimSpace(c.TranscribeModel) != ""
}

// MaxTranscribeBytes is the largest piece of audio one request carries: a few seconds of a meeting.
const MaxTranscribeBytes = 4 << 20

// TranscribeTimeout bounds one transcription call.
const TranscribeTimeout = 90 * time.Second

// markers are the bracketed sounds a whisper.cpp server writes for silence and noise, such as [BLANK_AUDIO] and [MUSIC]; they are not words.
var markers = regexp.MustCompile(`\[[A-Za-z_ ]+\]`)

// cleanTranscript trims a model's reply and drops those markers.
func cleanTranscript(s string) string {
	return strings.Join(strings.Fields(markers.ReplaceAllString(s, " ")), " ")
}

// Transcribe turns a short piece of audio into words with the company's own model (POST {media}/audio/transcriptions). Nothing leaves the building.
func (c *Client) Transcribe(ctx context.Context, audio []byte, filename string) (string, error) {
	if !c.cfg.TranscribeEnabled() {
		if !c.cfg.Enabled() {
			return "", ErrOff
		}
		return "", ErrNoTranscribeModel
	}
	if len(audio) < 64 || len(audio) > MaxTranscribeBytes {
		return "", errors.New("assistant: there is no audio to transcribe, or too much")
	}
	var body bytes.Buffer
	mw := multipart.NewWriter(&body)
	_ = mw.WriteField("model", c.cfg.TranscribeModel)
	_ = mw.WriteField("response_format", "json")
	if filename == "" {
		filename = "audio.webm"
	}
	fw, err := mw.CreateFormFile("file", filename)
	if err != nil {
		return "", err
	}
	if _, err := fw.Write(audio); err != nil {
		return "", err
	}
	if err := mw.Close(); err != nil {
		return "", err
	}
	// a speech-to-text server answers within seconds for a few seconds of audio; one that does not is down, and the person is told so
	ctx, cancel := context.WithTimeout(ctx, TranscribeTimeout)
	defer cancel()
	target := c.mediaBase() + "/audio/transcriptions"
	if u := strings.TrimSpace(c.cfg.TranscribeURL); u != "" {
		target = u
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, target, &body)
	if err != nil {
		return "", err
	}
	req.Header.Set("Content-Type", mw.FormDataContentType())
	if c.cfg.APIKey != "" && strings.TrimSpace(c.cfg.TranscribeURL) == "" { // the model's key goes to the model server, never to a speech server at its own address
		req.Header.Set("Authorization", "Bearer "+c.cfg.APIKey)
	}
	resp, err := c.hc.Do(req)
	if err != nil {
		return "", fmt.Errorf("assistant: cannot reach the model server: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode/100 != 2 {
		b, _ := io.ReadAll(io.LimitReader(resp.Body, 1024))
		return "", fmt.Errorf("assistant: the model server answered %d: %s", resp.StatusCode, strings.TrimSpace(string(b)))
	}
	var out struct {
		Text string `json:"text"`
	}
	if err := json.NewDecoder(io.LimitReader(resp.Body, 1<<20)).Decode(&out); err != nil {
		return "", errors.New("assistant: the transcription came back unreadable")
	}
	return cleanTranscript(out.Text), nil
}

// TranscribeEnabled reports whether meetings can show live captions.
func (s *Service) TranscribeEnabled() bool { return s.client.cfg.TranscribeEnabled() }

// Transcribe is Client.Transcribe with an audit row that names the person and the model, never the words or the audio.
func (s *Service) Transcribe(ctx context.Context, orgID, actorID string, audio []byte, filename string) (string, error) {
	text, err := s.client.Transcribe(ctx, audio, filename)
	detail := map[string]any{"model": s.client.cfg.TranscribeModel, "purpose": "captions"}
	if err != nil {
		detail["error"] = err.Error()
	}
	if aerr := s.audit(ctx, orgID, actorID, "assistant.meetings", detail); aerr != nil && err == nil {
		return "", fmt.Errorf("assistant: could not write the audit row: %w", aerr)
	}
	return text, err
}
