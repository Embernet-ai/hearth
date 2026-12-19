package web

// Audience questions for a presentation. Anyone who can read the deck can ask, vote on a question and see the list; whoever can edit it marks
// a question answered or clears the list. They are kept with the deck in the database (internal/deckqa), bounded so a deck cannot grow them
// without end. A server built without a database keeps them in memory for as long as it runs, which is the length of a talk.

import (
	"context"
	"errors"
	"net/http"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/google/uuid"

	"github.com/Embernet-ai/hearth/internal/auth"
	"github.com/Embernet-ai/hearth/internal/deckqa"
	"github.com/Embernet-ai/hearth/internal/realtime"
)

const (
	maxQuestions    = 200
	maxQuestionText = 300
	qaKeep          = 24 * time.Hour
)

type question struct {
	ID       string    `json:"id"`
	Text     string    `json:"text"`
	Asker    string    `json:"asker"`
	Asked    time.Time `json:"asked"`
	Votes    int       `json:"votes"`
	Answered bool      `json:"answered"`
	voters   map[string]bool
}

type qaStore struct {
	mu sync.Mutex
	by map[string][]*question
}

var deckQA = &qaStore{by: map[string][]*question{}}

func (q *qaStore) prune(deck string) {
	list := q.by[deck]
	keep := list[:0]
	for _, x := range list {
		if time.Since(x.Asked) < qaKeep {
			keep = append(keep, x)
		}
	}
	q.by[deck] = keep
}

// qaBackend is where the questions of a deck are kept.
type qaBackend interface {
	list(ctx context.Context, org, doc string) ([]deckqa.Question, error)
	ask(ctx context.Context, org, doc, principal, name, text string) error
	vote(ctx context.Context, org, doc, q, principal string) error
	answer(ctx context.Context, org, doc, q string) error
	clear(ctx context.Context, org, doc string) error
}

type dbQA struct{ svc *deckqa.Service }

func (b dbQA) list(ctx context.Context, org, doc string) ([]deckqa.Question, error) {
	return b.svc.List(ctx, org, doc)
}
func (b dbQA) ask(ctx context.Context, org, doc, principal, name, text string) error {
	return b.svc.Ask(ctx, org, doc, principal, name, text)
}
func (b dbQA) vote(ctx context.Context, org, doc, q, principal string) error {
	return b.svc.Vote(ctx, org, doc, q, principal)
}
func (b dbQA) answer(ctx context.Context, org, doc, q string) error {
	return b.svc.Answer(ctx, org, doc, q)
}
func (b dbQA) clear(ctx context.Context, org, doc string) error { return b.svc.Clear(ctx, org, doc) }

type memQA struct{ st *qaStore }

func (b memQA) list(_ context.Context, _, doc string) ([]deckqa.Question, error) {
	b.st.mu.Lock()
	defer b.st.mu.Unlock()
	b.st.prune(doc)
	out := []deckqa.Question{}
	for _, x := range b.st.by[doc] {
		out = append(out, deckqa.Question{ID: x.ID, Text: x.Text, Asker: x.Asker, Asked: x.Asked, Votes: x.Votes, Answered: x.Answered})
	}
	sort.SliceStable(out, func(i, j int) bool {
		if out[i].Answered != out[j].Answered {
			return !out[i].Answered
		}
		return out[i].Votes > out[j].Votes
	})
	return out, nil
}
func (b memQA) ask(_ context.Context, _, doc, _, name, text string) error {
	b.st.mu.Lock()
	defer b.st.mu.Unlock()
	b.st.prune(doc)
	if len(b.st.by[doc]) >= maxQuestions {
		return deckqa.ErrFull
	}
	if name == "" {
		name = "Someone"
	}
	b.st.by[doc] = append(b.st.by[doc], &question{ID: uuid.NewString(), Text: text, Asker: name, Asked: time.Now().UTC(), voters: map[string]bool{}})
	return nil
}
func (b memQA) find(doc, id string) *question {
	for _, x := range b.st.by[doc] {
		if x.ID == id {
			return x
		}
	}
	return nil
}
func (b memQA) vote(_ context.Context, _, doc, q, principal string) error {
	b.st.mu.Lock()
	defer b.st.mu.Unlock()
	x := b.find(doc, q)
	if x == nil {
		return deckqa.ErrNotFound
	}
	if !x.voters[principal] {
		x.voters[principal] = true
		x.Votes++
	}
	return nil
}
func (b memQA) answer(_ context.Context, _, doc, q string) error {
	b.st.mu.Lock()
	defer b.st.mu.Unlock()
	x := b.find(doc, q)
	if x == nil {
		return deckqa.ErrNotFound
	}
	x.Answered = !x.Answered
	return nil
}
func (b memQA) clear(_ context.Context, _, doc string) error {
	b.st.mu.Lock()
	defer b.st.mu.Unlock()
	delete(b.st.by, doc)
	return nil
}

