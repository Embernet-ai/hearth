package api

// The workspace suite as tools: retention and legal hold, eDiscovery, the usage report, devices, rooms and the wiki. An admin's
// token changes retention and holds and runs searches; the service checks that, so a tool and the Settings page answer the same.
// Every delete archives, and every archive has a restore.

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/Embernet-ai/hearth/internal/agents"
	"github.com/Embernet-ai/hearth/internal/workspace"
)

// WorkspaceStore is the workspace suite as the tools use it. *workspace.Service satisfies it.
type WorkspaceStore interface {
	Policies(ctx context.Context, orgID string) ([]workspace.Policy, error)
	SetPolicy(ctx context.Context, orgID, actor, scope string, days int, enabled bool) (*workspace.Policy, error)
	RemovePolicy(ctx context.Context, orgID, actor, id string) error
	SweepNow(ctx context.Context, orgID, actor string) (map[string]int, error)
	RestoreSwept(ctx context.Context, orgID, actor, scope string) (int, error)
	Holds(ctx context.Context, orgID string, withReleased bool) ([]workspace.Hold, error)
	PlaceHold(ctx context.Context, orgID, actor string, in workspace.HoldInput) (*workspace.Hold, error)
	ReleaseHold(ctx context.Context, orgID, actor, id string) error
	Discover(ctx context.Context, orgID, actor string, q workspace.DiscoveryQuery) ([]workspace.Hit, error)
	IsAdmin(ctx context.Context, orgID, actor string) bool
	Matters(ctx context.Context, orgID string, withClosed bool) ([]workspace.Matter, error)
	CreateMatter(ctx context.Context, orgID, actor string, in workspace.MatterInput) (*workspace.Matter, error)
	UpdateMatter(ctx context.Context, orgID, actor, id string, in workspace.MatterInput) (*workspace.Matter, error)
	CloseMatter(ctx context.Context, orgID, actor, id string, closed bool) error
	MatterSearch(ctx context.Context, orgID, actor, id, term string, limit int) ([]workspace.Hit, error)
	Usage(ctx context.Context, orgID, actor string, from, to time.Time) ([]workspace.UsageRow, workspace.UsageTotals, error)
	Devices(ctx context.Context, orgID, actor string) ([]workspace.Device, error)
	RevokeDevice(ctx context.Context, orgID, actor, id string) error
	Resources(ctx context.Context, orgID string, withArchived bool) ([]workspace.Resource, error)
	AddResource(ctx context.Context, orgID, actor string, r workspace.Resource) (*workspace.Resource, error)
	SetResourceArchived(ctx context.Context, orgID, actor, id string, archived bool) error
	BookResource(ctx context.Context, orgID, actor, resourceID, title string, from, to time.Time) (*workspace.Booking, error)
	Bookings(ctx context.Context, orgID, resourceID string, from, to time.Time, withCancelled bool) ([]workspace.Booking, error)
	CancelBooking(ctx context.Context, orgID, actor, id string) error
	WikiTree(ctx context.Context, orgID string, withArchived bool) ([]workspace.WikiPage, error)
	WikiPageBySlug(ctx context.Context, orgID, slug string, withArchived bool) (*workspace.WikiPage, error)
	CreateWikiPage(ctx context.Context, orgID, actor string, in workspace.WikiInput) (*workspace.WikiPage, error)
	UpdateWikiPage(ctx context.Context, orgID, actor, id string, version int, in workspace.WikiInput) (*workspace.WikiPage, error)
	SetWikiArchived(ctx context.Context, orgID, actor, id string, archived bool) error
}

// WithWorkspace switches the workspace tools on. Nil leaves them off.
func (s *Service) WithWorkspace(w WorkspaceStore) *Service { s.ws = w; return s }

func strArr(desc string) map[string]any {
	return map[string]any{"type": "array", "items": map[string]any{"type": "string"}, "description": desc}
}

func day(a map[string]any, k string, endOfDay bool) *time.Time {
	t, err := time.ParseInLocation("2006-01-02", argStr(a, k), time.Local)
	if err != nil {
		return nil
	}
	if endOfDay {
		t = t.Add(24*time.Hour - time.Second)
	}
	return &t
}

