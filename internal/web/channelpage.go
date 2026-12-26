package web

// Channels, messages, and comments.
//
// The realtime topics change shape here. Until now everything was one org-wide
// "something changed" signal, which is fine for a list that refetches. A
// conversation needs to know WHICH conversation, or every open tab in the
// company refetches every channel on every message.

import (
	"errors"
	"net/http"
	"net/url"
	"strings"

	"github.com/Embernet-ai/hearth/internal/auth"
	"github.com/Embernet-ai/hearth/internal/channels"
	"github.com/Embernet-ai/hearth/internal/core"
	"github.com/Embernet-ai/hearth/internal/realtime"
)

func (s *Server) listChannels(w http.ResponseWriter, r *http.Request) {
	id := auth.From(r.Context())
	archived := r.URL.Query().Get("archived") == "1"
	s.ensureChat(r.Context(), id.OrgID, id.PrincipalID)
	var list []*channels.Channel
	var err error
	if archived {
		list, err = s.channels.ListArchived(r.Context(), id.OrgID, id.PrincipalID)
	} else {
		list, err = s.channels.List(r.Context(), id.OrgID, id.PrincipalID)
	}
	if err != nil {
		s.log.ErrorContext(r.Context(), "list channels", "error", err)
		s.fail(w, r, http.StatusInternalServerError, "could not load the channels")
		return
	}
	// Chat opens on the conversation the person had open last. The list page is only for the phone (?list=1), for the archived ones and
	// for somebody in no conversation.
	if !archived && r.URL.Query().Get("list") != "1" {
		var last *channels.Channel
		for _, c := range list {
			if !c.Member {
				continue
			}
			if last == nil || (c.LastRead != nil && (last.LastRead == nil || c.LastRead.After(*last.LastRead))) {
				last = c
			}
		}
		if last != nil {
			http.Redirect(w, r, "/chat/"+last.ID, http.StatusSeeOther)
			return
		}
	}
	title := "Chat"
	if archived {
		title = "Archived channels"
	}
	s.render(w, r, "channels", page{Title: title, Channels: list, ArchivedView: archived})
}

func (s *Server) createChannel(w http.ResponseWriter, r *http.Request) {
	id := auth.From(r.Context())
	if err := r.ParseForm(); err != nil {
		s.fail(w, r, http.StatusBadRequest, "malformed form")
		return
	}
	c, err := s.channels.CreateAs(r.Context(), id.OrgID, id.PrincipalID,
		r.FormValue("name"), r.FormValue("topic"), r.FormValue("visibility"))
	if errors.Is(err, channels.ErrNotRoomManager) {
		s.fail(w, r, http.StatusForbidden, strings.TrimPrefix(err.Error(), "channels: "))
		return
	}
	if err != nil {
		list, _ := s.channels.List(r.Context(), id.OrgID, id.PrincipalID)
		w.WriteHeader(http.StatusBadRequest)
		s.render(w, r, "channels", page{
			Title: "Channels", Channels: list,
			Message: strings.TrimPrefix(err.Error(), "channels: "),
		})
		return
	}
	http.Redirect(w, r, "/chat/"+c.ID, http.StatusSeeOther)
}

func (s *Server) getChannel(w http.ResponseWriter, r *http.Request) {
	id := auth.From(r.Context())
	channelID := r.PathValue("id")
	s.ensureChat(r.Context(), id.OrgID, id.PrincipalID)

	c, err := s.channels.Get(r.Context(), id.OrgID, id.PrincipalID, channelID)
	switch {
	case errors.Is(err, channels.ErrNotFound):
		s.fail(w, r, http.StatusNotFound, "no such channel")
		return
	case err != nil:
		s.log.ErrorContext(r.Context(), "get channel", "error", err)
		s.fail(w, r, http.StatusInternalServerError, "could not load that channel")
		return
	}

	timeline, err := s.channels.ChannelTimeline(r.Context(), id.OrgID, id.PrincipalID, channelID, 50)
	if err != nil {
		s.log.ErrorContext(r.Context(), "channel timeline", "error", err)
		s.fail(w, r, http.StatusInternalServerError, "could not load the messages")
		return
	}
	members, err := s.channels.Members(r.Context(), channelID)
	if err != nil {
		s.log.ErrorContext(r.Context(), "channel members", "error", err)
	}
	attached, err := s.channels.AttachedDocuments(r.Context(), id.OrgID, channelID)
	if err != nil {
		s.log.ErrorContext(r.Context(), "attached documents", "error", err)
	}

	// Reading it is what marks it read, and that is done when the conversation's messages are fetched (chatMessages), so the page can first
	// show where the person had read to.

	people, err := s.assignable(r)
	if err != nil {
		s.log.ErrorContext(r.Context(), "load people", "error", err)
	}

	// The channels rail beside the conversation.
	rail, err := s.channels.List(r.Context(), id.OrgID, id.PrincipalID)
	if err != nil {
		s.log.ErrorContext(r.Context(), "channel rail", "error", err)
	}
	title := c.Name
	if c.Kind == "dm" && len(c.Peers) > 0 {
		title = strings.Join(c.Peers, ", ")
	}
	s.render(w, r, "channel", page{
		Title: title, Channel: c, Messages: timeline, Channels: rail,
		ChannelMembers: members, AttachedDocs: attached, People: people,
	})
}

