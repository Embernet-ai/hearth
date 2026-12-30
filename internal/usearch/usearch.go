// Package usearch is the top bar's one search: everything in Hearth the person may open, and everything in EmberOps they may
// open there, in one answer that arrives in pieces.
//
// Each source runs on its own, under its own deadline, and reports as it finishes, so a quick answer from Hearth's index is on
// screen while a slow mailbox or a slow EmberOps is still working, and a source that fails or runs out of time is a small line in
// the answer rather than an error that takes the rest with it.
//
// # Permissions
//
// Nothing here widens what a source already enforces. Hearth's documents, files and CRM go through search.Service, which filters
// by the person's grants in the engine. Chat is filtered to channels they belong to or that are public. Mail is their own mailbox.
// People are listed only for someone who may open the people pages. EmberOps is asked as the person, with the token Vord gave
// that person, and is never asked as the service account (see emberops.ErrNoPerson). A contractor or a guest gets documents
// and files and nothing else.
package usearch

import (
	"context"
	"errors"
	"fmt"
	"html"
	"log/slog"
	"net/url"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"github.com/Embernet-ai/hearth/internal/auth"
	"github.com/Embernet-ai/hearth/internal/core"
	"github.com/Embernet-ai/hearth/internal/emberops"
	"github.com/Embernet-ai/hearth/internal/mail"
	"github.com/Embernet-ai/hearth/internal/search"
)

// Source names, as the client sees them on each event.
const (
	SourceDocs   = "docs"
	SourceChat   = "chat"
	SourceMail   = "mail"
	SourcePeople = "people"
	SourceOps    = "ops"
	// SourceChannels, SourceCalendar and SourceForms are Hearth's own channels, events and forms; SourceThoth is the help desk.
	SourceChannels = "channels"
	SourceCalendar = "calendar"
	SourceForms    = "forms"
	// SourceSites is the pages and news posts of the intranet sites the person may read.
	SourceSites = "sites"
	// SourceNotes is the person's own notes and the ones shared with them.
	SourceNotes = "notes"
	// SourceTraining is the training assigned to the person, and to the people they manage.
	SourceTraining = "training"
	SourceThoth    = "thoth"
	// SourcePublic is the pages of our public sites (embernet.ai, hotloop.io, fireballindustries.com and the rest), the same index
	// the search box on those sites uses. Public text, so nothing is filtered by person.
	SourcePublic = "public"
)

// Item is one result.
type Item struct {
	ID string `json:"id"`
	// Title is escaped text with the matching words wrapped in <mark>; the client draws it as HTML.
	Title string `json:"title"`
	// Snippet is escaped text with the matching words wrapped in <mark>, and nothing else is HTML.
	Snippet string `json:"snippet,omitempty"`
	// Meta is the quiet line: who, where, when, what state.
	Meta string `json:"meta,omitempty"`
	// Href is where the result opens. For Hearth it is a path in this app; for EmberOps it is an absolute address on the
	// EmberOps site, and External is true.
	Href     string `json:"href"`
	External bool   `json:"external,omitempty"`
	// Icon names the glyph the client draws: task, doc, file, contact, company, deal, note, chat, mail, person, asset...
	Icon string `json:"icon"`
	// App and Type say where the result lives and what it is, for the one result list: app is hearth, thoth, ops or university,
	// type is task, document, ticket, work_order, course and so on.
	App  string `json:"app,omitempty"`
	Type string `json:"type,omitempty"`
	// Owner, Updated, Status and Place are what a source knows of the result, for the filters. Each is empty when the source does
	// not say. Updated is RFC 3339.
	Owner   string `json:"owner,omitempty"`
	Updated string `json:"updated,omitempty"`
	Status  string `json:"status,omitempty"`
	Place   string `json:"place,omitempty"`
	// OwnerID and PlaceID are the stable ids behind Owner and Place, for the filters; empty when the source has only the name.
	OwnerID string `json:"ownerId,omitempty"`
	PlaceID string `json:"placeId,omitempty"`
}

// Group is the results of one kind.
type Group struct {
	Key   string `json:"key"`
	Label string `json:"label"`
	// System is "hearth" or "ops", which the client uses to say where a group lives.
	System string `json:"system"`
	Items  []Item `json:"items"`
}

// Event is one piece of the answer.
type Event struct {
	Source string  `json:"source"`
	Groups []Group `json:"groups,omitempty"`
	// Error is set when the source failed or ran out of time; the rest of the answer stands. It is a sentence for a person.
	Error string `json:"error,omitempty"`
	// Unavailable is set when the source does not apply to this person or this install: no mailbox, no EmberOps. Not a fault.
	Unavailable string `json:"unavailable,omitempty"`
	// Engine says what answered the document search, "opensearch" or "postgres".
	Engine string `json:"engine,omitempty"`
	// Pending is set on a quick answer when the source was still working at its short wait: not a fault, its answer is kept and the next
	// ask for the same words has it. The client asks again a moment later instead of showing a warning.
	Pending bool `json:"pending,omitempty"`
	// Done is the last event of an answer.
	Done bool `json:"done,omitempty"`
}