func (s *Service) workspaceTools() []appTool {
	return []appTool{
		{name: "retention_status", desc: "The retention policies (how long messages, files and documents are kept before they are archived), the legal holds, and how many items retention has archived and not yet restored.",
			run: func(s *Service, ctx context.Context, c *agents.Caller, a map[string]any) (string, error) {
				pols, err := s.ws.Policies(ctx, c.OrgID)
				if err != nil {
					return "", err
				}
				holds, err := s.ws.Holds(ctx, c.OrgID, false)
				if err != nil {
					return "", err
				}
				var b strings.Builder
				for _, p := range pols {
					fmt.Fprintf(&b, "- policy %s: archive after %d days, enabled=%v id=%s\n", p.Scope, p.Days, p.Enabled, p.ID)
				}
				for _, h := range holds {
					fmt.Fprintf(&b, "- hold %q matter=%q custodians=%s id=%s\n", h.Name, h.Matter, strings.Join(h.CustodianNames, ", "), h.ID)
				}
				if b.Len() == 0 {
					return "No retention policies and no legal holds.", nil
				}
				return b.String(), nil
			}},
		{name: "retention_set", write: true, desc: "Set how long a kind of content is kept before retention archives it: messages, files or documents, in days. Archived items are restorable and a legal hold keeps its custodians' content out of every sweep. An admin only.",
			props:    map[string]any{"scope": p("string", "messages, files or documents."), "days": p("integer", "Archive what is older than this many days."), "enabled": p("boolean", "Default true.")},
			required: []string{"scope", "days"},
			run: func(s *Service, ctx context.Context, c *agents.Caller, a map[string]any) (string, error) {
				days, _ := argInt(a, "days")
				pol, err := s.ws.SetPolicy(ctx, c.OrgID, c.AgentID, argStr(a, "scope"), days, a["enabled"] != false)
				if err != nil {
					return "", err
				}
				return fmt.Sprintf("Retention for %s is %d days, enabled=%v.", pol.Scope, pol.Days, pol.Enabled), nil
			}},
		{name: "retention_remove", write: true, desc: "Archive a retention policy by id. What it already archived stays archived until retention_restore. An admin only.",
			props: map[string]any{"id": p("string", "The policy id from retention_status.")}, required: []string{"id"},
			run: func(s *Service, ctx context.Context, c *agents.Caller, a map[string]any) (string, error) {
				if err := s.ws.RemovePolicy(ctx, c.OrgID, c.AgentID, argStr(a, "id")); err != nil {
					return "", err
				}
				return "Policy archived.", nil
			}},
		{name: "retention_run", write: true, desc: "Apply the retention policies now. Returns how many items were archived per kind. An admin only.",
			run: func(s *Service, ctx context.Context, c *agents.Caller, a map[string]any) (string, error) {
				got, err := s.ws.SweepNow(ctx, c.OrgID, c.AgentID)
				if err != nil {
					return "", err
				}
				return fmt.Sprintf("Archived: %v.", got), nil
			}},
		{name: "retention_restore", write: true, desc: "Restore everything retention archived in one kind (messages, files or documents) that is still archived. An admin only.",
			props: map[string]any{"scope": p("string", "messages, files or documents.")}, required: []string{"scope"},
			run: func(s *Service, ctx context.Context, c *agents.Caller, a map[string]any) (string, error) {
				n, err := s.ws.RestoreSwept(ctx, c.OrgID, c.AgentID, argStr(a, "scope"))
				if err != nil {
					return "", err
				}
				return fmt.Sprintf("Restored %d.", n), nil
			}},
		{name: "legalhold_place", write: true, desc: "Place a legal hold: the content of the custodians (everybody if none are named), optionally inside a date range, is kept out of every retention sweep until the hold is released. An admin only.",
			props: map[string]any{"name": p("string", "The hold's name."), "matter": p("string", "The matter or case."), "custodians": strArr("Person ids. None means everybody."),
				"from": p("string", "Optional YYYY-MM-DD."), "to": p("string", "Optional YYYY-MM-DD.")}, required: []string{"name"},
			run: func(s *Service, ctx context.Context, c *agents.Caller, a map[string]any) (string, error) {
				h, err := s.ws.PlaceHold(ctx, c.OrgID, c.AgentID, workspace.HoldInput{Name: argStr(a, "name"), Matter: argStr(a, "matter"),
					Custodians: argStrs(a, "custodians"), From: day(a, "from", false), To: day(a, "to", true)})
				if err != nil {
					return "", err
				}
				return "Hold placed. id=" + h.ID, nil
			}},
		{name: "legalhold_release", write: true, desc: "Release a legal hold. The hold stays in the history with who released it. An admin only.",
			props: map[string]any{"id": p("string", "The hold id from retention_status.")}, required: []string{"id"},
			run: func(s *Service, ctx context.Context, c *agents.Caller, a map[string]any) (string, error) {
				if err := s.ws.ReleaseHold(ctx, c.OrgID, c.AgentID, argStr(a, "id")); err != nil {
					return "", err
				}
				return "Hold released.", nil
			}},
		{name: "ediscovery_search", desc: "Search messages, documents and file names, archived ones included, for a term, optionally by custodian and date range. The search is written to the audit log. An admin only.",
			props: map[string]any{"term": p("string", "Words to find."), "custodians": strArr("Person ids."), "from": p("string", "Optional YYYY-MM-DD."),
				"to": p("string", "Optional YYYY-MM-DD."), "limit": p("integer", "Up to 200. Default 50.")},
			run: func(s *Service, ctx context.Context, c *agents.Caller, a map[string]any) (string, error) {
				limit, _ := argInt(a, "limit")
				if limit <= 0 || limit > 200 {
					limit = 50
				}
				hits, err := s.ws.Discover(ctx, c.OrgID, c.AgentID, workspace.DiscoveryQuery{Term: argStr(a, "term"), Custodians: argStrs(a, "custodians"),
					From: day(a, "from", false), To: day(a, "to", true), Limit: limit})
				if err != nil {
					return "", err
				}
				var b strings.Builder
				for _, h := range hits {
					fmt.Fprintf(&b, "- %s %s by %s %q archived=%v id=%s\n", h.Kind, h.When.Format("2006-01-02"), h.Author, h.Title, h.Archived, h.ID)
				}
				if b.Len() == 0 {
					return "Nothing found.", nil
				}
				return b.String(), nil
			}},
		{name: "matter_list", desc: "List the matters (a client matter's folders, people, words, dates and retention period). Closed ones are included when asked for. An admin only.",
			props: map[string]any{"include_closed": p("boolean", "Also list closed matters.")},
			run: func(s *Service, ctx context.Context, c *agents.Caller, a map[string]any) (string, error) {
				if !s.ws.IsAdmin(ctx, c.OrgID, c.AgentID) {
					return "", workspace.ErrNotAdmin
				}
				ms, err := s.ws.Matters(ctx, c.OrgID, argBool(a, "include_closed"))
				if err != nil {
					return "", err
				}
				var b strings.Builder
				for _, m := range ms {
					ret := "organisation policy"
					if m.RetentionDays != nil {
						ret = fmt.Sprintf("%d days", *m.RetentionDays)
					}
					fmt.Fprintf(&b, "- %s client=%q ref=%q retention=%s open=%v folders=%d people=%d words=%d id=%s\n", m.Name, m.Client, m.Reference, ret, m.Open(), len(m.Spaces), len(m.Custodians), len(m.Terms), m.ID)
				}
				if b.Len() == 0 {
					return "No matters.", nil
				}
				return b.String(), nil
			}},
		{name: "matter_save", write: true, desc: "Open a matter, or change one when an id is given. A matter takes in everything in its folders (and below), and anything with one of its words that belongs to one of its people, inside its dates. Retention days, when set, archive what the matter holds after that long instead of the organisation's policy. An admin only.",
			props: map[string]any{"id": p("string", "Leave empty to open a new matter."), "name": p("string", "The matter's name."), "client": p("string", "The client."), "reference": p("string", "A matter number."),
				"folders": strArr("Folder (space) ids."), "people": strArr("Person ids."), "words": strArr("Words that find the matter's content, like a client name."),
				"from": p("string", "Optional YYYY-MM-DD."), "to": p("string", "Optional YYYY-MM-DD."), "retention_days": p("integer", "Optional. Empty follows the organisation's policy.")}, required: []string{"name"},
			run: func(s *Service, ctx context.Context, c *agents.Caller, a map[string]any) (string, error) {
				in := workspace.MatterInput{Name: argStr(a, "name"), Client: argStr(a, "client"), Reference: argStr(a, "reference"), Spaces: argStrs(a, "folders"),
					Custodians: argStrs(a, "people"), Terms: argStrs(a, "words"), From: day(a, "from", false), To: day(a, "to", true)}
				if d, ok := argInt(a, "retention_days"); ok && d > 0 {
					in.RetentionDays = &d
				}
				var m *workspace.Matter
				var err error
				if id := argStr(a, "id"); id != "" {
					m, err = s.ws.UpdateMatter(ctx, c.OrgID, c.AgentID, id, in)
				} else {
					m, err = s.ws.CreateMatter(ctx, c.OrgID, c.AgentID, in)
				}
				if err != nil {
					return "", err
				}
				return "Saved. id=" + m.ID, nil
			}},
		{name: "matter_close", write: true, desc: "Close a matter, or reopen it. A closed matter keeps its retention rule and stays searchable. An admin only.",
			props: map[string]any{"id": p("string", "The matter id."), "reopen": p("boolean", "Reopen instead of close.")}, required: []string{"id"},
			run: func(s *Service, ctx context.Context, c *agents.Caller, a map[string]any) (string, error) {
				if err := s.ws.CloseMatter(ctx, c.OrgID, c.AgentID, argStr(a, "id"), !argBool(a, "reopen")); err != nil {
					return "", err
				}
				return "Done.", nil
			}},
		{name: "matter_search", desc: "Everything a matter takes in: every message, document, file and stored email, archived ones included, optionally narrowed by a word. The search is written to the audit log. An admin only.",
			props: map[string]any{"id": p("string", "The matter id."), "term": p("string", "Optional word to narrow by."), "limit": p("integer", "Up to 200. Default 50.")}, required: []string{"id"},
			run: func(s *Service, ctx context.Context, c *agents.Caller, a map[string]any) (string, error) {
				limit, _ := argInt(a, "limit")
				if limit <= 0 || limit > 200 {
					limit = 50
				}
				hits, err := s.ws.MatterSearch(ctx, c.OrgID, c.AgentID, argStr(a, "id"), argStr(a, "term"), limit)
				if err != nil {
					return "", err
				}
				var b strings.Builder
				for _, h := range hits {
					fmt.Fprintf(&b, "- %s %s by %s %q archived=%v id=%s\n", h.Kind, h.When.Format("2006-01-02"), h.Author, h.Title, h.Archived, h.ID)
				}
				if b.Len() == 0 {
					return "Nothing found.", nil
				}
				return b.String(), nil
			}},
		{name: "usage_report", desc: "How each person used the workspace between two dates (default the last 30 days): messages, documents, files, bookings, devices and when they were last seen. An admin only.",
			props: map[string]any{"from": p("string", "YYYY-MM-DD."), "to": p("string", "YYYY-MM-DD.")},
			run: func(s *Service, ctx context.Context, c *agents.Caller, a map[string]any) (string, error) {
				to, from := time.Now().Add(time.Hour), time.Now().AddDate(0, 0, -30)
				if t := day(a, "from", false); t != nil {
					from = *t
				}
				if t := day(a, "to", false); t != nil {
					to = t.Add(24 * time.Hour)
				}
				rows, tot, err := s.ws.Usage(ctx, c.OrgID, c.AgentID, from, to)
				if err != nil {
					return "", err
				}
				var b strings.Builder
				fmt.Fprintf(&b, "%d people, %d active; %d messages, %d documents, %d files; storage %d bytes.\n", tot.People, tot.ActivePeople, tot.Messages, tot.Documents, tot.Files, tot.StorageBytes)
				for _, r := range rows {
					fmt.Fprintf(&b, "- %s: %d messages, %d documents, %d files, %d bookings, %d devices\n", r.Name, r.Messages, r.Documents, r.Files, r.Bookings, r.Devices)
				}
				return b.String(), nil
			}},
		{name: "devices_list", desc: "The browsers and phones signed in to Hearth: your own, or everybody's for an admin.",
			run: func(s *Service, ctx context.Context, c *agents.Caller, a map[string]any) (string, error) {
				ds, err := s.ws.Devices(ctx, c.OrgID, c.AgentID)
				if err != nil {
					return "", err
				}
				var b strings.Builder
				for _, d := range ds {
					fmt.Fprintf(&b, "- %s %s %q ip=%s since %s id=%s\n", d.Person, d.Kind, d.Label, d.IP, d.CreatedAt.Format("2006-01-02"), d.ID)
				}
				if b.Len() == 0 {
					return "No devices.", nil
				}
				return b.String(), nil
			}},
		{name: "device_revoke", write: true, desc: "Sign a device out. Your own, or anybody's for an admin. The audit log records who did it.",
			props: map[string]any{"id": p("string", "The device id from devices_list.")}, required: []string{"id"},
			run: func(s *Service, ctx context.Context, c *agents.Caller, a map[string]any) (string, error) {
				if err := s.ws.RevokeDevice(ctx, c.OrgID, c.AgentID, argStr(a, "id")); err != nil {
					return "", err
				}
				return "Signed out.", nil
			}},
		{name: "rooms_list", desc: "The rooms and equipment people can book, and what is booked in the next seven days.",
			run: func(s *Service, ctx context.Context, c *agents.Caller, a map[string]any) (string, error) {
				rooms, err := s.ws.Resources(ctx, c.OrgID, false)
				if err != nil {
					return "", err
				}
				now := time.Now()
				bs, err := s.ws.Bookings(ctx, c.OrgID, "", now, now.AddDate(0, 0, 7), false)
				if err != nil {
					return "", err
				}
				var b strings.Builder
				for _, r := range rooms {
					fmt.Fprintf(&b, "- %s (%s, seats %d) id=%s\n", r.Name, r.Kind, r.Capacity, r.ID)
				}
				for _, x := range bs {
					fmt.Fprintf(&b, "  booked %s to %s: %s %q id=%s\n", x.Starts.Format("Mon 2006-01-02 15:04"), x.Ends.Format("15:04"), x.Resource, x.Title, x.ID)
				}
				if b.Len() == 0 {
					return "No rooms set up.", nil
				}
				return b.String(), nil
			}},
		{name: "room_add", write: true, desc: "Add a room or piece of equipment people can book. An admin only.",
			props: map[string]any{"name": p("string", ""), "kind": p("string", "room, equipment, vehicle or desk. Default room."), "capacity": p("integer", ""), "location": p("string", "")}, required: []string{"name"},
			run: func(s *Service, ctx context.Context, c *agents.Caller, a map[string]any) (string, error) {
				n, _ := argInt(a, "capacity")
				r, err := s.ws.AddResource(ctx, c.OrgID, c.AgentID, workspace.Resource{Name: argStr(a, "name"), Kind: argStr(a, "kind"), Capacity: n, Location: argStr(a, "location")})
				if err != nil {
					return "", err
				}
				return "Added. id=" + r.ID, nil
			}},
		{name: "room_archive", write: true, desc: "Archive a room (it takes no new bookings) or restore it. An admin only.",
			props: map[string]any{"id": p("string", ""), "restore": p("boolean", "True to restore.")}, required: []string{"id"},
			run: func(s *Service, ctx context.Context, c *agents.Caller, a map[string]any) (string, error) {
				if err := s.ws.SetResourceArchived(ctx, c.OrgID, c.AgentID, argStr(a, "id"), a["restore"] != true); err != nil {
					return "", err
				}
				return "Done.", nil
			}},
		{name: "room_book", write: true, desc: "Book a room for a time. Refused if the room is taken then. The booking lands on your calendar.",
			props: map[string]any{"room_id": p("string", ""), "title": p("string", "What it is for."), "starts": p("string", "YYYY-MM-DDTHH:MM, your own clock."),
				"ends": p("string", "YYYY-MM-DDTHH:MM.")}, required: []string{"room_id", "title", "starts", "ends"},
			run: func(s *Service, ctx context.Context, c *agents.Caller, a map[string]any) (string, error) {
				from, e1 := time.ParseInLocation("2006-01-02T15:04", argStr(a, "starts"), s.zoneOf(ctx, c))
				to, e2 := time.ParseInLocation("2006-01-02T15:04", argStr(a, "ends"), s.zoneOf(ctx, c))
				if e1 != nil || e2 != nil {
					return "", Refuse("starts and ends are YYYY-MM-DDTHH:MM")
				}
				b, err := s.ws.BookResource(ctx, c.OrgID, c.AgentID, argStr(a, "room_id"), argStr(a, "title"), from, to)
				if err != nil {
					return "", err
				}
				return "Booked. id=" + b.ID, nil
			}},
		{name: "room_cancel", write: true, desc: "Cancel a booking. The person who booked it or an admin. The booking stays in the history, marked cancelled.",
			props: map[string]any{"id": p("string", "The booking id.")}, required: []string{"id"},
			run: func(s *Service, ctx context.Context, c *agents.Caller, a map[string]any) (string, error) {
				if err := s.ws.CancelBooking(ctx, c.OrgID, c.AgentID, argStr(a, "id")); err != nil {
					return "", err
				}
				return "Cancelled.", nil
			}},
		{name: "wiki_list", desc: "The pages of the team wiki.",
			run: func(s *Service, ctx context.Context, c *agents.Caller, a map[string]any) (string, error) {
				ps, err := s.ws.WikiTree(ctx, c.OrgID, false)
				if err != nil {
					return "", err
				}
				var b strings.Builder
				for _, pg := range ps {
					fmt.Fprintf(&b, "- %s (/wiki/%s) published=%v version=%d\n", pg.Title, pg.Slug, pg.Published, pg.Version)
				}
				if b.Len() == 0 {
					return "The wiki has no pages.", nil
				}
				return b.String(), nil
			}},
		{name: "wiki_read", desc: "Read a wiki page by its slug. Markdown.",
			props: map[string]any{"slug": p("string", "")}, required: []string{"slug"},
			run: func(s *Service, ctx context.Context, c *agents.Caller, a map[string]any) (string, error) {
				pg, err := s.ws.WikiPageBySlug(ctx, c.OrgID, argStr(a, "slug"), false)
				if err != nil {
					return "", err
				}
				return fmt.Sprintf("# %s\nversion %d, published=%v, id=%s\n\n%s", pg.Title, pg.Version, pg.Published, pg.ID, pg.Body), nil
			}},
		{name: "wiki_write", write: true, desc: "Create a wiki page, or save a new version of an existing one by slug. Every save is kept as a revision. A page with published true is on the public team site.",
			props: map[string]any{"title": p("string", ""), "slug": p("string", "Address. Made from the title when new."), "body": p("string", "Markdown."),
				"parent_slug": p("string", "Optional parent page."), "published": p("boolean", ""), "version": p("integer", "When changing a page: the version you read. A stale one is refused.")},
			required: []string{"title", "body"},
			run: func(s *Service, ctx context.Context, c *agents.Caller, a map[string]any) (string, error) {
				in := workspace.WikiInput{Title: argStr(a, "title"), Slug: argStr(a, "slug"), Body: argStr(a, "body"), Published: a["published"] == true}
				if ps := argStr(a, "parent_slug"); ps != "" {
					par, err := s.ws.WikiPageBySlug(ctx, c.OrgID, ps, false)
					if err != nil {
						return "", Refuse("no such parent page")
					}
					in.ParentID = par.ID
				}
				slug := in.Slug
				if slug == "" {
					slug = workspace.Slugify(in.Title)
				}
				if cur, err := s.ws.WikiPageBySlug(ctx, c.OrgID, slug, false); err == nil {
					v, ok := argInt(a, "version")
					if !ok {
						v = cur.Version
					}
					in.Position = cur.Position
					pg, err := s.ws.UpdateWikiPage(ctx, c.OrgID, c.AgentID, cur.ID, v, in)
					if err != nil {
						return "", err
					}
					return fmt.Sprintf("Saved version %d of /wiki/%s.", pg.Version, pg.Slug), nil
				}
				pg, err := s.ws.CreateWikiPage(ctx, c.OrgID, c.AgentID, in)
				if err != nil {
					return "", err
				}
				return "Created /wiki/" + pg.Slug, nil
			}},
		{name: "wiki_archive", write: true, desc: "Archive a wiki page (it leaves the tree and its public address stops answering) or restore it. History is kept.",
			props: map[string]any{"slug": p("string", ""), "restore": p("boolean", "True to restore.")}, required: []string{"slug"},
			run: func(s *Service, ctx context.Context, c *agents.Caller, a map[string]any) (string, error) {
				pg, err := s.ws.WikiPageBySlug(ctx, c.OrgID, argStr(a, "slug"), true)
				if err != nil {
					return "", err
				}
				if err := s.ws.SetWikiArchived(ctx, c.OrgID, c.AgentID, pg.ID, a["restore"] != true); err != nil {
					return "", err
				}
				return "Done.", nil
			}},
	}
}

func argBool(a map[string]any, k string) bool {
	b, _ := a[k].(bool)
	return b
}
