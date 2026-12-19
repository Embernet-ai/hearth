package web

// Mail beside the mailbox: group addresses and aliases on the company's Mox mail server app, templates, and mail merge. The service is
// internal/mailtools; this file is the pages and the forms.

import (
	"errors"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"github.com/Embernet-ai/hearth/internal/auth"
	"github.com/Embernet-ai/hearth/internal/mail"
	"github.com/Embernet-ai/hearth/internal/mailtools"
	"github.com/Embernet-ai/hearth/internal/moxadmin"
)

func (s *Server) mtOn(w http.ResponseWriter, r *http.Request) bool {
	if s.mbx == nil || s.mailtools == nil {
		s.fail(w, r, http.StatusNotFound, "this deployment does not have mail")
		return false
	}
	return true
}

// mtText is what a mail tools error says on the page.
func (s *Server) mtText(r *http.Request, err error) string {
	switch {
	case errors.Is(err, mailtools.ErrNotAdmin), errors.Is(err, mailtools.ErrInvalid), errors.Is(err, mailtools.ErrNotFound):
		return strings.TrimPrefix(err.Error(), "that is not valid: ")
	case errors.Is(err, moxadmin.ErrOff):
		return "Group addresses need the mail server app. Install it from the Store beside Hearth."
	case errors.Is(err, mail.ErrNoMailbox), errors.Is(err, mail.ErrNotConfigured):
		return strings.TrimPrefix(err.Error(), "mail: ")
	}
	return s.mxText(r, err)
}

func (s *Server) mtBase(r *http.Request) MXPage {
	pg := s.mxBase(r)
	pg.ListsOn, pg.Domain = s.mailtools.ListsOn(), s.mailtools.Domain()
	pg.Notice = r.URL.Query().Get("notice")
	return pg
}

func (s *Server) getMailLists(w http.ResponseWriter, r *http.Request) {
	if !s.mtOn(w, r) {
		return
	}
	id := auth.From(r.Context())
	pg := s.mtBase(r)
	pg.Lists, _ = s.mailtools.Lists(r.Context(), id.OrgID)
	if pg.Admin {
		if s.teams != nil {
			pg.Teams, _ = s.teams.List(r.Context(), id.OrgID)
		}
		if s.audience != nil {
			pg.Audiences, _ = s.audience.Lists(r.Context(), id.OrgID)
		}
		pg.Mailboxes, _ = s.mailtools.Mailboxes(r.Context(), id.OrgID)
	}
	if pg.Connected {
		pg.Account, pg.Aliases, _ = s.mailtools.Aliases(r.Context(), id.OrgID, id.PrincipalID)
	}
	s.render(w, r, "maillists", page{Title: "Group addresses", MX: &pg})
}

func (s *Server) mtFail(w http.ResponseWriter, r *http.Request, err error) {
	if errors.Is(err, mailtools.ErrNotAdmin) {
		s.fail(w, r, http.StatusForbidden, err.Error())
		return
	}
	if errors.Is(err, mailtools.ErrInvalid) || errors.Is(err, mailtools.ErrNotFound) || errors.Is(err, moxadmin.ErrOff) || errors.Is(err, mail.ErrNoMailbox) {
		s.fail(w, r, http.StatusBadRequest, s.mtText(r, err))
		return
	}
	s.log.WarnContext(r.Context(), "mail tools", "error", err)
	s.fail(w, r, http.StatusBadGateway, "the mail server did not answer, try again in a moment")
}

func (s *Server) postMailListCreate(w http.ResponseWriter, r *http.Request) {
	if !s.mtOn(w, r) {
		return
	}
	if err := r.ParseForm(); err != nil {
		s.fail(w, r, http.StatusBadRequest, "malformed form")
		return
	}
	id := auth.From(r.Context())
	src := r.FormValue("source")
	switch {
	case src == "" || src == "emails":
		src = "emails"
	case !strings.HasPrefix(src, "team:") && !strings.HasPrefix(src, "audience:"):
		s.fail(w, r, http.StatusBadRequest, "pick a team, an audience list, or type the addresses")
		return
	}
	l, err := s.mailtools.CreateList(r.Context(), id.OrgID, id.PrincipalID, r.FormValue("address"), r.FormValue("name"), src, r.FormValue("members"), r.FormValue("public") == "1")
	if err != nil {
		s.mtFail(w, r, err)
		return
	}
	http.Redirect(w, r, "/mail/lists?notice="+url.QueryEscape("Made "+l.Address+" with "+strconv.Itoa(len(l.Members))+" members."), http.StatusSeeOther)
}

func (s *Server) postMailListVerb(w http.ResponseWriter, r *http.Request) {
	if !s.mtOn(w, r) {
		return
	}
	id := auth.From(r.Context())
	var err error
	note := ""
	switch r.PathValue("verb") {
	case "sync":
		err, note = s.mailtools.SyncList(r.Context(), id.OrgID, id.PrincipalID, r.PathValue("id")), "Updated the members."
	case "archive":
		err, note = s.mailtools.ArchiveList(r.Context(), id.OrgID, id.PrincipalID, r.PathValue("id")), "Archived. It can be restored."
	case "restore":
		err, note = s.mailtools.RestoreList(r.Context(), id.OrgID, id.PrincipalID, r.PathValue("id")), "Restored."
	default:
		s.fail(w, r, http.StatusNotFound, "no such action")
		return
	}
	if err != nil {
		s.mtFail(w, r, err)
		return
	}
	http.Redirect(w, r, "/mail/lists?notice="+url.QueryEscape(note), http.StatusSeeOther)
}

