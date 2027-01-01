package api

// The rest of what the app does, as connector tools: archive and restore for
// everything that can be removed, comments, time logging, assigning, attachments
// and a company's sites. Each tool calls the service the page calls, with the
// caller's own subject set, so the permission check, the audit row and the
// cascade are the page's. A write tool is offered only to a caller whose writes
// land directly, the same test as the document tools.
//
// Archive never destroys anything: the record stays, leaves the lists and the
// search, and comes back with restore. The tool descriptions say so.

import (
	"context"
	"errors"
	"fmt"
	"sort"
	"strings"
	"time"

	"github.com/Embernet-ai/hearth/internal/agents"
	"github.com/Embernet-ai/hearth/internal/blocklist"
	"github.com/Embernet-ai/hearth/internal/calendar"
	"github.com/Embernet-ai/hearth/internal/calls"
	"github.com/Embernet-ai/hearth/internal/channels"
	"github.com/Embernet-ai/hearth/internal/core"
	"github.com/Embernet-ai/hearth/internal/crm"
	"github.com/Embernet-ai/hearth/internal/docs"
	"github.com/Embernet-ai/hearth/internal/maint"
	"github.com/Embernet-ai/hearth/internal/remotearchive"
	"github.com/Embernet-ai/hearth/internal/servicereport"
	"github.com/Embernet-ai/hearth/internal/userzone"
)

// Commenter is the comment thread of a document: the channels service, or
// anything with its shape.
type Commenter interface {
	Post(ctx context.Context, orgID string, actor core.Subjects, p channels.PostParams) (*channels.Message, error)
	Comments(ctx context.Context, orgID string, actor core.Subjects, ref core.Ref, limit int) ([]*channels.Message, error)
	Edit(ctx context.Context, orgID string, actor core.Subjects, id, body string) error
	Delete(ctx context.Context, orgID string, actor core.Subjects, id string) error
	Restore(ctx context.Context, orgID string, actor core.Subjects, id string) error
}

// CallLog is the logged calls: the calls service.
type CallLog interface {
	Remove(ctx context.Context, orgID string, actor core.Subjects, id string) error
	Restore(ctx context.Context, orgID string, actor core.Subjects, id string) error
	Archived(ctx context.Context, orgID string, actor core.Subjects) ([]*calls.Call, error)
}

// WithCalls switches archive and restore of logged calls on.
func (s *Service) WithCalls(c CallLog) *Service {
	s.calls = c
	return s
}

// WithRemoteArchive switches archive and restore of forms, marketing items and social posts on.
func (s *Service) WithRemoteArchive(r *remotearchive.Service) *Service {
	s.remote = r
	return s
}

// WithMaint switches archive and restore of maintenance schedules on.
func (s *Service) WithMaint(m maint.Store) *Service {
	s.maint = m
	return s
}

// WithCalendar switches the calendar tools on.
func (s *Service) WithCalendar(c calendar.Store) *Service {
	s.calendar = c
	return s
}

// WithComments switches the comment tools on.
func (s *Service) WithComments(c Commenter) *Service {
	s.comments = c
	return s
}

type appTool struct {
	name, desc string
	write      bool
	props      map[string]any
	required   []string
	run        func(s *Service, ctx context.Context, c *agents.Caller, a map[string]any) (string, error)
}

type appTools struct {
	s     *Service
	tools []appTool
	byKey map[string]appTool
}

// AppTools is the tool set, built from whatever this deployment has switched on.
func (s *Service) AppTools() agents.ToolSet {
	t := &appTools{s: s, byKey: map[string]appTool{}}
	for _, x := range archiveTools {
		if extra := s.extraArchiveTypes(); extra != "" {
			x.desc += " More types: " + extra + "."
		}
		t.tools = append(t.tools, x)
	}
	t.tools = append(t.tools, workTools...)
	t.tools = append(t.tools, docMakeTools...)
	t.tools = append(t.tools, s.halyardTools()...)
	if s.comments != nil {
		t.tools = append(t.tools, commentTools...)
	}
	if s.time != nil {
		t.tools = append(t.tools, timeTools...)
	}
	if s.calendar != nil {
		t.tools = append(t.tools, calendarTools...)
	}
	if s.formsApp != nil && s.formsApp.Enabled() {
		t.tools = append(t.tools, s.formsTools()...)
	}
	if s.socialApp != nil && s.socialApp.Enabled() {
		t.tools = append(t.tools, s.socialTools()...)
	}
	if s.marketingApp != nil {
		t.tools = append(t.tools, s.marketingTools()...)
	}
	if s.blocks != nil {
		t.tools = append(t.tools, s.blocklistTools()...)
	}
	if s.scripts != nil {
		t.tools = append(t.tools, s.scriptTools()...)
	}
	if s.ws != nil {
		t.tools = append(t.tools, s.workspaceTools()...)
	}
	if s.mbx != nil {
		t.tools = append(t.tools, s.mailTools()...)
	}
	if s.reportStore() != nil {
		t.tools = append(t.tools, dailyReportTools...)
	}
	if s.sales != nil {
		t.tools = append(t.tools, siteTools...)
	}
	for _, x := range t.tools {
		t.byKey[x.name] = x
	}
	return t
}

func (t *appTools) Tools(c *agents.Caller, write bool) []agents.Tool {
	var out []agents.Tool
	for _, x := range t.tools {
		if x.write && !write {
			continue
		}
		props := x.props
		if props == nil {
			props = map[string]any{}
		}
		schema := map[string]any{"type": "object", "properties": props}
		if len(x.required) > 0 {
			schema["required"] = x.required
		}
		out = append(out, agents.Tool{Name: x.name, Description: x.desc, InputSchema: schema})
	}
	return out
}

