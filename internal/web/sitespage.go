package web

// Sites (internal/sites): a team's intranet, the way SharePoint has team sites and communication sites. Pages of web parts (text, news, a document library, a
// list, quick links, events, people and the blocks of the first builder), news posts, a navigation, hubs, versions, approval, comments and likes. Who may
// read or change a site is a grant on it, or the department it belongs to; the builder and the reader write and read JSON. A site that is published is also
// drawn at /s/<address> for anybody with the link, with every word escaped and no script, and only the parts that carry no company data.

import (
	"bytes"
	"encoding/json"
	"errors"
	"html/template"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/Embernet-ai/hearth/internal/auth"
	cal "github.com/Embernet-ai/hearth/internal/calendar"
	"github.com/Embernet-ai/hearth/internal/channels"
	"github.com/Embernet-ai/hearth/internal/core"
	"github.com/Embernet-ai/hearth/internal/docs"
	"github.com/Embernet-ai/hearth/internal/platform/markdown"
	"github.com/Embernet-ai/hearth/internal/sites"
)

func (s *Server) sitesErr(w http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, sites.ErrNotFound):
		s.writeJSON(w, http.StatusNotFound, map[string]string{"error": "no such site"})
	case errors.Is(err, sites.ErrTaken):
		s.writeJSON(w, http.StatusConflict, map[string]string{"error": "that address is taken, try another"})
	case errors.Is(err, sites.ErrBad):
		s.writeJSON(w, http.StatusBadRequest, map[string]string{"error": "that is not valid: an address is 3 to 40 letters, digits and dashes; links are web, mail, a page of the site or a place in Hearth"})
	default:
		s.log.Error("sites", "error", err)
		s.writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "the sites could not be reached"})
	}
}

// siteAccess opens a site for the person and checks they hold at least need on it. Admin on a site is also what an organization admin holds on any site they
// can read. It answers 404 for a site the person may not read and 403 for one they may read but not change.
func (s *Server) siteAccess(w http.ResponseWriter, r *http.Request, need core.AccessLevel) (*sites.Site, core.AccessLevel, *auth.Identity, bool) {
	id := auth.From(r.Context())
	lvl, site, err := s.sites.Level(r.Context(), id.OrgID, id.Subjects, r.PathValue("id"))
	if err != nil {
		s.sitesErr(w, err)
		return nil, core.AccessNone, id, false
	}
	if lvl != core.AccessAdmin {
		if admin, _ := s.auth.IsAdmin(r.Context(), id.OrgID, id.PrincipalID); admin {
			lvl = core.AccessAdmin
		}
	}
	if !lvl.AtLeast(need) {
		msg := "only the people who run this site change it"
		if need == core.AccessEdit {
			msg = "you can read this site; ask one of its owners to let you edit it"
		}
		s.writeJSON(w, http.StatusForbidden, map[string]string{"error": msg})
		return nil, lvl, id, false
	}
	site.Level = string(lvl)
	return site, lvl, id, true
}

func (s *Server) getSitesPage(w http.ResponseWriter, r *http.Request) {
	s.render(w, r, "sites", page{Title: "Sites"})
}

// getSiteReader draws a site for reading: the home page or any page or news post of it.
func (s *Server) getSiteReader(w http.ResponseWriter, r *http.Request) {
	s.render(w, r, "siteview", page{Title: "Site"})
}

func (s *Server) getSiteEditor(w http.ResponseWriter, r *http.Request) {
	s.render(w, r, "siteeditor", page{Title: "Site"})
}

// getSitesAPI is the start page's data: every site the person may read (a department's and a project's among them, made on the spot where they do not
// yet exist), the organization's news, and what a new site can start from.
func (s *Server) getSitesAPI(w http.ResponseWriter, r *http.Request) {
	id := auth.From(r.Context())
	if err := s.sites.EnsureForSpaces(r.Context(), id.OrgID); err != nil {
		s.log.Error("sites for departments", "error", err)
	}
	list, err := s.sites.List(r.Context(), id.OrgID, id.Subjects)
	if err != nil {
		s.sitesErr(w, err)
		return
	}
	tpl, _ := s.sites.Templates(r.Context(), id.OrgID)
	news, _ := s.sites.News(r.Context(), id.OrgID, id.Subjects, "", "org", 8)
	out := map[string]any{"sites": list, "fonts": []string{"sans", "serif", "mono"}, "templates": tpl, "news": news}
	if s.plant != nil {
		if sp, err := s.plant.SpaceTree(r.Context(), id.OrgID, id.Subjects); err == nil {
			type dep struct{ ID, Name string }
			var deps []dep
			for _, x := range sp {
				if x.ParentID == nil {
					deps = append(deps, dep{x.ID, x.Name})
				}
			}
			out["departments"] = deps
		}
	}
	s.writeJSON(w, http.StatusOK, out)
}

