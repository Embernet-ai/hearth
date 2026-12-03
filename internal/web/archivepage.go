package web

// The Archive: everything somebody removed that can be brought back, by kind, with who archived it and when, and a Restore
// button. Nothing in Hearth is deleted; removing a record archives it, and this is where it comes back. A person is shown
// what they could restore, which is what they could remove: the same rights, asked of each kind.

import (
	"context"
	"errors"
	"github.com/Embernet-ai/hearth/internal/agents"
	"github.com/Embernet-ai/hearth/internal/api"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"time"

	"github.com/Embernet-ai/hearth/internal/auth"
	"github.com/Embernet-ai/hearth/internal/core"
	"github.com/Embernet-ai/hearth/internal/crm"
	"github.com/Embernet-ai/hearth/internal/remotearchive"
)

// ArchiveItem is one archived record as the Archive page lists it.
type ArchiveItem struct {
	// Kind is the restore key: what to send back to restore it. Label is what a person reads for it.
	Kind, Label, ID, Name, Detail string
	// ParentID is the company a site belongs to, needed to restore it.
	ParentID string
	// Scope is what the kind needs besides the id to restore: a custom field's record kind, or a favorite's.
	Scope  string
	By, At string
}

// ArchiveGroup is the archived records of one kind.
type ArchiveGroup struct {
	Title string
	Items []ArchiveItem
}

const archiveLimit = 100

func archiveAt(t time.Time) string {
	if t.IsZero() {
		return ""
	}
	return t.Local().Format("2006-01-02 15:04")
}

// archiveGroups reads every kind the caller could restore. A kind a deployment does not run is simply absent.
func (s *Server) archiveGroups(ctx context.Context, id *auth.Identity) []ArchiveGroup {
	groups := map[string]*ArchiveGroup{}
	var order []string
	add := func(title string, it ArchiveItem) {
		g, ok := groups[title]
		if !ok {
			g = &ArchiveGroup{Title: title}
			groups[title] = g
			order = append(order, title)
		}
		g.Items = append(g.Items, it)
	}
	var ids []string
	type pending struct {
		title string
		item  ArchiveItem
		at    time.Time
	}
	var rows []pending
	queue := func(title string, it ArchiveItem, at time.Time) {
		ids = append(ids, it.ID)
		rows = append(rows, pending{title, it, at})
	}

	if s.docs != nil {
		if list, err := s.docs.ArchivedList(ctx, id.OrgID, id.Subjects, "", archiveLimit); err == nil {
			for _, d := range list {
				queue("Documents and work", ArchiveItem{Kind: "document", Label: kindLabel(d.Kind), ID: d.ID, Name: d.Title}, d.ArchivedAt)
			}
		}
	}
	if s.calendar != nil {
		if list, err := s.calendar.Archived(ctx, id.OrgID, id.PrincipalID, archiveLimit); err == nil {
			for _, e := range list {
				queue("Calendar events", ArchiveItem{Kind: "event", Label: "Event", ID: e.ID, Name: e.Title, Detail: archiveAt(e.StartsAt)}, time.Time{})
			}
		}
	}
	if s.maint != nil {
		if list, err := s.maint.Archived(ctx, id.OrgID, id.Subjects); err == nil {
			for _, m := range list {
				queue("Maintenance schedules", ArchiveItem{Kind: "schedule", Label: "Schedule", ID: m.ID, Name: m.Name}, time.Time{})
			}
		}
	}
	if s.calls != nil {
		if list, err := s.calls.Archived(ctx, id.OrgID, id.Subjects); err == nil {
			for _, c := range list {
				queue("Calls", ArchiveItem{Kind: "call", Label: "Call", ID: c.ID, Name: c.Direction + " call " + c.Number, Detail: c.ContactName}, c.StartedAt)
			}
		}
	}
	for _, k := range []struct {
		kind  core.EntityType
		key   string
		label string
		title string
	}{
		{core.EntityCompany, "company", "Company", "Companies"}, {core.EntityContact, "contact", "Contact", "People"},
		{core.EntityDeal, "deal", "Deal", "Deals"}, {crm.EntityActivity, "activity", "Note or call", "Notes and calls"},
		{crm.EntitySite, "site", "Site", "Sites"}, {crm.EntityFollowup, "followup", "Follow-up", "Follow-ups"},
		{crm.EntityPart, "part", "Part", "Parts"},
	} {
		ar := s.crmArchiver(k.kind)
		if ar == nil {
			continue
		}
		list, err := ar.Archived(ctx, id.OrgID, id.Subjects, k.kind, archiveLimit)
		if err != nil {
			continue
		}
		for _, r := range list {
			queue(k.title, ArchiveItem{Kind: k.key, Label: k.label, ID: r.ID, Name: r.Name, ParentID: r.ParentID}, r.ArchivedAt)
		}
	}
	// The settings kinds, from the registry the assistant's tools use (spaces, teams, webhooks, rules, views, custom fields, stars, and the
	// lines under a canvas, an asset or a document), each with its own rights.
	if s.api != nil {
		caller := &agents.Caller{OrgID: id.OrgID, AgentID: id.PrincipalID, Subjects: id.Subjects, Person: true}
		for _, k := range archiveSettingsKinds {
			if !slices.Contains(s.api.ArchiveKinds(), k.name) {
				continue
			}
			for _, it := range s.archivedSettings(ctx, id, caller, k) {
				queue(k.title, it, time.Time{})
			}
		}
	}
	// Who, from the audit log, for everything above. The log keeps the time too, which stands in where the record has none.
	var who map[string]string
	var when map[string]time.Time
	if s.audit != nil {
		if by, err := s.audit.Archivers(ctx, id.OrgID, ids); err == nil {
			who, when = map[string]string{}, map[string]time.Time{}
			for k, v := range by {
				who[k], when[k] = v.ActorName, v.At
			}
		}
	}
	for _, p := range rows {
		it := p.item
		it.By = who[it.ID]
		at := p.at
		if at.IsZero() {
			at = when[it.ID]
		}
		it.At = archiveAt(at)
		add(p.title, it)
	}
	// The other apps' items carry their own who and when.
	if s.remote != nil {
		for _, k := range []struct{ kind, label, title string }{
			{remotearchive.KindForm, "Form", "Forms"}, {remotearchive.KindPost, "Social post", "Social posts"},
			{remotearchive.KindEmail, "Email", "Marketing emails"}, {remotearchive.KindCampaign, "Campaign", "Marketing campaigns"},
			{remotearchive.KindSegment, "Segment", "Marketing segments"}, {remotearchive.KindContact, "Person", "Marketing people"},
		} {
			list, err := s.remote.List(ctx, id.OrgID, k.kind, archiveLimit)
			if err != nil {
				continue
			}
			for _, r := range list {
				key := k.kind
				if key == remotearchive.KindContact {
					key = "marketing_contact" // "contact" is the CRM person
				}
				add(k.title, ArchiveItem{Kind: key, Label: k.label, ID: r.RemoteID, Name: r.Name, By: r.By, At: archiveAt(r.ArchivedAt)})
			}
		}
	}
	out := make([]ArchiveGroup, 0, len(order))
	for _, t := range order {
		out = append(out, *groups[t])
	}
	return out
}

