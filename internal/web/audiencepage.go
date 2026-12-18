package web

// The audience lists: the named lists a press release or a mailing goes to (industry, trade press, partners, the press list).
// Who is on a list is the notify_lists field on the contact, so the website signup, the unsubscribe link and the Press Release Send
// flow read the same thing. Anyone on the Sales team can put people on a list from the contacts list; the lists page adds and renames.

import (
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"github.com/Embernet-ai/hearth/internal/audience"
	"github.com/Embernet-ai/hearth/internal/auth"
	"github.com/Embernet-ai/hearth/internal/core"
	"github.com/Embernet-ai/hearth/internal/crm"
)

// contactsDesk is what the contacts list offers beside its rows: the Mautic segments to enrol people into, when Mautic is connected,
// and the audience lists to put them on, for the Sales team.
func (s *Server) contactsDesk(r *http.Request) *deskData {
	d := s.mauticChoices(r)
	if s.audience == nil || !s.salesNav(r) {
		return d
	}
	id := auth.From(r.Context())
	if id == nil {
		return d
	}
	ls, err := s.audience.Lists(r.Context(), id.OrgID)
	if err != nil {
		s.log.WarnContext(r.Context(), "load the audience lists", "error", err)
		return d
	}
	if d == nil {
		d = &deskData{}
	}
	d.Audiences = ls
	return d
}

func (s *Server) audienceAccess(w http.ResponseWriter, r *http.Request) (crm.Props, bool) {
	p, ok := s.propsFor(w, r)
	if !ok {
		return nil, false
	}
	if s.audience == nil {
		s.fail(w, r, http.StatusNotFound, "lists are not available on this deployment")
		return nil, false
	}
	return p, true
}

func (s *Server) audiencesPage(w http.ResponseWriter, r *http.Request) {
	if _, ok := s.audienceAccess(w, r); !ok {
		return
	}
	id := auth.From(r.Context())
	ls, err := s.audience.Lists(r.Context(), id.OrgID)
	if err != nil {
		s.log.ErrorContext(r.Context(), "load the audience lists", "error", err)
		s.fail(w, r, http.StatusInternalServerError, "could not load the lists")
		return
	}
	s.render(w, r, "audiences", page{Title: "Audience lists", SalesOn: true, Desk: &deskData{Audiences: ls, Notice: r.URL.Query().Get("notice")}})
}

func (s *Server) audienceFail(w http.ResponseWriter, r *http.Request, err error) {
	if errors.Is(err, audience.ErrInvalid) {
		s.fail(w, r, http.StatusBadRequest, strings.TrimPrefix(err.Error(), "audience: "))
		return
	}
	s.log.ErrorContext(r.Context(), "audience lists", "error", err)
	s.fail(w, r, http.StatusInternalServerError, "that did not work")
}

func (s *Server) addAudience(w http.ResponseWriter, r *http.Request) {
	if _, ok := s.audienceAccess(w, r); !ok {
		return
	}
	if err := r.ParseForm(); err != nil {
		s.fail(w, r, http.StatusBadRequest, "malformed form")
		return
	}
	id := auth.From(r.Context())
	l, err := s.audience.Add(r.Context(), id.OrgID, r.FormValue("name"))
	if err != nil {
		s.audienceFail(w, r, err)
		return
	}
	http.Redirect(w, r, "/crm/audiences?notice="+url.QueryEscape("Added the list "+l.Name+"."), http.StatusSeeOther)
}

func (s *Server) renameAudience(w http.ResponseWriter, r *http.Request) {
	if _, ok := s.audienceAccess(w, r); !ok {
		return
	}
	if err := r.ParseForm(); err != nil {
		s.fail(w, r, http.StatusBadRequest, "malformed form")
		return
	}
	id := auth.From(r.Context())
	if err := s.audience.Rename(r.Context(), id.OrgID, r.PathValue("key"), r.FormValue("name")); err != nil {
		s.audienceFail(w, r, err)
		return
	}
	http.Redirect(w, r, "/crm/audiences?notice="+url.QueryEscape("Renamed."), http.StatusSeeOther)
}

// audienceMembers puts the ticked people on a list, or takes them off, from the contacts list.
func (s *Server) audienceMembers(w http.ResponseWriter, r *http.Request) {
	p, ok := s.audienceAccess(w, r)
	if !ok {
		return
	}
	if err := r.ParseForm(); err != nil {
		s.fail(w, r, http.StatusBadRequest, "malformed form")
		return
	}
	id := auth.From(r.Context())
	ids := r.Form["ids"]
	if len(ids) == 0 || len(ids) > 200 {
		s.fail(w, r, http.StatusBadRequest, "tick between 1 and 200 people")
		return
	}
	key := strings.TrimSpace(r.FormValue("list"))
	if key == "" {
		s.fail(w, r, http.StatusBadRequest, "choose a list")
		return
	}
	on := r.FormValue("action") != "remove"
	var may []string
	for _, c := range ids {
		c = strings.TrimSpace(c)
		if s.az.Require(r.Context(), id.Subjects, core.Ref{Type: core.EntityContact, ID: c}, core.AccessEdit) == nil {
			may = append(may, c)
		}
	}
	res, err := s.audience.SetMembers(r.Context(), p, id.OrgID, id.Subjects, may, key, on)
	if err != nil {
		s.audienceFail(w, r, err)
		return
	}
	verb := "Put %d on the list."
	if !on {
		verb = "Took %d off the list."
	}
	msg := fmt.Sprintf(verb, res.Changed)
	if res.Already > 0 {
		msg += " " + strconv.Itoa(res.Already) + " were already so."
	}
	if skipped := len(ids) - len(may); skipped > 0 {
		msg += fmt.Sprintf(" %d you cannot edit were left out.", skipped)
	}
	if len(res.Failed) > 0 {
		msg += fmt.Sprintf(" %d could not be changed.", len(res.Failed))
	}
	back := localBack(r.FormValue("back"), "/contacts")
	sep := "?"
	if strings.Contains(back, "?") {
		sep = "&"
	}
	http.Redirect(w, r, back+sep+"notice="+url.QueryEscape(msg), http.StatusSeeOther)
}