func (t *appTools) Call(ctx context.Context, c *agents.Caller, name string, args map[string]any, write bool) (*agents.ToolResult, bool) {
	x, ok := t.byKey[name]
	if !ok {
		return nil, false
	}
	if x.write && !write {
		return text("this token cannot change anything here", true), true
	}
	for _, k := range x.required {
		if v, _ := args[k]; v == nil || strings.TrimSpace(fmt.Sprint(v)) == "" {
			return text(name+" needs "+k, true), true
		}
	}
	out, err := x.run(t.s, ctx, c, args)
	if err != nil {
		return text(refusal(name, err), true), true
	}
	return text(out, false), true
}

// refusal turns a service error into a sentence an assistant can act on. A
// missing record and one the caller may not see read the same, as they do on
// the pages.
func refusal(name string, err error) string {
	var u userError
	switch {
	case errors.As(err, &u):
		return string(u)
	case errors.Is(err, docs.ErrNotFound), errors.Is(err, crm.ErrNotFound), errors.Is(err, ErrNotFound):
		return name + ": not found, not in the state this needs (already archived, or not archived), or not yours to see"
	case blocklist.IsBlocked(err), errors.Is(err, blocklist.ErrNotAdmin), errors.Is(err, blocklist.ErrExists), errors.Is(err, blocklist.ErrInvalid), errors.Is(err, blocklist.ErrNotFound):
		return name + ": " + err.Error()
	case errors.Is(err, crm.ErrDuplicate):
		return name + ": " + strings.TrimPrefix(err.Error(), "crm: ")
	case errors.Is(err, crm.ErrInvalid):
		return name + ": " + strings.TrimPrefix(err.Error(), "crm: ")
	case errors.Is(err, docs.ErrConflict):
		return name + ": it changed since it was read; read it again and retry"
	}
	return name + ": you may not do that, or it could not be done: " + err.Error()
}

type userError string

func (e userError) Error() string { return string(e) }

func argStr(a map[string]any, k string) string {
	v, _ := a[k].(string)
	return strings.TrimSpace(v)
}

func argInt(a map[string]any, k string) (int, bool) {
	switch v := a[k].(type) {
	case float64:
		return int(v), true
	case int:
		return v, true
	}
	return 0, false
}

func argStrs(a map[string]any, k string) []string {
	var out []string
	switch v := a[k].(type) {
	case []string:
		for _, x := range v {
			if x = strings.TrimSpace(x); x != "" {
				out = append(out, x)
			}
		}
	case []any:
		for _, x := range v {
			if s, ok := x.(string); ok && strings.TrimSpace(s) != "" {
				out = append(out, strings.TrimSpace(s))
			}
		}
	case string:
		for _, x := range strings.Split(v, ",") {
			if x = strings.TrimSpace(x); x != "" {
				out = append(out, x)
			}
		}
	}
	return out
}

// -----------------------------------------------------------------------------
// Archive and restore
// -----------------------------------------------------------------------------

const archiveTypes = "document (any work order, task, doc, wiki page, note, asset or purchase order), event (a calendar event), schedule (a maintenance schedule: restored paused on EmberOps), call (a logged call), form, post (a social post), email, campaign, segment, marketing_contact (a person in Marketing; archiving marks it do not contact, tags it archived and takes it out of its segments, restore reverses that) (the last six live in other apps: archiving pauses or unpublishes the item there and records its state, restore puts that state back), company, contact, deal, activity (a note or call on a timeline), site (needs company_id), followup, part, time_entry, comment (a message on a document), attachment (needs document_id)"

var archiveTools = []appTool{
	{name: "archive", write: true,
		desc: "Archive one record. Nothing is lost: it stays in Hearth with its history, leaves the normal lists and search, and restore brings it back exactly as it was. It records who archived it and needs the same rights as the Delete button on the page (a person who may not delete it gets a refusal). Types: " + archiveTypes + ". Archiving a company leaves its people with no company until it is restored, and restoring it puts them back.",
		props: map[string]any{"type": p("string", "What kind of record: "+archiveTypes+"."), "id": p("string", "The record's id."),
			"company_id": p("string", "For a site: the company it belongs to."), "document_id": p("string", "For an attachment: the document it is on."),
			"kind": p("string", "For a property or favorite: company, contact or deal."), "canvas_id": p("string", "For a canvas_node or canvas_edge: the canvas it is on.")},
		required: []string{"type", "id"},
		run: func(s *Service, ctx context.Context, c *agents.Caller, a map[string]any) (string, error) {
			return s.archive(ctx, c, a, true)
		}},
	{name: "restore", write: true,
		desc: "Restore an archived record, as it was. Needs the same rights as archiving it, and records who did it. Find archived records with list_archived. Types: " + archiveTypes + ".",
		props: map[string]any{"type": p("string", "What kind of record: "+archiveTypes+"."), "id": p("string", "The record's id."),
			"company_id": p("string", "For a site: the company it belongs to."), "document_id": p("string", "For an attachment: the document it is on."),
			"kind": p("string", "For a property or favorite: company, contact or deal."), "canvas_id": p("string", "For a canvas_node or canvas_edge: the canvas it is on.")},
		required: []string{"type", "id"},
		run: func(s *Service, ctx context.Context, c *agents.Caller, a map[string]any) (string, error) {
			return s.archive(ctx, c, a, false)
		}},
	{name: "list_archived",
		desc: "List what is archived and that you could restore, newest first. Types: " + archiveTypes + ". For an attachment give document_id; for a time_entry it lists your own.",
		props: map[string]any{"type": p("string", "What kind of record."), "document_id": p("string", "For attachments, downtime (the asset) and checklist_item: the document."),
			"kind": p("string", "For a property: company, contact or deal."), "canvas_id": p("string", "For canvas_node or canvas_edge: the canvas."),
			"limit": p("integer", "Up to 100. Default 50.")},
		required: []string{"type"},
		run: func(s *Service, ctx context.Context, c *agents.Caller, a map[string]any) (string, error) {
			return s.listArchived(ctx, c, a)
		}},
}