// postSitesAPI makes a site. Only an admin (the owner or a super admin, the same check the rail's Admin entry uses) makes one: the departments and
// projects have theirs made for them, and everybody else reads and edits the sites they were given.
func (s *Server) postSitesAPI(w http.ResponseWriter, r *http.Request) {
	id := auth.From(r.Context())
	admin, err := s.auth.IsAdmin(r.Context(), id.OrgID, id.PrincipalID)
	if err != nil {
		s.log.Error("sites: resolve admin", "error", err)
		s.writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "could not check who may make a site"})
		return
	}
	if !admin {
		s.writeJSON(w, http.StatusForbidden, map[string]string{"error": "only an admin makes a new site, so ask one of them"})
		return
	}
	var in struct {
		Title       string `json:"title"`
		Slug        string `json:"slug"`
		Kind        string `json:"kind"`
		Description string `json:"description"`
		SpaceID     string `json:"space_id"`
		Template    string `json:"template"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 4<<10)).Decode(&in); err != nil {
		s.writeJSON(w, http.StatusBadRequest, map[string]string{"error": "malformed request"})
		return
	}
	site, err := s.sites.Create(r.Context(), id.OrgID, id.Subjects, sites.CreateParams{Title: in.Title, Slug: in.Slug, Kind: in.Kind, Description: in.Description, SpaceID: in.SpaceID, Template: in.Template})
	if err != nil {
		s.sitesErr(w, err)
		return
	}
	s.writeJSON(w, http.StatusOK, site)
}

func (s *Server) getSiteAPI(w http.ResponseWriter, r *http.Request) {
	id := auth.From(r.Context())
	site, err := s.sites.Get(r.Context(), id.OrgID, id.Subjects, r.PathValue("id"))
	if err != nil {
		s.sitesErr(w, err)
		return
	}
	if admin, _ := s.auth.IsAdmin(r.Context(), id.OrgID, id.PrincipalID); admin {
		site.Level = "admin"
	}
	if r.URL.Query().Get("visit") == "1" {
		s.sites.Visit(r.Context(), site.ID, id.PrincipalID)
	}
	s.writeJSON(w, http.StatusOK, site)
}

// postSiteAct changes a site's settings: its look, navigation, footer, hub, approval rule, and whether it is published or archived. Owners only.
func (s *Server) postSiteAct(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Title           *string       `json:"title"`
		Description     *string       `json:"description"`
		Theme           *sites.Theme  `json:"theme"`
		Published       *bool         `json:"published"`
		Nav             *[]sites.Link `json:"nav"`
		Footer          *string       `json:"footer"`
		Logo            *string       `json:"logo"`
		RequireApproval *bool         `json:"require_approval"`
		Hub             *bool         `json:"hub"`
		HubID           *string       `json:"hub_id"`
		Archive         bool          `json:"archive"`
		Follow          *bool         `json:"follow"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 32<<10)).Decode(&in); err != nil {
		s.writeJSON(w, http.StatusBadRequest, map[string]string{"error": "malformed request"})
		return
	}
	need := core.AccessAdmin
	if in.Follow != nil && !in.Archive {
		need = core.AccessView
	}
	site, _, id, ok := s.siteAccess(w, r, need)
	if !ok {
		return
	}
	if in.Follow != nil {
		if err := s.sites.Follow(r.Context(), site.ID, id.PrincipalID, *in.Follow); err != nil {
			s.sitesErr(w, err)
			return
		}
		if need == core.AccessView {
			s.writeJSON(w, http.StatusOK, map[string]bool{"following": *in.Follow})
			return
		}
	}
	if in.Archive {
		if err := s.sites.Archive(r.Context(), id.OrgID, site.ID); err != nil {
			s.sitesErr(w, err)
			return
		}
		s.writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
		return
	}
	up, err := s.sites.Update(r.Context(), id.OrgID, id.Subjects, site.ID, sites.Settings{Title: in.Title, Description: in.Description, Theme: in.Theme, Published: in.Published,
		Nav: in.Nav, Footer: in.Footer, Logo: in.Logo, RequireApproval: in.RequireApproval, Hub: in.Hub, HubID: in.HubID})
	if err != nil {
		s.sitesErr(w, err)
		return
	}
	up.Level = string(core.AccessAdmin)
	s.writeJSON(w, http.StatusOK, up)
}

// getSitePage reads one page or news post, with its comments when asked; a reader opening it is counted.
func (s *Server) getSitePage(w http.ResponseWriter, r *http.Request) {
	site, lvl, id, ok := s.siteAccess(w, r, core.AccessView)
	if !ok {
		return
	}
	pg, err := s.sites.Page(r.Context(), site.ID, r.PathValue("slug"), id.PrincipalID, lvl.AtLeast(core.AccessEdit))
	if err != nil {
		s.sitesErr(w, err)
		return
	}
	if r.URL.Query().Get("view") == "1" && pg.Status == "published" {
		s.sites.CountView(r.Context(), pg.ID)
		pg.Views++
	}
	out := map[string]any{"page": pg}
	if r.URL.Query().Get("comments") == "1" {
		cs, _ := s.sites.Comments(r.Context(), pg.ID)
		out["comments"] = cs
	}
	s.writeJSON(w, http.StatusOK, out)
}

