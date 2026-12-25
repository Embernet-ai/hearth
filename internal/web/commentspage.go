package web

// Comments on a place in a document, a slide or a cell (internal/comments). JSON for the editors; the access check is the document's.

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"time"

	"github.com/Embernet-ai/hearth/internal/auth"
	"github.com/Embernet-ai/hearth/internal/comments"
	"github.com/Embernet-ai/hearth/internal/core"
	"github.com/Embernet-ai/hearth/internal/notify"
)

func (s *Server) commentsErr(w http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, comments.ErrNotFound):
		s.writeJSON(w, http.StatusNotFound, map[string]string{"error": "no such comment"})
	case errors.Is(err, comments.ErrBad):
		s.writeJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
	default:
		if errors.Is(err, comments.ErrForbidden) {
			s.writeJSON(w, http.StatusForbidden, map[string]string{"error": err.Error()})
			return
		}
		s.log.Error("comments", "error", err)
		s.writeJSON(w, http.StatusForbidden, map[string]string{"error": "you may not comment on this"})
	}
}

func (s *Server) commentsList(w http.ResponseWriter, r *http.Request) {
	id := auth.From(r.Context())
	list, err := s.comments.List(r.Context(), id.OrgID, id.Subjects, r.PathValue("id"))
	if err != nil {
		s.commentsErr(w, err)
		return
	}
	people, _ := s.comments.People(r.Context(), id.OrgID, id.Subjects, r.PathValue("id"))
	s.writeJSON(w, http.StatusOK, map[string]any{"comments": list, "me": id.PrincipalID, "people": people, "away": s.awayToday(r.Context(), id.OrgID)})
}

// awayToday is the people who are out of the office today and the last day they are out, so the page can say so when somebody names or assigns them.
// Only that they are away, never why.
func (s *Server) awayToday(ctx context.Context, orgID string) map[string]string {
	out := map[string]string{}
	st, ok := s.timeoff.(interface {
		OutToday(context.Context, string, time.Time) (map[string]time.Time, error)
	})
	if !ok {
		return out
	}
	m, err := st.OutToday(ctx, orgID, time.Now())
	if err != nil {
		s.log.Error("comments: out today", "error", err)
		return out
	}
	for who, until := range m {
		out[who] = until.Format("2006-01-02")
	}
	return out
}

