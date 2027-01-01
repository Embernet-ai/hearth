package web

// The workspace suite on screen: retention, legal hold and eDiscovery, the usage report, signed-in devices, rooms and booking
// pages, and the team wiki. The service is internal/workspace; this file is only the pages and the forms. The public booking
// page and the published wiki page are server-drawn HTML, because the person on the other end has no session.

import (
	"errors"
	"html/template"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/Embernet-ai/hearth/internal/auth"
	"github.com/Embernet-ai/hearth/internal/platform/markdown"
	"github.com/Embernet-ai/hearth/internal/workspace"
)

// WSPage is the data of every workspace page. Each page fills the part it draws.
type WSPage struct {
	Admin    bool
	Scopes   []string
	Policies []workspace.Policy
	Holds    []workspace.Hold
	Swept    map[string]int
	Ran      string
	People   []auth.Person

	Matters []workspace.Matter
	Matter  *workspace.Matter
	Folders []workspace.Folder

	Term, Custodian, From, To string
	Hits                      []workspace.Hit
	Searched                  bool
	CSVURL                    string

	Usage  []workspace.UsageRow
	Totals workspace.UsageTotals
	Bytes  string

	Devices []workspace.Device

	Rooms    []workspace.Resource
	Bookings []workspace.Booking
	Day      string
	Pages    []workspace.BookingPage
	BookBase string

	Tree      []wikiRow
	Wiki      *workspace.WikiPage
	WikiMD    template.HTML
	History   []workspace.WikiRevision
	Parents   []workspace.WikiPage
	Editing   bool
	PublicURL string
}

type wikiRow struct {
	workspace.WikiPage
	Depth int
}

// archiveVerb says whether the {verb} of an archive route is archive (true) or restore (false); ok is false for anything else.
func archiveVerb(r *http.Request) (archive, ok bool) {
	switch r.PathValue("verb") {
	case "archive":
		return true, true
	case "restore":
		return false, true
	}
	return false, false
}

func (s *Server) wsOn(w http.ResponseWriter, r *http.Request) bool {
	if s.ws == nil {
		s.fail(w, r, http.StatusNotFound, "this deployment does not have the workspace pages")
		return false
	}
	return true
}

// wsErr answers a service error with the status it means.
func (s *Server) wsErr(w http.ResponseWriter, r *http.Request, err error) {
	switch {
	case errors.Is(err, workspace.ErrNotAdmin):
		s.fail(w, r, http.StatusForbidden, err.Error())
	case errors.Is(err, workspace.ErrInvalid):
		s.fail(w, r, http.StatusBadRequest, strings.TrimPrefix(err.Error(), "that is not valid: "))
	case errors.Is(err, workspace.ErrNotFound):
		s.fail(w, r, http.StatusNotFound, "that does not exist, or it is not yours to change")
	case errors.Is(err, workspace.ErrConflict):
		s.fail(w, r, http.StatusConflict, strings.TrimPrefix(err.Error(), "that is already taken: "))
	default:
		s.log.ErrorContext(r.Context(), "workspace", "error", err)
		s.fail(w, r, http.StatusInternalServerError, "that did not work, and it has been logged")
	}
}

// wsAdmin is the person's identity if they are an admin, and answers 403 if not.
func (s *Server) wsAdmin(w http.ResponseWriter, r *http.Request) (*auth.Identity, bool) {
	if !s.wsOn(w, r) {
		return nil, false
	}
	id := auth.From(r.Context())
	if !s.ws.IsAdmin(r.Context(), id.OrgID, id.PrincipalID) {
		s.fail(w, r, http.StatusForbidden, workspace.ErrNotAdmin.Error())
		return nil, false
	}
	return id, true
}

func wsDay(v string) (time.Time, bool) {
	t, err := time.ParseInLocation("2006-01-02", strings.TrimSpace(v), time.Local)
	return t, err == nil
}

// ---- retention and legal hold ----