var crmKinds = map[string]core.EntityType{
	"company": core.EntityCompany, "contact": core.EntityContact, "deal": core.EntityDeal,
	"activity": crm.EntityActivity, "site": crm.EntitySite, "followup": crm.EntityFollowup, "part": crm.EntityPart,
}

func covers(c *agents.Caller, kind string) bool {
	if len(c.Kinds) == 0 {
		return true
	}
	for _, k := range c.Kinds {
		if k == kind {
			return true
		}
	}
	return false
}

func (s *Service) archive(ctx context.Context, c *agents.Caller, a map[string]any, doArchive bool) (string, error) {
	typ, id := strings.ToLower(argStr(a, "type")), argStr(a, "id")
	verb, done := "restore", "Restored"
	if doArchive {
		verb, done = "archive", "Archived"
	}
	switch typ {
	case "document":
		if doArchive {
			d, err := s.docs.Get(ctx, c.OrgID, c.Subjects, id)
			if err != nil || !covers(c, d.Kind) {
				return "", docs.ErrNotFound
			}
			if err := s.docs.Delete(ctx, c.OrgID, c.Subjects, id); err != nil {
				return "", err
			}
			return fmt.Sprintf("%s %s %q (%s). It is archived, not lost: restore with type document and id %s.", done, d.Kind, d.Title, id, id), nil
		}
		kind, err := s.docs.Unarchive(ctx, c.OrgID, c.Subjects, id)
		if err != nil {
			return "", err
		}
		if !covers(c, kind) {
			// Out of this caller's confinement: put it back as it was.
			_ = s.docs.Delete(ctx, c.OrgID, c.Subjects, id)
			return "", docs.ErrNotFound
		}
		return fmt.Sprintf("Restored %s %s.", kind, id), nil
	case "company", "contact", "deal", "activity", "site", "followup", "part":
		return s.archiveCRM(ctx, c, a, typ, id, doArchive)
	case "form", "post", "email", "campaign", "segment", "marketing_contact":
		if s.remote == nil {
			return "", userError("forms, marketing and social are not set up on this deployment")
		}
		kind := typ
		if typ == "marketing_contact" {
			kind = remotearchive.KindContact
		}
		if doArchive {
			name, err := s.remote.Archive(ctx, c.OrgID, c.AgentID, kind, id)
			if err != nil {
				return "", remoteErr(err)
			}
			return fmt.Sprintf("Archived %s %q. It is paused or unpublished where it lives, not deleted: restore with type %s and id %s puts it back as it was.", typ, name, typ, id), nil
		}
		if err := s.remote.Restore(ctx, c.OrgID, c.AgentID, kind, id); err != nil {
			return "", remoteErr(err)
		}
		return "Restored " + typ + " " + id + " as it was.", nil
	case "schedule":
		if s.maint == nil {
			return "", userError("maintenance is not available on this deployment")
		}
		var err error
		if doArchive {
			err = s.maint.Delete(ctx, c.OrgID, c.Subjects, id)
		} else {
			err = s.maint.Restore(ctx, c.OrgID, c.Subjects, id)
		}
		if err != nil {
			return "", mapNotFound(err)
		}
		return done + " schedule " + id + ".", nil
	case "call":
		if s.calls == nil {
			return "", userError("calls are not available on this deployment")
		}
		var err error
		if doArchive {
			err = s.calls.Remove(ctx, c.OrgID, c.Subjects, id)
		} else {
			err = s.calls.Restore(ctx, c.OrgID, c.Subjects, id)
		}
		if err != nil {
			return "", mapNotFound(err)
		}
		return done + " call " + id + ".", nil
	case "event":
		if s.calendar == nil {
			return "", userError("the calendar is not available on this deployment")
		}
		if ar, ok := s.calendar.(calendar.Archiver); !ok || !ar.Archives() {
			return "", userError(verb + " event: this deployment keeps events in EmberOps, which cannot archive them yet, so nothing was changed")
		}
		var err error
		if doArchive {
			err = s.calendar.Delete(ctx, c.OrgID, c.AgentID, id)
		} else {
			err = s.calendar.Restore(ctx, c.OrgID, c.AgentID, id)
		}
		if err != nil {
			if errors.Is(err, calendar.ErrNotFound) {
				return "", crm.ErrNotFound
			}
			return "", err
		}
		return done + " event " + id + ".", nil
	case "time_entry":
		if s.time == nil {
			return "", userError("time is not available on this deployment")
		}
		var err error
		if doArchive {
			err = s.time.Remove(ctx, c.OrgID, c.Subjects, id)
		} else {
			err = s.time.Restore(ctx, c.OrgID, c.Subjects, id)
		}
		if err != nil {
			return "", err
		}
		return done + " time entry " + id + ".", nil
	case "comment":
		if s.comments == nil {
			return "", userError("comments are not available on this deployment")
		}
		var err error
		if doArchive {
			err = s.comments.Delete(ctx, c.OrgID, c.Subjects, id)
		} else {
			err = s.comments.Restore(ctx, c.OrgID, c.Subjects, id)
		}
		if err != nil {
			return "", err
		}
		return done + " comment " + id + ".", nil
	case "attachment":
		doc := argStr(a, "document_id")
		if doc == "" {
			return "", userError(verb + " attachment needs document_id")
		}
		var err error
		if doArchive {
			err = s.docs.RemoveAttachment(ctx, c.OrgID, c.Subjects, doc, id)
		} else {
			err = s.docs.RestoreAttachment(ctx, c.OrgID, c.Subjects, doc, id)
		}
		if err != nil {
			return "", err
		}
		return done + " attachment " + id + " on " + doc + ".", nil
	}
	if msg, ok, err := s.archiveExtra(ctx, c, a, typ, id, doArchive); ok {
		return msg, err
	}
	return "", userError(verb + ": type is one of " + archiveTypes + ", " + s.extraArchiveTypes())
}