type sitePageIn struct {
	Title    string         `json:"title"`
	Blocks   []*sites.Block `json:"blocks"`
	Archive  bool           `json:"archive"`
	Kind     string         `json:"kind"`
	Status   string         `json:"status"`
	Draft    bool           `json:"draft"`
	Summary  *string        `json:"summary"`
	Thumb    *string        `json:"thumb"`
	Promoted *bool          `json:"promoted"`
	Note     string         `json:"note"`
	Announce bool           `json:"announce"`
	Template string         `json:"template"`
}

func (s *Server) postSitePage(w http.ResponseWriter, r *http.Request) {
	site, lvl, id, ok := s.siteAccess(w, r, core.AccessEdit)
	if !ok {
		return
	}
	var in sitePageIn
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 512<<10)).Decode(&in); err != nil {
		s.writeJSON(w, http.StatusBadRequest, map[string]string{"error": "malformed request"})
		return
	}
	slug := r.PathValue("slug")
	if in.Archive {
		if err := s.sites.ArchivePage(r.Context(), site.ID, slug); err != nil {
			s.sitesErr(w, err)
			return
		}
		s.writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
		return
	}
	if in.Template != "" && in.Blocks == nil {
		bl, err := s.sites.TemplateBlocks(r.Context(), id.OrgID, in.Template, in.Title, site.SpaceID)
		if err != nil {
			s.sitesErr(w, err)
			return
		}
		in.Blocks = bl
	}
	owner := lvl.AtLeast(core.AccessAdmin)
	if in.Promoted != nil && !owner {
		in.Promoted = nil
	}
	p, err := s.sites.SavePage(r.Context(), id.OrgID, site.ID, slug, in.Title, in.Blocks, sites.SaveOpts{Actor: id.PrincipalID, Owner: owner, Kind: in.Kind, Status: in.Status,
		AsDraft: in.Draft, Summary: in.Summary, Thumb: in.Thumb, Promote: in.Promoted, Note: in.Note})
	if err != nil {
		s.sitesErr(w, err)
		return
	}
	if in.Announce && p.Kind == "news" && p.Status == "published" {
		s.announceNews(r, id, site, p)
	}
	s.writeJSON(w, http.StatusOK, p)
}

// announceNews posts a news post to the Announcements channel, for the people who may post there; for anybody else it is left unsaid.
func (s *Server) announceNews(r *http.Request, id *auth.Identity, site *sites.Site, p *sites.Page) {
	if s.channels == nil {
		return
	}
	list, err := s.channels.List(r.Context(), id.OrgID, id.PrincipalID)
	if err != nil {
		return
	}
	for _, c := range list {
		if c.Slug == "announcements" {
			body := "**" + p.Title + "**\n" + p.Summary + "\n/sites/" + site.ID + "?page=" + p.Slug
			if _, err := s.channels.Post(r.Context(), id.OrgID, id.Subjects, channels.PostParams{ChannelID: c.ID, Body: strings.TrimSpace(body)}); err != nil {
				s.log.Info("news not announced", "error", err)
			}
			return
		}
	}
}

