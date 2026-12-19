package web

// Audience questions for a presentation. Anyone who can read the deck can ask, vote on a question and see the list; whoever can edit it marks
// a question answered or clears the list. The questions live for as long as the server runs, which is the length of a talk, and are
// bounded so a deck cannot grow them without end.

import (
	"net/http"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/google/uuid"

	"github.com/Embernet-ai/hearth/internal/auth"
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

func (s *Server) getDeckQA(w http.ResponseWriter, r *http.Request) {
	d, can, ok := s.openDeck(w, r)
	if !ok {
		return
	}
	deckQA.mu.Lock()
	deckQA.prune(d.ID)
	out := make([]*question, len(deckQA.by[d.ID]))
	copy(out, deckQA.by[d.ID])
	deckQA.mu.Unlock()
	sort.SliceStable(out, func(i, j int) bool {
		if out[i].Answered != out[j].Answered {
			return !out[i].Answered
		}
		return out[i].Votes > out[j].Votes
	})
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
	deckQA.mu.Lock()
	deckQA.prune(d.ID)
	if len(deckQA.by[d.ID]) >= maxQuestions {
		deckQA.mu.Unlock()
		s.writeJSON(w, http.StatusTooManyRequests, map[string]string{"error": "that presentation has all the questions it can hold"})
		return
	}
	name := id.DisplayName
	if name == "" {
		name = "Someone"
	}
	deckQA.by[d.ID] = append(deckQA.by[d.ID], &question{ID: uuid.NewString(), Text: text, Asker: name, Asked: time.Now().UTC(), voters: map[string]bool{}})
	deckQA.mu.Unlock()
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
	deckQA.mu.Lock()
	defer deckQA.mu.Unlock()
	if act == "clear" {
		if !can {
			s.writeJSON(w, http.StatusForbidden, map[string]string{"error": "only someone who can edit the presentation clears its questions"})
			return
		}
		delete(deckQA.by, d.ID)
	} else {
		var q *question
		for _, x := range deckQA.by[d.ID] {
			if x.ID == r.FormValue("q") {
				q = x
			}
		}
		if q == nil {
			s.writeJSON(w, http.StatusNotFound, map[string]string{"error": "no such question"})
			return
		}
		switch act {
		case "vote":
			if !q.voters[id.PrincipalID] {
				q.voters[id.PrincipalID] = true
				q.Votes++
			}
		case "answer":
			if !can {
				s.writeJSON(w, http.StatusForbidden, map[string]string{"error": "only someone who can edit the presentation marks a question answered"})
				return
			}
			q.Answered = !q.Answered
		default:
			s.writeJSON(w, http.StatusNotFound, map[string]string{"error": "no such action"})
			return
		}
	}
	s.hub.Publish(realtime.DocTopic(d.ID), realtime.Event{Name: "qa", Data: d.ID})
	s.writeJSON(w, http.StatusOK, map[string]string{"ok": act})
}