// crmArchiver is whichever CRM service can restore this kind, or nil.
func (s *Server) crmArchiver(kind core.EntityType) crm.Archiver {
	switch kind {
	case core.EntityCompany, core.EntityContact, crm.EntityPart:
		if ar, ok := s.crm.(crm.Archiver); ok {
			return ar
		}
		return nil
	}
	if s.sales == nil {
		return nil
	}
	if ar, ok := s.sales.(crm.Archiver); ok {
		return ar
	}
	return nil
}

func kindLabel(kind string) string {
	switch kind {
	case "work_order":
		return "Work order"
	case "purchase_order":
		return "Purchase order"
	case "wiki":
		return "Wiki page"
	case "":
		return "Document"
	}
	return string(kind[0]-32) + kind[1:]
}

// getArchive lists what can be restored.
func (s *Server) getArchive(w http.ResponseWriter, r *http.Request) {
	id := auth.From(r.Context())
	s.render(w, r, "archive", page{Title: "Archive", ArchiveGroups: s.archiveGroups(r.Context(), id), Flash: r.URL.Query().Get("notice")})
}

// postArchiveRestore brings one record back, with the rights restoring it needs, and returns to the Archive.
func (s *Server) postArchiveRestore(w http.ResponseWriter, r *http.Request) {
	id := auth.From(r.Context())
	if err := r.ParseForm(); err != nil {
		s.fail(w, r, http.StatusBadRequest, "malformed form")
		return
	}
	kind, rid := r.FormValue("kind"), r.FormValue("id")
	err := s.restoreOne(r.Context(), id, kind, rid, strings.TrimSpace(r.FormValue("scope")), strings.TrimSpace(r.FormValue("parent")))
	q := url.Values{}
	switch {
	case err == nil:
		q.Set("notice", "Restored.")
	case errors.Is(err, errArchiveNotOffered):
		s.fail(w, r, http.StatusNotFound, "that cannot be restored here")
		return
	default:
		s.log.WarnContext(r.Context(), "restore refused", "kind", kind, "error", err)
		q.Set("notice", "You cannot restore that, or it is not archived.")
	}
	http.Redirect(w, r, "/archive?"+q.Encode(), http.StatusSeeOther)
}

var errArchiveNotOffered = errors.New("not offered")