// postSitePageDo is what is done to a page: publish it, approve or send back a submitted change, discard a draft, promote news, like it, and comment.
func (s *Server) postSitePageDo(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Do       string `json:"do"`
		Note     string `json:"note"`
		Body     string `json:"body"`
		Comment  string `json:"comment"`
		Announce bool   `json:"announce"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 16<<10)).Decode(&in); err != nil {
		s.writeJSON(w, http.StatusBadRequest, map[string]string{"error": "malformed request"})
		return
	}
	need := core.AccessEdit
	switch in.Do {
	case "like", "unlike", "comment", "uncomment":
		need = core.AccessView
	case "approve", "reject", "promote", "unpromote":
		need = core.AccessAdmin
	}
	site, lvl, id, ok := s.siteAccess(w, r, need)
	if !ok {
		return
	}
	slug := r.PathValue("slug")
	pg, err := s.sites.Page(r.Context(), site.ID, slug, id.PrincipalID, lvl.AtLeast(core.AccessEdit))
	if err != nil {
		s.sitesErr(w, err)
		return
	}
	switch in.Do {
	case "publish":
		pg, err = s.sites.Publish(r.Context(), id.OrgID, site.ID, slug, id.PrincipalID, lvl.AtLeast(core.AccessAdmin))
		if err == nil && in.Announce && pg.Kind == "news" && pg.Status == "published" {
			s.announceNews(r, id, site, pg)
		}
	case "approve":
		pg, err = s.sites.Decide(r.Context(), id.OrgID, site.ID, slug, id.PrincipalID, true, in.Note)
	case "reject":
		pg, err = s.sites.Decide(r.Context(), id.OrgID, site.ID, slug, id.PrincipalID, false, in.Note)
	case "discard":
		if err = s.sites.DiscardDraft(r.Context(), site.ID, slug); err == nil {
			pg, err = s.sites.Page(r.Context(), site.ID, slug, id.PrincipalID, true)
			if errors.Is(err, sites.ErrNotFound) {
				s.writeJSON(w, http.StatusOK, map[string]bool{"gone": true})
				return
			}
		}
	case "promote", "unpromote":
		if err = s.sites.Promote(r.Context(), site.ID, slug, in.Do == "promote"); err == nil {
			pg, err = s.sites.Page(r.Context(), site.ID, slug, id.PrincipalID, true)
		}
	case "like", "unlike":
		if err = s.sites.Like(r.Context(), pg.ID, id.PrincipalID, in.Do == "like"); err == nil {
			pg, err = s.sites.Page(r.Context(), site.ID, slug, id.PrincipalID, lvl.AtLeast(core.AccessEdit))
		}
	case "comment":
		if err = s.sites.AddComment(r.Context(), pg.ID, id.PrincipalID, in.Body); err == nil {
			cs, _ := s.sites.Comments(r.Context(), pg.ID)
			s.writeJSON(w, http.StatusOK, map[string]any{"comments": cs})
			return
		}
	case "uncomment":
		if err = s.sites.DeleteComment(r.Context(), pg.ID, in.Comment, id.PrincipalID, lvl.AtLeast(core.AccessAdmin)); err == nil {
			cs, _ := s.sites.Comments(r.Context(), pg.ID)
			s.writeJSON(w, http.StatusOK, map[string]any{"comments": cs})
			return
		}
	default:
		s.writeJSON(w, http.StatusBadRequest, map[string]string{"error": "unknown action"})
		return
	}
	if err != nil {
		s.sitesErr(w, err)
		return
	}
	s.writeJSON(w, http.StatusOK, pg)
}

func (s *Server) getSiteVersions(w http.ResponseWriter, r *http.Request) {
	site, _, _, ok := s.siteAccess(w, r, core.AccessEdit)
	if !ok {
		return
	}
	if n := r.PathValue("n"); n != "" {
		v, err := strconv.Atoi(n)
		if err != nil {
			s.sitesErr(w, sites.ErrNotFound)
			return
		}
		ver, err := s.sites.VersionOf(r.Context(), site.ID, r.PathValue("slug"), v)
		if err != nil {
			s.sitesErr(w, err)
			return
		}
		s.writeJSON(w, http.StatusOK, ver)
		return
	}
	list, err := s.sites.Versions(r.Context(), site.ID, r.PathValue("slug"))
	if err != nil {
		s.sitesErr(w, err)
		return
	}
	s.writeJSON(w, http.StatusOK, map[string]any{"versions": list})
}

func (s *Server) postSiteRestore(w http.ResponseWriter, r *http.Request) {
	site, lvl, id, ok := s.siteAccess(w, r, core.AccessEdit)
	if !ok {
		return
	}
	var in struct {
		Version int `json:"version"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<10)).Decode(&in); err != nil {
		s.writeJSON(w, http.StatusBadRequest, map[string]string{"error": "malformed request"})
		return
	}
	p, err := s.sites.Restore(r.Context(), id.OrgID, site.ID, r.PathValue("slug"), in.Version, sites.SaveOpts{Actor: id.PrincipalID, Owner: lvl.AtLeast(core.AccessAdmin)})
	if err != nil {
		s.sitesErr(w, err)
		return
	}
	s.writeJSON(w, http.StatusOK, p)
}

// getSiteMembers lists who has the site by name, in the three SharePoint groups; postSiteMember gives or takes away a level.
func (s *Server) getSiteMembers(w http.ResponseWriter, r *http.Request) {
	site, _, id, ok := s.siteAccess(w, r, core.AccessAdmin)
	if !ok {
		return
	}
	m, err := s.sites.Members(r.Context(), site.ID)
	if err != nil {
		s.sitesErr(w, err)
		return
	}
	var people []map[string]string
	if list, err := s.docs.Assignable(r.Context(), id.OrgID); err == nil {
		for _, p := range list {
			if !p.Automation {
				people = append(people, map[string]string{"id": p.ID, "name": p.Name})
			}
		}
	}
	s.writeJSON(w, http.StatusOK, map[string]any{"members": m, "people": people, "department": site.SpaceName})
}

func (s *Server) postSiteMember(w http.ResponseWriter, r *http.Request) {
	site, _, id, ok := s.siteAccess(w, r, core.AccessAdmin)
	if !ok {
		return
	}
	var in struct{ Subject, Level string }
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<10)).Decode(&in); err != nil {
		s.writeJSON(w, http.StatusBadRequest, map[string]string{"error": "malformed request"})
		return
	}
	if err := s.sites.SetMember(r.Context(), id.OrgID, id.PrincipalID, site.ID, in.Subject, in.Level); err != nil {
		s.sitesErr(w, err)
		return
	}
	m, _ := s.sites.Members(r.Context(), site.ID)
	s.writeJSON(w, http.StatusOK, map[string]any{"members": m})
}

func (s *Server) getSiteNews(w http.ResponseWriter, r *http.Request) {
	site, _, id, ok := s.siteAccess(w, r, core.AccessView)
	if !ok {
		return
	}
	limit, _ := strconv.Atoi(r.URL.Query().Get("limit"))
	n, err := s.sites.News(r.Context(), id.OrgID, id.Subjects, site.ID, r.URL.Query().Get("scope"), limit)
	if err != nil {
		s.sitesErr(w, err)
		return
	}
	s.writeJSON(w, http.StatusOK, map[string]any{"news": n})
}