func (s *Server) postChannelMessage(w http.ResponseWriter, r *http.Request) {
	id := auth.From(r.Context())
	channelID := r.PathValue("id")
	if err := r.ParseForm(); err != nil {
		s.fail(w, r, http.StatusBadRequest, "malformed form")
		return
	}

	_, err := s.channels.Post(r.Context(), id.OrgID, id.Subjects, channels.PostParams{
		ChannelID: channelID,
		ParentID:  r.FormValue("parent"),
		Body:      r.FormValue("body"),
	})
	switch {
	case errors.Is(err, channels.ErrEmpty):
		http.Redirect(w, r, "/chat/"+channelID, http.StatusSeeOther)
		return
	case errors.Is(err, channels.ErrArchived):
		s.fail(w, r, http.StatusForbidden, "that channel is archived, so it is read only until it is restored")
		return
	case errors.Is(err, channels.ErrLocked):
		s.fail(w, r, http.StatusForbidden, "that channel is The Machine's. Only the system posts in it, and you can react to what it says")
		return
	case errors.Is(err, channels.ErrNotPoster):
		s.fail(w, r, http.StatusForbidden, "only the people on this channel's posting list can post in it. You can read it and react to what is said")
		return
	case errors.Is(err, channels.ErrNotMember):
		s.fail(w, r, http.StatusForbidden, "join the channel before posting in it")
		return
	case err != nil:
		s.log.ErrorContext(r.Context(), "post message", "error", err)
		s.fail(w, r, http.StatusInternalServerError, "could not post that")
		return
	}

	// Named, so only the tabs looking at this channel refetch.
	s.hub.Publish(realtime.ChannelTopic(channelID),
		realtime.Event{Name: "message", Data: channelID})
	http.Redirect(w, r, "/chat/"+channelID, http.StatusSeeOther)
}

func (s *Server) joinChannel(w http.ResponseWriter, r *http.Request) {
	id := auth.From(r.Context())
	channelID := r.PathValue("id")
	if err := s.channels.Join(r.Context(), id.OrgID, id.PrincipalID, channelID); err != nil {
		s.fail(w, r, http.StatusNotFound, "no such channel, or it is not open to join")
		return
	}
	http.Redirect(w, r, "/chat/"+channelID, http.StatusSeeOther)
}

func (s *Server) leaveChannel(w http.ResponseWriter, r *http.Request) {
	id := auth.From(r.Context())
	if err := s.channels.Leave(r.Context(), r.PathValue("id"), id.PrincipalID); errors.Is(err, channels.ErrLocked) {
		s.fail(w, r, http.StatusForbidden, "everybody in the company is in The Machine, and it stays that way")
		return
	} else if err != nil {
		s.log.ErrorContext(r.Context(), "leave channel", "error", err)
		s.fail(w, r, http.StatusInternalServerError, "could not leave")
		return
	}
	// Back to the list rather than the channel, because leaving a private one
	// means the page they came from is now a 404 and landing on it looks like
	// something broke.
	http.Redirect(w, r, "/chat", http.StatusSeeOther)
}

