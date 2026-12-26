package api

// People and who a task belongs to, for the managers' reads: GET /v1/people, and the assignee, creator and last editor on
// every task in a list or a read. The rules are in internal/agents (Wide, Resolve, Meta): this file only puts them on the wire.

import (
	"context"
	"net/http"
	"strconv"

	"github.com/Embernet-ai/hearth/internal/agents"
	"github.com/Embernet-ai/hearth/internal/docs"
)

// directory is the people and reporting-line reads, on this service's database.
func (s *Service) directory() *agents.Service { return agents.New(s.db, nil) }

// taskFacts returns a function that adds, to a rendered document, who it is assigned to (names and ids), who made it, and who
// changed it last. One read for the whole page of documents.
func (s *Service) taskFacts(ctx context.Context, orgID string, list []*docs.Document) func(*docs.Document, map[string]any) {
	dir := s.directory()
	ids := make([]string, 0, len(list))
	for _, d := range list {
		ids = append(ids, d.ID)
	}
	meta := dir.Meta(ctx, orgID, ids)
	var who []string
	for _, d := range list {
		mt := meta[d.ID]
		who = append(who, mt.CreatedBy, mt.UpdatedBy)
		who = append(who, mt.Assignees...)
		if d.Task != nil && d.Task.AssigneeID != nil {
			who = append(who, *d.Task.AssigneeID)
		}
	}
	names := dir.Names(ctx, orgID, who)
	return func(d *docs.Document, m map[string]any) {
		mt := meta[d.ID]
		m["created_by"], m["created_by_name"] = mt.CreatedBy, names[mt.CreatedBy]
		m["updated_by"], m["updated_by_name"] = mt.UpdatedBy, names[mt.UpdatedBy]
		if d.Task == nil {
			return
		}
		var as []map[string]string
		seen := map[string]bool{}
		add := func(id string) {
			if id != "" && !seen[id] {
				seen[id] = true
				as = append(as, map[string]string{"id": id, "name": names[id]})
			}
		}
		if d.Task.AssigneeID != nil {
			add(*d.Task.AssigneeID)
		}
		for _, id := range mt.Assignees {
			add(id)
		}
		m["assignees"] = as
		if t, ok := m["task"].(map[string]any); ok && d.Task.AssigneeID != nil {
			t["assignee_name"] = names[*d.Task.AssigneeID]
		}
	}
}

// people is GET /v1/people: name, email, id, title and manager for each person, narrowed by query, manager (id, email or name)
// or my_reports=true.
func (s *Service) people(w http.ResponseWriter, r *http.Request) {
	c := from(r)
	dir := s.directory()
	q := r.URL.Query()
	manager := ""
	if ref := q.Get("manager"); ref != "" {
		id, _, err := dir.Resolve(r.Context(), c.OrgID, ref)
		if err != nil {
			writeErr(w, http.StatusBadRequest, err.Error())
			return
		}
		manager = id
	}
	if q.Get("my_reports") == "true" {
		manager = c.PrincipalID
	}
	limit, _ := strconv.Atoi(q.Get("limit"))
	list, err := dir.PeopleList(r.Context(), c.OrgID, c.Subjects, q.Get("query"), manager, limit)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "could not list people")
		return
	}
	out := make([]map[string]any, 0, len(list))
	for _, p := range list {
		out = append(out, map[string]any{"id": p.ID, "name": p.Name, "email": p.Email, "title": p.Title,
			"manager_id": p.ManagerID, "manager": p.ManagerName, "departments": p.Departments, "manages": p.Manages})
	}
	writeJSON(w, http.StatusOK, map[string]any{"people": out})
}
