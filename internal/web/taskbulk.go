package web

// The bulk bar of a task list: select many tasks and change them together. Everything is the tasks package, which calls the same service
// methods the single-task controls call as the signed-in person, so the web list and the phone app skip exactly what the page would refuse.

import (
	"encoding/json"
	"net/http"

	"github.com/Embernet-ai/hearth/internal/auth"
	"github.com/Embernet-ai/hearth/internal/docs"
	"github.com/Embernet-ai/hearth/internal/tasks"
)

// getAppTaskBulkOptions: GET /app/tasks/bulk/options, what the bar can offer: the statuses, the people, the spaces and the select custom fields.
func (s *Server) getAppTaskBulkOptions(w http.ResponseWriter, r *http.Request) {
	id := auth.From(r.Context())
	out := map[string]any{"statuses": docs.Statuses, "priorities": []map[string]any{{"value": 3, "label": "Urgent"}, {"value": 2, "label": "High"}, {"value": 1, "label": "Normal"}, {"value": 0, "label": "Low"}}}
	people := []map[string]string{}
	if !id.Contractor && !id.Guest && !id.Reviewer && s.auth != nil {
		if list, err := s.auth.People(r.Context(), id.OrgID); err == nil {
			for _, p := range list {
				if p.Status == "active" && !p.Guest && !p.Contractor {
					people = append(people, map[string]string{"id": p.PrincipalID, "name": p.DisplayName})
				}
			}
		}
	}
	out["people"] = people
	spaces := []map[string]string{}
	if s.plant != nil {
		if tree, err := s.plant.SpaceTree(r.Context(), id.OrgID, id.Subjects); err == nil {
			for _, sp := range tree {
				name := sp.Name
				if sp.Path != "" {
					name = sp.Path
				}
				spaces = append(spaces, map[string]string{"id": sp.ID, "name": name})
			}
		}
	}
	out["spaces"] = spaces
	fields := []map[string]any{}
	if defs, err := s.docs.PropertyDefsFor(r.Context(), id.OrgID, docs.KindTask); err == nil {
		for _, d := range defs {
			fields = append(fields, map[string]any{"id": d.ID, "label": d.Label, "type": d.DataType, "options": d.Options})
		}
	}
	out["fields"] = fields
	out["types"] = tasks.Types
	if s.tasks != nil {
		if tags, err := s.tasks.Tags(r.Context(), id.OrgID); err == nil {
			out["tags"] = tags
		}
	}
	s.writeJSON(w, http.StatusOK, out)
}

// postAppTaskBulk: POST /app/tasks/bulk {ids, op}. Answers what was applied, what was skipped and why, and a batch id for the undo.
func (s *Server) postAppTaskBulk(w http.ResponseWriter, r *http.Request) {
	id := auth.From(r.Context())
	if s.tasks == nil {
		s.writeJSON(w, http.StatusServiceUnavailable, map[string]string{"error": "bulk changes are not available here"})
		return
	}
	var in struct {
		IDs []string `json:"ids"`
		Op  tasks.Op `json:"op"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<20)).Decode(&in); err != nil {
		s.writeJSON(w, http.StatusBadRequest, map[string]string{"error": "malformed request"})
		return
	}
	res, err := s.tasks.Apply(r.Context(), id.OrgID, id.Subjects, in.IDs, in.Op)
	if err != nil {
		s.log.WarnContext(r.Context(), "bulk task change", "error", err)
		s.writeJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
		return
	}
	s.notify(id.OrgID, "documents")
	s.writeJSON(w, http.StatusOK, res)
}

// postAppTaskBulkUndo: POST /app/tasks/bulk/undo {batch}: the whole change put back, once.
func (s *Server) postAppTaskBulkUndo(w http.ResponseWriter, r *http.Request) {
	id := auth.From(r.Context())
	if s.tasks == nil {
		s.writeJSON(w, http.StatusServiceUnavailable, map[string]string{"error": "bulk changes are not available here"})
		return
	}
	var in struct {
		Batch string `json:"batch"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<16)).Decode(&in); err != nil {
		s.writeJSON(w, http.StatusBadRequest, map[string]string{"error": "malformed request"})
		return
	}
	res, err := s.tasks.Undo(r.Context(), id.OrgID, id.Subjects, in.Batch)
	if err != nil {
		s.writeJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
		return
	}
	s.notify(id.OrgID, "documents")
	s.writeJSON(w, http.StatusOK, res)
}

// getAppTaskMeta: GET /app/tasks/meta?id=, a task's type, planned start, estimate, tags and extra lists, for a task the person can see.
func (s *Server) getAppTaskMeta(w http.ResponseWriter, r *http.Request) {
	id := auth.From(r.Context())
	docID := r.URL.Query().Get("id")
	if s.tasks == nil {
		s.writeJSON(w, http.StatusServiceUnavailable, map[string]string{"error": "not available here"})
		return
	}
	if _, err := s.docs.Get(r.Context(), id.OrgID, id.Subjects, docID); err != nil {
		s.writeJSON(w, http.StatusNotFound, map[string]string{"error": "no such task"})
		return
	}
	ms, err := s.tasks.Of(r.Context(), id.OrgID, []string{docID})
	if err != nil || ms[docID] == nil {
		s.writeJSON(w, http.StatusNotFound, map[string]string{"error": "no such task"})
		return
	}
	s.writeJSON(w, http.StatusOK, ms[docID])
}
