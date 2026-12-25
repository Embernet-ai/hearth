package web

// The right-click menus of Tasks and Files. Each menu asks the server what this person may do with the one item, and each action is the
// server's own check again: nothing here is a second way to write. Rename, move and share are the document service called as the person
// asking; assign, due date and duplicate on a task are the bulk change on one id, so a task you may not edit is refused with the reason.

import (
	"encoding/json"
	"errors"
	"net/http"
	"strings"
	"time"

	"github.com/Embernet-ai/hearth/internal/auth"
	"github.com/Embernet-ai/hearth/internal/core"
	"github.com/Embernet-ai/hearth/internal/docs"
	"github.com/Embernet-ai/hearth/internal/plant"
)

func (s *Server) menuErr(w http.ResponseWriter, code int, msg string) {
	s.writeJSON(w, code, map[string]string{"error": msg})
}

// mayDoc is whether this person holds the level on the document. No authorization service answers no.
func (s *Server) mayDoc(r *http.Request, docID string, level core.AccessLevel) bool {
	if s.az == nil {
		return false
	}
	id := auth.From(r.Context())
	return s.az.Require(r.Context(), id.Subjects, core.Ref{Type: core.EntityDocument, ID: docID}, level) == nil
}

type menuPerson struct {
	ID   string `json:"id"`
	Name string `json:"name"`
}

func (s *Server) menuPeople(r *http.Request) []menuPerson {
	out := []menuPerson{}
	list, err := s.assignable(r)
	if err != nil {
		return out
	}
	for _, p := range list {
		if !p.Automation {
			out = append(out, menuPerson{ID: p.ID, Name: p.Name})
		}
	}
	return out
}

func (s *Server) menuSpaces(r *http.Request) []menuPerson {
	out := []menuPerson{}
	if s.plant == nil {
		return out
	}
	id := auth.From(r.Context())
	tree, err := s.plant.SpaceTree(r.Context(), id.OrgID, id.Subjects)
	if err != nil {
		return out
	}
	for _, sp := range tree {
		name := sp.Name
		if sp.Path != "" {
			name = sp.Path
		}
		out = append(out, menuPerson{ID: sp.ID, Name: name})
	}
	return out
}

// getAppFileMenu: GET /files/menu/{id}. What the Files right-click menu may offer for one file, and what its panels need.
func (s *Server) getAppFileMenu(w http.ResponseWriter, r *http.Request) {
	id := auth.From(r.Context())
	d, err := s.docs.Get(r.Context(), id.OrgID, id.Subjects, r.PathValue("id"))
	if err != nil {
		s.menuErr(w, http.StatusNotFound, "no such file")
		return
	}
	row := fileRow(d)
	canEdit := s.mayDoc(r, d.ID, core.AccessEdit)
	canShare := false
	if ok, err := s.docs.MayAssign(r.Context(), id.OrgID, id.Subjects, d.ID); err == nil {
		canShare = ok
	}
	pdf := ""
	switch d.Kind {
	case docs.KindDoc:
		pdf = "/documents/" + d.ID + "/export/pdf"
	case docs.KindSheet:
		pdf = "/sheets/" + d.ID + "/export/pdf"
	case docs.KindDeck:
		pdf = "/slides/" + d.ID + "/export/pdf"
	case docs.KindPDF:
		pdf = "/pdf/" + d.ID
	}
	type guest struct {
		ID      string `json:"id"`
		Name    string `json:"name"`
		Level   string `json:"level"`
		Expires string `json:"expires,omitempty"`
	}
	guests := []guest{}
	if canShare {
		if list, err := s.docs.Guests(r.Context(), id.OrgID, d.ID); err == nil {
			for _, g := range list {
				x := guest{ID: g.PersonID, Name: g.Name, Level: g.Level}
				if g.ExpiresAt != nil {
					x.Expires = g.ExpiresAt.Format("2006-01-02")
				}
				guests = append(guests, x)
			}
		}
	}
	out := map[string]any{
		"id": d.ID, "title": row.Title, "kind": d.Kind, "href": row.Href, "history": "/documents/" + d.ID + "/history", "pdf": pdf,
		"rename": canEdit, "move": canEdit, "share": canShare, "guests": guests,
		"space": "", "people": []menuPerson{}, "spaces": []menuPerson{},
	}
	if d.SpaceID != nil {
		out["space"] = *d.SpaceID
	}
	if canShare {
		out["people"] = s.menuPeople(r)
	}
	if canEdit {
		out["spaces"] = s.menuSpaces(r)
	}
	s.writeJSON(w, http.StatusOK, out)
}

