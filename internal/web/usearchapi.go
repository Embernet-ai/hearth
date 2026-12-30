package web

// The top bar's search: one endpoint over Hearth and EmberOps. See internal/usearch for what it searches and how it is bounded.

import (
	"context"
	"net/http"
	"strings"

	"github.com/Embernet-ai/hearth/internal/auth"
	"github.com/Embernet-ai/hearth/internal/authz"
	"github.com/Embernet-ai/hearth/internal/channels"
	"github.com/Embernet-ai/hearth/internal/usearch"
)

// chatFinder adapts the chat service to usearch.
type chatFinder struct{ c *channels.Service }

func (f chatFinder) Messages(ctx context.Context, orgID, principalID, q string, limit int) ([]usearch.ChatHit, error) {
	hits, err := f.c.SearchMessages(ctx, orgID, principalID, q, limit)
	if err != nil {
		return nil, err
	}
	out := make([]usearch.ChatHit, 0, len(hits))
	for _, h := range hits {
		out = append(out, usearch.ChatHit{ChannelID: h.ChannelID, ChannelName: h.ChannelName, AuthorName: h.AuthorName,
			Excerpt: h.Excerpt, Archived: h.Archived, At: h.CreatedAt})
	}
	return out, nil
}

type peopleFinder struct{ s *Server }

func (f peopleFinder) People(ctx context.Context, orgID string) ([]usearch.Person, error) {
	list, err := f.s.docs.Assignable(ctx, orgID)
	if err != nil {
		return nil, err
	}
	out := make([]usearch.Person, 0, len(list))
	for _, p := range list {
		out = append(out, usearch.Person{ID: p.ID, Name: p.Name})
	}
	return out, nil
}

// newUnifiedSearch wires the sources this install has. A source that is not there is left nil, never a typed nil.
func newUnifiedSearch(s *Server, d Deps) *usearch.Service {
	u := &usearch.Service{Docs: d.Search, OpsBase: s.kbBase, Ops: d.OpsSearch}
	if d.Channels != nil {
		u.Chat = chatFinder{d.Channels}
	}
	if d.Mailbox != nil {
		u.Mail = d.Mailbox
	}
	if d.Docs != nil {
		u.People = peopleFinder{s}
	}
	if s.kbBase == "" {
		u.Ops = nil
	}
	if d.Channels != nil {
		u.Channels = channelListFinder{d.Channels}
	}
	if d.Calendar != nil {
		u.Calendar = calendarFinder{d.Calendar}
	}
	if d.Forms.Enabled() {
		u.Forms = formFinder{d.Forms}
	}
	if s.sites != nil {
		u.Sites = siteFinder{s}
	}
	if s.notes != nil {
		u.Notes = noteFinder{s}
	}
	if s.uni != nil {
		u.Training = trainingFinder{s}
	}
	u.Thoth = d.ThothSearch
	u.Public = d.PublicSearch
	u.Labels = d.SearchLabels
	return u
}

// getUnifiedSearch answers /search/unified?q=...&source=docs,chat. Without source it runs every source that applies.
func (s *Server) getUnifiedSearch(w http.ResponseWriter, r *http.Request) {
	id := auth.From(r.Context())
	if s.usearch == nil || s.usearch.Docs == nil {
		s.fail(w, r, http.StatusNotFound, "search is not available here")
		return
	}
	who := usearch.Who{OrgID: id.OrgID, PrincipalID: id.PrincipalID, Subjects: id.Subjects, Restricted: id.Contractor || id.Guest}
	if !who.Restricted && s.az != nil {
		held, err := s.az.Capabilities(r.Context(), id.OrgID, id.PrincipalID)
		if err != nil {
			s.log.WarnContext(r.Context(), "search: capabilities", "error", err)
		} else {
			who.CanPeople = held.Has(authz.People)
		}
	}
	var only []string
	for _, p := range strings.Split(r.URL.Query().Get("source"), ",") {
		if p = strings.TrimSpace(p); p != "" {
			only = append(only, p)
		}
	}
	events := []usearch.Event{}
	s.usearch.Run(r.Context(), who, r.URL.Query().Get("q"), only, func(e usearch.Event) {
		if !e.Done {
			events = append(events, e)
		}
	})
	if r.Context().Err() != nil {
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	s.writeJSON(w, http.StatusOK, map[string]any{"events": events})
}

// siteFinder searches the intranet sites as the person: only live pages of sites they may read.
type siteFinder struct{ s *Server }

func (f siteFinder) Sites(ctx context.Context, orgID, principalID, q string, limit int) ([]usearch.EntryHit, error) {
	subjects, err := f.s.az.SubjectsFor(ctx, orgID, principalID)
	if err != nil {
		return nil, err
	}
	hits, err := f.s.sites.Search(ctx, orgID, subjects, q, "", limit)
	if err != nil {
		return nil, err
	}
	out := make([]usearch.EntryHit, 0, len(hits))
	for _, h := range hits {
		st := ""
		if h.Kind == "news" {
			st = "news"
		}
		out = append(out, usearch.EntryHit{ID: h.SiteID + ":" + h.Slug, Title: h.Title, Detail: h.Snippet, Href: "/sites/" + h.SiteID + "?page=" + h.Slug, Owner: h.Author, Place: h.SiteTitle, Status: st, At: h.Updated})
	}
	return out, nil
}

// noteFinder searches a person's own notes and the notes shared with them, and nobody else's.
type noteFinder struct{ s *Server }

func (f noteFinder) Notes(ctx context.Context, orgID, principalID, q string, limit int) ([]usearch.EntryHit, error) {
	hits, err := f.s.notes.Find(ctx, orgID, principalID, q, limit)
	if err != nil {
		return nil, err
	}
	out := make([]usearch.EntryHit, 0, len(hits))
	for _, h := range hits {
		title := h.Title
		if title == "" {
			title = strings.SplitN(strings.TrimSpace(h.Body), "\n", 2)[0]
		}
		detail := h.Body
		if r := []rune(detail); len(r) > 200 {
			detail = string(r[:200]) + "..."
		}
		out = append(out, usearch.EntryHit{ID: h.ID, Title: title, Detail: detail, Href: "/notes?note=" + h.ID, Owner: h.Owner, At: h.Updated})
	}
	return out, nil
}
