package web

// The assistant on screen. A person asks a question and the assistant answers with Hearth's own tools as that person, from a
// model the customer runs (internal/assistant). An admin sees where the model is and tests it. The conversation lives in the
// page, not on the server: each turn carries the user and assistant text before it and nothing else, so a form cannot slip in a
// system line or a tool answer.

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"
	"time"

	"github.com/Embernet-ai/hearth/internal/agents"
	"github.com/Embernet-ai/hearth/internal/assistant"
	"github.com/Embernet-ai/hearth/internal/auth"
)

// AIPage is the data of the assistant pages.
type AIPage struct {
	On       bool
	Admin    bool
	Endpoint string
	Model    string
	KeySet   bool
	Turns    []AITurn
	History  string
	Question string
	Error    string
	Test     *AITest
}

// AITurn is one line of the conversation.
type AITurn struct {
	Role string
	Text string
}

// AITest is what the admin's Test button found.
type AITest struct {
	OK      bool
	Model   string
	Models  []string
	Reply   string
	Latency string
	Error   string
}

const (
	aiMaxTurns = 24
	aiMaxText  = 8000
)

func (s *Server) aiOn(w http.ResponseWriter, r *http.Request) bool {
	if s.ai == nil {
		s.fail(w, r, http.StatusNotFound, "this deployment does not have the assistant")
		return false
	}
	return true
}

func (s *Server) aiBase(r *http.Request) AIPage {
	id := auth.From(r.Context())
	cfg := s.ai.Client().Config()
	return AIPage{On: s.ai.Enabled(), Admin: s.ws != nil && s.ws.IsAdmin(r.Context(), id.OrgID, id.PrincipalID),
		Endpoint: cfg.BaseURL, Model: cfg.Model, KeySet: s.aiKeySet}
}

type aiHist struct {
	R string `json:"r"`
	T string `json:"t"`
}

// aiTurns reads the conversation back from the page: user and assistant text only, bounded.
func aiTurns(raw string) []AITurn {
	var in []aiHist
	if strings.TrimSpace(raw) == "" || json.Unmarshal([]byte(raw), &in) != nil {
		return nil
	}
	var out []AITurn
	for _, h := range in {
		if (h.R != "user" && h.R != "assistant") || strings.TrimSpace(h.T) == "" {
			continue
		}
		t := h.T
		if len(t) > aiMaxText {
			t = t[:aiMaxText]
		}
		out = append(out, AITurn{Role: h.R, Text: t})
	}
	if len(out) > aiMaxTurns {
		out = out[len(out)-aiMaxTurns:]
	}
	return out
}

func aiHistory(ts []AITurn) string {
	h := make([]aiHist, 0, len(ts))
	for _, t := range ts {
		h = append(h, aiHist{R: t.Role, T: t.Text})
	}
	b, _ := json.Marshal(h)
	return string(b)
}

func (s *Server) getAssistant(w http.ResponseWriter, r *http.Request) {
	if !s.aiOn(w, r) {
		return
	}
	pg := s.aiBase(r)
	pg.History = "[]"
	s.render(w, r, "assistant", page{Title: "Assistant", AI: &pg})
}

func (s *Server) postAssistant(w http.ResponseWriter, r *http.Request) {
	if !s.aiOn(w, r) {
		return
	}
	id := auth.From(r.Context())
	pg := s.aiBase(r)
	pg.Turns = aiTurns(r.FormValue("history"))
	q := strings.TrimSpace(r.FormValue("question"))
	if len(q) > aiMaxText {
		q = q[:aiMaxText]
	}
	if q == "" {
		pg.Error = "Ask a question."
	} else if !pg.On {
		pg.Question, pg.Error = q, assistant.ErrOff.Error()
	} else {
		var hist []assistant.Message
		for _, t := range pg.Turns {
			hist = append(hist, assistant.Message{Role: t.Role, Content: t.Text})
		}
		caller := &agents.Caller{OrgID: id.OrgID, AgentID: id.PrincipalID, AgentName: id.DisplayName, Person: true,
			Scopes:   []string{agents.ScopeRead, agents.ScopeSuggest, agents.ScopeWrite},
			Subjects: id.Subjects}
		ctx, stop := aiCallContext(r)
		defer stop()
		reply, _, err := s.ai.Ask(ctx, caller, hist, q)
		if err != nil {
			s.log.WarnContext(r.Context(), "assistant", "error", err)
			pg.Question, pg.Error = q, err.Error()
		} else {
			pg.Turns = append(pg.Turns, AITurn{Role: "user", Text: q}, AITurn{Role: "assistant", Text: reply})
		}
	}
	pg.History = aiHistory(pg.Turns)
	s.render(w, r, "assistant", page{Title: "Assistant", AI: &pg})
}

func (s *Server) aiAdmin(w http.ResponseWriter, r *http.Request) (AIPage, bool) {
	if !s.aiOn(w, r) {
		return AIPage{}, false
	}
	pg := s.aiBase(r)
	if !pg.Admin {
		s.fail(w, r, http.StatusForbidden, "only an admin does that")
		return pg, false
	}
	return pg, true
}

func (s *Server) getAssistantSettings(w http.ResponseWriter, r *http.Request) {
	pg, ok := s.aiAdmin(w, r)
	if !ok {
		return
	}
	s.render(w, r, "assistantsettings", page{Title: "Assistant settings", AI: &pg})
}

// aiCallContext is the context for one call to the model. It keeps the request's values but not its cancellation: a model that has
// gone cold takes longer to load onto the GPU than the proxy in front of Hearth waits for an answer, and when the proxy hung up, the
// cancelled request told the model server to drop the load, so the next try started from nothing and never got there (found 2026-12-17
// proving the Hearth with Private AI card). Now the load finishes after the page gives up, and the next try finds the model warm.
func aiCallContext(r *http.Request) (context.Context, context.CancelFunc) {
	return context.WithTimeout(context.WithoutCancel(r.Context()), 5*time.Minute)
}

// postAssistantTest lists the models and asks the configured one a short question, and draws what happened on the page.
func (s *Server) postAssistantTest(w http.ResponseWriter, r *http.Request) {
	pg, ok := s.aiAdmin(w, r)
	if !ok {
		return
	}
	t := &AITest{Model: pg.Model}
	if !pg.On {
		t.Error = assistant.ErrOff.Error()
	} else {
		ctx, stop := aiCallContext(r)
		defer stop()
		res, err := s.ai.Client().Test(ctx)
		t.Models = res.Models
		if err != nil {
			t.Error = err.Error()
		} else {
			t.OK, t.Reply, t.Latency = true, res.Reply, res.Latency.Round(time.Millisecond).String()
		}
	}
	id := auth.From(r.Context())
	if s.aiAudit != nil {
		_ = s.aiAudit(r.Context(), id.OrgID, id.PrincipalID, "assistant.test", map[string]any{"model": pg.Model, "ok": t.OK})
	}
	pg.Test = t
	s.render(w, r, "assistantsettings", page{Title: "Assistant settings", AI: &pg})
}