// getSiteSearch searches one site, or every site the person may read when the address names none.
func (s *Server) getSiteSearch(w http.ResponseWriter, r *http.Request) {
	id := auth.From(r.Context())
	siteID := ""
	if r.PathValue("id") != "" {
		site, _, _, ok := s.siteAccess(w, r, core.AccessView)
		if !ok {
			return
		}
		siteID = site.ID
	}
	hits, err := s.sites.Search(r.Context(), id.OrgID, id.Subjects, r.URL.Query().Get("q"), siteID, 30)
	if err != nil {
		s.sitesErr(w, err)
		return
	}
	type hit struct {
		SiteID    string `json:"site_id"`
		SiteTitle string `json:"site_title"`
		Slug      string `json:"slug"`
		Title     string `json:"title"`
		Kind      string `json:"kind"`
		Snippet   string `json:"snippet"`
	}
	out := []hit{}
	for _, h := range hits {
		out = append(out, hit{h.SiteID, h.SiteTitle, h.Slug, h.Title, h.Kind, h.Snippet})
	}
	s.writeJSON(w, http.StatusOK, map[string]any{"hits": out})
}

// getSiteRefs is what a library or a list can point at: the folders and departments the person can open, and their own saved views.
func (s *Server) getSiteRefs(w http.ResponseWriter, r *http.Request) {
	id := auth.From(r.Context())
	type ref struct {
		ID   string `json:"id"`
		Name string `json:"name"`
	}
	folders, vs := []ref{}, []ref{}
	if s.plant != nil {
		if sp, err := s.plant.SpaceTree(r.Context(), id.OrgID, id.Subjects); err == nil {
			for _, x := range sp {
				folders = append(folders, ref{x.ID, x.Path})
			}
		}
	}
	if list, err := s.views.List(r.Context(), id.OrgID, id.PrincipalID); err == nil {
		for _, v := range list {
			vs = append(vs, ref{v.ID, v.Name})
		}
	}
	s.writeJSON(w, http.StatusOK, map[string]any{"folders": folders, "views": vs})
}

// postSiteRender draws Markdown for the builder's preview, escaped.
func (s *Server) postSiteRender(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Text string `json:"text"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 64<<10)).Decode(&in); err != nil {
		s.writeJSON(w, http.StatusBadRequest, map[string]string{"error": "malformed request"})
		return
	}
	s.writeJSON(w, http.StatusOK, map[string]string{"html": sites.Render(in.Text)})
}

func (s *Server) postSiteTemplate(w http.ResponseWriter, r *http.Request) {
	id := auth.From(r.Context())
	var in struct {
		Name   string         `json:"name"`
		Kind   string         `json:"kind"`
		Blocks []*sites.Block `json:"blocks"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 512<<10)).Decode(&in); err != nil {
		s.writeJSON(w, http.StatusBadRequest, map[string]string{"error": "malformed request"})
		return
	}
	t, err := s.sites.SaveTemplate(r.Context(), id.OrgID, id.PrincipalID, in.Name, in.Kind, in.Blocks)
	if err != nil {
		s.sitesErr(w, err)
		return
	}
	s.writeJSON(w, http.StatusOK, t)
}

