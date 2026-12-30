package web

// GET /api/search: the one search every app's top bar and /search page call. Hearth federates (see internal/usearch): its own
// documents, files, CRM, chat, mail, people, channels, events and forms, and EmberOps (the University and inspections too) and Thoth
// as the signed-in person. Permissions are enforced by each source; nothing here widens them. The answer is the shape in
// codex work/notes/2026-12-20-search-result-contract.md.

import (
	"context"
	"net/http"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/Embernet-ai/hearth/internal/auth"
	"github.com/Embernet-ai/hearth/internal/authz"
	calpkg "github.com/Embernet-ai/hearth/internal/calendar"
	"github.com/Embernet-ai/hearth/internal/channels"
	"github.com/Embernet-ai/hearth/internal/forms"
	"github.com/Embernet-ai/hearth/internal/usearch"
)

// channelListFinder finds channels the person may see, by name or topic.
type channelListFinder struct{ c *channels.Service }

func (f channelListFinder) Channels(ctx context.Context, orgID, principalID, q string, limit int) ([]usearch.EntryHit, error) {
	list, err := f.c.List(ctx, orgID, principalID)
	if err != nil {
		return nil, err
	}
	needle := strings.ToLower(strings.TrimSpace(q))
	var out []usearch.EntryHit
	for _, c := range list {
		if !strings.Contains(strings.ToLower(c.Name), needle) && !strings.Contains(strings.ToLower(c.Topic), needle) {
			continue
		}
		out = append(out, usearch.EntryHit{ID: c.ID, Title: "#" + c.Name, Detail: c.Topic, Href: "/channels/" + c.ID, At: c.CreatedAt})
		if len(out) == limit {
			break
		}
	}
	return out, nil
}

// calendarFinder finds events from two months back to six ahead on the person's own calendar and the ones shared with them.
type calendarFinder struct{ c calpkg.Store }

func (f calendarFinder) Events(ctx context.Context, orgID, principalID, q string, limit int) ([]usearch.EntryHit, error) {
	now := time.Now()
	entries, err := f.c.Between(ctx, orgID, principalID, now.AddDate(0, -2, 0), now.AddDate(0, 6, 0))
	if err != nil {
		return nil, err
	}
	needle := strings.ToLower(strings.TrimSpace(q))
	sort.SliceStable(entries, func(i, j int) bool { return entries[i].StartsAt.After(entries[j].StartsAt) })
	var out []usearch.EntryHit
	for _, e := range entries {
		if e.Kind != calpkg.KindEvent && e.Kind != calpkg.KindGoogle {
			continue // work due and maintenance jobs are found as the tasks and work orders they are
		}
		if !strings.Contains(strings.ToLower(e.Title), needle) && !strings.Contains(strings.ToLower(e.Notes), needle) &&
			!strings.Contains(strings.ToLower(e.Place), needle) {
			continue
		}
		detail := e.Notes
		if detail == "" {
			detail = e.Place
		}
		out = append(out, usearch.EntryHit{ID: e.ID, Title: e.Title, Detail: detail, Href: "/calendar?date=" + e.StartsAt.Format("2006-01-02"),
			Owner: e.OwnerName, Place: e.Place, At: e.StartsAt})
		if len(out) == limit {
			break
		}
	}
	return out, nil
}

// formFinder finds forms by name.
type formFinder struct{ c *forms.Client }

func (f formFinder) Forms(ctx context.Context, q string, limit int) ([]usearch.EntryHit, error) {
	list, err := f.c.Forms(ctx)
	if err != nil {
		return nil, err
	}
	needle := strings.ToLower(strings.TrimSpace(q))
	var out []usearch.EntryHit
	for _, f := range list {
		if !strings.Contains(strings.ToLower(f.Name), needle) {
			continue
		}
		t, _ := time.Parse(time.RFC3339, f.Updated)
		out = append(out, usearch.EntryHit{ID: f.ID, Title: f.Name, Href: "/forms?id=" + f.ID, Status: string(f.Status), At: t})
		if len(out) == limit {
			break
		}
	}
	return out, nil
}

// ---- the contract ----

