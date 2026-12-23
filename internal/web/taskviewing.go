package web

// Whose tasks the task list shows.
//
// Everybody opens on the tasks assigned to them, and only those: Me never takes in what a person created and handed on. Who
// else they may see is decided in the query (core.TaskScopeOK), so nothing here is what keeps a list to what a person may
// read. A picker beside the title switches to a colleague or to Everyone, and the choice rides in the address (an assignee
// filter, or who=all), so a link carries it.

import (
	"net/http"

	"github.com/Embernet-ai/hearth/internal/auth"
	"github.com/Embernet-ai/hearth/internal/docs"
)

// TaskViewingOption is one entry of the "Viewing" picker.
type TaskViewingOption struct {
	Label string
	Href  string
	On    bool
}

// TaskViewing is the picker an admin sees on the task list: whose tasks are showing, and a link to each other choice.
type TaskViewing struct {
	// Label is what the button says: Me, Everyone, a name, or Custom for a filter the picker did not make.
	Label   string
	Options []TaskViewingOption
}

// withoutAssignee drops every assignee filter from a copy of the query.
func withoutAssignee(q docs.Query) docs.Query {
	out := q
	out.Filters = nil
	for _, f := range q.Filters {
		if f.Field.Column == "assignee" && !f.Field.IsProperty() {
			continue
		}
		out.Filters = append(out.Filters, f)
	}
	return out
}

func hasAssignee(q docs.Query) bool {
	return len(withoutAssignee(q).Filters) != len(q.Filters)
}

func viewingAs(q docs.Query, who string) docs.Query {
	out := withoutAssignee(q)
	out.Offset = 0
	out.Everyone = false
	out.TaskAssignee = ""
	if who == "" {
		out.Everyone = true
		return out
	}
	if q.Kind == "" {
		// A list of every kind: only its tasks are narrowed, by person.
		out.TaskAssignee = who
		return out
	}
	out.Filters = append(out.Filters, docs.Filter{Field: docs.Col("assignee"), Op: docs.OpIs, Values: []string{who}})
	return out
}

// taskViewing defaults everybody's task list to the tasks assigned to them, and builds the picker. Me is assigned to me and
// nothing else: what a person created and handed on is not mixed in. Seeing somebody else, a department or Everyone is a
// choice made in the picker or the filter, and the query still decides what each person may see. It returns nil for every
// list that is not the task list, and leaves the request untouched then.
func (s *Server) taskViewing(r *http.Request, id *auth.Identity, req *listRequest) *TaskViewing {
	allKinds := req.query.Kind == ""
	if (req.query.Kind != docs.KindTask && !allKinds) || id == nil {
		return nil
	}
	me := id.PrincipalID
	if allKinds {
		if !req.query.Everyone && req.query.TaskAssignee == "" {
			req.query.TaskAssignee = me
		}
	} else if !req.query.Everyone && !hasAssignee(req.query) {
		req.query.Filters = append(append([]docs.Filter{}, req.query.Filters...),
			docs.Filter{Field: docs.Col("assignee"), Op: docs.OpIs, Values: []string{me}})
	}

	selected, label := "", "Custom"
	switch {
	case req.query.Everyone:
		selected, label = "", "Everyone"
	case allKinds:
		selected = req.query.TaskAssignee
		if selected == me {
			label = "Me"
		}
	default:
		for _, f := range req.query.Filters {
			if f.Field.Column == "assignee" && f.Op == docs.OpIs && len(f.Values) == 1 {
				selected = f.Values[0]
				break
			}
		}
		if selected == me {
			label = "Me"
		}
	}

	people, err := s.docs.Assignable(r.Context(), id.OrgID)
	if err != nil {
		s.log.ErrorContext(r.Context(), "load assignable", "error", err)
	}
	v := &TaskViewing{Label: label}
	href := func(who string) string {
		return listURL(req.base, viewingAs(req.query, who), req.viewKind)
	}
	v.Options = append(v.Options,
		TaskViewingOption{Label: "Me", Href: href(me), On: selected == me && !req.query.Everyone},
		TaskViewingOption{Label: "Everyone", Href: href(""), On: req.query.Everyone})
	for _, p := range s.onlyReachable(r, people) {
		if p.ID == me || p.Automation {
			continue
		}
		on := !req.query.Everyone && selected == p.ID
		if on {
			v.Label = p.Name
		}
		v.Options = append(v.Options, TaskViewingOption{Label: p.Name, Href: href(p.ID), On: on})
	}
	return v
}
