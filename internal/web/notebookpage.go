package web

// The Notebook on screen: a question answered from the documents and files the signed-in person may open, with the sources
// numbered and linked (internal/notebook). Only the person's own history is shown.

import (
	"context"
	"net/http"
	"strings"
	"time"

	"github.com/Embernet-ai/hearth/internal/auth"
	"github.com/Embernet-ai/hearth/internal/notebook"
)

// NotebookPage is the data of the Notebook page.
type NotebookPage struct {
	On       bool
	Question string
	Error    string
	Answer   *notebook.Answer
	History  []notebook.Answer
}

func (s *Server) notebookOn(w http.ResponseWriter, r *http.Request) bool {
	if s.notebook == nil {
		s.fail(w, r, http.StatusNotFound, "this deployment does not have the Notebook")
		return false
	}
	return true
}

func (s *Server) notebookBase(r *http.Request) *NotebookPage {
	id := auth.From(r.Context())
	pg := &NotebookPage{On: s.notebook.Enabled()}
	if h, err := s.notebook.History(r.Context(), id.OrgID, id.PrincipalID, 20); err == nil {
		pg.History = h
	}
	return pg
}

func (s *Server) getNotebook(w http.ResponseWriter, r *http.Request) {
	if !s.notebookOn(w, r) {
		return
	}
	s.render(w, r, "notebook", page{Title: "Notebook", Notebook: s.notebookBase(r)})
}

func (s *Server) postNotebook(w http.ResponseWriter, r *http.Request) {
	if !s.notebookOn(w, r) {
		return
	}
	id := auth.From(r.Context())
	q := strings.TrimSpace(r.FormValue("question"))
	pg := &NotebookPage{On: s.notebook.Enabled(), Question: q}
	switch {
	case q == "":
		pg.Error = "Ask a question."
	case !pg.On:
		pg.Error = notebook.ErrOff.Error()
	default:
		// Like the assistant: a model that has gone cold can take longer to load than the page waits, so the call is not cancelled with the request.
		ctx, stop := context.WithTimeout(context.WithoutCancel(r.Context()), 5*time.Minute)
		defer stop()
		ans, err := s.notebook.Ask(ctx, id.OrgID, id.PrincipalID, id.Subjects, q)
		if err != nil {
			s.log.WarnContext(r.Context(), "notebook", "error", err)
			pg.Error = err.Error()
		} else {
			pg.Answer, pg.Question = ans, ""
		}
	}
	if h, err := s.notebook.History(r.Context(), id.OrgID, id.PrincipalID, 20); err == nil {
		pg.History = h
		if pg.Answer != nil && len(h) > 0 && h[0].ID == pg.Answer.ID {
			pg.History = h[1:] // the answer on screen is the newest; the list below is the ones before it
		}
	}
	s.render(w, r, "notebook", page{Title: "Notebook", Notebook: pg})
}
