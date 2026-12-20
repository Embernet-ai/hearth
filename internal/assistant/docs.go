package assistant

// What Documents asks of the model: one plain answer with no tools (Help me write, Refine, Translate, reply drafts) and a
// picture. Both go to the same endpoint the assistant already uses, so the words and pictures stay on the customer's own
// hardware, and both write the same audit row the assistant writes (the person and the model, never the text).

import (
	"context"
	"encoding/base64"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
)

// ErrNoImageModel is an assistant with a chat model and no picture model.
var ErrNoImageModel = errors.New("no picture model is connected: an admin names one the model server can draw with (assistant.imageModel in the chart)")

// ImageEnabled reports whether a picture model is set beside the chat model.
func (c Config) ImageEnabled() bool { return c.Enabled() && strings.TrimSpace(c.ImageModel) != "" }

// Image draws one picture from words, with the picture model, and returns the PNG or JPEG bytes and their content type.
func (c *Client) Image(ctx context.Context, prompt string) ([]byte, string, error) {
	if !c.cfg.ImageEnabled() {
		if !c.cfg.Enabled() {
			return nil, "", ErrOff
		}
		return nil, "", ErrNoImageModel
	}
	resp, err := c.doBase(ctx, c.mediaBase(), http.MethodPost, "/images/generations", map[string]any{"model": c.cfg.ImageModel, "prompt": prompt, "n": 1, "response_format": "b64_json"})
	if err != nil {
		return nil, "", err
	}
	defer resp.Body.Close()
	var out struct {
		Data []struct {
			B64 string `json:"b64_json"`
		} `json:"data"`
	}
	if err := decodeLimited(resp.Body, 48<<20, &out); err != nil {
		return nil, "", fmt.Errorf("assistant: the picture answer was not readable: %w", err)
	}
	if len(out.Data) == 0 || out.Data[0].B64 == "" {
		return nil, "", errors.New("assistant: the model drew no picture")
	}
	b, err := base64.StdEncoding.DecodeString(out.Data[0].B64)
	if err != nil || len(b) < 8 {
		return nil, "", errors.New("assistant: the picture came back unreadable")
	}
	ct := http.DetectContentType(b)
	if ct != "image/png" && ct != "image/jpeg" && ct != "image/gif" && ct != "image/webp" {
		return nil, "", errors.New("assistant: the model's picture was not an image")
	}
	return b, ct, nil
}

// ImageEnabled reports whether Documents can draw pictures.
func (s *Service) ImageEnabled() bool { return s.client.cfg.ImageEnabled() }

// Complete asks the model one thing and returns its answer. The purpose is written to the audit row with the model name.
func (s *Service) Complete(ctx context.Context, orgID, actorID, purpose, system, user string) (string, error) {
	if !s.Enabled() {
		return "", ErrOff
	}
	m, u, err := s.client.Chat(ctx, []Message{{Role: "system", Content: system}, {Role: "user", Content: user}}, nil)
	detail := map[string]any{"model": s.client.cfg.Model, "purpose": purpose, "prompt_tokens": u.PromptTokens, "completion_tokens": u.CompletionTokens}
	if err != nil {
		detail["error"] = err.Error()
		_ = s.audit(ctx, orgID, actorID, "assistant.docs", detail)
		return "", err
	}
	if aerr := s.audit(ctx, orgID, actorID, "assistant.docs", detail); aerr != nil {
		return "", fmt.Errorf("assistant: could not write the audit row: %w", aerr)
	}
	out := strings.TrimSpace(m.Content)
	if out == "" {
		return "", errors.New("assistant: the model gave an empty answer")
	}
	return out, nil
}

// Draw is Image with the audit row.
func (s *Service) Draw(ctx context.Context, orgID, actorID, prompt string) ([]byte, string, error) {
	b, ct, err := s.client.Image(ctx, prompt)
	detail := map[string]any{"model": s.client.cfg.ImageModel, "purpose": "image"}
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

func decodeLimited(r io.Reader, n int64, v any) error {
	return jsonDecode(io.LimitReader(r, n), v)
}