type searchPerson struct {
	ID   string `json:"id"`
	Name string `json:"name"`
}

type searchHitOut struct {
	App        string        `json:"app"`
	Type       string        `json:"type"`
	ID         string        `json:"id"`
	Title      string        `json:"title"`
	Breadcrumb []string      `json:"breadcrumb"`
	Snippet    string        `json:"snippet"`
	URL        string        `json:"url"`
	External   bool          `json:"external"`
	Owner      *searchPerson `json:"owner,omitempty"`
	Updated    string        `json:"updated,omitempty"`
	Status     string        `json:"status,omitempty"`
	Tags       []string      `json:"tags"`
	Place      *searchPerson `json:"place,omitempty"`
}

type facetOut struct {
	Key   string `json:"key"`
	Label string `json:"label"`
	N     int    `json:"n"`
	App   string `json:"app,omitempty"`
}

type partialOut struct {
	App  string `json:"app"`
	Note string `json:"note"`
}

var appLabels = map[string]string{"hearth": "Hearth", "thoth": "Thoth", "ops": "EmberOps", "university": "University", "public": "Public sites"}
var appOrder = map[string]int{"hearth": 0, "thoth": 1, "ops": 2, "university": 3, "public": 4}

// sourceApp is which app a source belongs to, for the partial list and for the app filter. EmberOps answers both ops and university.
func sourceApp(source string) string {
	switch source {
	case usearch.SourceOps:
		return "ops"
	case usearch.SourceThoth:
		return "thoth"
	case usearch.SourcePublic:
		return "public"
	}
	return "hearth"
}

// sourcesFor turns the app filter into the sources to run: none chosen means all.
func sourcesFor(apps []string) []string {
	if len(apps) == 0 {
		return nil
	}
	var out []string
	for _, a := range apps {
		switch a {
		case "hearth":
			out = append(out, usearch.SourceDocs, usearch.SourceChat, usearch.SourceMail, usearch.SourcePeople, usearch.SourceChannels,
				usearch.SourceCalendar, usearch.SourceForms, usearch.SourceTraining)
		case "thoth":
			out = append(out, usearch.SourceThoth)
		case "ops", "university":
			out = append(out, usearch.SourceOps)
		case "public":
			out = append(out, usearch.SourcePublic)
		}
	}
	return out
}

type searchFilter struct {
	apps, types, tags   map[string]bool
	person, place, stat string
	from, to            time.Time
}

func setOf(vs []string) map[string]bool {
	m := map[string]bool{}
	for _, v := range vs {
		for _, p := range strings.Split(v, ",") {
			if p = strings.TrimSpace(p); p != "" {
				m[p] = true
			}
		}
	}
	return m
}

// match reports whether a hit passes every filter except the one named in skip (app, type, person, place, status, tag, date).
func (f searchFilter) match(h searchHitOut, skip string) bool {
	if skip != "app" && len(f.apps) > 0 && !f.apps[h.App] {
		return false
	}
	if skip != "type" && len(f.types) > 0 && !f.types[h.Type] {
		return false
	}
	if skip != "person" && f.person != "" && (h.Owner == nil || (h.Owner.Name != f.person && h.Owner.ID != f.person)) {
		return false
	}
	if skip != "place" && f.place != "" && (h.Place == nil || (h.Place.Name != f.place && h.Place.ID != f.place)) {
		return false
	}
	if skip != "status" && f.stat != "" && !strings.EqualFold(h.Status, f.stat) {
		return false
	}
	if skip != "tag" && len(f.tags) > 0 {
		ok := false
		for _, t := range h.Tags {
			if f.tags[t] {
				ok = true
			}
		}
		if !ok {
			return false
		}
	}
	if skip != "date" && (!f.from.IsZero() || !f.to.IsZero()) {
		t, err := time.Parse(time.RFC3339, h.Updated)
		if err != nil || (!f.from.IsZero() && t.Before(f.from)) || (!f.to.IsZero() && !t.Before(f.to.AddDate(0, 0, 1))) {
			return false
		}
	}
	return true
}