func (s *Server) getRetention(w http.ResponseWriter, r *http.Request) {
	id, ok := s.wsAdmin(w, r)
	if !ok {
		return
	}
	ctx := r.Context()
	pols, err := s.ws.Policies(ctx, id.OrgID)
	if err == nil {
		var holds []workspace.Hold
		var swept map[string]int
		if holds, err = s.ws.Holds(ctx, id.OrgID, true); err == nil {
			if swept, err = s.ws.SweptCount(ctx, id.OrgID); err == nil {
				s.render(w, r, "retention", page{Title: "Retention and legal hold", WS: &WSPage{Admin: true, Scopes: workspace.Scopes,
					Policies: pols, Holds: holds, Swept: swept, People: s.owners(r), Ran: r.URL.Query().Get("ran")}})
				return
			}
		}
	}
	s.wsErr(w, r, err)
}

func (s *Server) postRetentionPolicy(w http.ResponseWriter, r *http.Request) {
	id, ok := s.wsAdmin(w, r)
	if !ok {
		return
	}
	days, _ := strconv.Atoi(strings.TrimSpace(r.FormValue("days")))
	if _, err := s.ws.SetPolicy(r.Context(), id.OrgID, id.PrincipalID, r.FormValue("scope"), days, r.FormValue("enabled") != ""); err != nil {
		s.wsErr(w, r, err)
		return
	}
	http.Redirect(w, r, "/settings/retention", http.StatusSeeOther)
}

func (s *Server) postRetentionPolicyRemove(w http.ResponseWriter, r *http.Request) {
	id, ok := s.wsAdmin(w, r)
	if !ok {
		return
	}
	if err := s.ws.RemovePolicy(r.Context(), id.OrgID, id.PrincipalID, r.PathValue("id")); err != nil {
		s.wsErr(w, r, err)
		return
	}
	http.Redirect(w, r, "/settings/retention", http.StatusSeeOther)
}

func (s *Server) postRetentionSweep(w http.ResponseWriter, r *http.Request) {
	id, ok := s.wsAdmin(w, r)
	if !ok {
		return
	}
	got, err := s.ws.SweepNow(r.Context(), id.OrgID, id.PrincipalID)
	if err != nil {
		s.wsErr(w, r, err)
		return
	}
	var parts []string
	for _, sc := range workspace.Scopes {
		if n, ok := got[sc]; ok {
			parts = append(parts, strconv.Itoa(n)+" "+sc)
		}
	}
	http.Redirect(w, r, "/settings/retention?ran="+strings.ReplaceAll(strings.Join(parts, ", "), " ", "+"), http.StatusSeeOther)
}

func (s *Server) postRetentionRestore(w http.ResponseWriter, r *http.Request) {
	id, ok := s.wsAdmin(w, r)
	if !ok {
		return
	}
	if _, err := s.ws.RestoreSwept(r.Context(), id.OrgID, id.PrincipalID, r.FormValue("scope")); err != nil {
		s.wsErr(w, r, err)
		return
	}
	http.Redirect(w, r, "/settings/retention", http.StatusSeeOther)
}

func (s *Server) postHold(w http.ResponseWriter, r *http.Request) {
	id, ok := s.wsAdmin(w, r)
	if !ok {
		return
	}
	in := workspace.HoldInput{Name: r.FormValue("name"), Matter: r.FormValue("matter"), Custodians: r.Form["custodian"]}
	if t, ok := wsDay(r.FormValue("from")); ok {
		in.From = &t
	}
	if t, ok := wsDay(r.FormValue("to")); ok {
		t = t.Add(24*time.Hour - time.Second)
		in.To = &t
	}
	if _, err := s.ws.PlaceHold(r.Context(), id.OrgID, id.PrincipalID, in); err != nil {
		s.wsErr(w, r, err)
		return
	}
	http.Redirect(w, r, "/settings/retention", http.StatusSeeOther)
}

func (s *Server) postHoldRelease(w http.ResponseWriter, r *http.Request) {
	id, ok := s.wsAdmin(w, r)
	if !ok {
		return
	}
	if err := s.ws.ReleaseHold(r.Context(), id.OrgID, id.PrincipalID, r.PathValue("id")); err != nil {
		s.wsErr(w, r, err)
		return
	}
	http.Redirect(w, r, "/settings/retention", http.StatusSeeOther)
}

