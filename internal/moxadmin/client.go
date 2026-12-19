// Package moxadmin drives the Mox mail server app's admin API: the domain's DNS records, group addresses (Mox calls them aliases
// with members), and mailboxes with their extra addresses. Hearth signs in as the admin with the password the Store app made, keeps
// the session, and signs in again when it lapses. The API is Sherpa JSON over HTTP: POST /admin/api/<Function> with {"params":[...]}.
package moxadmin

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/cookiejar"
	"strings"
	"sync"
	"time"
)

// ErrOff is a deployment with no Mox app beside it.
var ErrOff = errors.New("the mail server app is not installed beside Hearth")

// Client is a signed-in session with the admin API.
type Client struct {
	base, password string
	http           *http.Client
	mu             sync.Mutex
	csrf           string
}

// New builds a client. An empty base or password is an install with no mail server app: every call answers ErrOff.
func New(baseURL, adminPassword string) *Client {
	jar, _ := cookiejar.New(nil)
	return &Client{base: strings.TrimRight(baseURL, "/"), password: adminPassword, http: &http.Client{Timeout: 20 * time.Second, Jar: jar}}
}

// On reports whether the mail server app is wired in.
func (c *Client) On() bool { return c != nil && c.base != "" && c.password != "" }

// Error is an answer from the server that is a refusal, not an outage: the message is fit to show.
type Error struct{ Code, Message string }

func (e *Error) Error() string { return e.Message }

func (c *Client) post(ctx context.Context, fn string, params []any, withCSRF bool) (json.RawMessage, error) {
	body, err := json.Marshal(map[string]any{"params": params})
	if err != nil {
		return nil, err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.base+"/admin/api/"+fn, bytes.NewReader(body))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", "application/json")
	if withCSRF {
		req.Header.Set("x-mox-csrf", c.csrf)
	}
	resp, err := c.http.Do(req)
	if err != nil {
		return nil, fmt.Errorf("the mail server did not answer: %w", err)
	}
	defer resp.Body.Close()
	raw, _ := io.ReadAll(io.LimitReader(resp.Body, 8<<20))
	var out struct {
		Result json.RawMessage `json:"result"`
		Error  *Error          `json:"error"`
	}
	if err := json.Unmarshal(raw, &out); err != nil {
		return nil, fmt.Errorf("the mail server answered something that is not its API (%d)", resp.StatusCode)
	}
	if out.Error != nil {
		return nil, out.Error
	}
	return out.Result, nil
}

func (c *Client) login(ctx context.Context) error {
	raw, err := c.post(ctx, "LoginPrep", nil, false)
	if err != nil {
		return err
	}
	var tok string
	if err := json.Unmarshal(raw, &tok); err != nil {
		return err
	}
	raw, err = c.post(ctx, "Login", []any{tok, c.password}, false)
	if err != nil {
		return err
	}
	var csrf string
	if err := json.Unmarshal(raw, &csrf); err != nil {
		return err
	}
	c.csrf = csrf
	return nil
}

// Call runs one API function and decodes its result into out (nil to ignore it). A lapsed session is signed in again once.
func (c *Client) Call(ctx context.Context, fn string, out any, params ...any) error {
	if !c.On() {
		return ErrOff
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	for attempt := 0; ; attempt++ {
		if c.csrf == "" {
			if err := c.login(ctx); err != nil {
				return err
			}
		}
		raw, err := c.post(ctx, fn, params, true)
		var me *Error
		if errors.As(err, &me) && (me.Code == "user:noAuth" || me.Code == "user:badAuth") && attempt == 0 {
			c.csrf = ""
			continue
		}
		if err != nil {
			return err
		}
		if out != nil && len(raw) > 0 {
			return json.Unmarshal(raw, out)
		}
		return nil
	}
}