// getSitePart is the data a web part draws, read as the person: a library lists the documents they may open in a folder, a list runs a saved view or lists
// the work in a folder, events are what is on their calendar, people are who works in the site. Nothing is shown that they could not open themselves.
func (s *Server) getSitePart(w http.ResponseWriter, r *http.Request) {
	site, _, id, ok := s.siteAccess(w, r, core.AccessView)
	if !ok {
		return
	}
	q := r.URL.Query()
	limit, _ := strconv.Atoi(q.Get("limit"))
	if limit < 1 || limit > 25 {
		limit = 5
	}
	ref := q.Get("ref")
	if ref == "" {
		ref = site.SpaceID
	}
	ctx := r.Context()
	type item struct {
		ID      string `json:"id"`
		Title   string `json:"title"`
		Kind    string `json:"kind,omitempty"`
		Href    string `json:"href,omitempty"`
		Status  string `json:"status,omitempty"`
		Due     string `json:"due,omitempty"`
		Updated string `json:"updated,omitempty"`
		Role    string `json:"role,omitempty"`
		Place   string `json:"place,omitempty"`
	}
	out := []item{}
	more := ""
	switch r.PathValue("part") {
	case "library":
		more = "/files"
		var rows []*docs.Row
		sp := &ref
		if ref == "" {
			sp = nil
		} else {
			more = "/files?space=" + url.QueryEscape(ref)
		}
		for _, k := range []string{docs.KindDoc, docs.KindSheet, docs.KindDeck, docs.KindPDF} {
			got, err := s.docs.Search(ctx, id.OrgID, id.Subjects, docs.Query{Kind: k, SpaceID: sp, Light: true, Limit: limit})
			if err != nil {
				s.log.Error("site library", "error", err)
				continue
			}
			rows = append(rows, got...)
		}
		sort.Slice(rows, func(i, j int) bool { return rows[i].UpdatedAt.After(rows[j].UpdatedAt) })
		if len(rows) > limit {
			rows = rows[:limit]
		}
		for _, d := range rows {
			fr := fileRow(d.Document)
			out = append(out, item{ID: d.ID, Title: fr.Title, Kind: fr.KindLabel, Href: fr.Href, Updated: d.UpdatedAt.Format(time.RFC3339)})
		}
	case "list", "recent":
		qy := docs.Query{Light: true, Limit: limit}
		if ref != "" {
			if v, err := s.views.Get(ctx, id.OrgID, id.PrincipalID, ref); err == nil && v != nil && r.PathValue("part") == "list" {
				qy = v.Query
				qy.Light, qy.Limit = true, limit
				more = "/views/" + v.ID
			} else {
				qy.SpaceID = &ref
				more = "/documents?space=" + url.QueryEscape(ref)
			}
		}
		if k := q.Get("kind"); k == "task" || k == "doc" || k == "wiki" {
			qy.Kind = k
		}
		if more == "" {
			more = "/documents"
		}
		if qy.Kind == docs.KindTask && !qy.Closed {
			qy.Filters = append(append([]docs.Filter{}, qy.Filters...), docs.Filter{Field: docs.Col("status"), Op: docs.OpIsNot, Values: []string{docs.StatusDone}},
				docs.Filter{Field: docs.Col("status"), Op: docs.OpIsNot, Values: []string{docs.StatusCancelled}})
		}
		rows, err := s.docs.Search(ctx, id.OrgID, id.Subjects, qy)
		if err != nil {
			s.log.Error("site list", "error", err)
			rows = nil
		}
		if r.PathValue("part") == "recent" {
			sort.Slice(rows, func(i, j int) bool { return rows[i].UpdatedAt.After(rows[j].UpdatedAt) })
		}
		for _, d := range rows {
			if len(out) >= limit {
				break
			}
			it := item{ID: d.ID, Title: d.Title, Kind: d.Kind, Href: "/documents/" + d.ID, Updated: d.UpdatedAt.Format(time.RFC3339)}
			if d.Task != nil {
				it.Status = d.Task.Status
				if d.Task.DueAt != nil {
					it.Due = d.Task.DueAt.Format("2006-01-02")
				}
			} else if fr := fileRow(d.Document); fr.Href != "" {
				it.Href = fr.Href
			}
			if it.Title == "" {
				it.Title = "Untitled"
			}
			out = append(out, it)
		}
	case "events":
		more = "/calendar"
		if s.calendar != nil {
			now := time.Now()
			es, err := s.calendar.Between(ctx, id.OrgID, id.PrincipalID, now, now.AddDate(0, 0, 30))
			if err == nil {
				for _, e := range es {
					if e.Kind != cal.KindEvent || (site.SpaceID != "" && e.SpaceID != "" && e.SpaceID != site.SpaceID) || e.Masked {
						continue
					}
					out = append(out, item{ID: e.ID, Title: e.Title, Updated: e.StartsAt.Format(time.RFC3339), Place: e.Place, Href: "/calendar", Status: strconv.FormatBool(e.AllDay)})
					if len(out) >= limit {
						break
					}
				}
			}
		}
	case "people":
		more = "/people"
		ps, err := s.sites.People(ctx, site.ID, site.SpaceID, limit)
		if err == nil {
			for _, p := range ps {
				out = append(out, item{ID: p.ID, Title: p.Name, Role: p.Role})
			}
		}
	default:
		s.sitesErr(w, sites.ErrNotFound)
		return
	}
	s.writeJSON(w, http.StatusOK, map[string]any{"items": out, "more": more})
}

var sitesFileID = regexp.MustCompile(`^[0-9a-f-]{36}$`)

var siteImageTypes = map[string]bool{"image/png": true, "image/jpeg": true, "image/gif": true, "image/webp": true}

// postSiteImage keeps a picture for a site's builder and answers with its file id.
func (s *Server) postSiteImage(w http.ResponseWriter, r *http.Request) {
	_, _, id, ok := s.siteAccess(w, r, core.AccessEdit)
	if !ok {
		return
	}
	r.Body = http.MaxBytesReader(w, r.Body, 12<<20)
	data, err := io.ReadAll(r.Body)
	if err != nil || len(data) == 0 {
		s.writeJSON(w, http.StatusBadRequest, map[string]string{"error": "no picture was sent, or it is over 10 MB"})
		return
	}
	ct := http.DetectContentType(data)
	if !siteImageTypes[ct] {
		s.writeJSON(w, http.StatusUnsupportedMediaType, map[string]string{"error": "send a PNG, JPEG, GIF or WebP picture"})
		return
	}
	stored, err := s.files.Upload(r.Context(), id.OrgID, id.PrincipalID, "site-picture", ct, int64(len(data)), bytes.NewReader(data))
	if err != nil {
		s.log.Error("site picture", "error", err)
		s.writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "the picture could not be kept"})
		return
	}
	s.writeJSON(w, http.StatusOK, map[string]string{"file": stored.ID})
}