func (s *Server) postMailAlias(w http.ResponseWriter, r *http.Request) {
	if !s.mtOn(w, r) {
		return
	}
	if err := r.ParseForm(); err != nil {
		s.fail(w, r, http.StatusBadRequest, "malformed form")
		return
	}
	id := auth.From(r.Context())
	if err := s.mailtools.AddAlias(r.Context(), id.OrgID, id.PrincipalID, r.FormValue("person"), r.FormValue("address")); err != nil {
		s.mtFail(w, r, err)
		return
	}
	http.Redirect(w, r, "/mail/lists?notice="+url.QueryEscape("Added the address."), http.StatusSeeOther)
}

func (s *Server) postMailAliasRemove(w http.ResponseWriter, r *http.Request) {
	if !s.mtOn(w, r) {
		return
	}
	if err := r.ParseForm(); err != nil {
		s.fail(w, r, http.StatusBadRequest, "malformed form")
		return
	}
	id := auth.From(r.Context())
	if err := s.mailtools.RemoveAlias(r.Context(), id.OrgID, id.PrincipalID, r.FormValue("person"), r.FormValue("address")); err != nil {
		s.mtFail(w, r, err)
		return
	}
	http.Redirect(w, r, "/mail/lists?notice="+url.QueryEscape("Removed the address."), http.StatusSeeOther)
}

func (s *Server) getMailTemplates(w http.ResponseWriter, r *http.Request) {
	if !s.mtOn(w, r) {
		return
	}
	id := auth.From(r.Context())
	pg := s.mtBase(r)
	pg.Templates, _ = s.mailtools.Templates(r.Context(), id.OrgID, id.PrincipalID)
	if s.audience != nil {
		pg.Audiences, _ = s.audience.Lists(r.Context(), id.OrgID)
	}
	s.render(w, r, "mailtemplates", page{Title: "Mail templates", MX: &pg})
}

func (s *Server) postMailTemplate(w http.ResponseWriter, r *http.Request) {
	if !s.mtOn(w, r) {
		return
	}
	if err := r.ParseForm(); err != nil {
		s.fail(w, r, http.StatusBadRequest, "malformed form")
		return
	}
	id := auth.From(r.Context())
	_, err := s.mailtools.SaveTemplate(r.Context(), id.OrgID, id.PrincipalID, r.FormValue("id"), mailtools.Template{
		Name: r.FormValue("name"), Subject: r.FormValue("subject"), Body: r.FormValue("body"), Shared: r.FormValue("shared") == "1"})
	if err != nil {
		s.mtFail(w, r, err)
		return
	}
	http.Redirect(w, r, "/mail/templates?notice="+url.QueryEscape("Saved."), http.StatusSeeOther)
}

func (s *Server) postMailTemplateArchive(w http.ResponseWriter, r *http.Request) {
	if !s.mtOn(w, r) {
		return
	}
	id := auth.From(r.Context())
	if err := s.mailtools.ArchiveTemplate(r.Context(), id.OrgID, id.PrincipalID, r.PathValue("id")); err != nil {
		s.mtFail(w, r, err)
		return
	}
	http.Redirect(w, r, "/mail/templates?notice="+url.QueryEscape("Removed. It can be asked back from an admin."), http.StatusSeeOther)
}

// postMailMerge sends one message each, from the person's own mailbox, to the people typed, or to a CRM audience list.
func (s *Server) postMailMerge(w http.ResponseWriter, r *http.Request) {
	if !s.mtOn(w, r) {
		return
	}
	if err := r.ParseForm(); err != nil {
		s.fail(w, r, http.StatusBadRequest, "malformed form")
		return
	}
	id := auth.From(r.Context())
	var people []mailtools.Person
	if k := strings.TrimSpace(r.FormValue("audience")); k != "" {
		ps, err := (mailtools.PeopleDirectory{Audience: s.audience}).AudienceRecipients(r.Context(), id.OrgID, k)
		if err != nil {
			s.mtFail(w, r, err)
			return
		}
		people = ps
	}
	typed, bad := mailtools.Parse(r.FormValue("recipients"))
	people = append(people, typed...)
	pg := s.mtBase(r)
	pg.Templates, _ = s.mailtools.Templates(r.Context(), id.OrgID, id.PrincipalID)
	pg.TemplateID, pg.Recipients, pg.Subject, pg.Body = r.FormValue("template"), r.FormValue("recipients"), r.FormValue("subject"), r.FormValue("body")
	if len(bad) > 0 {
		pg.Error = "That is not an address: " + bad[0]
		s.render(w, r, "mailtemplates", page{Title: "Mail templates", MX: &pg})
		return
	}
	res, err := s.mailtools.Merge(r.Context(), id.OrgID, id.PrincipalID, r.FormValue("template"), r.FormValue("subject"), r.FormValue("body"), dedupe(people))
	pg.Merged = res
	if err != nil {
		pg.Error = s.mtText(r, err)
	} else {
		pg.Notice = "Sent " + strconv.Itoa(res.Sent) + "."
		pg.Recipients, pg.Subject, pg.Body = "", "", ""
	}
	s.render(w, r, "mailtemplates", page{Title: "Mail templates", MX: &pg})
}

func dedupe(in []mailtools.Person) []mailtools.Person {
	seen := map[string]bool{}
	var out []mailtools.Person
	for _, p := range in {
		k := strings.ToLower(p.Email)
		if !seen[k] {
			seen[k] = true
			out = append(out, p)
		}
	}
	return out
}