// Who is the person asking.
type Who struct {
	OrgID       string
	PrincipalID string
	Subjects    core.Subjects
	// Restricted is a contractor or a guest: documents and files only.
	Restricted bool
	// CanPeople is whether they may open the people pages, which is what listing a person leads to.
	CanPeople bool
	// PerGroup is how many results a group keeps; zero means the dropdown's few.
	PerGroup int
	// Quick is the dropdown: each source gets QuickWait and a slower one is left out with a note, its answer kept for the next ask.
	Quick bool
}

func (w Who) per() int {
	if w.PerGroup > 0 {
		return w.PerGroup
	}
	return perGroup
}

// DocFinder is Hearth's own search over documents, files and the CRM.
type DocFinder interface {
	Search(ctx context.Context, orgID string, subjects core.Subjects, q search.Query) (*search.Results, error)
}

// DocLabels is the owner and space of documents, by id.
type DocLabels interface {
	DocMeta(ctx context.Context, orgID string, ids []string) (map[string]search.DocMeta, error)
}

// ChatHit is one chat message found.
type ChatHit struct {
	ChannelID, ChannelName, AuthorName, Excerpt string
	Archived                                    bool
	At                                          time.Time
}

// ChatFinder searches the messages the person may read.
type ChatFinder interface {
	Messages(ctx context.Context, orgID, principalID, q string, limit int) ([]ChatHit, error)
}

// MailFinder searches the person's own mailbox.
type MailFinder interface {
	Search(ctx context.Context, org, principal, folder, text string, from, to time.Time, limit int) ([]mail.Summary, error)
}

// Person is a colleague.
type Person struct{ ID, Name string }

// PeopleFinder lists the people of an organization.
type PeopleFinder interface {
	People(ctx context.Context, orgID string) ([]Person, error)
}

// OpsFinder searches EmberOps as the person on ctx.
type OpsFinder interface {
	GlobalSearch(ctx context.Context, text string, limit int) ([]emberops.SearchHit, error)
}

// EntryHit is one thing on the person's calendar, a channel or a form, in the plain shape the sources share.
type EntryHit struct {
	ID, Title, Detail, Href, Owner, Place, Status string
	At                                            time.Time
}

// ChannelFinder lists the channels the person may see whose name or topic matches.
type ChannelFinder interface {
	Channels(ctx context.Context, orgID, principalID, q string, limit int) ([]EntryHit, error)
}

// CalendarFinder finds events on the person's own calendar, and the ones shared with them, whose title, notes or place match.
type CalendarFinder interface {
	Events(ctx context.Context, orgID, principalID, q string, limit int) ([]EntryHit, error)
}

// SiteFinder finds live pages and news posts on the sites the person may read whose title or words match.
type SiteFinder interface {
	Sites(ctx context.Context, orgID, principalID, q string, limit int) ([]EntryHit, error)
}

// PublicFinder finds pages of the public sites whose words match. Href is the page's own address on its site and Place its site's name.
type PublicFinder interface {
	Public(ctx context.Context, q string, limit int) ([]EntryHit, error)
}

// NoteFinder finds the person's own notes, and the ones shared with them, whose words match.
type NoteFinder interface {
	Notes(ctx context.Context, orgID, principalID, q string, limit int) ([]EntryHit, error)
}

// FormFinder finds forms whose name matches.
type FormFinder interface {
	Forms(ctx context.Context, q string, limit int) ([]EntryHit, error)
}

// TrainingFinder finds training assignments the person may see on the University screen (their own, and their people's for a manager)
// whose course or person matches.
type TrainingFinder interface {
	Training(ctx context.Context, orgID, principalID, q string, limit int) ([]EntryHit, error)
}

// ThothHit is one ticket, reply or knowledge article the person may open in Thoth.
type ThothHit struct {
	Type, ID, Title, Snippet, URL, Status, Owner, Place string
	Updated                                             time.Time
}

// ThothFinder searches Thoth as the person on ctx, with their own token, so Thoth applies its own rules.
type ThothFinder interface {
	Search(ctx context.Context, text string, limit int) ([]ThothHit, error)
}

// Service runs searches.
type Service struct {
	// Labels names the owner and space of document hits. Optional: without it those hits carry neither.
	Labels   DocLabels
	Channels ChannelFinder
	Calendar CalendarFinder
	Forms    FormFinder
	Sites    SiteFinder
	Notes    NoteFinder
	Training TrainingFinder
	Thoth    ThothFinder
	Public   PublicFinder
	Docs     DocFinder
	Chat     ChatFinder
	Mail     MailFinder
	People   PeopleFinder
	Ops      OpsFinder
	// OpsBase is the EmberOps site root that result addresses are made from; empty means no EmberOps on this install.
	OpsBase string
	// DocTimeout and OpsTimeout bound a source. Zero means the defaults.
	DocTimeout, OpsTimeout time.Duration
	// QuickWait is how long a quick (dropdown) answer waits for any one source before it goes without it and says so. Zero means 250 ms; EmberOps and the calendar get two fifths of it.
	QuickWait time.Duration

	mu      sync.Mutex
	flights map[string]*flightCall
}