func (s *Server) inviteToChannel(w http.ResponseWriter, r *http.Request) {
	id := auth.From(r.Context())
	channelID := r.PathValue("id")
	if err := r.ParseForm(); err != nil {
		s.fail(w, r, http.StatusBadRequest, "malformed form")
		return
	}
	err := s.channels.Invite(r.Context(), id.OrgID, id.PrincipalID, channelID, r.FormValue("principal"))
	if err != nil {
		s.log.WarnContext(r.Context(), "invite refused", "channel", channelID, "error", err)
		s.fail(w, r, http.StatusForbidden, "could not add them")
		return
	}
	http.Redirect(w, r, "/chat/"+channelID, http.StatusSeeOther)
}

// attachToChannel is the interface finally reaching the grant that docs.Create
// has been making since the substrate landed.
func (s *Server) attachToChannel(w http.ResponseWriter, r *http.Request) {
	id := auth.From(r.Context())
	docID := r.PathValue("id")
	if err := r.ParseForm(); err != nil {
		s.fail(w, r, http.StatusBadRequest, "malformed form")
		return
	}
	channelID := r.FormValue("channel")
	if channelID == "" {
		http.Redirect(w, r, "/documents/"+docID, http.StatusSeeOther)
		return
	}
	if err := s.channels.Attach(r.Context(), id.OrgID, id.Subjects, channelID, docID); err != nil {
		s.log.WarnContext(r.Context(), "attach refused", "doc", docID, "error", err)
		s.fail(w, r, http.StatusForbidden,
			"you need admin on this document and membership of that channel")
		return
	}
	s.notify(id.OrgID, "documents")
	http.Redirect(w, r, "/documents/"+docID, http.StatusSeeOther)
}

// postComment adds a comment to a document.
//
// It needs COMMENT access, not edit. That level has been in the enum since the
// beginning with nothing using it, and this is what it was for: somebody who
// may discuss a work order without being trusted to change it.
func (s *Server) postComment(w http.ResponseWriter, r *http.Request) {
	id := auth.From(r.Context())
	docID := r.PathValue("id")
	if err := r.ParseForm(); err != nil {
		s.fail(w, r, http.StatusBadRequest, "malformed form")
		return
	}

	_, err := s.channels.Post(r.Context(), id.OrgID, id.Subjects, channels.PostParams{
		Entity:   core.Ref{Type: core.EntityDocument, ID: docID},
		ParentID: r.FormValue("parent"),
		Body:     r.FormValue("body"),
	})
	switch {
	case errors.Is(err, channels.ErrEmpty):
		http.Redirect(w, r, docPage(r, docID), http.StatusSeeOther)
		return
	case err != nil:
		s.log.WarnContext(r.Context(), "comment refused", "doc", docID, "error", err)
		s.fail(w, r, http.StatusForbidden, "you cannot comment on this")
		return
	}

	s.hub.Publish(realtime.DocTopic(docID), realtime.Event{Name: "comment", Data: docID})
	http.Redirect(w, r, docPage(r, docID), http.StatusSeeOther)
}

func (s *Server) deleteMessage(w http.ResponseWriter, r *http.Request) {
	id := auth.From(r.Context())
	msgID := r.PathValue("id")
	if err := s.channels.Delete(r.Context(), id.OrgID, id.Subjects, msgID); err != nil {
		s.log.WarnContext(r.Context(), "delete message refused", "error", err)
		s.fail(w, r, http.StatusForbidden, "you cannot remove that")
		return
	}
	// Back where they came from, because a message is deleted from two very
	// different pages and neither of them is a message page. commentRemoved
	// carries the id through so the page it lands on can offer an immediate
	// Undo -- same mechanism as time entries' justRemoved, an unrecognised
	// query param is harmless on the pages that do not look for it.
	back := r.Referer()
	if back == "" {
		back = "/chat"
	}
	http.Redirect(w, r, withParam(back, "commentRemoved", msgID), http.StatusSeeOther)
}

// editMessage changes a message's body in place. Same generic shape as
// deleteMessage: the service knows a message's home well enough that the
// route does not need to.
func (s *Server) editMessage(w http.ResponseWriter, r *http.Request) {
	id := auth.From(r.Context())
	if err := r.ParseForm(); err != nil {
		s.fail(w, r, http.StatusBadRequest, "malformed form")
		return
	}
	back := r.FormValue("back")
	if back == "" {
		back = r.Referer()
	}
	if back == "" {
		back = "/chat"
	}
	err := s.channels.Edit(r.Context(), id.OrgID, id.Subjects, r.PathValue("id"), r.FormValue("body"))
	switch {
	case errors.Is(err, channels.ErrEmpty):
		// Nothing typed -- leave the message as it was rather than erroring.
	case errors.Is(err, channels.ErrDeleted):
		s.fail(w, r, http.StatusConflict, "that comment was removed -- restore it first")
		return
	case err != nil:
		s.log.WarnContext(r.Context(), "edit message refused", "error", err)
		s.fail(w, r, http.StatusForbidden, "you cannot edit that")
		return
	}
	http.Redirect(w, r, back, http.StatusSeeOther)
}