// ---- eDiscovery ----

func (s *Server) discoveryQuery(r *http.Request) workspace.DiscoveryQuery {
	q := r.URL.Query()
	dq := workspace.DiscoveryQuery{Term: q.Get("term")}
	if c := strings.TrimSpace(q.Get("custodian")); c != "" {
		dq.Custodians = []string{c}
	}
	if t, ok := wsDay(q.Get("from")); ok {
		dq.From = &t
	}
	if t, ok := wsDay(q.Get("to")); ok {
		t = t.Add(24*time.Hour - time.Second)
		dq.To = &t
	}
	return dq
}

func (s *Server) getDiscovery(w http.ResponseWriter, r *http.Request) {
	id, ok := s.wsAdmin(w, r)
	if !ok {
		return
	}
	q := r.URL.Query()
	p := &WSPage{Admin: true, Term: q.Get("term"), Custodian: q.Get("custodian"), From: q.Get("from"), To: q.Get("to"), People: s.owners(r)}
	if r.URL.RawQuery != "" && (strings.TrimSpace(p.Term) != "" || p.Custodian != "") {
		hits, err := s.ws.Discover(r.Context(), id.OrgID, id.PrincipalID, s.discoveryQuery(r))
		if err != nil {
			s.wsErr(w, r, err)
			return
		}
		p.Hits, p.Searched = hits, true
		p.CSVURL = "/settings/ediscovery.csv?" + r.URL.RawQuery
	}
	s.render(w, r, "ediscovery", page{Title: "eDiscovery", WS: p})
}

func (s *Server) getDiscoveryCSV(w http.ResponseWriter, r *http.Request) {
	id, ok := s.wsAdmin(w, r)
	if !ok {
		return
	}
	hits, err := s.ws.Discover(r.Context(), id.OrgID, id.PrincipalID, s.discoveryQuery(r))
	if err != nil {
		s.wsErr(w, r, err)
		return
	}
	w.Header().Set("Content-Type", "text/csv; charset=utf-8")
	w.Header().Set("Content-Disposition", `attachment; filename="ediscovery.csv"`)
	_ = workspace.WriteDiscoveryCSV(w, hits)
}

// ---- usage and devices ----

func (s *Server) usageRange(r *http.Request) (time.Time, time.Time) {
	to := time.Now().Add(time.Hour)
	from := to.AddDate(0, 0, -30)
	if t, ok := wsDay(r.URL.Query().Get("from")); ok {
		from = t
	}
	if t, ok := wsDay(r.URL.Query().Get("to")); ok {
		to = t.Add(24 * time.Hour)
	}
	return from, to
}

func humanBytes(n int64) string {
	const u = 1024
	if n < u {
		return strconv.FormatInt(n, 10) + " B"
	}
	div, exp := int64(u), 0
	for m := n / u; m >= u; m /= u {
		div *= u
		exp++
	}
	return strconv.FormatFloat(float64(n)/float64(div), 'f', 1, 64) + " " + string("KMGTPE"[exp]) + "B"
}

func (s *Server) getUsage(w http.ResponseWriter, r *http.Request) {
	id, ok := s.wsAdmin(w, r)
	if !ok {
		return
	}
	from, to := s.usageRange(r)
	rows, tot, err := s.ws.Usage(r.Context(), id.OrgID, id.PrincipalID, from, to)
	if err != nil {
		s.wsErr(w, r, err)
		return
	}
	s.render(w, r, "usage", page{Title: "Usage report", WS: &WSPage{Admin: true, Usage: rows, Totals: tot, Bytes: humanBytes(tot.StorageBytes),
		From: from.Format("2006-01-02"), To: to.Add(-24 * time.Hour).Format("2006-01-02"), CSVURL: "/settings/usage.csv?" + r.URL.RawQuery}})
}