const (
	defaultQuickWait = 250 * time.Millisecond
	// answerTTL is how long a finished answer is reused for the same person and the same words. Short, so a change in what they may see
	// shows within seconds, long enough that the keystroke after a slow source gave up finds it ready.
	answerTTL = 20 * time.Second
)

// flightCall is one source's search for one person and one query, shared by everyone asking the same thing while it runs and for a
// moment after.
type flightCall struct {
	done chan struct{}
	e    Event
	err  error
	at   time.Time
}

// flight starts fn once for a key and lets every asker wait on it; a finished answer younger than answerTTL is handed back as it is.
// A failed call is not kept.
func (s *Service) flight(key string, fn func() (Event, error)) *flightCall {
	s.mu.Lock()
	if s.flights == nil {
		s.flights = map[string]*flightCall{}
	}
	if c, ok := s.flights[key]; ok {
		select {
		case <-c.done:
			if c.err == nil && time.Since(c.at) < answerTTL {
				s.mu.Unlock()
				return c
			}
		default:
			s.mu.Unlock()
			return c
		}
	}
	if len(s.flights) > 2000 {
		for k, c := range s.flights {
			select {
			case <-c.done:
				if time.Since(c.at) >= answerTTL {
					delete(s.flights, k)
				}
			default:
			}
		}
	}
	c := &flightCall{done: make(chan struct{})}
	s.flights[key] = c
	s.mu.Unlock()
	go func() {
		c.e, c.err = fn()
		c.at = time.Now()
		close(c.done)
	}()
	return c
}

const (
	defaultDocTimeout = 4 * time.Second
	defaultOpsTimeout = 5 * time.Second
	// MinChars is the shortest query that is searched.
	MinChars = 2
	perGroup = 8
)

// Run searches every source that applies and calls emit once per source as it finishes, then once with Done. emit is called from
// one goroutine at a time and never after Run returns.
//
// only names the sources to run, as the client's parallel requests do (so the quick ones are not held by a slow one); empty means all.
func (s *Service) Run(ctx context.Context, who Who, q string, only []string, emit func(Event)) {
	want := func(source string) bool {
		if len(only) == 0 {
			return true
		}
		for _, o := range only {
			if o == source {
				return true
			}
		}
		return false
	}
	q = strings.TrimSpace(q)
	if utf8.RuneCountInString(q) < MinChars {
		emit(Event{Done: true})
		return
	}
	var mu sync.Mutex
	send := func(e Event) {
		mu.Lock()
		defer mu.Unlock()
		emit(e)
	}
	var wg sync.WaitGroup
	run := func(source string, timeout time.Duration, fn func(ctx context.Context) (Event, error)) {
		quickWait := orDefault(s.QuickWait, defaultQuickWait)
		// Sources that answer from another system or assemble a window (EmberOps, Thoth, the calendar) get a shorter wait, so a
		// dropdown is never held for them; the ones that read Hearth's own index get the full wait.
		if source == SourceOps || source == SourceCalendar {
			quickWait = orDefault(s.QuickWait, defaultQuickWait) * 2 / 5
		}
		if !want(source) {
			return
		}
		wg.Add(1)
		go func() {
			defer wg.Done()
			key := source + "\x00" + who.OrgID + "\x00" + who.PrincipalID + "\x00" + strings.ToLower(q) + "\x00" + strconv.Itoa(who.per())
			call := s.flight(key, func() (Event, error) {
				// The call outlives a request that gave up on it, so the next keystroke or the results page finds its answer ready.
				c, cancel := context.WithTimeout(context.WithoutCancel(ctx), timeout)
				defer cancel()
				return fn(c)
			})
			var e Event
			var err error
			if who.Quick {
				select {
				case <-call.done:
					e, err = call.e, call.err
				case <-time.After(quickWait):
					send(Event{Source: source, Pending: true})
					return
				case <-ctx.Done():
					return
				}
			} else {
				select {
				case <-call.done:
					e, err = call.e, call.err
				case <-ctx.Done():
					return
				}
			}
			e.Source = source
			if err != nil {
				e = Event{Source: source}
				switch {
				case errors.Is(err, errUnavailable{}):
					e.Unavailable = err.Error()
				case errors.Is(err, auth.ErrTokenExpired), errors.Is(err, auth.ErrNoUserToken):
					// The Vord session behind this one has ended: the person signs in again, which is not a fault of the source.
					e.Unavailable = "sign in again to search " + sourceName(source)
				case ctx.Err() != nil:
					return // the person went away; nothing to tell them
				case errors.Is(err, context.DeadlineExceeded):
					e.Error = "took too long to answer"
				default:
					// Say why, for whoever runs the site: the person gets one plain sentence, and the cause used to go nowhere.
					slog.Warn("unified search: a source failed", "source", source, "error", err)
					e.Error = "could not be searched right now"
				}
			}
			send(e)
		}()
	}

	dt := orDefault(s.DocTimeout, defaultDocTimeout)
	run(SourceDocs, dt, func(c context.Context) (Event, error) { return s.docs(c, who, q) })
	if !who.Restricted {
		if s.Chat != nil {
			run(SourceChat, dt, func(c context.Context) (Event, error) { return s.chat(c, who, q) })
		}
		if s.Mail != nil {
			run(SourceMail, dt, func(c context.Context) (Event, error) { return s.mail(c, who, q) })
		}
		if s.People != nil && who.CanPeople {
			run(SourcePeople, dt, func(c context.Context) (Event, error) { return s.people(c, who, q) })
		}
		if s.Channels != nil {
			run(SourceChannels, dt, func(c context.Context) (Event, error) { return s.channels(c, who, q) })
		}
		if s.Calendar != nil {
			run(SourceCalendar, dt, func(c context.Context) (Event, error) { return s.calendar(c, who, q) })
		}
		if s.Forms != nil {
			run(SourceForms, dt, func(c context.Context) (Event, error) { return s.forms(c, who, q) })
		}
		if s.Notes != nil {
			run(SourceNotes, dt, func(c context.Context) (Event, error) { return s.noteHits(c, who, q) })
		}
		if s.Sites != nil {
			run(SourceSites, dt, func(c context.Context) (Event, error) { return s.sites(c, who, q) })
		}
		if s.Training != nil {
			run(SourceTraining, dt, func(c context.Context) (Event, error) { return s.training(c, who, q) })
		}
		if s.Thoth != nil {
			run(SourceThoth, orDefault(s.OpsTimeout, defaultOpsTimeout), func(c context.Context) (Event, error) { return s.thoth(c, who, q) })
		}
		if s.Public != nil {
			run(SourcePublic, dt, func(c context.Context) (Event, error) { return s.public(c, who, q) })
		}
		if s.Ops != nil && s.OpsBase != "" {
			run(SourceOps, orDefault(s.OpsTimeout, defaultOpsTimeout), func(c context.Context) (Event, error) { return s.ops(c, who, q) })
		}
	}
	wg.Wait()
	if ctx.Err() == nil {
		send(Event{Done: true})
	}
}