func (s *Server) restoreOne(ctx context.Context, id *auth.Identity, kind, rid, scope, parent string) error {
	switch kind {
	case "document":
		if s.docs == nil {
			return errArchiveNotOffered
		}
		_, err := s.docs.Unarchive(ctx, id.OrgID, id.Subjects, rid)
		return err
	case "event":
		if s.calendar == nil {
			return errArchiveNotOffered
		}
		return s.calendar.Restore(ctx, id.OrgID, id.PrincipalID, rid)
	case "schedule":
		if s.maint == nil {
			return errArchiveNotOffered
		}
		return s.maint.Restore(ctx, id.OrgID, id.Subjects, rid)
	case "call":
		if s.calls == nil {
			return errArchiveNotOffered
		}
		return s.calls.Restore(ctx, id.OrgID, id.Subjects, rid)
	case "company", "contact", "deal", "activity", "site", "followup", "part":
		kinds := map[string]core.EntityType{"company": core.EntityCompany, "contact": core.EntityContact, "deal": core.EntityDeal,
			"activity": crm.EntityActivity, "site": crm.EntitySite, "followup": crm.EntityFollowup, "part": crm.EntityPart}
		ar := s.crmArchiver(kinds[kind])
		if ar == nil {
			return errArchiveNotOffered
		}
		return ar.Restore(ctx, id.OrgID, id.Subjects, kinds[kind], rid)
	case remotearchive.KindForm, remotearchive.KindPost, remotearchive.KindEmail, remotearchive.KindCampaign, remotearchive.KindSegment, "marketing_contact":
		if s.remote == nil {
			return errArchiveNotOffered
		}
		if kind == "marketing_contact" {
			kind = remotearchive.KindContact
		}
		return s.remote.Restore(ctx, id.OrgID, id.PrincipalID, kind, rid)
	}
	// The settings kinds, restored through the registry the assistant's tools use, with the caller's own rights.
	if s.api != nil {
		args := map[string]any{"kind": scope}
		for _, k := range archiveSettingsKinds {
			if k.name == kind && k.parentArg != "" {
				args[k.parentArg] = parent
			}
		}
		caller := &agents.Caller{OrgID: id.OrgID, AgentID: id.PrincipalID, Subjects: id.Subjects, Person: true}
		if ok, err := s.api.ArchiveRestore(ctx, caller, kind, rid, args); ok {
			return err
		}
	}
	return errArchiveNotOffered
}

// archiveSettingsKind is one settings kind on the Archive page. scope says what its list needs: nothing, a custom field's record kind, or
// the parent (a canvas, an asset or a document) found from the audit log, because those can only be listed under one.
type archiveSettingsKind struct {
	name, label, title string
	scope              string // "", "kind" or "parent"
	parentArg          string // the argument the kind takes the parent as
}

var archiveSettingsKinds = []archiveSettingsKind{
	{"space", "Space", "Spaces", "", ""},
	{"team", "Team", "Teams", "", ""},
	{"webhook", "Webhook", "Webhooks", "", ""},
	{"rule", "Rule", "Rules", "", ""},
	{"view", "View", "Saved views", "", ""},
	{"crm_view", "CRM view", "CRM saved views", "", ""},
	{"property", "Custom field", "Custom fields", "kind", ""},
	{"favorite", "Star", "Stars", "", ""},
	{"canvas_node", "Canvas card", "Canvas cards", "parent", "canvas_id"},
	{"canvas_edge", "Canvas line", "Canvas lines", "parent", "canvas_id"},
	{"downtime", "Downtime", "Downtime entries", "parent", "document_id"},
	{"checklist_item", "Checklist line", "Checklist lines", "parent", "document_id"},
}

// archivedSettings lists one settings kind the person could restore, as the page shows it.
func (s *Server) archivedSettings(ctx context.Context, id *auth.Identity, c *agents.Caller, k archiveSettingsKind) []ArchiveItem {
	var out []ArchiveItem
	add := func(it api.ArchivedItem, scope, parent string) {
		out = append(out, ArchiveItem{Kind: k.name, Label: k.label, ID: it.ID, Name: it.Name, Detail: strings.TrimSpace(it.Extra),
			ParentID: parent, Scope: scope, At: archiveAt(it.At)})
	}
	switch k.scope {
	case "kind":
		for _, rk := range []string{"company", "contact", "deal"} {
			if list, err := s.api.ArchiveList(ctx, c, k.name, map[string]any{"kind": rk}, archiveLimit); err == nil {
				for _, it := range list {
					add(it, rk, "")
				}
			}
		}
	case "parent":
		if s.audit == nil {
			return nil
		}
		refs, err := s.audit.ArchivedUnder(ctx, id.OrgID, k.name, 200)
		if err != nil {
			return nil
		}
		seen := map[string]bool{}
		for _, r := range refs {
			if r.Parent == "" || seen[r.Parent] {
				continue
			}
			seen[r.Parent] = true
			list, err := s.api.ArchiveList(ctx, c, k.name, map[string]any{k.parentArg: r.Parent}, archiveLimit)
			if err != nil {
				continue
			}
			for _, it := range list {
				add(it, "", r.Parent)
			}
		}
	default:
		if list, err := s.api.ArchiveList(ctx, c, k.name, map[string]any{}, archiveLimit); err == nil {
			for _, it := range list {
				add(it, "", "")
			}
		}
	}
	return out
}