// getSiteImagePreview shows a site's pictures to the people who may read the site: the ones its pages and logo hold, and the uploader's own before they are
// placed.
func (s *Server) getSiteImagePreview(w http.ResponseWriter, r *http.Request) {
	site, _, id, ok := s.siteAccess(w, r, core.AccessView)
	if !ok {
		return
	}
	fid := r.PathValue("fid")
	meta, rc, err := s.files.Open(r.Context(), id.OrgID, fid)
	if err != nil || !siteImageTypes[strings.ToLower(meta.ContentType)] || !sitesFileID.MatchString(fid) {
		http.NotFound(w, r)
		return
	}
	defer rc.Close()
	if meta.UploadedBy != id.PrincipalID && !s.sites.HoldsFile(r.Context(), site.ID, fid) {
		http.NotFound(w, r)
		return
	}
	w.Header().Set("Content-Type", meta.ContentType)
	w.Header().Set("Cache-Control", "private, no-store")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	_, _ = io.Copy(w, rc)
}

// ---- the public site ---------------------------------------------------------------------------------------------------------------

type blocksCtx struct {
	Blocks []*sites.Block
	Slug   string
}
type blockCtx struct {
	B    *sites.Block
	Slug string
}

var siteFuncs = template.FuncMap{
	"dict2":  func(b []*sites.Block, slug string) blocksCtx { return blocksCtx{b, slug} },
	"dict2b": func(b *sites.Block, slug string) blockCtx { return blockCtx{b, slug} },
	"yt":     sites.YouTubeID,
	"md":     func(src string) template.HTML { return template.HTML(markdown.Render(src, markdown.Options{})) },
	"href": func(slug, u string) string {
		if strings.HasPrefix(u, "/") {
			return u
		}
		if p, err := url.Parse(u); err == nil && p.Scheme == "" {
			return "/s/" + slug + "/" + strings.TrimSpace(u)
		}
		return u
	},
}

var publicSiteTmpl = template.Must(template.New("pubsite").Funcs(siteFuncs).Parse(`<!doctype html><html lang="en"><head><meta charset="utf-8"><meta name="viewport" content="width=device-width,initial-scale=1">
<meta name="robots" content="noindex"><title>{{.Page.Title}} - {{.Site.Title}}</title>
<style>:root{--accent:{{.Accent}}}body{font:17px/1.6 {{.Font}};margin:0;color:#1a1a1a;background:#fff}header{border-bottom:3px solid var(--accent);padding:.8rem 1rem;display:flex;gap:1.2rem;flex-wrap:wrap;align-items:baseline}
header b{font-size:1.15rem}header a{color:inherit;text-decoration:none}header a.on{border-bottom:2px solid var(--accent)}main{max-width:52rem;margin:0 auto;padding:1.2rem 1rem 3rem}
h1,h2,h3{line-height:1.2}p{white-space:pre-wrap;margin:.6rem 0}img{max-width:100%;height:auto;border-radius:6px}.center{text-align:center}.btn{display:inline-block;padding:.6rem 1.1rem;background:var(--accent);color:#fff;border-radius:6px;text-decoration:none;margin:.5rem 0}
.hero{padding:3rem 1.2rem;border-radius:10px;background:var(--accent) center/cover;color:#fff;margin:.6rem 0}.hero h1{margin:.2rem 0}.callout{border-left:4px solid var(--accent);background:#8881;padding:.6rem 1rem;margin:.8rem 0;border-radius:6px}.callout.warn{border-color:#c2410c}.callout.good{border-color:#15803d}.ql ul{list-style:none;padding:0;margin:0;display:grid;gap:.3rem}.rich p{margin:.6rem 0}
.cols{display:grid;gap:1.2rem;grid-template-columns:repeat(var(--n),minmax(0,1fr))}hr{border:0;border-top:1px solid #ccc;margin:1.5rem 0}.video{position:relative;padding-top:56.25%;margin:.8rem 0}.video iframe{position:absolute;inset:0;width:100%;height:100%;border:0}
@media(max-width:640px){.cols{grid-template-columns:1fr}}@media(prefers-color-scheme:dark){body{background:#151515;color:#eee}hr{border-color:#444}}</style></head><body>
<header><b><a href="/s/{{.Site.Slug}}">{{.Site.Title}}</a></b>{{range .Site.Pages}}<a href="/s/{{$.Site.Slug}}{{if ne .Slug "home"}}/{{.Slug}}{{end}}"{{if eq .Slug $.Page.Slug}} class="on"{{end}}>{{.Title}}</a>{{end}}</header>
<main>{{template "blocks" dict2 .Page.Blocks .Site.Slug}}</main></body></html>
{{define "blocks"}}{{$slug := .Slug}}{{range .Blocks}}{{template "block" dict2b . $slug}}{{end}}{{end}}
{{define "block"}}{{$slug := .Slug}}{{with .B}}{{if eq .Type "heading"}}{{if eq .Level 1}}<h1{{if eq .Align "center"}} class="center"{{end}}>{{.Text}}</h1>{{else if eq .Level 2}}<h2{{if eq .Align "center"}} class="center"{{end}}>{{.Text}}</h2>{{else}}<h3{{if eq .Align "center"}} class="center"{{end}}>{{.Text}}</h3>{{end}}
{{else if eq .Type "text"}}<p{{if eq .Align "center"}} class="center"{{end}}>{{.Text}}</p>
{{else if eq .Type "image"}}<p{{if eq .Align "center"}} class="center"{{end}}><img src="/s/{{$slug}}/img/{{.File}}" alt="{{.Alt}}" loading="lazy"></p>
{{else if eq .Type "button"}}<p{{if eq .Align "center"}} class="center"{{end}}><a class="btn" href="{{href $slug .URL}}">{{.Label}}</a></p>
{{else if eq .Type "video"}}<div class="video"><iframe src="https://www.youtube-nocookie.com/embed/{{yt .URL}}" title="Video" allowfullscreen loading="lazy" referrerpolicy="no-referrer"></iframe></div>
{{else if eq .Type "divider"}}<hr>
{{else if eq .Type "richtext"}}<div class="rich{{if eq .Align "center"}} center{{end}}">{{md .Text}}</div>
{{else if eq .Type "hero"}}<section class="hero"{{if .File}} style="background-image:linear-gradient(#0008,#0008),url('/s/{{$slug}}/img/{{.File}}')"{{end}}><h1>{{.Title}}</h1>{{if .Text}}<p>{{.Text}}</p>{{end}}{{if .URL}}<a class="btn" href="{{href $slug .URL}}">{{.Label}}</a>{{end}}</section>
{{else if eq .Type "callout"}}<aside class="callout {{.Tone}}">{{if .Title}}<b>{{.Title}}</b>{{end}}{{if .Text}}<p>{{.Text}}</p>{{end}}{{if .URL}}<a class="btn" href="{{href $slug .URL}}">{{.Label}}</a>{{end}}</aside>
{{else if eq .Type "quicklinks"}}<nav class="ql">{{if .Title}}<h3>{{.Title}}</h3>{{end}}<ul>{{range .Links}}{{if .URL}}<li><a href="{{href $slug .URL}}">{{.Label}}</a></li>{{end}}{{end}}</ul></nav>
{{else if eq .Type "spacer"}}<div style="height:{{.Size}}rem"></div>
{{else if eq .Type "columns"}}<div class="cols" style="--n:{{len .Cols}}">{{range .Cols}}<div>{{template "blocks" dict2 . $slug}}</div>{{end}}</div>{{end}}{{end}}{{end}}`))