func orDefault(d, def time.Duration) time.Duration {
	if d > 0 {
		return d
	}
	return def
}

// sourceName is how a source is named in a sentence for a person.
func sourceName(source string) string {
	switch source {
	case SourceOps:
		return "EmberOps"
	case SourceThoth:
		return "Thoth"
	}
	return source
}

// errUnavailable marks a source that does not apply, as opposed to one that failed.
type errUnavailable struct{ why string }

// Unavailable is the error a finder answers with when its source does not apply to this person right now (not a fault).
func Unavailable(why string) error { return errUnavailable{why} }

func (e errUnavailable) Error() string { return e.why }
func (e errUnavailable) Is(t error) bool {
	_, ok := t.(errUnavailable)
	return ok
}

// ---- Hearth documents, files and CRM ----

type groupDef struct{ label, icon string }

var hearthGroups = []struct {
	key string
	groupDef
}{
	{"task", groupDef{"Tasks", "task"}},
	{"document", groupDef{"Documents", "doc"}},
	{"contact", groupDef{"Contacts", "contact"}},
	{"company", groupDef{"Companies", "company"}},
	{"deal", groupDef{"Deals", "deal"}},
	{"note", groupDef{"Notes and calls", "note"}},
	{"file", groupDef{"Files", "file"}},
	{"chat", groupDef{"Messages", "chat"}},
	{"mail", groupDef{"Mail", "mail"}},
	{"person", groupDef{"People", "person"}},
	{"channel", groupDef{"Channels", "chat"}},
	{"event", groupDef{"Events", "task"}},
	{"form", groupDef{"Forms", "doc"}},
	{"quicknote", groupDef{"My notes", "note"}},
	{"sitepage", groupDef{"Site pages", "doc"}},
	{"sitenews", groupDef{"News", "doc"}},
	{"training", groupDef{"Training", "task"}},
	{"public", groupDef{"Public sites", "doc"}},
}

func hearthGroup(key string) (string, string) {
	for _, g := range hearthGroups {
		if g.key == key {
			return g.label, g.icon
		}
	}
	return key, "doc"
}

// kindNames is what a document kind is called where a person reads it.
var kindNames = map[string]string{
	"doc": "Documents", "wiki": "Wiki page", "note": "Note", "template": "Template", "daily_report": "Daily report", "sheet": "Sheets", "deck": "Slides", "pdf": "PDF",
	"work_order": "Work order", "asset": "Asset", "purchase_order": "Purchase order",
}

