package web

// The block list: people and companies nobody contacts. Anybody in the company may read it, so the person about to write to
// somebody can see that they are on it; an admin adds and removes. The banner on a contact, a company and a deal comes from here
// too, and so does the one answer every send refuses with.

import (
	"errors"
	"net/http"
	"strings"

	"github.com/Embernet-ai/hearth/internal/auth"
	"github.com/Embernet-ai/hearth/internal/blocklist"
)

// blockBanner is what a blocked record shows at the top.
type blockBanner struct {
	// Message is the whole sentence: who is blocked, by whom, and when.
	Message string
	Covers  string
	By      string
	Reason  string
	When    string
}

// blockRow is one entry of the list as the page draws it.
type blockRow struct {
	ID        string
	Kind      string
	Name      string
	Email     string
	Domain    string
	Reason    string
	By        string
	When      string
	RemovedBy string
	RemovedAt string
}

func bannerOf(e *blocklist.Entry) *blockBanner {
	if e == nil {
		return nil
	}
	by := e.AddedByName
	if by == "" {
		by = "an admin"
	}
	msg := "Blocked: " + e.Covers() + " is on the block list, added by " + by + " on " + e.AddedAt.Format("2006-01-02")
	if e.Reason != "" {
		msg += " (" + e.Reason + ")"
	}
	return &blockBanner{Message: msg + ". Nobody contacts them.", Covers: e.Covers(), By: by, Reason: e.Reason, When: e.AddedAt.Format("2006-01-02")}
}

func blockRowOf(e blocklist.Entry) blockRow {
	r := blockRow{ID: e.ID, Kind: string(e.Kind), Name: e.Name, Email: e.Email, Domain: e.Domain, Reason: e.Reason,
		By: e.AddedByName, When: e.AddedAt.Format("2006-01-02")}
	if e.RemovedAt != nil {
		r.RemovedBy, r.RemovedAt = e.RemovedByName, e.RemovedAt.Format("2006-01-02")
	}
	return r
}

// blockedFor sets the banner on a contact, company or deal page. A failure to read the list leaves the page without it and says so
// in the log; the sends do their own check and fail closed.
func (s *Server) blockedFor(r *http.Request, kind, recordID string, p *page) {
	if s.blocks == nil || recordID == "" {
		return
	}
	id := auth.From(r.Context())
	var e *blocklist.Entry
	var err error
	switch kind {
	case "contact":
		e, err = s.blocks.ForContact(r.Context(), id.OrgID, recordID)
	case "company":
		e, err = s.blocks.ForCompany(r.Context(), id.OrgID, recordID)
	case "deal":
		e, err = s.blocks.ForDeal(r.Context(), id.OrgID, recordID)
	}
	if err != nil {
		s.log.WarnContext(r.Context(), "read the block list", "error", err)
		return
	}
	p.Blocked = bannerOf(e)
}

func (s *Server) blocklistOn(w http.ResponseWriter, r *http.Request) bool {
	if s.blocks == nil {
		s.fail(w, r, http.StatusNotFound, "the block list is not available on this deployment")
		return false
	}
	return true
}

func (s *Server) getBlocklist(w http.ResponseWriter, r *http.Request) {
	if !s.blocklistOn(w, r) {
		return
	}
	id := auth.From(r.Context())
	list, err := s.blocks.List(r.Context(), id.OrgID, true)
	if err != nil {
		s.log.ErrorContext(r.Context(), "read the block list", "error", err)
		s.fail(w, r, http.StatusInternalServerError, "could not load the block list")
		return
	}
	p := page{Title: "Block list"}
	for _, e := range list {
		if e.Active() {
			p.Blocklist = append(p.Blocklist, blockRowOf(e))
		} else {
			p.BlocklistRemoved = append(p.BlocklistRemoved, blockRowOf(e))
		}
	}
	p.CanManageBlocklist, _ = s.auth.IsAdmin(r.Context(), id.OrgID, id.PrincipalID)
	s.render(w, r, "blocklist", p)
}

func (s *Server) postBlocklistAdd(w http.ResponseWriter, r *http.Request) {
	if !s.blocklistOn(w, r) {
		return
	}
	id := auth.From(r.Context())
	if err := r.ParseForm(); err != nil {
		s.fail(w, r, http.StatusBadRequest, "malformed form")
		return
	}
	kind := blocklist.Kind(strings.TrimSpace(r.FormValue("kind")))
	_, err := s.blocks.Add(r.Context(), id.OrgID, id.PrincipalID, blocklist.Input{Kind: kind, Name: r.FormValue("name"),
		Email: r.FormValue("email"), Domain: r.FormValue("domain"), Reason: r.FormValue("reason")})
	s.blocklistDone(w, r, err)
}

func (s *Server) postBlocklistRemove(w http.ResponseWriter, r *http.Request) {
	if !s.blocklistOn(w, r) {
		return
	}
	id := auth.From(r.Context())
	s.blocklistDone(w, r, s.blocks.Remove(r.Context(), id.OrgID, id.PrincipalID, r.PathValue("id")))
}

func (s *Server) blocklistDone(w http.ResponseWriter, r *http.Request, err error) {
	switch {
	case err == nil:
		http.Redirect(w, r, "/settings/blocklist", http.StatusSeeOther)
	case errors.Is(err, blocklist.ErrNotAdmin):
		s.fail(w, r, http.StatusForbidden, err.Error())
	case errors.Is(err, blocklist.ErrInvalid):
		s.fail(w, r, http.StatusBadRequest, strings.TrimPrefix(err.Error(), "that is not a block list entry: "))
	case errors.Is(err, blocklist.ErrExists):
		s.fail(w, r, http.StatusConflict, err.Error())
	case errors.Is(err, blocklist.ErrNotFound):
		s.fail(w, r, http.StatusNotFound, err.Error())
	default:
		s.log.ErrorContext(r.Context(), "change the block list", "error", err)
		s.fail(w, r, http.StatusInternalServerError, "could not change the block list")
	}
}