func (s *Server) getUsageCSV(w http.ResponseWriter, r *http.Request) {
	id, ok := s.wsAdmin(w, r)
	if !ok {
		return
	}
	from, to := s.usageRange(r)
	rows, _, err := s.ws.Usage(r.Context(), id.OrgID, id.PrincipalID, from, to)
	if err != nil {
		s.wsErr(w, r, err)
		return
	}
	w.Header().Set("Content-Type", "text/csv; charset=utf-8")
	w.Header().Set("Content-Disposition", `attachment; filename="usage.csv"`)
	_ = workspace.WriteUsageCSV(w, rows)
}

func (s *Server) getDevices(w http.ResponseWriter, r *http.Request) {
	if !s.wsOn(w, r) {
		return
	}
	id := auth.From(r.Context())
	list, err := s.ws.Devices(r.Context(), id.OrgID, id.PrincipalID)
	if err != nil {
		s.wsErr(w, r, err)
		return
	}
	s.render(w, r, "devices", page{Title: "Devices", WS: &WSPage{Admin: s.ws.IsAdmin(r.Context(), id.OrgID, id.PrincipalID), Devices: list}})
}

func (s *Server) postDeviceRevoke(w http.ResponseWriter, r *http.Request) {
	if !s.wsOn(w, r) {
		return
	}
	id := auth.From(r.Context())
	if err := s.ws.RevokeDevice(r.Context(), id.OrgID, id.PrincipalID, r.FormValue("device")); err != nil {
		s.wsErr(w, r, err)
		return
	}
	http.Redirect(w, r, "/settings/devices", http.StatusSeeOther)
}

// ---- rooms ----

// roomsData reads the room booking screen. False means the answer was already written.
func (s *Server) roomsData(w http.ResponseWriter, r *http.Request) (*WSPage, bool) {
	if !s.wsOn(w, r) {
		return nil, false
	}
	id := auth.From(r.Context())
	day := time.Now()
	if t, ok := wsDay(r.URL.Query().Get("day")); ok {
		day = t
	}
	day = time.Date(day.Year(), day.Month(), day.Day(), 0, 0, 0, 0, time.Local)
	rooms, err := s.ws.Resources(r.Context(), id.OrgID, false)
	if err != nil {
		s.wsErr(w, r, err)
		return nil, false
	}
	bs, err := s.ws.Bookings(r.Context(), id.OrgID, "", day, day.AddDate(0, 0, 7), false)
	if err != nil {
		s.wsErr(w, r, err)
		return nil, false
	}
	return &WSPage{Admin: s.ws.IsAdmin(r.Context(), id.OrgID, id.PrincipalID), Rooms: rooms, Bookings: bs, Day: day.Format("2006-01-02")}, true
}

// getRooms sends the old Rooms address to room booking inside Chat.
func (s *Server) getRooms(w http.ResponseWriter, r *http.Request) {
	to := "/chat/booking"
	if d := r.URL.Query().Get("day"); d != "" {
		to += "?day=" + url.QueryEscape(d)
	}
	http.Redirect(w, r, to, http.StatusSeeOther)
}

func (s *Server) postRoomAdd(w http.ResponseWriter, r *http.Request) {
	id, ok := s.wsAdmin(w, r)
	if !ok {
		return
	}
	cap, _ := strconv.Atoi(strings.TrimSpace(r.FormValue("capacity")))
	if _, err := s.ws.AddResource(r.Context(), id.OrgID, id.PrincipalID, workspace.Resource{Name: r.FormValue("name"), Kind: r.FormValue("kind"),
		Capacity: cap, Location: r.FormValue("location")}); err != nil {
		s.wsErr(w, r, err)
		return
	}
	http.Redirect(w, r, "/chat/booking", http.StatusSeeOther)
}