// HitHref is where a Hearth search hit opens. A file leads to the document it hangs off, because a file has no page of its own and
// its permissions live there. A note or a call has no page either; it lives on the timeline of the record it is about.
func HitHref(h search.Hit) string {
	switch {
	case h.EntityType == string(core.EntityFile) && h.ParentID != "":
		return "/documents/" + h.ParentID
	case h.EntityType == string(core.EntityContact):
		return "/contacts/" + h.EntityID
	case h.EntityType == string(core.EntityCompany):
		return "/companies/" + h.EntityID
	case h.EntityType == string(core.EntityDeal):
		return "/deals/" + h.EntityID
	case h.EntityType == search.EntityActivity:
		if kind, id, ok := strings.Cut(h.ParentID, ":"); ok {
			if base, ok := map[string]string{"company": "/companies/", "contact": "/contacts/", "deal": "/deals/"}[kind]; ok {
				return base + id + "#timeline"
			}
		}
		return "/search"
	}
	return "/documents/" + h.EntityID
}

func (s *Service) docs(ctx context.Context, who Who, q string) (Event, error) {
	res, err := s.Docs.Search(ctx, who.OrgID, who.Subjects, search.Query{Text: q, Limit: 40 + 5*who.per()})
	if err != nil {
		return Event{}, err
	}
	terms := Terms(q)
	by := map[string][]Item{}
	var labels map[string]search.DocMeta
	if s.Labels != nil {
		var ids []string
		for _, h := range res.Hits {
			if h.EntityType == string(core.EntityDocument) {
				ids = append(ids, h.EntityID)
			} else if h.EntityType == string(core.EntityFile) && h.ParentID != "" {
				ids = append(ids, h.ParentID)
			}
		}
		labels, _ = s.Labels.DocMeta(ctx, who.OrgID, ids) // a label that cannot be read is a result without one, never a failed search
	}
	for _, h := range res.Hits {
		key := "document"
		meta := kindNames[h.Kind]
		switch {
		case h.EntityType == string(core.EntityFile):
			key, meta = "file", "File"
		case h.EntityType == string(core.EntityContact):
			key, meta = "contact", ""
		case h.EntityType == string(core.EntityCompany):
			key, meta = "company", ""
		case h.EntityType == string(core.EntityDeal):
			key, meta = "deal", ""
		case h.EntityType == search.EntityActivity:
			key, meta = "note", ""
		case h.Kind == "task":
			key, meta = "task", ""
		}
		_, icon := hearthGroup(key)
		it := Item{
			ID: h.EntityType + ":" + h.EntityID, Title: Highlight(orUntitled(h.Title), terms), Snippet: fromEngine(h.Snippet, terms),
			Meta: meta, Href: HitHref(h), Icon: icon, Updated: rfc(h.UpdatedAt),
		}
		lid := h.EntityID
		if h.EntityType == string(core.EntityFile) {
			lid = h.ParentID
		}
		if m, ok := labels[lid]; ok {
			it.OwnerID, it.Owner, it.PlaceID, it.Place = m.OwnerID, m.OwnerName, m.SpaceID, m.SpaceName
		}
		by[key] = append(by[key], it)
	}
	return Event{Groups: ordered(by, "hearth", who.per()), Engine: res.Engine}, nil
}

func rfc(t time.Time) string {
	if t.IsZero() {
		return ""
	}
	return t.UTC().Format(time.RFC3339)
}

func orUntitled(t string) string {
	if strings.TrimSpace(t) == "" {
		return "Untitled"
	}
	return t
}

// ordered turns buckets into groups in the house order, capped per group.
func ordered(by map[string][]Item, system string, n int) []Group {
	var out []Group
	for _, g := range hearthGroups {
		items := by[g.key]
		if len(items) == 0 {
			continue
		}
		if len(items) > n {
			items = items[:n]
		}
		for i := range items {
			items[i].App, items[i].Type = system, g.key
		}
		out = append(out, Group{Key: g.key, Label: g.label, System: system, Items: items})
	}
	return out
}

// ---- chat ----

func (s *Service) chat(ctx context.Context, who Who, q string) (Event, error) {
	hits, err := s.Chat.Messages(ctx, who.OrgID, who.PrincipalID, q, who.per())
	if err != nil {
		return Event{}, err
	}
	terms := Terms(q)
	var items []Item
	for i, h := range hits {
		meta := h.AuthorName + " · " + h.At.Format("2 Jan 2006")
		if h.Archived {
			meta += " · archived"
		}
		items = append(items, Item{ID: fmt.Sprintf("message:%s:%d", h.ChannelID, i), Title: Highlight("#"+h.ChannelName, terms),
			Snippet: Highlight(stripBold(h.Excerpt), terms), Meta: meta, Href: "/channels/" + h.ChannelID, Icon: "chat",
			Owner: h.AuthorName, Updated: rfc(h.At), Place: "#" + h.ChannelName})
	}
	return Event{Groups: ordered(map[string][]Item{"chat": items}, "hearth", who.per())}, nil
}

var boldTags = strings.NewReplacer("<b>", "", "</b>", "")

func stripBold(s string) string { return boldTags.Replace(s) }

// ---- mail ----

