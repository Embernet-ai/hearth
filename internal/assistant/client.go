// Package assistant is Hearth's own assistant. It talks to a model the customer runs, over the OpenAI-compatible API
// (POST {base}/chat/completions, GET {base}/models), and it answers with Hearth's own tools under the signed-in person's
// grants. There is no default endpoint and never a cloud one: with no base URL set the assistant is off and says so, so
// nothing leaves the customer's network unless an admin points it somewhere.
package assistant

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"
)

// ErrOff is an assistant nobody has pointed at a model yet.
var ErrOff = errors.New("the assistant is not set up: an admin sets the model endpoint in settings")

// Config is where the model is.
type Config struct {
	// BaseURL is the model server's OpenAI-compatible root, for example http://model.ns.svc.cluster.local:11434/v1.
	BaseURL string
	// Model is the model name the server knows.
	Model string
	// EmbedModel is the model that turns text into vectors for the Notebook (POST {base}/embeddings). Empty means the Notebook ranks
	// by keywords alone.
	EmbedModel string
	// ImageModel is the model that draws pictures for Documents (POST {base}/images/generations). Empty means Documents says no picture
	// model is connected.
	ImageModel string
	// MediaBaseURL is where pictures and speech come from when that is not the chat server (the Private AI app serves them from a
	// second port beside the chat model). Empty means the chat server's own root.
	MediaBaseURL string
	// SpeechModel is the model that reads text aloud for Documents (POST {media}/audio/speech). Empty means Documents reads with the
	// voices on the person's own device.
	SpeechModel string
	// TranscribeModel is the model that turns meeting audio into live captions (POST {media}/audio/transcriptions). Empty means no captions.
	TranscribeModel string
	// TranscribeURL is the whole address audio is posted to when speech-to-text is its own server (a whisper.cpp server answers at /inference). Empty means {media}/audio/transcriptions.
	TranscribeURL string
	// APIKey is sent as a bearer token when set.
	APIKey string
	// Timeout bounds one call. A model on a GPU that is loading it can take minutes on its first answer.
	Timeout time.Duration
}

func jsonDecode(r io.Reader, v any) error { return json.NewDecoder(r).Decode(v) }

// Enabled reports whether the assistant has somewhere to go.
func (c Config) Enabled() bool {
	return strings.TrimSpace(c.BaseURL) != "" && strings.TrimSpace(c.Model) != ""
}

// Validate refuses an endpoint that is not an http or https address.
func (c Config) Validate() error {
	if !c.Enabled() {
		return ErrOff
	}
	u, err := url.Parse(strings.TrimSpace(c.BaseURL))
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
		return fmt.Errorf("assistant: %q is not an http or https address", c.BaseURL)
	}
	return nil
}

// Message is one turn of a conversation, in the OpenAI shape.
type Message struct {
	Role       string     `json:"role"`
	Content    string     `json:"content,omitempty"`
	ToolCalls  []ToolCall `json:"tool_calls,omitempty"`
	ToolCallID string     `json:"tool_call_id,omitempty"`
	Name       string     `json:"name,omitempty"`
}

// ToolCall is the model asking for one of the tools.
type ToolCall struct {
	ID       string `json:"id"`
	Type     string `json:"type"`
	Function struct {
		Name      string `json:"name"`
		Arguments string `json:"arguments"`
	} `json:"function"`
}

// ToolDef is a tool the model may call.
type ToolDef struct {
	Type     string `json:"type"`
	Function struct {
		Name        string          `json:"name"`
		Description string          `json:"description"`
		Parameters  json.RawMessage `json:"parameters"`
	} `json:"function"`
}

// Usage is what the server says a call cost.
type Usage struct {
	PromptTokens     int `json:"prompt_tokens"`
	CompletionTokens int `json:"completion_tokens"`
}

// Client calls the model.
type Client struct {
	cfg Config
	hc  *http.Client
}

// New builds a client. A zero Timeout is five minutes, which covers a first load of a large model.
func New(cfg Config) *Client {
	if cfg.Timeout <= 0 {
		cfg.Timeout = 5 * time.Minute
	}
	cfg.BaseURL = strings.TrimRight(strings.TrimSpace(cfg.BaseURL), "/")
	cfg.MediaBaseURL = strings.TrimRight(strings.TrimSpace(cfg.MediaBaseURL), "/")
	return &Client{cfg: cfg, hc: &http.Client{Timeout: cfg.Timeout}}
}