// deleter is a service that can archive one kind, found by assertion because the
// stores are interfaces that differ by deployment.
type followupDeleter interface {
	DeleteFollowup(ctx context.Context, orgID string, actor core.Subjects, id string) error
}

func (s *Service) archiveCRM(ctx context.Context, c *agents.Caller, a map[string]any, typ, id string, doArchive bool) (string, error) {
	if s.crmStore == nil {
		return "", userError("the CRM is not available on this deployment")
	}
	kind := crmKinds[typ]
	if !doArchive {
		ar, ok := s.crmArchiver(kind)
		if !ok {
			return "", userError("restoring a " + typ + " is not available on this deployment's back end")
		}
		if err := ar.Restore(ctx, c.OrgID, c.Subjects, kind, id); err != nil {
			return "", err
		}
		return "Restored " + typ + " " + id + ".", nil
	}
	var err error
	switch typ {
	case "company":
		err = s.crmStore.DeleteCompany(ctx, c.OrgID, c.Subjects, id)
	case "contact":
		err = s.crmStore.DeleteContact(ctx, c.OrgID, c.Subjects, id)
	case "part":
		err = s.crmStore.DeletePart(ctx, c.OrgID, c.Subjects, id)
	case "deal", "activity", "site", "followup":
		if s.sales == nil {
			return "", userError("sales records are not available on this deployment")
		}
		switch typ {
		case "deal":
			err = s.sales.DeleteDeal(ctx, c.OrgID, c.Subjects, id)
		case "activity":
			err = s.sales.DeleteActivity(ctx, c.OrgID, c.Subjects, id)
		case "site":
			company := argStr(a, "company_id")
			if company == "" {
				return "", userError("archive site needs company_id")
			}
			err = s.sales.DeleteSite(ctx, c.OrgID, c.Subjects, company, id)
		case "followup":
			fd, ok := s.sales.(followupDeleter)
			if !ok {
				return "", userError("follow-ups are not available on this deployment")
			}
			err = fd.DeleteFollowup(ctx, c.OrgID, c.Subjects, id)
		}
	}
	if err != nil {
		return "", err
	}
	return fmt.Sprintf("Archived %s %s. It is archived, not lost: restore with type %s and id %s.", typ, id, typ, id), nil
}

// crmArchiver is whichever of the stores holds this kind and can restore it.
func (s *Service) crmArchiver(kind core.EntityType) (crm.Archiver, bool) {
	switch kind {
	case core.EntityCompany, core.EntityContact, crm.EntityPart:
		ar, ok := s.crmStore.(crm.Archiver)
		return ar, ok
	}
	if s.sales == nil {
		return nil, false
	}
	ar, ok := s.sales.(crm.Archiver)
	return ar, ok
}

