package assistant

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	"github.com/Embernet-ai/hearth/internal/agents"
)

// Toolbox is Hearth's own tools, the same set the assistant connector serves, answering only with what the caller may see.
// *agents.Connector satisfies it.
type Toolbox interface {
	Tools(c *agents.Caller) []agents.Tool
	CallTool(ctx context.Context, c *agents.Caller, name string, args map[string]any) (string, bool)
}

// AuditFunc writes one audit row for the person.
type AuditFunc func(ctx context.Context, orgID, actorID, action string, details map[string]any) error

// Service answers a person's question with the model and Hearth's tools.
type Service struct {
	client *Client
	tools  Toolbox
	audit  AuditFunc
	// MaxRounds bounds how many times the model may ask for tools before it must answer.
	MaxRounds int
}

// NewService builds the assistant. Audit is required: every call to the model is written down with the person and the
// model name, and an assistant that could not say what it did would not be asked.
func NewService(c *Client, tools Toolbox, audit AuditFunc) (*Service, error) {
	if c == nil || tools == nil || audit == nil {
		return nil, errors.New("assistant: a client, the tools and an audit sink are all required")
	}
	return &Service{client: c, tools: tools, audit: audit, MaxRounds: 6}, nil
}

// Enabled reports whether the model endpoint is set.
func (s *Service) Enabled() bool { return s.client.cfg.Enabled() }

// Client is the model client, for the admin's test.
func (s *Service) Client() *Client { return s.client }

const system = "You are Hearth's assistant. Hearth holds a company's tasks, work orders, documents, contacts, deals and chat. " +
	"Answer from what the tools return, and say so when they return nothing: an empty result can mean the person may not see it. " +
	"Use ids exactly as a tool returned them. Keep answers short and plain."

func toolDefs(ts []agents.Tool) []ToolDef {
	out := make([]ToolDef, 0, len(ts))
	for _, t := range ts {
		var d ToolDef
		d.Type = "function"
		d.Function.Name = t.Name
		d.Function.Description = t.Description
		if t.InputSchema != nil {
			d.Function.Parameters, _ = json.Marshal(t.InputSchema)
		} else {
			d.Function.Parameters = json.RawMessage(`{"type":"object","properties":{}}`)
		}
		out = append(out, d)
	}
	return out
}

// Ask continues a conversation with one more question and returns the reply and the conversation to keep. Tool calls run
// under the caller's own grants, so the assistant sees exactly what the person sees.
func (s *Service) Ask(ctx context.Context, caller *agents.Caller, history []Message, question string) (string, []Message, error) {
	if !s.Enabled() {
		return "", history, ErrOff
	}
	question = strings.TrimSpace(question)
	if question == "" {
		return "", history, errors.New("assistant: ask a question")
	}
	msgs := append([]Message{}, history...)
	if len(msgs) == 0 || msgs[0].Role != "system" {
		msgs = append([]Message{{Role: "system", Content: system}}, msgs...)
	}
	msgs = append(msgs, Message{Role: "user", Content: question})
	defs := toolDefs(s.tools.Tools(caller))
	model := s.client.cfg.Model

	for round := 0; round <= s.MaxRounds; round++ {
		offer := defs
		if round == s.MaxRounds {
			offer = nil // the last round must answer
		}
		m, u, err := s.client.Chat(ctx, msgs, offer)
		detail := map[string]any{"model": model, "round": round, "tool_calls": len(m.ToolCalls), "prompt_tokens": u.PromptTokens, "completion_tokens": u.CompletionTokens}
		if err != nil {
			detail["error"] = err.Error()
			_ = s.audit(ctx, caller.OrgID, caller.AgentID, "assistant.chat", detail)
			return "", history, err
		}
		if aerr := s.audit(ctx, caller.OrgID, caller.AgentID, "assistant.chat", detail); aerr != nil {
			return "", history, fmt.Errorf("assistant: could not write the audit row: %w", aerr)
		}
		msgs = append(msgs, m)
		if len(m.ToolCalls) == 0 {
			return strings.TrimSpace(m.Content), msgs, nil
		}
		for _, tc := range m.ToolCalls {
			args := map[string]any{}
			if a := strings.TrimSpace(tc.Function.Arguments); a != "" {
				if err := json.Unmarshal([]byte(a), &args); err != nil {
					args = nil
				}
			}
			var text string
			refused := false
			if args == nil {
				text, refused = "those arguments are not a JSON object", true
			} else {
				text, refused = s.tools.CallTool(ctx, caller, tc.Function.Name, args)
			}
			if aerr := s.audit(ctx, caller.OrgID, caller.AgentID, "assistant.tool", map[string]any{"model": model, "tool": tc.Function.Name, "refused": refused}); aerr != nil {
				return "", history, fmt.Errorf("assistant: could not write the audit row: %w", aerr)
			}
			if len(text) > 24000 {
				text = text[:24000] + "\n[cut]"
			}
			msgs = append(msgs, Message{Role: "tool", ToolCallID: tc.ID, Name: tc.Function.Name, Content: text})
		}
	}
	return "", history, errors.New("assistant: the model kept asking for tools and never answered")
}