func searchDay(v string) time.Time {
	for _, l := range []string{time.RFC3339, "2006-01-02"} {
		if t, err := time.Parse(l, v); err == nil {
			return t
		}
	}
	return time.Time{}
}

// allowSearchOrigin sets the cross-origin headers for a sibling app's bar. Only the sites named in the config get them, credentials
// are allowed because the person's Hearth session is what authenticates, and the route is a GET that changes nothing.
func (s *Server) allowSearchOrigin(w http.ResponseWriter, r *http.Request) {
	w.Header().Add("Vary", "Origin")
	o := r.Header.Get("Origin")
	if o == "" {
		return
	}
	for _, a := range s.searchOrigins {
		if strings.EqualFold(a, o) {
			w.Header().Set("Access-Control-Allow-Origin", a)
			w.Header().Set("Access-Control-Allow-Credentials", "true")
			return
		}
	}
}

// siblingCORS lets the sites named in the config (Thoth and the other apps' top bars) call this route with the person's own Hearth
// session and read the answer: the Notebook card, the Notes menu and the bell's count. Nothing is opened to any other origin. The
// calls are simple requests (a form post, or JSON sent as text/plain), so the browser needs no preflight and the session cookie
// only travels between sibling sites.
func (s *Server) siblingCORS(next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		s.allowSearchOrigin(w, r)
		next(w, r)
	}
}

// getInboxUnread answers GET /inbox/unread: how many alerts the person has not read, for the bell in another app's top bar.
func (s *Server) getInboxUnread(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	n := 0
	if id := auth.From(r.Context()); id != nil && s.inbox != nil {
		if c, err := s.inbox.UnreadFor(r.Context(), id.Subjects); err == nil {
			n = c
		}
	}
	s.writeJSON(w, http.StatusOK, map[string]int{"unread": n})
}

func (s *Server) getSearchAPI(w http.ResponseWriter, r *http.Request) {
	started := time.Now()
	s.allowSearchOrigin(w, r)
	id := auth.From(r.Context())
	if s.usearch == nil || s.usearch.Docs == nil {
		s.fail(w, r, http.StatusNotFound, "search is not available here")
		return
	}
	qv := r.URL.Query()
	size := 10
	if n, err := strconv.Atoi(qv.Get("size")); err == nil && n > 0 {
		size = min(n, 50)
	}
	page := 1
	if n, err := strconv.Atoi(qv.Get("page")); err == nil && n > 0 {
		page = n
	}
	quick := qv.Get("quick") == "1"
	f := searchFilter{apps: setOf(qv["app"]), types: setOf(qv["type"]), tags: setOf(qv["tag"]), person: qv.Get("person"), place: qv.Get("place"),
		stat: qv.Get("status"), from: searchDay(qv.Get("from")), to: searchDay(qv.Get("to"))}

	who := usearch.Who{OrgID: id.OrgID, PrincipalID: id.PrincipalID, Subjects: id.Subjects, Restricted: id.Contractor || id.Guest}
	// The page asks each source for enough to fill several pages and the facets; the dropdown asks for as many as it shows.
	who.PerGroup = 40
	if quick {
		who.PerGroup, who.Quick = max(size, 3), true
	}
	if !who.Restricted && s.az != nil {
		if held, err := s.az.Capabilities(r.Context(), id.OrgID, id.PrincipalID); err == nil {
			who.CanPeople = held.Has(authz.People)
		}
	}

	var all []searchHitOut
	partial := []partialOut{}
	pending := []string{}
	var evs []usearch.Event
	s.usearch.Run(r.Context(), who, qv.Get("q"), sourcesFor(setKeys(f.apps)), func(e usearch.Event) {
		if !e.Done {
			evs = append(evs, e)
		}
	})
	if r.Context().Err() != nil {
		return
	}
	for _, e := range evs {
		if e.Pending {
			pending = append(pending, sourceApp(e.Source))
			continue
		}
		if e.Error != "" {
			partial = append(partial, partialOut{App: sourceApp(e.Source), Note: e.Error})
		}
		if e.Unavailable != "" && e.Source != usearch.SourceMail && e.Source != usearch.SourcePeople {
			partial = append(partial, partialOut{App: sourceApp(e.Source), Note: e.Unavailable})
		}
		for _, g := range e.Groups {
			for _, it := range g.Items {
				all = append(all, hitOut(g, it))
			}
		}
	}
	sort.SliceStable(all, func(i, j int) bool { return appOrder[all[i].App] < appOrder[all[j].App] })

	var matched []searchHitOut
	for _, h := range all {
		if f.match(h, "") {
			matched = append(matched, h)
		}
	}
	total := len(matched)
	lo := (page - 1) * size
	if lo > total {
		lo = total
	}
	hi := min(lo+size, total)
	resp := map[string]any{"q": strings.TrimSpace(qv.Get("q")), "total": total, "page": page, "size": size,
		"hits": append([]searchHitOut{}, matched[lo:hi]...), "partial": partial, "pending": dedup(pending)}
	if !quick {
		resp["facets"] = facets(all, f)
	}
	resp["tookMs"] = time.Since(started).Milliseconds()
	w.Header().Set("Cache-Control", "no-store")
	s.writeJSON(w, http.StatusOK, resp)
}

