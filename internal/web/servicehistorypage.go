package web

// Service history: a customer's work, day by day, as a page and as a PDF or CSV
// to send them. The customer is a department in the space tree, so the picker
// is the same department picker the daily reports use.

import (
	"net/http"
	"time"

	"github.com/google/uuid"

	"github.com/Embernet-ai/hearth/internal/auth"
	"github.com/Embernet-ai/hearth/internal/docs"
)

func serviceFilterFrom(r *http.Request) docs.ServiceFilter {
	q := r.URL.Query()
	f := docs.ServiceFilter{SpaceID: q.Get("space")}
	if uuid.Validate(f.SpaceID) != nil {
		f.SpaceID = ""
	}
	valid := func(v string) string {
		if _, err := time.Parse("2006-01-02", v); err != nil {
			return ""
		}
		return v
	}
	f.From, f.To = valid(q.Get("from")), valid(q.Get("to"))
	if f.From != "" && f.To != "" && f.From > f.To {
		f.From, f.To = f.To, f.From
	}
	return f
}

func (s *Server) serviceTitle(r *http.Request, id *auth.Identity, f docs.ServiceFilter) (name, sub string) {
	name = "Service history"
	if tree, err := s.plant.SpaceTree(r.Context(), id.OrgID, id.Subjects); err == nil {
		for _, sp := range tree {
			if sp.ID == f.SpaceID {
				name = sp.Name
				sub = sp.Path
			}
		}
	}
	rng := "all dates"
	switch {
	case f.From != "" && f.To != "":
		rng = f.From + " to " + f.To
	case f.From != "":
		rng = "from " + f.From
	case f.To != "":
		rng = "through " + f.To
	}
	if sub != "" {
		sub += ", " + rng
	} else {
		sub = rng
	}
	return name, sub
}

func (s *Server) loadService(w http.ResponseWriter, r *http.Request) (*auth.Identity, docs.ServiceFilter, []*docs.ServiceRecord, bool) {
	id := auth.From(r.Context())
	f := serviceFilterFrom(r)
	if f.SpaceID == "" {
		s.fail(w, r, http.StatusBadRequest, "choose a customer first")
		return nil, f, nil, false
	}
	recs, err := s.docs.ServiceHistory(r.Context(), id.OrgID, id.Subjects, f)
	if err != nil {
		s.log.ErrorContext(r.Context(), "service history export", "error", err)
		s.fail(w, r, http.StatusInternalServerError, "could not load the service history")
		return nil, f, nil, false
	}
	return id, f, recs, true
}