func (s *Server) qa() qaBackend {
	if s.deckqa != nil {
		return dbQA{s.deckqa}
	}
	return memQA{deckQA}
}

func (s *Server) getDeckQA(w http.ResponseWriter, r *http.Request) {
	d, can, ok := s.openDeck(w, r)
	if !ok {
		return
	}
	out, err := s.qa().list(r.Context(), auth.From(r.Context()).OrgID, d.ID)
	if err != nil {
		s.log.Error("deck questions", "error", err)
		s.writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "the questions could not be read"})
		return
	}
	s.writeJSON(w, http.StatusOK, map[string]any{"questions": out, "canManage": can})
}

func (s *Server) postDeckQA(w http.ResponseWriter, r *http.Request) {
	d, _, ok := s.openDeck(w, r)
	if !ok {
		return
	}
	id := auth.From(r.Context())
	text := strings.TrimSpace(r.FormValue("text"))
	if text == "" || len(text) > maxQuestionText {
		s.writeJSON(w, http.StatusBadRequest, map[string]string{"error": "a question is 1 to 300 characters"})
		return
	}
	if err := s.qa().ask(r.Context(), id.OrgID, d.ID, id.PrincipalID, id.DisplayName, text); err != nil {
		if errors.Is(err, deckqa.ErrFull) {
			s.writeJSON(w, http.StatusTooManyRequests, map[string]string{"error": err.Error()})
			return
		}
		s.log.Error("deck questions", "error", err)
		s.writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "the question could not be kept"})
		return
	}
	s.hub.Publish(realtime.DocTopic(d.ID), realtime.Event{Name: "qa", Data: d.ID})
	s.writeJSON(w, http.StatusOK, map[string]string{"ok": "asked"})
}

func (s *Server) postDeckQAAct(w http.ResponseWriter, r *http.Request) {
	d, can, ok := s.openDeck(w, r)
	if !ok {
		return
	}
	id := auth.From(r.Context())
	act := r.PathValue("act")
	var err error
	switch act {
	case "clear":
		if !can {
			s.writeJSON(w, http.StatusForbidden, map[string]string{"error": "only someone who can edit the presentation clears its questions"})
			return
		}
		err = s.qa().clear(r.Context(), id.OrgID, d.ID)
	case "vote":
		err = s.qa().vote(r.Context(), id.OrgID, d.ID, r.FormValue("q"), id.PrincipalID)
	case "answer":
		if !can {
			s.writeJSON(w, http.StatusForbidden, map[string]string{"error": "only someone who can edit the presentation marks a question answered"})
			return
		}
		err = s.qa().answer(r.Context(), id.OrgID, d.ID, r.FormValue("q"))
	default:
		s.writeJSON(w, http.StatusNotFound, map[string]string{"error": "no such action"})
		return
	}
	if errors.Is(err, deckqa.ErrNotFound) {
		s.writeJSON(w, http.StatusNotFound, map[string]string{"error": "no such question"})
		return
	}
	if err != nil {
		s.log.Error("deck questions", "error", err)
		s.writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "that could not be done"})
		return
	}
	s.hub.Publish(realtime.DocTopic(d.ID), realtime.Event{Name: "qa", Data: d.ID})
	s.writeJSON(w, http.StatusOK, map[string]string{"ok": act})
}
