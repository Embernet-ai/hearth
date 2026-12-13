package assistant_test

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"

	"github.com/Embernet-ai/hearth/internal/agents"
	"github.com/Embernet-ai/hearth/internal/assistant"
)

type box struct {
	mu    sync.Mutex
	calls []string
	who   []string
}

func (b *box) Tools(c *agents.Caller) []agents.Tool {
	return []agents.Tool{{Name: "find_task", Description: "find a task", InputSchema: map[string]any{"type": "object", "properties": map[string]any{"q": map[string]any{"type": "string"}}}}}
}
func (b *box) CallTool(_ context.Context, c *agents.Caller, name string, args map[string]any) (string, bool) {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.calls = append(b.calls, name+":"+args["q"].(string))
	b.who = append(b.who, c.AgentID)
	return "task 42: pour the slab", false
}

type rows struct {
	mu sync.Mutex
	a  []string
}

func (r *rows) write(_ context.Context, org, actor, action string, d map[string]any) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.a = append(r.a, org+"/"+actor+"/"+action+"/"+d["model"].(string))
	return nil
}

// The loop is checked against a server that speaks the OpenAI protocol and scripts the model's turns, because a small real
// model cannot be made to ask for a tool on cue. What the real model does is in TestTheClientAgainstARealModel.
func TestTheAssistantRunsToolsAsThePersonAndAuditsEveryCall(t *testing.T) {
	step := 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var req struct {
			Messages []assistant.Message `json:"messages"`
			Tools    []any               `json:"tools"`
		}
		_ = json.NewDecoder(r.Body).Decode(&req)
		step++
		w.Header().Set("Content-Type", "application/json")
		if step == 1 {
			if len(req.Tools) != 1 || req.Messages[0].Role != "system" {
				t.Errorf("first call: tools %d, first role %q", len(req.Tools), req.Messages[0].Role)
			}
			_, _ = w.Write([]byte(`{"choices":[{"message":{"role":"assistant","content":"","tool_calls":[{"id":"c1","type":"function","function":{"name":"find_task","arguments":"{\"q\":\"slab\"}"}}]}}],"usage":{"prompt_tokens":10,"completion_tokens":3}}`))
			return
		}
		last := req.Messages[len(req.Messages)-1]
		if last.Role != "tool" || !strings.Contains(last.Content, "pour the slab") || last.ToolCallID != "c1" {
			t.Errorf("second call did not carry the tool answer: %+v", last)
		}
		_, _ = w.Write([]byte(`{"choices":[{"message":{"role":"assistant","content":"Task 42 is to pour the slab."}}]}`))
	}))
	defer srv.Close()

	tb, au := &box{}, &rows{}
	svc, err := assistant.NewService(assistant.New(assistant.Config{BaseURL: srv.URL + "/v1", Model: "llama-test"}), tb, au.write)
	if err != nil {
		t.Fatal(err)
	}
	me := &agents.Caller{OrgID: "org1", AgentID: "sam", Person: true}
	reply, hist, err := svc.Ask(context.Background(), me, nil, "what is the slab task?")
	if err != nil || reply != "Task 42 is to pour the slab." {
		t.Fatalf("ask: %q %v", reply, err)
	}
	if len(tb.calls) != 1 || tb.calls[0] != "find_task:slab" || tb.who[0] != "sam" {
		t.Fatalf("the tool ran %v as %v", tb.calls, tb.who)
	}
	want := []string{"org1/sam/assistant.chat/llama-test", "org1/sam/assistant.tool/llama-test", "org1/sam/assistant.chat/llama-test"}
	if strings.Join(au.a, ",") != strings.Join(want, ",") {
		t.Fatalf("audit rows %v, want %v", au.a, want)
	}
	if hist[0].Role != "system" || hist[len(hist)-1].Content != reply {
		t.Fatalf("the conversation kept is wrong: %+v", hist)
	}
}

func TestAnOffAssistantSaysSoAndNeedsAnAuditSink(t *testing.T) {
	svc, err := assistant.NewService(assistant.New(assistant.Config{}), &box{}, (&rows{}).write)
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err := svc.Ask(context.Background(), &agents.Caller{}, nil, "hi"); err != assistant.ErrOff {
		t.Fatalf("off assistant: %v", err)
	}
	if _, err := assistant.NewService(assistant.New(assistant.Config{}), &box{}, nil); err == nil {
		t.Fatal("an assistant with no audit sink was built")
	}
}

func TestAModelThatNeverStopsAskingForToolsIsStopped(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var req struct {
			Tools []any `json:"tools"`
		}
		_ = json.NewDecoder(r.Body).Decode(&req)
		if len(req.Tools) == 0 { // the last round offers none
			_, _ = w.Write([]byte(`{"choices":[{"message":{"role":"assistant","content":"I give up."}}]}`))
			return
		}
		_, _ = w.Write([]byte(`{"choices":[{"message":{"role":"assistant","tool_calls":[{"id":"c","type":"function","function":{"name":"find_task","arguments":"{\"q\":\"x\"}"}}]}}]}`))
	}))
	defer srv.Close()
	svc, _ := assistant.NewService(assistant.New(assistant.Config{BaseURL: srv.URL, Model: "m"}), &box{}, (&rows{}).write)
	svc.MaxRounds = 2
	reply, _, err := svc.Ask(context.Background(), &agents.Caller{OrgID: "o", AgentID: "p"}, nil, "loop")
	if err != nil || reply != "I give up." {
		t.Fatalf("bounded loop: %q %v", reply, err)
	}
}