func (s *Server) postRoomArchive(w http.ResponseWriter, r *http.Request) {
	arch, vok := archiveVerb(r)
	if !vok {
		s.fail(w, r, http.StatusNotFound, "no such page")
		return
	}
	id, ok := s.wsAdmin(w, r)
	if !ok {
		return
	}
	if err := s.ws.SetResourceArchived(r.Context(), id.OrgID, id.PrincipalID, r.PathValue("id"), arch); err != nil {
		s.wsErr(w, r, err)
		return
	}
	http.Redirect(w, r, "/chat/booking", http.StatusSeeOther)
}

func (s *Server) postRoomBook(w http.ResponseWriter, r *http.Request) {
	if !s.wsOn(w, r) {
		return
	}
	id := auth.From(r.Context())
	from, e1 := parseWhen(r.FormValue("starts"), false, s.loc(r))
	to, e2 := parseWhen(r.FormValue("ends"), false, s.loc(r))
	if e1 != nil || e2 != nil {
		s.fail(w, r, http.StatusBadRequest, "that is not a date and time")
		return
	}
	if _, err := s.ws.BookResource(r.Context(), id.OrgID, id.PrincipalID, r.PathValue("id"), r.FormValue("title"), from, to); err != nil {
		s.wsErr(w, r, err)
		return
	}
	http.Redirect(w, r, "/chat/booking?day="+from.Format("2006-01-02"), http.StatusSeeOther)
}

func (s *Server) postBookingCancel(w http.ResponseWriter, r *http.Request) {
	if !s.wsOn(w, r) {
		return
	}
	id := auth.From(r.Context())
	if err := s.ws.CancelBooking(r.Context(), id.OrgID, id.PrincipalID, r.PathValue("id")); err != nil {
		s.wsErr(w, r, err)
		return
	}
	http.Redirect(w, r, "/chat/booking", http.StatusSeeOther)
}

// ---- booking pages ----

func (s *Server) getBookingPages(w http.ResponseWriter, r *http.Request) {
	if !s.wsOn(w, r) {
		return
	}
	id := auth.From(r.Context())
	pages, err := s.ws.Pages(r.Context(), id.OrgID, id.PrincipalID, false, true)
	if err != nil {
		s.wsErr(w, r, err)
		return
	}
	rooms, _ := s.ws.Resources(r.Context(), id.OrgID, false)
	s.render(w, r, "bookingpages", page{Title: "Booking pages", WS: &WSPage{Pages: pages, Rooms: rooms, BookBase: s.baseURL + "/book/"}})
}

func (s *Server) postBookingPage(w http.ResponseWriter, r *http.Request) {
	if !s.wsOn(w, r) {
		return
	}
	id := auth.From(r.Context())
	atoi := func(k string) int { n, _ := strconv.Atoi(strings.TrimSpace(r.FormValue(k))); return n }
	var days []int32
	for _, d := range r.Form["weekday"] {
		if n, err := strconv.Atoi(d); err == nil {
			days = append(days, int32(n))
		}
	}
	clock := func(k string) int {
		t, err := time.Parse("15:04", strings.TrimSpace(r.FormValue(k)))
		if err != nil {
			return 0
		}
		return t.Hour()*60 + t.Minute()
	}
	_, err := s.ws.CreatePage(r.Context(), id.OrgID, id.PrincipalID, workspace.BookingPage{Slug: r.FormValue("slug"), Title: r.FormValue("title"),
		Description: r.FormValue("description"), Minutes: atoi("minutes"), BufferMin: atoi("buffer"), DaysAhead: atoi("ahead"), Weekdays: days,
		StartMin: clock("start"), EndMin: clock("end"), TZ: r.FormValue("tz"), ResourceID: strings.TrimSpace(r.FormValue("room"))})
	if err != nil {
		s.wsErr(w, r, err)
		return
	}
	http.Redirect(w, r, "/settings/booking", http.StatusSeeOther)
}

func (s *Server) postBookingPageArchive(w http.ResponseWriter, r *http.Request) {
	arch, vok := archiveVerb(r)
	if !vok {
		s.fail(w, r, http.StatusNotFound, "no such page")
		return
	}
	if !s.wsOn(w, r) {
		return
	}
	id := auth.From(r.Context())
	if err := s.ws.SetPageArchived(r.Context(), id.OrgID, id.PrincipalID, r.PathValue("id"), arch); err != nil {
		s.wsErr(w, r, err)
		return
	}
	http.Redirect(w, r, "/settings/booking", http.StatusSeeOther)
}

