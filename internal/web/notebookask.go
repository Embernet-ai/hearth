package web

// The Notebook's answers, asked from the top search bar. A question typed there is answered from the documents, files and mail
// the signed-in person may open, with the sources numbered and linked (internal/notebook). Only the person's own history is shown.
// There is no Notebook page: /notebook sends people to the search bar so no old link breaks.

import (
	"context"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/Embernet-ai/hearth/internal/auth"
	"github.com/Embernet-ai/hearth/internal/notebook"
)

// askReply is what the search bar's answer card draws.
type askReply struct {
	// On is whether a model is set up. Off is a plain sentence in the card, not an error.
	On     bool
	Answer *notebook.Answer `json:",omitempty"`
	// Error is a sentence for a person.
	Error string `json:",omitempty"`
}

// historyReply is the person's earlier questions, newest first.
type historyReply struct {
	On      bool
	History []notebook.Answer
}

// getNotebookMoved sends the old Notebook address to the search bar, with the question carried over when there was one.
func (s *Server) getNotebookMoved(w http.ResponseWriter, r *http.Request) {
	q := strings.TrimSpace(r.FormValue("question"))
	http.Redirect(w, r, "/?search="+url.QueryEscape(q), http.StatusSeeOther)
}

// getSearchAsked answers /search/asked: whether the Notebook is on, and the person's earlier questions.
func (s *Server) getSearchAsked(w http.ResponseWriter, r *http.Request) {
	if s.notebook == nil {
		s.writeJSON(w, http.StatusOK, historyReply{})
		return
	}
	id := auth.From(r.Context())
	out := historyReply{On: s.notebook.Enabled(), History: []notebook.Answer{}}
	if h, err := s.notebook.History(r.Context(), id.OrgID, id.PrincipalID, 20); err == nil && h != nil {
		out.History = h
	}
	w.Header().Set("Cache-Control", "no-store")
	s.writeJSON(w, http.StatusOK, out)
}

// postSearchAsk answers POST /search/ask with a question in the field "q".
func (s *Server) postSearchAsk(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	if s.notebook == nil {
		s.writeJSON(w, http.StatusOK, askReply{})
		return
	}
	id := auth.From(r.Context())
	q := strings.TrimSpace(r.FormValue("q"))
	rep := askReply{On: s.notebook.Enabled()}
	switch {
	case q == "":
		rep.Error = "Ask a question."
	case !rep.On:
		rep.Error = notebook.ErrOff.Error()
	default:
		// Like the assistant: a model that has gone cold can take longer to load than the request waits, so the call is not
		// cancelled with the request.
		ctx, stop := context.WithTimeout(context.WithoutCancel(r.Context()), 5*time.Minute)
		defer stop()
		ans, err := s.notebook.Ask(ctx, id.OrgID, id.PrincipalID, id.Subjects, q)
		if err != nil {
			s.log.WarnContext(r.Context(), "notebook", "error", err)
			rep.Error = err.Error()
		} else {
			rep.Answer = ans
		}
	}
	s.writeJSON(w, http.StatusOK, rep)
}