// postAppFileRename: POST /files/menu/{id}/rename {title}.
func (s *Server) postAppFileRename(w http.ResponseWriter, r *http.Request) {
	id := auth.From(r.Context())
	var in struct {
		Title string `json:"title"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 4096)).Decode(&in); err != nil {
		s.menuErr(w, http.StatusBadRequest, "malformed request")
		return
	}
	t := strings.TrimSpace(in.Title)
	if t == "" || len([]rune(t)) > 300 {
		s.menuErr(w, http.StatusBadRequest, "give it a name of up to 300 characters")
		return
	}
	if _, err := s.docs.Update(r.Context(), id.OrgID, id.Subjects, r.PathValue("id"), docs.UpdateParams{Title: &t}); err != nil {
		switch {
		case errors.Is(err, docs.ErrNotFound):
			s.menuErr(w, http.StatusNotFound, "no such file")
		case errors.Is(err, docs.ErrLocked):
			s.menuErr(w, http.StatusConflict, err.Error())
		case errors.Is(err, docs.ErrConflict):
			s.menuErr(w, http.StatusConflict, "someone else saved it just now, try again")
		default:
			s.menuErr(w, http.StatusForbidden, "you can read this file but not rename it")
		}
		return
	}
	s.notify(id.OrgID, "documents")
	s.writeJSON(w, http.StatusOK, map[string]string{"title": t})
}

// postAppFileMove: POST /files/menu/{id}/move {space}. An empty space takes it out of every folder.
func (s *Server) postAppFileMove(w http.ResponseWriter, r *http.Request) {
	id := auth.From(r.Context())
	var in struct {
		Space string `json:"space"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 4096)).Decode(&in); err != nil {
		s.menuErr(w, http.StatusBadRequest, "malformed request")
		return
	}
	var space *string
	if v := strings.TrimSpace(in.Space); v != "" {
		space = &v
	}
	if s.plant == nil {
		s.menuErr(w, http.StatusServiceUnavailable, "folders are not available here")
		return
	}
	if err := s.plant.MoveDocument(r.Context(), id.OrgID, id.Subjects, r.PathValue("id"), space); err != nil {
		switch {
		case errors.Is(err, plant.ErrNotFound):
			s.menuErr(w, http.StatusNotFound, "no such file or folder")
		default:
			s.menuErr(w, http.StatusForbidden, "you cannot file it there")
		}
		return
	}
	s.notify(id.OrgID, "documents")
	s.writeJSON(w, http.StatusOK, map[string]string{"space": in.Space})
}

// postAppFileShare: POST /files/menu/{id}/share {person, level, expires}; DELETE-like removal is POST /files/menu/{id}/unshare {person}.
func (s *Server) postAppFileShare(w http.ResponseWriter, r *http.Request) {
	id := auth.From(r.Context())
	var in struct {
		Person  string `json:"person"`
		Level   string `json:"level"`
		Expires string `json:"expires"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 4096)).Decode(&in); err != nil {
		s.menuErr(w, http.StatusBadRequest, "malformed request")
		return
	}
	var expires *time.Time
	if day := strings.TrimSpace(in.Expires); day != "" {
		loc, lerr := time.LoadLocation(accessZone)
		if lerr != nil {
			loc = time.UTC
		}
		d, perr := time.ParseInLocation("2006-01-02", day, loc)
		if perr != nil {
			s.menuErr(w, http.StatusBadRequest, "that last day is not a date")
			return
		}
		end := d.AddDate(0, 0, 1).Add(-time.Second)
		expires = &end
	}
	docID := r.PathValue("id")
	if d, derr := s.docs.Get(r.Context(), id.OrgID, id.Subjects, docID); derr == nil && s.dlpCheck(w, r, id, d, "share") {
		return
	}
	if err := s.docs.ShareWithUntil(r.Context(), id.OrgID, id.Subjects, docID, in.Person, core.AccessLevel(in.Level), expires); err != nil {
		s.menuShareErr(w, err)
		return
	}
	s.notify(id.OrgID, "documents")
	s.writeJSON(w, http.StatusOK, map[string]string{"person": in.Person})
}

func (s *Server) postAppFileUnshare(w http.ResponseWriter, r *http.Request) {
	id := auth.From(r.Context())
	var in struct {
		Person string `json:"person"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 4096)).Decode(&in); err != nil {
		s.menuErr(w, http.StatusBadRequest, "malformed request")
		return
	}
	if err := s.docs.UnshareGuest(r.Context(), id.OrgID, id.Subjects, r.PathValue("id"), in.Person); err != nil {
		s.menuShareErr(w, err)
		return
	}
	s.notify(id.OrgID, "documents")
	s.writeJSON(w, http.StatusOK, map[string]string{"person": in.Person})
}