// ---- the team wiki ----

func flattenWiki(pages []workspace.WikiPage) []wikiRow {
	kids := map[string][]workspace.WikiPage{}
	have := map[string]bool{}
	for _, p := range pages {
		have[p.ID] = true
	}
	for _, p := range pages {
		par := p.ParentID
		if !have[par] {
			par = ""
		}
		kids[par] = append(kids[par], p)
	}
	var out []wikiRow
	var walk func(parent string, depth int)
	walk = func(parent string, depth int) {
		for _, p := range kids[parent] {
			out = append(out, wikiRow{WikiPage: p, Depth: depth})
			if depth < 12 {
				walk(p.ID, depth+1)
			}
		}
	}
	walk("", 0)
	return out
}

func (s *Server) wikiPage(w http.ResponseWriter, r *http.Request, slug string, editing bool) {
	if !s.wsOn(w, r) {
		return
	}
	id := auth.From(r.Context())
	all, err := s.ws.WikiTree(r.Context(), id.OrgID, false)
	if err != nil {
		s.wsErr(w, r, err)
		return
	}
	p := &WSPage{Tree: flattenWiki(all), Parents: all, Editing: editing}
	title := "Wiki"
	if slug != "" {
		pg, err := s.ws.WikiPageBySlug(r.Context(), id.OrgID, slug, false)
		if err != nil {
			s.wsErr(w, r, err)
			return
		}
		p.Wiki, title = pg, pg.Title
		p.WikiMD = template.HTML(markdown.Render(pg.Body, markdown.Options{})) //nolint:gosec // Render escapes the source
		if pg.Published {
			p.PublicURL = s.baseURL + "/w/" + pg.ID
		}
	}
	s.render(w, r, "wiki", page{Title: title, WS: p})
}

// wikiToKB sends a /wiki address to the EmberOps knowledge base once every page of the wiki has moved there (hearthctl kb-move): the
// wiki and the knowledge base are one thing, and it lives in EmberOps. The page named by slug goes to its article, anything else to
// the knowledge base itself. False means the wiki is not moved (no EmberOps, or a page still waiting), and Hearth answers as before.
func (s *Server) wikiToKB(w http.ResponseWriter, r *http.Request, slug string) bool {
	if s.kbBase == "" || s.searchDB == nil {
		return false
	}
	var unmoved int
	if err := s.searchDB.QueryRow(r.Context(), `SELECT count(*) FROM wiki_pages p WHERE p.archived_at IS NULL
		AND NOT EXISTS (SELECT 1 FROM kb_wiki_moves m WHERE m.page_id = p.id)`).Scan(&unmoved); err != nil || unmoved > 0 {
		return false
	}
	to := "/knowledge-base"
	if slug != "" {
		var article string
		if err := s.searchDB.QueryRow(r.Context(), `SELECT article FROM kb_wiki_moves WHERE slug = $1 ORDER BY moved_at DESC LIMIT 1`, slug).Scan(&article); err == nil {
			to += "/" + url.PathEscape(article)
		}
	}
	code := http.StatusMovedPermanently
	if r.Method != http.MethodGet {
		code = http.StatusSeeOther
	}
	http.Redirect(w, r, s.opsEntry(to), code)
	return true
}

func (s *Server) getWiki(w http.ResponseWriter, r *http.Request) {
	if s.wikiToKB(w, r, "") {
		return
	}
	s.wikiPage(w, r, "", false)
}
func (s *Server) getWikiNew(w http.ResponseWriter, r *http.Request) {
	if s.wikiToKB(w, r, "") {
		return
	}
	s.wikiPage(w, r, "", true)
}
func (s *Server) getWikiSlug(w http.ResponseWriter, r *http.Request) {
	if s.wikiToKB(w, r, r.PathValue("slug")) {
		return
	}
	s.wikiPage(w, r, r.PathValue("slug"), r.URL.Query().Get("edit") == "1")
}