func (s *Service) listArchived(ctx context.Context, c *agents.Caller, a map[string]any) (string, error) {
	typ := strings.ToLower(argStr(a, "type"))
	limit, ok := argInt(a, "limit")
	if !ok || limit <= 0 || limit > 100 {
		limit = 50
	}
	var b strings.Builder
	n := 0
	line := func(id, name, extra string, when time.Time) {
		n++
		fmt.Fprintf(&b, "- %s id=%s archived %s%s\n", name, id, when.Format("2006-01-02 15:04"), extra)
	}
	switch typ {
	case "document":
		rows, err := s.docs.ArchivedList(ctx, c.OrgID, c.Subjects, "", limit)
		if err != nil {
			return "", err
		}
		for _, r := range rows {
			if covers(c, r.Kind) {
				line(r.ID, r.Title+" ["+r.Kind+"]", "", r.ArchivedAt)
			}
		}
	case "company", "contact", "deal", "activity", "site", "followup", "part":
		if s.crmStore == nil {
			return "", userError("the CRM is not available on this deployment")
		}
		kind := crmKinds[typ]
		ar, ok := s.crmArchiver(kind)
		if !ok {
			return "", userError("the archive of " + typ + " is not available on this deployment's back end")
		}
		rows, err := ar.Archived(ctx, c.OrgID, c.Subjects, kind, limit)
		if err != nil {
			return "", err
		}
		for _, r := range rows {
			extra := ""
			if r.ParentID != "" {
				extra = " company_id=" + r.ParentID
			}
			line(r.ID, r.Name, extra, r.ArchivedAt)
		}
	case "form", "post", "email", "campaign", "segment", "marketing_contact":
		if s.remote == nil {
			return "", userError("forms, marketing and social are not set up on this deployment")
		}
		kind := typ
		if typ == "marketing_contact" {
			kind = remotearchive.KindContact
		}
		rows, err := s.remote.List(ctx, c.OrgID, kind, limit)
		if err != nil {
			return "", err
		}
		for _, r := range rows {
			line(r.RemoteID, r.Name, "", r.ArchivedAt)
		}
	case "schedule":
		if s.maint == nil {
			return "", userError("maintenance is not available on this deployment")
		}
		rows, err := s.maint.Archived(ctx, c.OrgID, c.Subjects)
		if err != nil {
			return "", err
		}
		for _, r := range rows {
			if n < limit {
				n++
				fmt.Fprintf(&b, "- %s id=%s asset=%s\n", r.Name, r.ID, r.AssetID)
			}
		}
	case "call":
		if s.calls == nil {
			return "", userError("calls are not available on this deployment")
		}
		rows, err := s.calls.Archived(ctx, c.OrgID, c.Subjects)
		if err != nil {
			return "", err
		}
		for _, r := range rows {
			if n < limit {
				line(r.ID, r.Direction+" call "+r.Number, " with "+r.ContactName, r.StartedAt)
			}
		}
	case "event":
		if s.calendar == nil {
			return "", userError("the calendar is not available on this deployment")
		}
		rows, err := s.calendar.Archived(ctx, c.OrgID, c.AgentID, limit)
		if err != nil {
			return "", err
		}
		for _, r := range rows {
			line(r.ID, r.Title, " starts "+r.StartsAt.Format("2006-01-02 15:04"), r.StartsAt)
		}
	case "time_entry":
		if s.time == nil {
			return "", userError("time is not available on this deployment")
		}
		to := time.Now().AddDate(0, 0, 1)
		rows, err := s.time.Mine(ctx, c.OrgID, c.AgentID, to.AddDate(-1, 0, 0), to, true)
		if err != nil {
			return "", err
		}
		for _, r := range rows {
			if r.DeletedAt != nil && n < limit {
				line(r.ID, fmt.Sprintf("%s on %q", minutesText(r.Minutes), r.DocTitle), "", *r.DeletedAt)
			}
		}
	case "attachment":
		doc := argStr(a, "document_id")
		if doc == "" {
			return "", userError("list_archived for attachments needs document_id")
		}
		rows, err := s.docs.RemovedAttachments(ctx, c.OrgID, c.Subjects, doc)
		if err != nil {
			return "", err
		}
		for _, r := range rows {
			n++
			fmt.Fprintf(&b, "- %s id=%s\n", r.Filename, r.FileID)
		}
	default:
		if msg, ok, err := s.listExtra(ctx, c, a, typ, limit); ok {
			return msg, err
		}
		return "", userError("list_archived: type is one of document, event, schedule, call, form, post, email, campaign, segment, marketing_contact, company, contact, deal, activity, site, followup, part, time_entry, attachment, " + strings.Join(s.extraArchiveNames(), ", "))
	}
	if n == 0 {
		return "Nothing is archived that you could restore.", nil
	}
	return b.String(), nil
}

// remoteErr says what the archive could not do, in the words the assistant can act on.
func remoteErr(err error) error {
	switch {
	case errors.Is(err, remotearchive.ErrNotFound):
		return crm.ErrNotFound
	case errors.Is(err, remotearchive.ErrUnsupported), errors.Is(err, remotearchive.ErrOff):
		return userError(err.Error())
	}
	return err
}

// mapNotFound reads each store's own not-found as the one every tool answers.
func mapNotFound(err error) error {
	if errors.Is(err, maint.ErrNotFound) || errors.Is(err, calls.ErrNotFound) {
		return crm.ErrNotFound
	}
	return err
}

func minutesText(m *int) string {
	if m == nil {
		return "running"
	}
	return fmt.Sprintf("%d min", *m)
}

// -----------------------------------------------------------------------------
// Assigning
// -----------------------------------------------------------------------------