// Config is the client's settings, with the key left out.
func (c *Client) Config() Config {
	x := c.cfg
	x.APIKey = ""
	return x
}

func (c *Client) do(ctx context.Context, method, path string, body any) (*http.Response, error) {
	return c.doBase(ctx, c.cfg.BaseURL, method, path, body)
}

// mediaBase is where pictures and speech are asked for.
func (c *Client) mediaBase() string {
	if c.cfg.MediaBaseURL != "" {
		return c.cfg.MediaBaseURL
	}
	return c.cfg.BaseURL
}

func (c *Client) doBase(ctx context.Context, base, method, path string, body any) (*http.Response, error) {
	if err := c.cfg.Validate(); err != nil {
		return nil, err
	}
	var rd io.Reader
	if body != nil {
		b, err := json.Marshal(body)
		if err != nil {
			return nil, err
		}
		rd = bytes.NewReader(b)
	}
	req, err := http.NewRequestWithContext(ctx, method, base+path, rd)
	if err != nil {
		return nil, err
	}
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	if c.cfg.APIKey != "" {
		req.Header.Set("Authorization", "Bearer "+c.cfg.APIKey)
	}
	resp, err := c.hc.Do(req)
	if err != nil {
		return nil, fmt.Errorf("assistant: cannot reach the model server: %w", err)
	}
	if resp.StatusCode/100 != 2 {
		defer resp.Body.Close()
		b, _ := io.ReadAll(io.LimitReader(resp.Body, 2048))
		switch resp.StatusCode {
		case http.StatusUnauthorized, http.StatusForbidden:
			return nil, errors.New("assistant: the model server refused the API key")
		}
		return nil, fmt.Errorf("assistant: the model server answered %d: %s", resp.StatusCode, strings.TrimSpace(string(b)))
	}
	return resp, nil
}

// Embed turns each text into a vector with the embedding model, in one call. It is an error when no embedding model is set.
func (c *Client) Embed(ctx context.Context, texts []string) ([][]float32, error) {
	if strings.TrimSpace(c.cfg.EmbedModel) == "" {
		return nil, errors.New("assistant: no embedding model is set")
	}
	if len(texts) == 0 {
		return nil, nil
	}
	resp, err := c.do(ctx, http.MethodPost, "/embeddings", map[string]any{"model": c.cfg.EmbedModel, "input": texts})
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	var out struct {
		Data []struct {
			Index     int       `json:"index"`
			Embedding []float32 `json:"embedding"`
		} `json:"data"`
	}
	if err := json.NewDecoder(io.LimitReader(resp.Body, 64<<20)).Decode(&out); err != nil {
		return nil, fmt.Errorf("assistant: the embeddings were not readable: %w", err)
	}
	if len(out.Data) != len(texts) {
		return nil, fmt.Errorf("assistant: asked for %d embeddings and got %d", len(texts), len(out.Data))
	}
	vecs := make([][]float32, len(texts))
	for _, d := range out.Data {
		if d.Index < 0 || d.Index >= len(vecs) || len(d.Embedding) == 0 {
			return nil, errors.New("assistant: the embeddings came back malformed")
		}
		vecs[d.Index] = d.Embedding
	}
	return vecs, nil
}

// Models lists the models the server offers.
func (c *Client) Models(ctx context.Context) ([]string, error) {
	resp, err := c.do(ctx, http.MethodGet, "/models", nil)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	var out struct {
		Data []struct {
			ID string `json:"id"`
		} `json:"data"`
	}
	if err := json.NewDecoder(io.LimitReader(resp.Body, 4<<20)).Decode(&out); err != nil {
		return nil, fmt.Errorf("assistant: the model list was not readable: %w", err)
	}
	ids := make([]string, 0, len(out.Data))
	for _, d := range out.Data {
		ids = append(ids, d.ID)
	}
	return ids, nil
}

type chatRequest struct {
	Model    string    `json:"model"`
	Messages []Message `json:"messages"`
	Tools    []ToolDef `json:"tools,omitempty"`
	Stream   bool      `json:"stream,omitempty"`
}

