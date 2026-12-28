package web

import (
	"encoding/json"
	"errors"
	"net/http"

	"github.com/Embernet-ai/hearth/internal/auth"
	"github.com/Embernet-ai/hearth/internal/forms"
	"github.com/Embernet-ai/hearth/internal/remotearchive"
)

// The phone's Forms: the live forms of the Forms area, listed, opened and answered, so an inspection or a survey that is more than a checklist is
// done standing at the machine. The forms app keeps the forms and the answers, as it does for the web; these routes only list what is live,
// hand over a form's questions, and record one finished set of answers. Staff only, like the directory.

func (s *Server) appFormsGate(w http.ResponseWriter, r *http.Request) (*auth.Identity, bool) {
	id := auth.From(r.Context())
	if id.Contractor || id.Guest || id.Reviewer {
		s.writeJSON(w, http.StatusForbidden, map[string]string{"error": "forms are for staff"})
		return nil, false
	}
	if !s.forms.Enabled() {
		s.writeJSON(w, http.StatusNotFound, map[string]string{"error": "Forms is not set up on this installation"})
		return nil, false
	}
	return id, true
}

// getAppForms: GET /app/forms, the forms that are taking answers, newest first as the forms app lists them.
func (s *Server) getAppForms(w http.ResponseWriter, r *http.Request) {
	id, ok := s.appFormsGate(w, r)
	if !ok {
		return
	}
	ctx, cancel := s.areaCtx(r)
	defer cancel()
	list, err := s.forms.Forms(ctx)
	if err != nil {
		s.log.ErrorContext(r.Context(), "app forms list", "error", err)
		s.writeJSON(w, http.StatusBadGateway, map[string]string{"error": areaErr(err)})
		return
	}
	hidden := map[string]bool{}
	if s.remote != nil {
		hidden = s.remote.Hidden(ctx, id.OrgID, remotearchive.KindForm)
	}
	out := make([]map[string]any, 0, len(list))
	for _, f := range list {
		if !f.Takes() || hidden[f.ID] {
			continue
		}
		out = append(out, map[string]any{"id": f.ID, "name": f.Name, "questions": len(f.Questions), "updated": f.Updated})
	}
	s.writeJSON(w, http.StatusOK, map[string]any{"forms": out})
}

// getAppForm: GET /app/forms/{id}, one live form with its questions and the jumps its answers make.
func (s *Server) getAppForm(w http.ResponseWriter, r *http.Request) {
	id, ok := s.appFormsGate(w, r)
	if !ok {
		return
	}
	f, ok := s.liveForm(w, r, id)
	if !ok {
		return
	}
	qs := make([]map[string]any, 0, len(f.Questions))
	for _, q := range f.Questions {
		m := map[string]any{"id": q.ID, "type": q.Type, "headline": q.Headline, "required": q.Required}
		if len(q.Choices) > 0 {
			m["choices"] = q.Choices
		}
		if len(q.Skips) > 0 {
			m["skips"] = q.Skips
		}
		qs = append(qs, m)
	}
	s.writeJSON(w, http.StatusOK, map[string]any{"id": f.ID, "name": f.Name, "questions": qs})
}

func (s *Server) liveForm(w http.ResponseWriter, r *http.Request, id *auth.Identity) (*forms.Form, bool) {
	ctx, cancel := s.areaCtx(r)
	defer cancel()
	f, err := s.forms.Get(ctx, r.PathValue("id"))
	switch {
	case errors.Is(err, forms.ErrNotFound):
		s.writeJSON(w, http.StatusNotFound, map[string]string{"error": "no such form"})
		return nil, false
	case err != nil:
		s.log.ErrorContext(r.Context(), "app form read", "error", err)
		s.writeJSON(w, http.StatusBadGateway, map[string]string{"error": areaErr(err)})
		return nil, false
	}
	if s.remote != nil && s.remote.Hidden(ctx, id.OrgID, remotearchive.KindForm)[f.ID] {
		s.writeJSON(w, http.StatusNotFound, map[string]string{"error": "no such form"})
		return nil, false
	}
	if !f.Takes() {
		s.writeJSON(w, http.StatusConflict, map[string]string{"error": "that form is not taking answers"})
		return nil, false
	}
	return f, true
}

// postAppFormAnswer: POST /app/forms/{id}/responses {answers: {questionId: value}}, one finished set of answers. A required question left empty or an
// answer the question does not offer is a 400 that says which.
func (s *Server) postAppFormAnswer(w http.ResponseWriter, r *http.Request) {
	id, ok := s.appFormsGate(w, r)
	if !ok {
		return
	}
	var in struct {
		Answers map[string]any `json:"answers"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 256<<10)).Decode(&in); err != nil {
		s.writeJSON(w, http.StatusBadRequest, map[string]string{"error": "malformed"})
		return
	}
	f, ok := s.liveForm(w, r, id)
	if !ok {
		return
	}
	data, score, err := f.Check(in.Answers)
	if err != nil {
		s.writeJSON(w, http.StatusBadRequest, map[string]string{"error": areaErr(err)})
		return
	}
	ctx, cancel := s.areaCtx(r)
	defer cancel()
	if err := s.forms.Submit(ctx, f.ID, data, score); err != nil {
		s.log.ErrorContext(r.Context(), "app form submit", "error", err)
		s.writeJSON(w, http.StatusBadGateway, map[string]string{"error": "could not send your answers"})
		return
	}
	s.writeJSON(w, http.StatusCreated, map[string]bool{"ok": true})
}
