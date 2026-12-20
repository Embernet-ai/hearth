package assistant

// Reading aloud for Documents: Tools, Audio, Listen, and the Listen buttons Insert, Audio puts in the text. The words go to the speech
// model the company runs beside its assistant (the Private AI app's second port) and come back as audio the browser plays. Nothing goes
// to an outside service. With no speech model the editor reads with the voices on the person's own device instead.

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
)

// ErrNoSpeechModel is an assistant with no speech model set.
var ErrNoSpeechModel = errors.New("no speech model is connected: an admin names one the model server can speak with (assistant.speechModel in the chart)")

// Narrator is a named voice a person picks for reading aloud. Voice is the id the speech model knows it by.
type Narrator struct {
	ID    string `json:"id"`
	Name  string `json:"name"`
	Style string `json:"style"`
	Voice string `json:"-"`
}

// Narrators are the voices Documents offers, each with a name of its own so a document says "read by Willow" and means the same voice on
// every machine. They are Kokoro's American English voices, which is what the Private AI app's speech model carries.
var Narrators = []Narrator{
	{"willow", "Willow", "Warm and clear", "af_heart"},
	{"juniper", "Juniper", "Calm and even", "af_nicole"},
	{"nova", "Nova", "Bright and quick", "af_nova"},
	{"sage", "Sage", "Soft and unhurried", "af_sarah"},
	{"atlas", "Atlas", "Deep and steady", "am_adam"},
	{"finn", "Finn", "Friendly and easy", "am_michael"},
	{"orion", "Orion", "Low and measured", "am_onyx"},
}

// NarratorByID finds a narrator, or the first one when the id is empty or unknown.
func NarratorByID(id string) Narrator {
	for _, n := range Narrators {
		if strings.EqualFold(n.ID, strings.TrimSpace(id)) {
			return n
		}
	}
	return Narrators[0]
}

// SpeechEnabled reports whether a speech model is set beside the chat model.
func (c Config) SpeechEnabled() bool { return c.Enabled() && strings.TrimSpace(c.SpeechModel) != "" }

// MaxSpeechChars is the most text one request reads: the editor sends a long document in parts.
const MaxSpeechChars = 1200

// Speak reads text aloud in a narrator's voice and returns the audio and its content type.
func (c *Client) Speak(ctx context.Context, text, narrator string) ([]byte, string, error) {
	if !c.cfg.SpeechEnabled() {
		if !c.cfg.Enabled() {
			return nil, "", ErrOff
		}
		return nil, "", ErrNoSpeechModel
	}
	text = strings.TrimSpace(text)
	if text == "" {
		return nil, "", errors.New("assistant: there is nothing to read")
	}
	if len([]rune(text)) > MaxSpeechChars {
		return nil, "", fmt.Errorf("assistant: read at most %d characters at a time", MaxSpeechChars)
	}
	resp, err := c.doBase(ctx, c.mediaBase(), http.MethodPost, "/audio/speech", map[string]any{"model": c.cfg.SpeechModel, "input": text, "voice": NarratorByID(narrator).Voice, "response_format": "wav"})
	if err != nil {
		return nil, "", err
	}
	defer resp.Body.Close()
	b, err := io.ReadAll(io.LimitReader(resp.Body, 32<<20))
	if err != nil || len(b) < 64 {
		return nil, "", errors.New("assistant: the speech came back unreadable")
	}
	ct := http.DetectContentType(b)
	switch {
	case string(b[:4]) == "RIFF":
		ct = "audio/wav"
	case strings.HasPrefix(ct, "audio/"), ct == "application/ogg":
	case string(b[:3]) == "ID3":
		ct = "audio/mpeg"
	default:
		return nil, "", errors.New("assistant: the model's speech was not audio")
	}
	return b, ct, nil
}

// SpeechEnabled reports whether Documents can read aloud with a model.
func (s *Service) SpeechEnabled() bool { return s.client.cfg.SpeechEnabled() }

// Speak is Client.Speak with the audit row (the person, the model and the narrator, never the words).
func (s *Service) Speak(ctx context.Context, orgID, actorID, text, narrator string) ([]byte, string, error) {
	b, ct, err := s.client.Speak(ctx, text, narrator)
	detail := map[string]any{"model": s.client.cfg.SpeechModel, "purpose": "speech", "narrator": NarratorByID(narrator).ID}
	if err != nil {
		detail["error"] = err.Error()
		_ = s.audit(ctx, orgID, actorID, "assistant.docs", detail)
		return nil, "", err
	}
	if aerr := s.audit(ctx, orgID, actorID, "assistant.docs", detail); aerr != nil {
		return nil, "", fmt.Errorf("assistant: could not write the audit row: %w", aerr)
	}
	return b, ct, nil
}