func wikiInput(r *http.Request) workspace.WikiInput {
	pos, _ := strconv.Atoi(strings.TrimSpace(r.FormValue("position")))
	return workspace.WikiInput{Title: r.FormValue("title"), Slug: r.FormValue("slug"), Body: r.FormValue("body"),
		ParentID: strings.TrimSpace(r.FormValue("parent")), Position: pos, Published: r.FormValue("published") != ""}
}

func (s *Server) postWikiCreate(w http.ResponseWriter, r *http.Request) {
	if s.wikiToKB(w, r, "") {
		return
	}
	if !s.wsOn(w, r) {
		return
	}
	id := auth.From(r.Context())
	pg, err := s.ws.CreateWikiPage(r.Context(), id.OrgID, id.PrincipalID, wikiInput(r))
	if err != nil {
		s.wsErr(w, r, err)
		return
	}
	http.Redirect(w, r, "/wiki/"+pg.Slug, http.StatusSeeOther)
}

func (s *Server) postWikiSave(w http.ResponseWriter, r *http.Request) {
	if s.wikiToKB(w, r, r.PathValue("slug")) {
		return
	}
	if !s.wsOn(w, r) {
		return
	}
	id := auth.From(r.Context())
	cur, err := s.ws.WikiPageBySlug(r.Context(), id.OrgID, r.PathValue("slug"), false)
	if err != nil {
		s.wsErr(w, r, err)
		return
	}
	ver, _ := strconv.Atoi(strings.TrimSpace(r.FormValue("version")))
	pg, err := s.ws.UpdateWikiPage(r.Context(), id.OrgID, id.PrincipalID, cur.ID, ver, wikiInput(r))
	if err != nil {
		s.wsErr(w, r, err)
		return
	}
	http.Redirect(w, r, "/wiki/"+pg.Slug, http.StatusSeeOther)
}

func (s *Server) postWikiArchive(w http.ResponseWriter, r *http.Request) {
	arch, vok := archiveVerb(r)
	if !vok {
		s.fail(w, r, http.StatusNotFound, "no such page")
		return
	}
	if !s.wsOn(w, r) {
		return
	}
	id := auth.From(r.Context())
	pg, err := s.ws.WikiPageBySlug(r.Context(), id.OrgID, r.PathValue("slug"), true)
	if err != nil {
		s.wsErr(w, r, err)
		return
	}
	if err := s.ws.SetWikiArchived(r.Context(), id.OrgID, id.PrincipalID, pg.ID, arch); err != nil {
		s.wsErr(w, r, err)
		return
	}
	if arch {
		http.Redirect(w, r, "/wiki", http.StatusSeeOther)
		return
	}
	http.Redirect(w, r, "/wiki/"+pg.Slug, http.StatusSeeOther)
}

func (s *Server) getWikiHistory(w http.ResponseWriter, r *http.Request) {
	if s.wikiToKB(w, r, r.PathValue("slug")) {
		return
	}
	if !s.wsOn(w, r) {
		return
	}
	id := auth.From(r.Context())
	pg, err := s.ws.WikiPageBySlug(r.Context(), id.OrgID, r.PathValue("slug"), false)
	if err != nil {
		s.wsErr(w, r, err)
		return
	}
	h, err := s.ws.WikiHistory(r.Context(), id.OrgID, pg.ID)
	if err != nil {
		s.wsErr(w, r, err)
		return
	}
	s.render(w, r, "wikihistory", page{Title: pg.Title + ": history", WS: &WSPage{Wiki: pg, History: h}})
}

// ---- matters ----