func (s *Service) mail(ctx context.Context, who Who, q string) (Event, error) {
	msgs, err := s.Mail.Search(ctx, who.OrgID, who.PrincipalID, "Inbox", q, time.Time{}, time.Time{}, who.per())
	if err != nil {
		switch {
		case errors.Is(err, mail.ErrNotConfigured), errors.Is(err, mail.ErrNoMailbox):
			return Event{}, errUnavailable{"no mailbox connected"}
		case errors.Is(err, mail.ErrLogin):
			return Event{}, errUnavailable{"mailbox sign-in needs attention"}
		}
		return Event{}, err
	}
	terms := Terms(q)
	var items []Item
	for _, m := range msgs {
		items = append(items, Item{ID: fmt.Sprintf("mail:%d", m.UID), Title: Highlight(orNoSubject(m.Subject), terms), Snippet: Highlight(m.From, terms),
			Meta: m.Date.Format("2 Jan 2006"), Href: fmt.Sprintf("/mail/message?folder=Inbox&uid=%d", m.UID), Icon: "mail", Updated: rfc(m.Date)})
	}
	return Event{Groups: ordered(map[string][]Item{"mail": items}, "hearth", who.per())}, nil
}

func orNoSubject(s string) string {
	if strings.TrimSpace(s) == "" {
		return "(no subject)"
	}
	return s
}

// ---- people ----

func (s *Service) people(ctx context.Context, who Who, q string) (Event, error) {
	list, err := s.People.People(ctx, who.OrgID)
	if err != nil {
		return Event{}, err
	}
	terms := Terms(q)
	needle := strings.ToLower(strings.TrimSpace(q))
	var items []Item
	for _, p := range list {
		if !strings.Contains(strings.ToLower(p.Name), needle) {
			continue
		}
		items = append(items, Item{ID: "person:" + p.ID, Title: Highlight(p.Name, terms), Href: "/people/" + p.ID, Icon: "person"})
		if len(items) == who.per() {
			break
		}
	}
	return Event{Groups: ordered(map[string][]Item{"person": items}, "hearth", who.per())}, nil
}

// ---- EmberOps ----

// opsLabels names an EmberOps doctype's group where a person reads it.
var opsLabels = map[string]groupDef{
	"Maintenance Work Order": {"Work orders", "workorder"}, "Work Order": {"Production orders", "workorder"},
	"Asset": {"Assets", "asset"}, "Purchase Order": {"Purchase orders", "purchase"}, "Supplier": {"Suppliers", "company"},
	"Customer": {"Customers", "company"}, "Item": {"Items", "item"}, "Maintenance Plan": {"Maintenance plans", "plan"},
	"Sales Order": {"Sales orders", "purchase"}, "Project": {"Projects", "task"},
	"Help Article": {"Knowledge base", "doc"}, "Wiki Page": {"Knowledge base", "doc"},
	"Quality Inspection": {"Inspections", "plan"}, "LMS Course": {"Courses", "doc"}, "Course Lesson": {"Lessons", "doc"},
}

// opsOrder puts the first-look doctypes in a fixed order; anything else follows alphabetically.
var opsOrder = []string{"Maintenance Work Order", "Asset", "Purchase Order", "Supplier", "Customer", "Item", "Maintenance Plan",
	"Work Order", "Sales Order", "Project", "Quality Inspection", "Help Article", "Wiki Page", "LMS Course", "Course Lesson"}

// DeskURL builds the address of an EmberOps record from the site root and the route the addon answered. Only a Desk route, the
// University (/lms) or the knowledge base reading pages (/knowledge-base/<article>) are accepted: an answer that names any other
// path is dropped rather than followed. EmberOps 2.0.14 moved a Help Article's route from the Desk form to the reading page, and
// until this accepted it every knowledge base article was dropped here without a word.
func DeskURL(base, route string) (string, bool) {
	if !(strings.HasPrefix(route, "/app/") || route == "/lms" || strings.HasPrefix(route, "/lms/") || strings.HasPrefix(route, "/knowledge-base/")) || strings.Contains(route, "..") || strings.ContainsAny(route, "?#\\\n\r") {
		return "", false
	}
	b, err := url.Parse(strings.TrimRight(base, "/"))
	if err != nil || (b.Scheme != "https" && b.Scheme != "http") || b.Host == "" {
		return "", false
	}
	parts := strings.Split(strings.TrimPrefix(route, "/"), "/")
	for i, p := range parts {
		parts[i] = url.PathEscape(p)
	}
	return b.Scheme + "://" + b.Host + strings.TrimRight(b.Path, "/") + "/" + strings.Join(parts, "/"), true
}