var workTools = []appTool{
	{name: "assign", write: true,
		desc: "Set exactly who a work order or task is assigned to: the people listed, the first one primary. An empty list unassigns everybody. Each new assignee gains edit on it and is notified. Needs the same rights as assigning on the page (the owner, a department manager, or an admin).",
		props: map[string]any{"id": p("string", "The work order or task id."),
			"assignees": map[string]any{"type": "array", "items": map[string]any{"type": "string"}, "description": "Person ids, primary first. Empty to unassign everyone."},
			"primary":   p("string", "Optional. Which assignee is the primary; defaults to the first.")},
		required: []string{"id"},
		run: func(s *Service, ctx context.Context, c *agents.Caller, a map[string]any) (string, error) {
			id := argStr(a, "id")
			d, err := s.docs.Get(ctx, c.OrgID, c.Subjects, id)
			if err != nil || !covers(c, d.Kind) {
				return "", docs.ErrNotFound
			}
			who := argStrs(a, "assignees")
			primary := argStr(a, "primary")
			if primary == "" && len(who) > 0 {
				primary = who[0]
			}
			if err := s.docs.Assign(ctx, c.OrgID, c.Subjects, id, who, primary); err != nil {
				return "", err
			}
			if len(who) == 0 {
				return "Unassigned everybody from " + id + ".", nil
			}
			return fmt.Sprintf("Assigned %s to %d people.", id, len(who)), nil
		}},
	{name: "service_report",
		desc: "The service report the Reports page makes: every work order and task in one department and what happened on it between two dates (opened, comments, time logged, completed), as the same CSV the page exports. Only what you may see.",
		props: map[string]any{"department_id": p("string", "The department or folder (space) id."),
			"from": p("string", "YYYY-MM-DD."), "to": p("string", "YYYY-MM-DD.")},
		required: []string{"department_id", "from", "to"},
		run: func(s *Service, ctx context.Context, c *agents.Caller, a map[string]any) (string, error) {
			from, to := argStr(a, "from"), argStr(a, "to")
			for _, v := range []string{from, to} {
				if _, err := time.Parse("2006-01-02", v); err != nil {
					return "", userError("from and to are YYYY-MM-DD")
				}
			}
			recs, err := s.docs.ServiceHistory(ctx, c.OrgID, c.Subjects, docs.ServiceFilter{SpaceID: argStr(a, "department_id"), From: from, To: to})
			if err != nil {
				return "", err
			}
			if len(recs) == 0 {
				return "Nothing happened in that range, or none of it is yours to see.", nil
			}
			var b strings.Builder
			if err := servicereport.WriteCSV(&b, recs); err != nil {
				return "", err
			}
			return b.String(), nil
		}},
	{name: "create_purchase_order", write: true,
		desc: "Make a purchase order for a supplier. The supplier is a company in the CRM, given by its name or id (a company that is not a customer: a vendor, partner or other). An unknown name is refused and the valid choices are named. Archive it with archive if it was a mistake; nothing is deleted.",
		props: map[string]any{"title": p("string", "A short title."), "supplier": p("string", "The supplier's name or company id."),
			"due_date": p("string", "Optional. YYYY-MM-DD, when it is required."), "body": p("string", "Optional detail.")},
		required: []string{"title", "supplier"},
		run: func(s *Service, ctx context.Context, c *agents.Caller, a map[string]any) (string, error) {
			if !covers(c, docs.KindPurchaseOrder) {
				return "", userError("this tool does not cover purchase orders")
			}
			sup, err := s.resolveSupplier(ctx, c, argStr(a, "supplier"))
			if err != nil {
				return "", err
			}
			cp := docs.CreateParams{Kind: docs.KindPurchaseOrder, Title: argStr(a, "title"), Body: argStr(a, "body"), SupplierID: sup.ID,
				Task: &docs.TaskFields{Status: docs.StatusTodo}}
			if v := argStr(a, "due_date"); v != "" {
				t, err := time.Parse("2006-01-02", v)
				if err != nil {
					return "", userError("due_date is YYYY-MM-DD")
				}
				cp.Task.DueAt = &t
			}
			create := s.docs.CreateAsAgent
			if c.Person {
				create = s.docs.Create
			}
			d, err := create(ctx, c.OrgID, c.Subjects, cp)
			if err != nil {
				return "", userError("create_purchase_order: could not make it: " + err.Error())
			}
			return fmt.Sprintf("Made purchase order %q for %s, id %s.", d.Title, sup.Name, d.ID), nil
		}},
	{name: "list_attachments",
		desc:  "List the files attached to a document or work order.",
		props: map[string]any{"id": p("string", "The document id.")}, required: []string{"id"},
		run: func(s *Service, ctx context.Context, c *agents.Caller, a map[string]any) (string, error) {
			rows, err := s.docs.Attachments(ctx, c.OrgID, c.Subjects, argStr(a, "id"))
			if err != nil {
				return "", err
			}
			if len(rows) == 0 {
				return "No files attached.", nil
			}
			var b strings.Builder
			for _, r := range rows {
				fmt.Fprintf(&b, "- %s (%s, %d bytes) file_id=%s\n", r.Filename, r.ContentType, r.Size, r.FileID)
			}
			return b.String(), nil
		}},
}

// -----------------------------------------------------------------------------
// Comments
// -----------------------------------------------------------------------------

var commentTools = []appTool{
	{name: "list_comments",
		desc:  "Read the comment thread on a document or work order, oldest first, with each comment's id.",
		props: map[string]any{"id": p("string", "The document id."), "limit": p("integer", "Up to 200. Default 50.")}, required: []string{"id"},
		run: func(s *Service, ctx context.Context, c *agents.Caller, a map[string]any) (string, error) {
			limit, ok := argInt(a, "limit")
			if !ok || limit <= 0 || limit > 200 {
				limit = 50
			}
			ms, err := s.comments.Comments(ctx, c.OrgID, c.Subjects, core.Ref{Type: core.EntityDocument, ID: argStr(a, "id")}, limit)
			if err != nil {
				return "", err
			}
			if len(ms) == 0 {
				return "No comments.", nil
			}
			var b strings.Builder
			for _, m := range ms {
				reply := ""
				if m.ParentID != nil {
					reply = " (reply to " + *m.ParentID + ")"
				}
				fmt.Fprintf(&b, "- %s at %s id=%s%s: %s\n", m.AuthorName, m.CreatedAt.Format("2006-01-02 15:04"), m.ID, reply, m.Body)
			}
			return b.String(), nil
		}},
	{name: "add_comment", write: true,
		desc:     "Comment on a document or work order, as the signed-in person or agent. Mentions notify the people named. Give parent_id to reply to a comment.",
		props:    map[string]any{"id": p("string", "The document id."), "body": p("string", "The comment."), "parent_id": p("string", "Optional. A comment to reply to.")},
		required: []string{"id", "body"},
		run: func(s *Service, ctx context.Context, c *agents.Caller, a map[string]any) (string, error) {
			m, err := s.comments.Post(ctx, c.OrgID, c.Subjects, channels.PostParams{
				Entity: core.Ref{Type: core.EntityDocument, ID: argStr(a, "id")}, ParentID: argStr(a, "parent_id"), Body: argStr(a, "body")})
			if err != nil {
				return "", err
			}
			return "Commented, id " + m.ID + ".", nil
		}},
	{name: "edit_comment", write: true,
		desc:  "Change the text of a comment you wrote.",
		props: map[string]any{"id": p("string", "The comment id."), "body": p("string", "The new text.")}, required: []string{"id", "body"},
		run: func(s *Service, ctx context.Context, c *agents.Caller, a map[string]any) (string, error) {
			if err := s.comments.Edit(ctx, c.OrgID, c.Subjects, argStr(a, "id"), argStr(a, "body")); err != nil {
				return "", err
			}
			return "Changed comment " + argStr(a, "id") + ".", nil
		}},
}