func (s *Server) commentsCreate(w http.ResponseWriter, r *http.Request) {
	id := auth.From(r.Context())
	var in struct {
		Kind     string          `json:"anchor_kind"`
		Anchor   json.RawMessage `json:"anchor"`
		ParentID string          `json:"parent_id"`
		Body     string          `json:"body"`
		Assignee string          `json:"assignee_id"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 64<<10)).Decode(&in); err != nil {
		s.writeJSON(w, http.StatusBadRequest, map[string]string{"error": "malformed comment"})
		return
	}
	c, err := s.comments.Create(r.Context(), id.OrgID, id.Subjects, r.PathValue("id"), comments.NewParams{AnchorKind: in.Kind, Anchor: in.Anchor, ParentID: in.ParentID, Body: in.Body, AssigneeID: in.Assignee})
	if err != nil {
		s.commentsErr(w, err)
		return
	}
	s.commentNotify(r.Context(), id.OrgID, id.PrincipalID, r.PathValue("id"), c)
	s.writeJSON(w, http.StatusOK, c)
}

// commentNotify tells the people a comment concerns, in their inbox, on their phone, and by email as they chose: whoever it names with @,
// whoever it is assigned to, and the writer of the thread it replies in. Somebody is told once per comment, by the strongest reason.
func (s *Server) commentNotify(ctx context.Context, orgID, writer, docID string, c *comments.Comment) {
	if s.inbox == nil || c == nil {
		return
	}
	ref := core.Ref{Type: core.EntityDocument, ID: docID}
	title := s.comments.DocTitle(ctx, orgID, docID)
	excerpt := c.Body
	if r := []rune(excerpt); len(r) > 160 {
		excerpt = string(r[:160]) + "..."
	}
	told := map[string]bool{writer: true}
	send := func(who, reason string) {
		if who == "" || told[who] {
			return
		}
		told[who] = true
		if _, err := s.inbox.DeliverAndMail(ctx, notify.Delivery{OrgID: orgID, PrincipalID: who, Reason: reason, Ref: ref, Title: title, Excerpt: excerpt, ActorID: writer,
			DedupeKey: "comment:" + c.ID + ":" + who}); err != nil {
			s.log.WarnContext(ctx, "comment notice", "error", err)
		}
	}
	if named, err := s.comments.Mentioned(ctx, orgID, writer, c.Body); err == nil {
		for _, p := range named {
			send(p.ID, notify.ReasonMentioned)
		}
	}
	if c.AssigneeID != nil {
		send(*c.AssigneeID, notify.ReasonAssigned)
	}
	if c.ParentID != nil {
		send(s.comments.AuthorOf(ctx, orgID, *c.ParentID), notify.ReasonCommented)
	}
}

// commentAssigned tells the person a thread was just given to. Giving it to them again writes nothing new.
func (s *Server) commentAssigned(ctx context.Context, orgID, writer, docID string, c *comments.Comment) {
	if s.inbox == nil || c.AssigneeID == nil {
		return
	}
	if _, err := s.inbox.DeliverAndMail(ctx, notify.Delivery{OrgID: orgID, PrincipalID: *c.AssigneeID, Reason: notify.ReasonAssigned,
		Ref: core.Ref{Type: core.EntityDocument, ID: docID}, Title: s.comments.DocTitle(ctx, orgID, docID), Excerpt: c.Body, ActorID: writer,
		DedupeKey: "comment-assigned:" + c.ID + ":" + *c.AssigneeID}); err != nil {
		s.log.WarnContext(ctx, "comment assignment notice", "error", err)
	}
}

// commentsAct is one endpoint for what is done to a comment: resolve, reopen, assign, edit, delete.
func (s *Server) commentsAct(w http.ResponseWriter, r *http.Request) {
	id := auth.From(r.Context())
	var in struct {
		Do       string `json:"do"`
		Body     string `json:"body"`
		Assignee string `json:"assignee_id"`
		Emoji    string `json:"emoji"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 64<<10)).Decode(&in); err != nil {
		s.writeJSON(w, http.StatusBadRequest, map[string]string{"error": "malformed request"})
		return
	}
	doc, cid := r.PathValue("id"), r.PathValue("cid")
	var c *comments.Comment
	var err error
	switch in.Do {
	case "resolve":
		c, err = s.comments.Resolve(r.Context(), id.OrgID, id.Subjects, doc, cid, true)
	case "reopen":
		c, err = s.comments.Resolve(r.Context(), id.OrgID, id.Subjects, doc, cid, false)
	case "assign":
		if c, err = s.comments.Assign(r.Context(), id.OrgID, id.Subjects, doc, cid, in.Assignee); err == nil && c.AssigneeID != nil {
			s.commentAssigned(r.Context(), id.OrgID, id.PrincipalID, doc, c)
		}
	case "react":
		c, err = s.comments.React(r.Context(), id.OrgID, id.Subjects, doc, cid, in.Emoji)
	case "edit":
		c, err = s.comments.Edit(r.Context(), id.OrgID, id.Subjects, doc, cid, in.Body)
	case "delete":
		if err = s.comments.Delete(r.Context(), id.OrgID, id.Subjects, doc, cid); err == nil {
			s.writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
			return
		}
	default:
		s.writeJSON(w, http.StatusBadRequest, map[string]string{"error": "unknown action"})
		return
	}
	if err != nil {
		s.commentsErr(w, err)
		return
	}
	s.writeJSON(w, http.StatusOK, c)
}