// restoreMessage undoes a Delete. Reachable today only from the inline Undo
// banner deleteMessage's redirect offers -- there is no "show removed
// comments" list yet, the way My Time has for time entries. A comment
// mistakenly removed is normally noticed on the spot; a persistent list is a
// reasonable later addition if that turns out not to hold.
func (s *Server) restoreMessage(w http.ResponseWriter, r *http.Request) {
	id := auth.From(r.Context())
	if err := r.ParseForm(); err != nil {
		s.fail(w, r, http.StatusBadRequest, "malformed form")
		return
	}
	back := r.FormValue("back")
	if back == "" {
		back = r.Referer()
	}
	if back == "" {
		back = "/chat"
	}
	if err := s.channels.Restore(r.Context(), id.OrgID, id.Subjects, r.PathValue("id")); err != nil {
		s.log.WarnContext(r.Context(), "restore message refused", "error", err)
		s.fail(w, r, http.StatusForbidden, "you cannot restore that")
		return
	}
	http.Redirect(w, r, back, http.StatusSeeOther)
}

// archiveChannel takes a channel out of the list and the default views. Nothing in it is deleted, and it stays searchable.
func (s *Server) archiveChannel(w http.ResponseWriter, r *http.Request) {
	s.setChannelArchived(w, r, true)
}

// unarchiveChannel puts an archived channel back.
func (s *Server) unarchiveChannel(w http.ResponseWriter, r *http.Request) {
	s.setChannelArchived(w, r, false)
}

func (s *Server) setChannelArchived(w http.ResponseWriter, r *http.Request, archived bool) {
	id := auth.From(r.Context())
	channelID := r.PathValue("id")
	if err := s.channels.SetArchived(r.Context(), id.OrgID, id.PrincipalID, channelID, archived); err != nil {
		s.fail(w, r, http.StatusForbidden, "only an admin of the channel archives or restores it")
		return
	}
	http.Redirect(w, r, "/chat/"+channelID, http.StatusSeeOther)
}

// oldChannelURL sends a link to the old /channels address to the same place under /chat.
func (s *Server) oldChannelURL(w http.ResponseWriter, r *http.Request) {
	to := "/chat"
	if id := r.PathValue("id"); id != "" {
		to += "/" + id
	}
	if q := r.URL.RawQuery; q != "" {
		to += "?" + q
	}
	http.Redirect(w, r, to, http.StatusMovedPermanently)
}

// chatEmbed is where EmberOps and Thoth point the frame that shows this chat. It is a chain of redirects and draws nothing: a
// person who already has a Hearth session goes to the chat, and one who does not goes through the single sign-in, which answers
// from their Vord session and sends them back to the chat with no page in between. A frame cannot show a login page (the
// identity provider refuses to be framed), so the sign-in page is never the answer here.
func (s *Server) chatEmbed(w http.ResponseWriter, r *http.Request) { s.embedTo(w, r, "/chat") }

// calendarEmbed is the same chain for the calendar. EmberOps and Thoth frame Hearth's one calendar, so an event made in any of the
// three is in all three.
func (s *Server) calendarEmbed(w http.ResponseWriter, r *http.Request) { s.embedTo(w, r, "/calendar") }

// embedTo sends a frame to a page that may be framed, through the single sign-in when the person has no session yet.
func (s *Server) embedTo(w http.ResponseWriter, r *http.Request, to string) {
	if auth.From(r.Context()) != nil {
		http.Redirect(w, r, to, http.StatusSeeOther)
		return
	}
	next := url.QueryEscape(to)
	if s.oidc != nil {
		http.Redirect(w, r, "/login/sso?next="+next, http.StatusSeeOther)
		return
	}
	http.Redirect(w, r, "/login?next="+next, http.StatusSeeOther)
}