// -----------------------------------------------------------------------------
// Time
// -----------------------------------------------------------------------------

var timeTools = []appTool{
	{name: "log_time", write: true,
		desc: "Log time worked, as yourself (the signed-in person, or the agent), on a work order or task, or on nothing for general time. Goes through the same approval as the Time page.",
		props: map[string]any{"id": p("string", "Optional. The work order or task the time was spent on."), "minutes": p("integer", "How long, in minutes."),
			"date": p("string", "Optional. YYYY-MM-DD, the day it was worked. Default today."), "note": p("string", "Optional. What was done.")},
		required: []string{"minutes"},
		run: func(s *Service, ctx context.Context, c *agents.Caller, a map[string]any) (string, error) {
			mins, _ := argInt(a, "minutes")
			on := time.Now()
			if d := argStr(a, "date"); d != "" {
				t, err := time.Parse("2006-01-02", d)
				if err != nil {
					return "", userError("date is YYYY-MM-DD")
				}
				on = t.Add(12 * time.Hour)
			}
			e, err := s.time.LogOwn(ctx, c.OrgID, c.Subjects, argStr(a, "id"), mins, on, argStr(a, "note"))
			if err != nil {
				return "", err
			}
			return "Logged " + fmt.Sprint(mins) + " minutes, entry " + e.ID + ". Archive it with type time_entry if it was a mistake.", nil
		}},
	{name: "list_time",
		desc:  "List your own logged time between two dates (default the last 7 days), with each entry's id.",
		props: map[string]any{"from": p("string", "Optional. YYYY-MM-DD."), "to": p("string", "Optional. YYYY-MM-DD.")},
		run: func(s *Service, ctx context.Context, c *agents.Caller, a map[string]any) (string, error) {
			to, from := time.Now().AddDate(0, 0, 1), time.Now().AddDate(0, 0, -7)
			if v := argStr(a, "from"); v != "" {
				t, err := time.Parse("2006-01-02", v)
				if err != nil {
					return "", userError("from is YYYY-MM-DD")
				}
				from = t
			}
			if v := argStr(a, "to"); v != "" {
				t, err := time.Parse("2006-01-02", v)
				if err != nil {
					return "", userError("to is YYYY-MM-DD")
				}
				to = t.AddDate(0, 0, 1)
			}
			rows, err := s.time.Mine(ctx, c.OrgID, c.AgentID, from, to, false)
			if err != nil {
				return "", err
			}
			if len(rows) == 0 {
				return "No time logged in that range.", nil
			}
			var b strings.Builder
			for _, r := range rows {
				fmt.Fprintf(&b, "- %s %s on %q id=%s %s\n", r.StartedAt.Format("2006-01-02"), minutesText(r.Minutes), r.DocTitle, r.ID, r.Note)
			}
			return b.String(), nil
		}},
}

// -----------------------------------------------------------------------------
// Sites
// -----------------------------------------------------------------------------

var siteProps = map[string]any{
	"name": p("string", "The site's name."), "kind": p("string", "site, plant, project or office."), "location": p("string", "The address as one line."),
	"street": p("string", ""), "city": p("string", ""), "state": p("string", ""), "postcode": p("string", ""), "country": p("string", ""),
	"equipment_notes": p("string", "What is installed there."), "notes": p("string", ""),
}

func siteFrom(a map[string]any, st *crm.Site) {
	set := func(dst *string, k string) {
		if _, ok := a[k]; ok {
			*dst = argStr(a, k)
		}
	}
	set(&st.Name, "name")
	set(&st.Kind, "kind")
	set(&st.Location, "location")
	set(&st.Street, "street")
	set(&st.City, "city")
	set(&st.State, "state")
	set(&st.Postcode, "postcode")
	set(&st.Country, "country")
	set(&st.EquipmentNotes, "equipment_notes")
	set(&st.Notes, "notes")
}

var siteTools = []appTool{
	{name: "crm_list_sites",
		desc:  "List a company's sites (the places it is worked at), by name, with their ids.",
		props: map[string]any{"company_id": p("string", "The company id.")}, required: []string{"company_id"},
		run: func(s *Service, ctx context.Context, c *agents.Caller, a map[string]any) (string, error) {
			rows, err := s.sales.Sites(ctx, c.OrgID, c.Subjects, argStr(a, "company_id"))
			if err != nil {
				return "", err
			}
			if len(rows) == 0 {
				return "No sites.", nil
			}
			sort.SliceStable(rows, func(i, j int) bool { return rows[i].Name < rows[j].Name })
			var b strings.Builder
			for _, r := range rows {
				fmt.Fprintf(&b, "- %s [%s] id=%s %s\n", r.Name, r.Kind, r.ID, r.Address())
			}
			return b.String(), nil
		}},
	{name: "crm_create_site", write: true,
		desc:  "Add a site to a company. A second site of the same name on the company is refused.",
		props: merge(map[string]any{"company_id": p("string", "The company id.")}, siteProps), required: []string{"company_id", "name"},
		run: func(s *Service, ctx context.Context, c *agents.Caller, a map[string]any) (string, error) {
			st := crm.Site{CompanyID: argStr(a, "company_id")}
			siteFrom(a, &st)
			out, err := s.sales.SaveSite(ctx, c.OrgID, c.Subjects, st)
			if err != nil {
				return "", err
			}
			return "Added site " + out.Name + ", id " + out.ID + ".", nil
		}},
	{name: "crm_update_site", write: true,
		desc:  "Change only the fields named on a site.",
		props: merge(map[string]any{"company_id": p("string", "The company id."), "id": p("string", "The site id.")}, siteProps), required: []string{"company_id", "id"},
		run: func(s *Service, ctx context.Context, c *agents.Caller, a map[string]any) (string, error) {
			cur, err := s.sales.Sites(ctx, c.OrgID, c.Subjects, argStr(a, "company_id"))
			if err != nil {
				return "", err
			}
			for _, x := range cur {
				if x.ID == argStr(a, "id") {
					st := *x
					siteFrom(a, &st)
					out, err := s.sales.SaveSite(ctx, c.OrgID, c.Subjects, st)
					if err != nil {
						return "", err
					}
					return "Changed site " + out.Name + ".", nil
				}
			}
			return "", crm.ErrNotFound
		}},
}