func (s *Server) menuShareErr(w http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, docs.ErrNotAllowed):
		s.menuErr(w, http.StatusForbidden, "only its owner, a manager of its folder, or an admin can change who it is shared with")
	case errors.Is(err, docs.ErrField):
		s.menuErr(w, http.StatusBadRequest, strings.TrimPrefix(err.Error(), "docs: "))
	case errors.Is(err, docs.ErrNotFound):
		s.menuErr(w, http.StatusNotFound, "no such file or person")
	default:
		s.log.Error("menu share", "error", err)
		s.menuErr(w, http.StatusInternalServerError, "could not change who it is shared with")
	}
}

// getAppTaskMenu: GET /app/tasks/{id}/menu. What the Tasks right-click menu needs for one task: who it is assigned to, its due date, the
// department it is in, and the people and departments to offer. The changes themselves go to /app/tasks/bulk with this one id.
func (s *Server) getAppTaskMenu(w http.ResponseWriter, r *http.Request) {
	id := auth.From(r.Context())
	d, err := s.docs.Get(r.Context(), id.OrgID, id.Subjects, r.PathValue("id"))
	if err != nil || d.Task == nil {
		s.menuErr(w, http.StatusNotFound, "no such task")
		return
	}
	assignees, _ := s.docs.Assignees(r.Context(), d.ID)
	if assignees == nil {
		assignees = []string{}
	}
	due := ""
	if d.Task.DueAt != nil {
		due = d.Task.DueAt.Format("2006-01-02")
	}
	canEdit := s.mayDoc(r, d.ID, core.AccessEdit)
	canAssign := false
	if ok, err := s.docs.MayAssign(r.Context(), id.OrgID, id.Subjects, d.ID); err == nil {
		canAssign = ok
	}
	space, spaceName := "", ""
	spaces := s.menuSpaces(r)
	if d.SpaceID != nil {
		space = *d.SpaceID
		for _, sp := range spaces {
			if sp.ID == space {
				spaceName = sp.Name
			}
		}
	}
	out := map[string]any{
		"id": d.ID, "title": d.Title, "assignees": assignees, "due": due, "space": space, "spaceName": spaceName,
		"edit": canEdit, "assign": canAssign, "me": id.PrincipalID,
		"people": []menuPerson{}, "spaces": []menuPerson{},
	}
	if canAssign {
		out["people"] = s.menuPeople(r)
	}
	if canEdit {
		out["spaces"] = spaces
	}
	s.writeJSON(w, http.StatusOK, out)
}

func (s *Server) registerMenuRoutes(authed interface {
	HandleFunc(string, func(http.ResponseWriter, *http.Request))
}) {
	authed.HandleFunc("GET /files/menu/{id}", s.getAppFileMenu)
	authed.HandleFunc("POST /files/menu/{id}/rename", s.postAppFileRename)
	authed.HandleFunc("POST /files/menu/{id}/move", s.postAppFileMove)
	authed.HandleFunc("POST /files/menu/{id}/share", s.postAppFileShare)
	authed.HandleFunc("POST /files/menu/{id}/unshare", s.postAppFileUnshare)
	authed.HandleFunc("GET /app/tasks/{id}/menu", s.getAppTaskMenu)
	authed.HandleFunc("GET /chat/api/messages/{id}/event", s.getChatEvent)
	authed.HandleFunc("POST /chat/api/messages/{id}/event", s.postChatEvent)
}