func siteHeaders(w http.ResponseWriter) {
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("Content-Security-Policy", "default-src 'none'; style-src 'unsafe-inline'; img-src 'self'; frame-src https://www.youtube-nocookie.com; base-uri 'none'; form-action 'none'; frame-ancestors 'none'")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("Referrer-Policy", "no-referrer")
}

func (s *Server) getPublicSite(w http.ResponseWriter, r *http.Request) {
	if s.sites == nil {
		http.NotFound(w, r)
		return
	}
	site, err := s.sites.Published(r.Context(), r.PathValue("slug"))
	if err != nil {
		http.NotFound(w, r)
		return
	}
	want := r.PathValue("page")
	if want == "" {
		want = "home"
	}
	var pg *sites.Page
	for _, p := range site.Pages {
		if p.Slug == want {
			pg = p
		}
	}
	if pg == nil {
		http.NotFound(w, r)
		return
	}
	siteHeaders(w)
	_ = publicSiteTmpl.Execute(w, map[string]any{"Site": site, "Page": pg, "Accent": template.CSS(site.Theme.Color), "Font": template.CSS(sites.Fonts[site.Theme.Font])})
}

// getPublicSiteImage serves a picture only to a site that shows it.
func (s *Server) getPublicSiteImage(w http.ResponseWriter, r *http.Request) {
	if s.sites == nil || !sitesFileID.MatchString(r.PathValue("fid")) || !s.sites.UsesFile(r.Context(), r.PathValue("slug"), r.PathValue("fid")) {
		http.NotFound(w, r)
		return
	}
	site, err := s.sites.Published(r.Context(), r.PathValue("slug"))
	if err != nil {
		http.NotFound(w, r)
		return
	}
	_ = site
	org, ok := s.sites.OrgOf(r.Context(), r.PathValue("slug"))
	if !ok {
		http.NotFound(w, r)
		return
	}
	meta, rc, err := s.files.Open(r.Context(), org, r.PathValue("fid"))
	if err != nil || !siteImageTypes[strings.ToLower(meta.ContentType)] {
		http.NotFound(w, r)
		return
	}
	defer rc.Close()
	w.Header().Set("Content-Type", meta.ContentType)
	w.Header().Set("Cache-Control", "public, max-age=300")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	_, _ = io.Copy(w, rc)
}