// Chat asks for one answer, which may be a request for tools.
func (c *Client) Chat(ctx context.Context, msgs []Message, tools []ToolDef) (Message, Usage, error) {
	resp, err := c.do(ctx, http.MethodPost, "/chat/completions", chatRequest{Model: c.cfg.Model, Messages: msgs, Tools: tools})
	if err != nil {
		return Message{}, Usage{}, err
	}
	defer resp.Body.Close()
	var out struct {
		Choices []struct {
			Message Message `json:"message"`
		} `json:"choices"`
		Usage Usage `json:"usage"`
	}
	if err := json.NewDecoder(io.LimitReader(resp.Body, 8<<20)).Decode(&out); err != nil {
		return Message{}, Usage{}, fmt.Errorf("assistant: the answer was not readable: %w", err)
	}
	if len(out.Choices) == 0 {
		return Message{}, Usage{}, errors.New("assistant: the model gave no answer")
	}
	m := out.Choices[0].Message
	m.Role = "assistant"
	return m, out.Usage, nil
}

// ChatStream asks for an answer and hands each piece of text to onDelta as it arrives. Tool calls arrive whole at the
// end, with the text.
func (c *Client) ChatStream(ctx context.Context, msgs []Message, tools []ToolDef, onDelta func(string)) (Message, error) {
	resp, err := c.do(ctx, http.MethodPost, "/chat/completions", chatRequest{Model: c.cfg.Model, Messages: msgs, Tools: tools, Stream: true})
	if err != nil {
		return Message{}, err
	}
	defer resp.Body.Close()
	var text strings.Builder
	calls := map[int]*ToolCall{}
	sc := bufio.NewScanner(resp.Body)
	sc.Buffer(make([]byte, 0, 64<<10), 4<<20)
	for sc.Scan() {
		line := strings.TrimSpace(sc.Text())
		if !strings.HasPrefix(line, "data:") {
			continue
		}
		data := strings.TrimSpace(strings.TrimPrefix(line, "data:"))
		if data == "[DONE]" {
			break
		}
		var ch struct {
			Choices []struct {
				Delta struct {
					Content   string `json:"content"`
					ToolCalls []struct {
						Index    int    `json:"index"`
						ID       string `json:"id"`
						Type     string `json:"type"`
						Function struct {
							Name      string `json:"name"`
							Arguments string `json:"arguments"`
						} `json:"function"`
					} `json:"tool_calls"`
				} `json:"delta"`
			} `json:"choices"`
		}
		if err := json.Unmarshal([]byte(data), &ch); err != nil || len(ch.Choices) == 0 {
			continue
		}
		d := ch.Choices[0].Delta
		if d.Content != "" {
			text.WriteString(d.Content)
			if onDelta != nil {
				onDelta(d.Content)
			}
		}
		for _, tc := range d.ToolCalls {
			cur := calls[tc.Index]
			if cur == nil {
				cur = &ToolCall{Type: "function"}
				calls[tc.Index] = cur
			}
			if tc.ID != "" {
				cur.ID = tc.ID
			}
			if tc.Function.Name != "" {
				cur.Function.Name = tc.Function.Name
			}
			cur.Function.Arguments += tc.Function.Arguments
		}
	}
	if err := sc.Err(); err != nil {
		return Message{}, fmt.Errorf("assistant: the answer stopped part way: %w", err)
	}
	m := Message{Role: "assistant", Content: text.String()}
	for i := 0; i < len(calls); i++ {
		if tc := calls[i]; tc != nil {
			if tc.ID == "" {
				tc.ID = fmt.Sprintf("call_%d", i)
			}
			m.ToolCalls = append(m.ToolCalls, *tc)
		}
	}
	return m, nil
}

// TestResult is what the admin's Test button shows.
type TestResult struct {
	Endpoint string        `json:"endpoint"`
	Model    string        `json:"model"`
	Models   []string      `json:"models"`
	Reply    string        `json:"reply"`
	Latency  time.Duration `json:"latency"`
}

// Test lists the models, checks the configured one is offered, and asks it one short question.
func (c *Client) Test(ctx context.Context) (TestResult, error) {
	start := time.Now()
	r := TestResult{Endpoint: c.cfg.BaseURL, Model: c.cfg.Model}
	models, err := c.Models(ctx)
	if err != nil {
		return r, err
	}
	r.Models = models
	found := false
	for _, m := range models {
		found = found || m == c.cfg.Model
	}
	if !found {
		return r, fmt.Errorf("assistant: the server does not offer %q (it offers %s)", c.cfg.Model, strings.Join(models, ", "))
	}
	m, _, err := c.Chat(ctx, []Message{{Role: "user", Content: "Say the single word ready."}}, nil)
	if err != nil {
		return r, err
	}
	r.Reply = strings.TrimSpace(m.Content)
	r.Latency = time.Since(start)
	return r, nil
}