func matterInput(r *http.Request) workspace.MatterInput {
	in := workspace.MatterInput{Name: r.FormValue("name"), Client: r.FormValue("client"), Reference: r.FormValue("reference"),
		Custodians: r.Form["custodian"], Spaces: r.Form["space"]}
	for _, t := range strings.FieldsFunc(r.FormValue("terms"), func(c rune) bool { return c == '\n' || c == ',' || c == ';' }) {
		in.Terms = append(in.Terms, t)
	}
	if t, ok := wsDay(r.FormValue("from")); ok {
		in.From = &t
	}
	if t, ok := wsDay(r.FormValue("to")); ok {
		t = t.Add(24*time.Hour - time.Second)
		in.To = &t
	}
	if d, err := strconv.Atoi(strings.TrimSpace(r.FormValue("retention_days"))); err == nil {
		in.RetentionDays = &d
	}
	return in
}

func (s *Server) getMatters(w http.ResponseWriter, r *http.Request) {
	id, ok := s.wsAdmin(w, r)
	if !ok {
		return
	}
	ms, err := s.ws.Matters(r.Context(), id.OrgID, true)
	if err != nil {
		s.wsErr(w, r, err)
		return
	}
	folders, _ := s.ws.Folders(r.Context(), id.OrgID)
	p := &WSPage{Admin: true, Matters: ms, Folders: folders, People: s.owners(r), Ran: r.URL.Query().Get("done")}
	if mid := r.URL.Query().Get("matter"); mid != "" {
		m, err := s.ws.Matter(r.Context(), id.OrgID, mid)
		if err != nil {
			s.wsErr(w, r, err)
			return
		}
		p.Matter, p.Term = m, r.URL.Query().Get("term")
		if r.URL.Query().Get("search") != "" {
			hits, err := s.ws.MatterSearch(r.Context(), id.OrgID, id.PrincipalID, mid, p.Term, 0)
			if err != nil {
				s.wsErr(w, r, err)
				return
			}
			p.Hits, p.Searched = hits, true
			p.CSVURL = "/settings/matters/" + mid + "/search.csv?term=" + url.QueryEscape(p.Term)
		}
	}
	s.render(w, r, "matters", page{Title: "Matters", WS: p})
}

func (s *Server) postMatter(w http.ResponseWriter, r *http.Request) {
	id, ok := s.wsAdmin(w, r)
	if !ok {
		return
	}
	if err := r.ParseForm(); err != nil {
		s.fail(w, r, http.StatusBadRequest, "malformed form")
		return
	}
	var m *workspace.Matter
	var err error
	if mid := r.PathValue("id"); mid != "" {
		m, err = s.ws.UpdateMatter(r.Context(), id.OrgID, id.PrincipalID, mid, matterInput(r))
	} else {
		m, err = s.ws.CreateMatter(r.Context(), id.OrgID, id.PrincipalID, matterInput(r))
	}
	if err != nil {
		s.wsErr(w, r, err)
		return
	}
	http.Redirect(w, r, "/settings/matters?matter="+m.ID+"&done=Saved", http.StatusSeeOther)
}

func (s *Server) postMatterClose(w http.ResponseWriter, r *http.Request) {
	id, ok := s.wsAdmin(w, r)
	if !ok {
		return
	}
	closed := r.PathValue("verb") == "close"
	if !closed && r.PathValue("verb") != "reopen" {
		s.fail(w, r, http.StatusNotFound, "not found")
		return
	}
	if err := s.ws.CloseMatter(r.Context(), id.OrgID, id.PrincipalID, r.PathValue("id"), closed); err != nil {
		s.wsErr(w, r, err)
		return
	}
	http.Redirect(w, r, "/settings/matters", http.StatusSeeOther)
}

func (s *Server) getMatterCSV(w http.ResponseWriter, r *http.Request) {
	id, ok := s.wsAdmin(w, r)
	if !ok {
		return
	}
	hits, err := s.ws.MatterSearch(r.Context(), id.OrgID, id.PrincipalID, r.PathValue("id"), r.URL.Query().Get("term"), 0)
	if err != nil {
		s.wsErr(w, r, err)
		return
	}
	w.Header().Set("Content-Type", "text/csv; charset=utf-8")
	w.Header().Set("Content-Disposition", `attachment; filename="matter.csv"`)
	_ = workspace.WriteDiscoveryCSV(w, hits)
}