func (s *Service) ops(ctx context.Context, who Who, q string) (Event, error) {
	hits, err := s.Ops.GlobalSearch(ctx, q, who.per())
	if err != nil {
		if errors.Is(err, emberops.ErrNoPerson) {
			return Event{}, errUnavailable{"sign in with Vord to search EmberOps"}
		}
		return Event{}, err
	}
	terms := Terms(q)
	byType := map[string][]Item{}
	for _, h := range hits {
		href, ok := DeskURL(s.OpsBase, h.Route)
		if !ok {
			continue
		}
		def, known := opsLabels[h.Doctype]
		if !known {
			def = groupDef{h.Doctype, "doc"}
		}
		meta := h.Subtitle
		app := "ops"
		if h.Area == "university" {
			app = "university"
		}
		byType[h.Doctype] = append(byType[h.Doctype], Item{ID: "ops:" + h.Doctype + ":" + h.Name, Title: Highlight(orName(h.Title, h.Name), terms),
			Snippet: Highlight(h.Snippet, terms), Meta: meta, Href: href, External: true, Icon: def.icon,
			App: app, Type: OpsType(h.Doctype), Status: h.Subtitle, Updated: opsTime(h.Modified)})
	}
	types := make([]string, 0, len(byType))
	for t := range byType {
		types = append(types, t)
	}
	rank := func(t string) int {
		for i, o := range opsOrder {
			if o == t {
				return i
			}
		}
		return len(opsOrder)
	}
	sort.Slice(types, func(i, j int) bool {
		if ri, rj := rank(types[i]), rank(types[j]); ri != rj {
			return ri < rj
		}
		return types[i] < types[j]
	})
	var groups []Group
	merged := map[string]int{}
	for _, t := range types {
		def, known := opsLabels[t]
		if !known {
			def = groupDef{t, "doc"}
		}
		items := byType[t]
		system := "ops"
		if len(items) > 0 && items[0].App == "university" {
			system = "university"
		}
		// Two doctypes can share a label (a help article and a wiki page are both the knowledge base).
		if i, ok := merged[def.label]; ok {
			groups[i].Items = append(groups[i].Items, items...)
			continue
		}
		merged[def.label] = len(groups)
		groups = append(groups, Group{Key: "ops:" + t, Label: def.label, System: system, Items: items})
	}
	return Event{Groups: groups}, nil
}

// OpsType is the one-word type an EmberOps doctype goes by in the result list.
func OpsType(doctype string) string {
	switch doctype {
	case "Maintenance Work Order":
		return "work_order"
	case "Work Order":
		return "production_order"
	case "Help Article", "Wiki Page":
		return "article"
	case "LMS Course":
		return "course"
	case "Course Lesson":
		return "lesson"
	case "Quality Inspection":
		return "inspection"
	}
	return strings.ReplaceAll(strings.ToLower(strings.TrimSpace(doctype)), " ", "_")
}

// opsTime reads Frappe's "2006-01-02 15:04:05.999999" into RFC 3339, or nothing when it does not parse.
func opsTime(v string) string {
	for _, layout := range []string{"2006-01-02 15:04:05.999999", "2006-01-02 15:04:05", time.RFC3339} {
		if t, err := time.Parse(layout, strings.TrimSpace(v)); err == nil {
			return t.UTC().Format(time.RFC3339)
		}
	}
	return ""
}

func orName(title, name string) string {
	if strings.TrimSpace(title) == "" {
		return name
	}
	return title
}

// ---- text ----

var wordRE = regexp.MustCompile(`[\p{L}\p{N}][\p{L}\p{N}'_-]*`)

// Terms are the words of a query worth marking: operators and one-letter words are not.
func Terms(q string) []string {
	var out []string
	seen := map[string]bool{}
	for _, w := range wordRE.FindAllString(q, -1) {
		lw := strings.ToLower(w)
		if utf8.RuneCountInString(lw) < 2 || lw == "or" || lw == "and" || seen[lw] {
			continue
		}
		seen[lw] = true
		out = append(out, w)
	}
	return out
}

// Highlight escapes text and wraps each occurrence of a term in <mark>. The only HTML it returns is its own <mark> tags.
func Highlight(text string, terms []string) string {
	text = strings.TrimSpace(text)
	if text == "" {
		return ""
	}
	text = clip(text, 220)
	if len(terms) == 0 {
		return html.EscapeString(text)
	}
	parts := make([]string, len(terms))
	for i, t := range terms {
		parts[i] = regexp.QuoteMeta(t)
	}
	re, err := regexp.Compile("(?i)" + strings.Join(parts, "|"))
	if err != nil {
		return html.EscapeString(text)
	}
	var b strings.Builder
	last := 0
	for _, m := range re.FindAllStringIndex(text, -1) {
		b.WriteString(html.EscapeString(text[last:m[0]]))
		b.WriteString("<mark>" + html.EscapeString(text[m[0]:m[1]]) + "</mark>")
		last = m[1]
	}
	b.WriteString(html.EscapeString(text[last:]))
	return b.String()
}

// fromEngine turns a snippet an engine made (escaped text with <mark>) into one in this package's own form, so every source's
// snippet is made by the same function and nothing an engine returns reaches a page as markup.
func fromEngine(snippet string, terms []string) string {
	plain := html.UnescapeString(strings.NewReplacer("<mark>", "", "</mark>", "").Replace(snippet))
	return Highlight(plain, terms)
}