// -----------------------------------------------------------------------------
// Calendar
// -----------------------------------------------------------------------------

func whenOf(v string, allDay bool, loc *time.Location) (time.Time, error) {
	v = strings.TrimSpace(v)
	if loc == nil {
		loc = time.Local
	}
	for _, layout := range []string{time.RFC3339, "2006-01-02T15:04", "2006-01-02 15:04", "2006-01-02"} {
		// A time with no zone is the clock of the person the assistant works for. A date for an all-day event is a date, the same for
		// everybody, and is anchored to the company zone like every all-day event.
		in := loc
		if allDay && layout == "2006-01-02" {
			in = time.Local
		}
		parse := userzone.ParseLocal
		if layout == time.RFC3339 {
			parse = time.ParseInLocation // it carries its own zone
		}
		if t, err := parse(layout, v, in); err == nil {
			return t, nil
		}
	}
	return time.Time{}, userError("a time is RFC 3339, YYYY-MM-DDTHH:MM, or YYYY-MM-DD for an all-day event")
}

var calendarTools = []appTool{
	{name: "calendar_list",
		desc:  "What is on your calendar between two dates (default the next 14 days): your own events, your departments' events, and work due, with event ids.",
		props: map[string]any{"from": p("string", "Optional. YYYY-MM-DD."), "to": p("string", "Optional. YYYY-MM-DD.")},
		run: func(s *Service, ctx context.Context, c *agents.Caller, a map[string]any) (string, error) {
			from, to := time.Now(), time.Now().AddDate(0, 0, 14)
			if v := argStr(a, "from"); v != "" {
				t, err := whenOf(v, false, s.zoneOf(ctx, c))
				if err != nil {
					return "", err
				}
				from = t
			}
			if v := argStr(a, "to"); v != "" {
				t, err := whenOf(v, false, s.zoneOf(ctx, c))
				if err != nil {
					return "", err
				}
				to = t.AddDate(0, 0, 1)
			}
			rows, err := s.calendar.Between(ctx, c.OrgID, c.AgentID, from, to)
			if err != nil {
				return "", err
			}
			if len(rows) == 0 {
				return "Nothing on the calendar in that range.", nil
			}
			var b strings.Builder
			for _, e := range rows {
				fmt.Fprintf(&b, "- %s [%s] %s to %s id=%s\n", e.Title, e.Kind, e.StartsAt.In(s.zoneOf(ctx, c)).Format("2006-01-02 15:04"), e.EndsAt.In(s.zoneOf(ctx, c)).Format("2006-01-02 15:04"), e.ID)
			}
			return b.String(), nil
		}},
	{name: "calendar_create", write: true,
		desc: "Add a calendar event: yours, or a department's when department_id is given. Archive it with type event if it was a mistake; nothing is deleted.",
		props: map[string]any{"title": p("string", "The event's title."), "starts": p("string", "RFC 3339, YYYY-MM-DDTHH:MM, or YYYY-MM-DD for an all-day event."),
			"ends": p("string", "Optional. Default one hour after it starts."), "all_day": p("boolean", "Optional."), "notes": p("string", "Optional."),
			"location": p("string", "Optional."), "department_id": p("string", "Optional. A department (space) id, to make it the department's event.")},
		required: []string{"title", "starts"},
		run: func(s *Service, ctx context.Context, c *agents.Caller, a map[string]any) (string, error) {
			start, err := whenOf(argStr(a, "starts"), a["all_day"] == true, s.zoneOf(ctx, c))
			if err != nil {
				return "", err
			}
			p := calendar.Params{Title: argStr(a, "title"), Notes: argStr(a, "notes"), Place: argStr(a, "location"), StartsAt: start,
				AllDay: a["all_day"] == true, SpaceID: argStr(a, "department_id")}
			if v := argStr(a, "ends"); v != "" {
				if p.EndsAt, err = whenOf(v, a["all_day"] == true, s.zoneOf(ctx, c)); err != nil {
					return "", err
				}
			} else if p.AllDay {
				p.EndsAt = start
			}
			e, err := s.calendar.Create(ctx, c.OrgID, c.AgentID, p)
			if err != nil {
				return "", userError(strings.TrimPrefix(err.Error(), "calendar: "))
			}
			return "Added event " + e.Title + ", id " + e.ID + ".", nil
		}},
}

// resolveSupplier finds the company a purchase order is for, from the same list the New purchase order form offers (crm.Suppliers). A
// miss names the choices.
func (s *Service) resolveSupplier(ctx context.Context, c *agents.Caller, want string) (*crm.Company, error) {
	if s.crmStore == nil {
		return nil, userError("create_purchase_order: the CRM is not available on this deployment, so there are no suppliers to choose")
	}
	list, err := crm.Suppliers(ctx, s.crmStore, c.OrgID, c.Subjects)
	if err != nil {
		return nil, err
	}
	if sup := crm.FindSupplier(list, want); sup != nil {
		return sup, nil
	}
	return nil, userError(fmt.Sprintf("create_purchase_order: no supplier %q; %s", want, crm.SupplierChoices(list)))
}