func firstOf(a, b string) string {
	if a != "" {
		return a
	}
	return b
}

func dedup(in []string) []string {
	seen := map[string]bool{}
	out := []string{}
	for _, v := range in {
		if !seen[v] {
			seen[v] = true
			out = append(out, v)
		}
	}
	return out
}

func setKeys(m map[string]bool) []string {
	out := make([]string, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}

func hitOut(g usearch.Group, it usearch.Item) searchHitOut {
	app, typ := it.App, it.Type
	if app == "" {
		app = g.System
	}
	if typ == "" {
		typ = strings.TrimPrefix(g.Key, "ops:")
	}
	h := searchHitOut{App: app, Type: typ, ID: it.ID, Title: it.Title, Breadcrumb: []string{}, Snippet: it.Snippet, URL: it.Href, External: it.External,
		Updated: it.Updated, Status: it.Status, Tags: []string{}}
	if it.Owner != "" {
		h.Owner = &searchPerson{ID: firstOf(it.OwnerID, it.Owner), Name: it.Owner}
	}
	if it.Place != "" {
		h.Place = &searchPerson{ID: firstOf(it.PlaceID, it.Place), Name: it.Place}
		h.Breadcrumb = []string{it.Place}
	}
	return h
}

// facets counts every dimension over the query with every other filter applied, so choosing a filter does not zero its siblings.
func facets(all []searchHitOut, f searchFilter) map[string][]facetOut {
	count := func(skip string, key func(searchHitOut) (string, string, string)) []facetOut {
		n := map[string]*facetOut{}
		for _, h := range all {
			if !f.match(h, skip) {
				continue
			}
			k, label, app := key(h)
			if k == "" {
				continue
			}
			if n[k] == nil {
				n[k] = &facetOut{Key: k, Label: label, App: app}
			}
			n[k].N++
		}
		out := make([]facetOut, 0, len(n))
		for _, v := range n {
			out = append(out, *v)
		}
		sort.Slice(out, func(i, j int) bool {
			if out[i].N != out[j].N {
				return out[i].N > out[j].N
			}
			return out[i].Key < out[j].Key
		})
		return out
	}
	return map[string][]facetOut{
		"app": count("app", func(h searchHitOut) (string, string, string) { return h.App, appLabels[h.App], "" }),
		"type": count("type", func(h searchHitOut) (string, string, string) {
			return h.Type, strings.ToUpper(h.Type[:1]) + strings.ReplaceAll(h.Type[1:], "_", " "), h.App
		}),
		"person": count("person", func(h searchHitOut) (string, string, string) {
			if h.Owner == nil {
				return "", "", ""
			}
			return h.Owner.ID, h.Owner.Name, ""
		}),
		"place": count("place", func(h searchHitOut) (string, string, string) {
			if h.Place == nil {
				return "", "", ""
			}
			return h.Place.ID, h.Place.Name, ""
		}),
		"status": count("status", func(h searchHitOut) (string, string, string) { return h.Status, h.Status, "" }),
		"tag":    {}, // no source tags its results yet; the key is here so the page can draw the filter when one does
	}
}