func clip(s string, n int) string {
	if utf8.RuneCountInString(s) <= n {
		return s
	}
	r := []rune(s)
	return strings.TrimSpace(string(r[:n])) + "…"
}

// ---- channels, calendar, forms ----

func (s *Service) entries(hits []EntryHit, key, system, icon string, who Who, q string) Event {
	terms := Terms(q)
	items := make([]Item, 0, len(hits))
	for _, h := range hits {
		items = append(items, Item{ID: key + ":" + h.ID, Title: Highlight(orUntitled(h.Title), terms), Snippet: Highlight(h.Detail, terms),
			Href: h.Href, Icon: icon, Owner: h.Owner, Place: h.Place, Status: h.Status, Updated: rfc(h.At)})
	}
	return Event{Groups: ordered(map[string][]Item{key: items}, system, who.per())}
}

func (s *Service) channels(ctx context.Context, who Who, q string) (Event, error) {
	hits, err := s.Channels.Channels(ctx, who.OrgID, who.PrincipalID, q, who.per())
	if err != nil {
		return Event{}, err
	}
	return s.entries(hits, "channel", "hearth", "chat", who, q), nil
}

func (s *Service) calendar(ctx context.Context, who Who, q string) (Event, error) {
	hits, err := s.Calendar.Events(ctx, who.OrgID, who.PrincipalID, q, who.per())
	if err != nil {
		return Event{}, err
	}
	return s.entries(hits, "event", "hearth", "task", who, q), nil
}

func (s *Service) forms(ctx context.Context, who Who, q string) (Event, error) {
	hits, err := s.Forms.Forms(ctx, q, who.per())
	if err != nil {
		return Event{}, err
	}
	return s.entries(hits, "form", "hearth", "doc", who, q), nil
}

func (s *Service) noteHits(ctx context.Context, who Who, q string) (Event, error) {
	hits, err := s.Notes.Notes(ctx, who.OrgID, who.PrincipalID, q, who.per())
	if err != nil {
		return Event{}, err
	}
	return s.entries(hits, "quicknote", "hearth", "note", who, q), nil
}

func (s *Service) sites(ctx context.Context, who Who, q string) (Event, error) {
	hits, err := s.Sites.Sites(ctx, who.OrgID, who.PrincipalID, q, who.per())
	if err != nil {
		return Event{}, err
	}
	var pages, news []EntryHit
	for _, h := range hits {
		if h.Status == "news" {
			h.Status = ""
			news = append(news, h)
		} else {
			pages = append(pages, h)
		}
	}
	a := s.entries(pages, "sitepage", "hearth", "doc", who, q)
	b := s.entries(news, "sitenews", "hearth", "doc", who, q)
	return Event{Groups: append(a.Groups, b.Groups...)}, nil
}

// public finds pages of our public sites. Each opens on its own site, so every item is external.
func (s *Service) public(ctx context.Context, who Who, q string) (Event, error) {
	hits, err := s.Public.Public(ctx, q, who.per())
	if err != nil {
		return Event{}, err
	}
	e := s.entries(hits, "public", "public", "doc", who, q)
	for gi := range e.Groups {
		for i := range e.Groups[gi].Items {
			e.Groups[gi].Items[i].External = true
		}
	}
	return e, nil
}

func (s *Service) training(ctx context.Context, who Who, q string) (Event, error) {
	hits, err := s.Training.Training(ctx, who.OrgID, who.PrincipalID, q, who.per())
	if err != nil {
		return Event{}, err
	}
	return s.entries(hits, "training", "hearth", "task", who, q), nil
}

// ---- Thoth ----

var thothGroups = []struct{ key, label string }{{"ticket", "Tickets"}, {"reply", "Ticket replies"}, {"article", "Knowledge base"}}

// thoth asks Thoth as the person. Its address comes from the person's own answer, never from the query, and only a path on the
// Thoth site's own origin is kept.
func (s *Service) thoth(ctx context.Context, who Who, q string) (Event, error) {
	hits, err := s.Thoth.Search(ctx, q, who.per())
	if err != nil {
		if errors.Is(err, emberops.ErrNoPerson) {
			return Event{}, errUnavailable{"sign in with Vord to search Thoth"}
		}
		return Event{}, err
	}
	terms := Terms(q)
	by := map[string][]Item{}
	for _, h := range hits {
		by[h.Type] = append(by[h.Type], Item{ID: "thoth:" + h.Type + ":" + h.ID, Title: Highlight(h.Title, terms), Snippet: Highlight(h.Snippet, terms),
			Meta: h.Status, Href: h.URL, External: true, Icon: "doc", App: "thoth", Type: h.Type, Owner: h.Owner, Status: h.Status, Place: h.Place,
			Updated: rfc(h.Updated)})
	}
	var groups []Group
	for _, g := range thothGroups {
		if items := by[g.key]; len(items) > 0 {
			if len(items) > who.per() {
				items = items[:who.per()]
			}
			groups = append(groups, Group{Key: "thoth:" + g.key, Label: g.label, System: "thoth", Items: items})
		}
	}
	return Event{Groups: groups}, nil
}
