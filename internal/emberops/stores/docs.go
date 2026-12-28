package stores

import (
	"context"
	"errors"
	"fmt"
	"github.com/Embernet-ai/hearth/internal/docexport"
	"github.com/google/uuid"

	"github.com/Embernet-ai/hearth/internal/emberops"
	"log/slog"
	"strings"
	"time"

	"github.com/Embernet-ai/hearth/internal/core"
	"github.com/Embernet-ai/hearth/internal/docs"
	"github.com/Embernet-ai/hearth/internal/emberops/mapping"
)

// Docs serves documents with EmberOPS holding the operational record.
//
// A document is not only its fields. Hearth's files, comments, links, grants,
// versions, time entries and search index all hang off the document id, and
// they stay in Hearth's database. So the document keeps a spine row in
// Postgres (the embedded docs.Store, which is the Postgres *docs.Service, unchanged), and the operational record
// is projected into EmberOPS beside it: every write goes to Postgres first,
// which keeps Hearth's own rules (access, versions, events, search) exactly as
// they are, and then to EmberOPS as the signed-in person, which applies
// EmberOPS's permissions and validation. Reads that show a task or work order
// take its status, priority, due date, assignees and title from EmberOPS, in
// one batched call per page, so an edit made in EmberOPS is what Hearth shows.
//
// What does not flow back: an edit made in EmberOPS is displayed by Hearth but
// is not copied into the spine, so Hearth's search index and version history
// see it only when Hearth next saves the document. See docs/emberops-backend.md.
type Docs struct {
	docs.Store
	Base
	Dir Directory
	Log *slog.Logger
	// Retry is where a copy EmberOPS did not take is queued to be sent again. Nil
	// (the migration command, tests) leaves a failed copy to be reported to the caller.
	Retry Enqueuer
	// Suppliers reads a company's name, kind and tax id, so a purchase order for a company EmberOPS has no Supplier for yet can make it.
	Suppliers interface {
		SupplierOf(ctx context.Context, orgID, companyID string) (name, kind, taxID string, err error)
	}
}

// CreateTimeout is how long a create waits for EmberOPS to take its copy. EmberOPS answered 5000 upserts in 35 ms at the
// median, 116 ms at p99 and 273 ms at the slowest (Loki, emberops-next, 2026-12-27 12:00Z to 2026-12-28 05:00Z), so five seconds is
// about eighteen times the slowest. A create that waits longer is in the middle of an outage: it fails fast, undoes its row, and the
// caller retries, instead of holding the caller for the client's 30 seconds per try.
const CreateTimeout = 5 * time.Second

var _ docs.Store = (*Docs)(nil)

// doctypeFor is where a kind of document lives in EmberOPS. The empty string
// means the kind has no operational record there (it stays a spine row only).
func doctypeFor(kind string) string {
	switch kind {
	case docs.KindTask:
		return "Task"
	case docs.KindWorkOrder:
		return "Maintenance Work Order"
	case docs.KindAsset:
		return "Asset"
	case docs.KindPurchaseOrder:
		return "Purchase Order"
	case docs.KindDoc, docs.KindWiki, docs.KindNote, docs.KindTemplate, docs.KindDailyReport:
		return "Hearth Document"
	}
	return ""
}

func (s *Docs) log() *slog.Logger {
	if s.Log != nil {
		return s.Log
	}
	return slog.Default()
}

// record builds the mapping row for a document from its spine and the
// operational pieces Hearth holds in Postgres.
func (s *Docs) record(ctx context.Context, orgID string, actor *core.Subjects, d *docs.Document) (mapping.Rec, error) {
	body, format := d.Body, d.BodyFormat
	if format == docs.BodyRich {
		// EmberOps' Hearth Document takes markdown or plain text only ("Body Format cannot be rich"), so its copy of a rich document is the
		// document read as Markdown. Hearth keeps the rich body and never reads this copy back over it (docsread.go keepBody).
		body, format = "", "markdown"
		if doc, err := docexport.Parse(d.Body); err == nil {
			body = docexport.Markdown(doc)
		}
	}
	rec := mapping.Rec{
		"id": d.ID, "kind": d.Kind, "title": d.Title, "body": body, "body_format": format,
		"space_id": deref(d.SpaceID), "parent_id": deref(d.ParentID),
	}
	if d.Task != nil {
		rec["status"] = d.Task.Status
		rec["priority"] = float64(d.Task.Priority)
		rec["due_at"] = timeOrNil(d.Task.DueAt)
		rec["started_at"] = timeOrNil(d.Task.StartedAt)
		rec["completed_at"] = timeOrNil(d.Task.CompletedAt)
	}
	if d.Kind == docs.KindPurchaseOrder {
		if sup, err := s.Store.LinkedCompany(ctx, orgID, d.ID); err == nil && sup != "" {
			rec["supplier_id"] = sup
		}
	}
	ids, err := s.Store.Assignees(ctx, d.ID)
	if err != nil {
		return nil, err
	}
	emails, err := s.Dir.Emails(ctx)
	if err != nil {
		return nil, err
	}
	if vals, err := s.Store.PropertyValuesFor(ctx, orgID, []string{d.ID}); err == nil && len(vals[d.ID]) > 0 {
		props := make(map[string]any, len(vals[d.ID]))
		for k, v := range vals[d.ID] {
			props[k] = v
		}
		rec["properties"] = props
	}
	if len(ids) > 0 {
		var list []any
		for _, id := range ids {
			if e := emails[id]; e != "" {
				list = append(list, e)
			} else {
				// EmberOPS holds no User for them, so the copy goes without; Hearth keeps the assignee.
				s.log().Warn("emberops: assignee has no User there, copied without them", "doc", d.ID, "person", id)
			}
		}
		rec["assignee_emails"] = list
		if len(list) > 0 {
			rec["primary_assignee_email"] = list[0]
		}
	}
	if actor != nil {
		items, err := s.Store.Checklist(ctx, orgID, *actor, d.ID)
		if err == nil {
			var cl []any
			for _, it := range items {
				m := map[string]any{"id": it.ID, "text": it.Text, "description": it.Description, "position": float64(it.Position)}
				if it.DoneAt != nil {
					m["done_at"] = it.DoneAt.UTC().Format(time.RFC3339)
					if it.DoneBy != nil {
						if e := emails[*it.DoneBy]; e != "" {
							m["done_by_email"] = e
						}
					}
				}
				cl = append(cl, m)
			}
			rec["checklist"] = cl
		}
	}
	return rec, nil
}

func timeOrNil(t *time.Time) any {
	if t == nil {
		return nil
	}
	return t.UTC().Format(time.RFC3339)
}

// payload is the upsert body for a document.
func (s *Docs) payload(d *docs.Document, rec mapping.Rec) (string, mapping.Doc) {
	z := mapping.TZ{Loc: s.loc()}
	var doc mapping.Doc
	switch d.Kind {
	case docs.KindTask:
		doc = z.TaskDoc(rec)
	case docs.KindWorkOrder:
		doc = z.WorkOrderDoc(rec)
	case docs.KindAsset:
		doc = z.AssetDoc(rec)
	case docs.KindPurchaseOrder:
		doc = z.PurchaseOrderDoc(rec)
	default:
		doc = z.DocumentDoc(rec)
	}
	dt := doctypeFor(d.Kind)
	delete(doc, "doctype")
	delete(doc, "hearth_id")
	return dt, doc
}

// push projects a document into EmberOPS.
func (s *Docs) push(ctx context.Context, orgID string, actor *core.Subjects, d *docs.Document) error {
	return s.pushWith(ctx, orgID, actor, d, nil)
}

// pushWith is push with extra fields for the row the mapping reads (the supplier of a purchase order that has no spine to link it).
func (s *Docs) pushWith(ctx context.Context, orgID string, actor *core.Subjects, d *docs.Document, extra mapping.Rec) error {
	dt := doctypeFor(d.Kind)
	if dt == "" {
		return nil
	}
	rec, err := s.record(ctx, orgID, actor, d)
	if err != nil {
		return err
	}
	for k, v := range extra {
		rec[k] = v
	}
	dt, doc := s.payload(d, rec)
	if actor == nil {
		// No person means no checklist was read (it needs one). Leave the field out
		// so EmberOPS keeps the checklist it has rather than being sent an empty one.
		delete(doc, "hearth_checklist")
		delete(doc, "checklist")
	}
	if d.Kind == docs.KindPurchaseOrder {
		if sup, _ := rec["supplier_id"].(string); sup != "" {
			if err := s.ensureSupplier(ctx, orgID, sup); err != nil {
				return err
			}
		}
	}
	// A Hearth Document is Hearth's own record: Hearth decided the person may make it, so the copy is written as the Hearth service and
	// never fails for a person who holds no EmberOPS role. The other kinds (tasks, work orders, assets, orders) stay the person's.
	uctx := ctx
	if dt == "Hearth Document" {
		uctx = s.C.ServiceCtx(ctx)
	}
	res, err := s.C.Upsert(uctx, dt, d.ID, doc)
	if err != nil && errors.Is(err, emberops.ErrNotFound) && d.ParentID != nil {
		// EmberOPS does not hold the task this one sits inside (a ClickUp import, or an
		// older save that never reached it). Send the parents first, root down, then retry.
		if perr := s.pushParents(ctx, orgID, d); perr != nil {
			return fmt.Errorf("emberops: save %s %s: %w", dt, d.ID, perr)
		}
		res, err = s.C.Upsert(uctx, dt, d.ID, doc)
	}
	if err != nil {
		return fmt.Errorf("emberops: save %s %s: %w", dt, d.ID, err)
	}
	// What Hearth just wrote is the baseline: a later `modified` that differs
	// from this is an edit made in EmberOPS.
	if res.Modified != "" {
		if err := s.Store.SetExternalMarks(ctx, map[string]string{d.ID: res.Modified}); err != nil {
			s.log().Warn("emberops: could not record the sync mark", "id", d.ID, "error", err)
		}
	}
	return nil
}

// pushByID is push for a write that returns no document.
func (s *Docs) pushByID(ctx context.Context, orgID string, actor core.Subjects, id string) error {
	d, err := s.Store.Get(ctx, orgID, actor, id)
	if err != nil {
		return err
	}
	return s.push(ctx, orgID, &actor, d)
}

// Create writes the spine, then the EmberOPS record. If EmberOPS refuses, the
// spine row is removed again so the two do not disagree about whether it exists.
func (s *Docs) Create(ctx context.Context, orgID string, actor core.Subjects, p docs.CreateParams) (*docs.Document, error) {
	if docs.IsPlantKind(p.Kind) {
		return s.createPlant(ctx, orgID, &actor, actor.Principal(), p)
	}
	d, err := s.Store.Create(ctx, orgID, actor, p)
	if err != nil {
		return nil, err
	}
	pctx, pcancel := context.WithTimeout(ctx, CreateTimeout)
	defer pcancel()
	if err := s.push(pctx, orgID, &actor, d); err != nil {
		// The undo runs even when the request is already cancelled (a client that gave up while EmberOps was slow), on its own
		// short deadline: on the cancelled context it failed, the row stayed with no external id, and the caller's retry made
		// another (255 duplicate Sentry tasks, 2026-12-28).
		uctx, ucancel := context.WithTimeout(context.WithoutCancel(ctx), 15*time.Second)
		defer ucancel()
		if derr := s.Store.Delete(uctx, orgID, actor, d.ID); derr != nil {
			s.log().Error("emberops: could not undo a document EmberOps refused", "id", d.ID, "error", derr)
		}
		return nil, err
	}
	return d, nil
}

// createPlant makes a work order, an asset or a purchase order. They are operations work, so the record is made in EmberOps and no
// Hearth row is written: the id is a new Hearth id the EmberOps record carries in hearth_id, which is what an old link resolves by.
func (s *Docs) createPlant(ctx context.Context, orgID string, actor *core.Subjects, principal string, p docs.CreateParams) (*docs.Document, error) {
	return s.createPlantWith(ctx, orgID, actor, principal, p, nil)
}

// createPlantWith is createPlant with extra fields for the row the mapping reads (a template's checklist).
func (s *Docs) createPlantWith(ctx context.Context, orgID string, actor *core.Subjects, principal string, p docs.CreateParams, extra mapping.Rec) (*docs.Document, error) {
	if strings.TrimSpace(p.Title) == "" && p.Kind != docs.KindAsset {
		return nil, errors.New("a title is required")
	}
	now := time.Now().UTC()
	created, updated := now, now
	if p.CreatedAt != nil {
		created = *p.CreatedAt
	}
	if p.UpdatedAt != nil {
		updated = *p.UpdatedAt
	}
	bf := p.BodyFormat
	if bf == "" {
		bf = "markdown"
	}
	id := p.PlantID
	if id == "" {
		id = uuid.NewString()
	}
	d := &docs.Document{ID: id, OrgID: orgID, Kind: p.Kind, Title: p.Title, Body: p.Body, BodyFormat: bf,
		SpaceID: p.SpaceID, ChannelID: p.ChannelID, OwnerID: principal, Version: 1, CreatedAt: created, UpdatedAt: updated, Task: p.Task}
	if docs.HasTaskFields(d.Kind) && d.Task == nil {
		d.Task = &docs.TaskFields{Status: "todo", Priority: 2}
	}
	if p.Kind == docs.KindPurchaseOrder {
		if p.SupplierID == "" {
			return nil, fmt.Errorf("%w: a purchase order needs a Supplier", docs.ErrSupplier)
		}
		if extra == nil {
			extra = mapping.Rec{}
		}
		extra["supplier_id"] = p.SupplierID
	}
	if err := s.pushWith(ctx, orgID, actor, d, extra); err != nil {
		return nil, err
	}
	return d, nil
}

// CreateAsAgent is Create for an agent.
func (s *Docs) CreateAsAgent(ctx context.Context, orgID string, actor core.Subjects, p docs.CreateParams) (*docs.Document, error) {
	return s.Create(ctx, orgID, actor, p)
}

// CreateAsSystem is Create for a rule; it has no person, so EmberOPS is called
// as the service client and the checklist (which needs a person) is left out.
func (s *Docs) CreateAsSystem(ctx context.Context, orgID string, actor docs.RuleActor, p docs.CreateParams, linkTo core.Ref) (*docs.Document, error) {
	if p.Kind == "" {
		p.Kind = docs.KindWorkOrder
	}
	if docs.IsPlantKind(p.Kind) {
		return s.createPlant(ctx, orgID, nil, actor.PrincipalID, p)
	}
	d, err := s.Store.CreateAsSystem(ctx, orgID, actor, p, linkTo)
	if err != nil {
		return nil, err
	}
	s.pushSoft(ctx, orgID, nil, d)
	return d, nil
}

// CreateAsRule is CreateAsSystem without the document.
func (s *Docs) CreateAsRule(ctx context.Context, orgID string, actor docs.RuleActor, p docs.CreateParams, linkTo core.Ref) error {
	_, err := s.CreateAsSystem(ctx, orgID, actor, p, linkTo)
	return err
}

// Update saves the spine, then the EmberOPS record, and the subtasks a close
// took with it.
func (s *Docs) Update(ctx context.Context, orgID string, actor core.Subjects, id string, p docs.UpdateParams) (*docs.Document, error) {
	ctx, closed := docs.WithClosedSinkShared(ctx)
	d, err := s.Store.Update(ctx, orgID, actor, id, p)
	if err != nil {
		return nil, err
	}
	s.pushSoft(ctx, orgID, &actor, d)
	return d, s.pushClosed(ctx, orgID, closed.IDs)
}

// pushClosed copies the subtasks a close took with its parent into EmberOPS,
// as the service client: the person who closed the parent may not see each of
// them, and the spine already did the change.
func (s *Docs) pushClosed(ctx context.Context, orgID string, ids []string) error {
	for _, id := range ids {
		d, err := s.Store.GetAsSystem(ctx, orgID, id)
		if err != nil {
			return err
		}
		s.pushSoft(ctx, orgID, nil, d)
	}
	return nil
}

// Restore puts back an earlier version.
func (s *Docs) Restore(ctx context.Context, orgID string, actor core.Subjects, docID string, version int64) (*docs.Document, error) {
	d, err := s.Store.Restore(ctx, orgID, actor, docID, version)
	if err != nil {
		return nil, err
	}
	s.pushSoft(ctx, orgID, &actor, d)
	return d, nil
}

// Instantiate makes a document from a template.
func (s *Docs) Instantiate(ctx context.Context, orgID string, actor core.Subjects, p docs.InstantiateParams) (*docs.Document, error) {
	if kind := s.Store.InstantiateKind(ctx, orgID, p); docs.IsPlantKind(kind) {
		tmpl, err := s.Store.Get(ctx, orgID, actor, p.TemplateID)
		if err != nil {
			return nil, err
		}
		return s.fromTemplate(ctx, orgID, &actor, actor.Principal(), kind, tmpl, p)
	}
	d, err := s.Store.Instantiate(ctx, orgID, actor, p)
	if err != nil {
		return nil, err
	}
	s.pushSoft(ctx, orgID, &actor, d)
	return d, nil
}

// InstantiateAsSystem is Instantiate for a rule or a schedule.
func (s *Docs) InstantiateAsSystem(ctx context.Context, orgID string, actor docs.RuleActor, p docs.InstantiateParams, linkTo core.Ref) (*docs.Document, error) {
	if kind := s.Store.InstantiateKind(ctx, orgID, p); docs.IsPlantKind(kind) {
		tmpl, err := s.Store.GetAsSystem(ctx, orgID, p.TemplateID)
		if err != nil {
			return nil, err
		}
		return s.fromTemplate(ctx, orgID, nil, actor.PrincipalID, kind, tmpl, p)
	}
	d, err := s.Store.InstantiateAsSystem(ctx, orgID, actor, p, linkTo)
	if err != nil {
		return nil, err
	}
	s.pushSoft(ctx, orgID, nil, d)
	return d, nil
}

// fromTemplate makes a work order, asset or purchase order from a template in EmberOps: the template's body and checklist, the title
// asked for or the template's own.
func (s *Docs) fromTemplate(ctx context.Context, orgID string, actor *core.Subjects, principal, kind string, tmpl *docs.Document, p docs.InstantiateParams) (*docs.Document, error) {
	title := strings.TrimSpace(p.Title)
	if title == "" {
		title = tmpl.Title
	}
	cp := docs.CreateParams{Kind: kind, Title: title, Body: tmpl.Body, BodyFormat: tmpl.BodyFormat, SpaceID: tmpl.SpaceID, Task: p.Task}
	var extra mapping.Rec
	if actor != nil {
		if items, err := s.Store.Checklist(ctx, orgID, *actor, tmpl.ID); err == nil && len(items) > 0 {
			var cl []any
			for i, it := range items {
				cl = append(cl, map[string]any{"id": uuid.NewString(), "text": it.Text, "description": it.Description, "position": float64(i)})
			}
			extra = mapping.Rec{"checklist": cl}
		}
	}
	return s.createPlantWith(ctx, orgID, actor, principal, cp, extra)
}

// Delete archives in both places. Nothing is removed from EmberOPS: the record is
// marked deleted there, as every other kind is, so Unarchive can bring it back
// with everything on it.
func (s *Docs) Delete(ctx context.Context, orgID string, actor core.Subjects, id string) error {
	d, err := s.Store.Get(ctx, orgID, actor, id)
	if err != nil {
		return err
	}
	if err := s.Store.Delete(ctx, orgID, actor, id); err != nil {
		return err
	}
	return s.markArchived(ctx, doctypeFor(d.Kind), id, true)
}

// Unarchive brings an archived document back in both places.
func (s *Docs) Unarchive(ctx context.Context, orgID string, actor core.Subjects, id string) (string, error) {
	kind, err := s.Store.Unarchive(ctx, orgID, actor, id)
	if err != nil {
		return "", err
	}
	return kind, s.markArchived(ctx, doctypeFor(kind), id, false)
}

func (s *Docs) markArchived(ctx context.Context, dt, id string, archived bool) error {
	if dt == "" {
		return nil
	}
	field := "hearth_deleted_at"
	if dt == "Hearth Document" {
		field = "deleted_at"
	}
	// A record that was never copied to EmberOPS (a document made straight in Hearth's own store, such as a Training task made from the
	// command line) has no mark to set: an upsert would try to create it and be refused for its missing subject.
	if name, err := s.C.Resolve(ctx, dt, id); err == nil && name == "" {
		return nil
	}
	var v any
	if archived {
		now := time.Now().UTC()
		v = s.ts(&now)
	}
	if dt == "Hearth Document" {
		ctx = s.C.ServiceCtx(ctx)
	}
	if _, err := s.C.Upsert(ctx, dt, id, map[string]any{field: v}); err != nil {
		return fmt.Errorf("emberops: archive %s %s: %w", dt, id, err)
	}
	return nil
}

// SetField changes one field from a board or table.
func (s *Docs) SetField(ctx context.Context, orgID string, actor core.Subjects, docID string, field docs.Field, value string) error {
	ctx, closed := docs.WithClosedSinkShared(ctx)
	if err := s.Store.SetField(ctx, orgID, actor, docID, field, value); err != nil {
		return err
	}
	s.pushByIDSoft(ctx, orgID, actor, docID)
	return s.pushClosed(ctx, orgID, closed.IDs)
}

// Assign sets a task's assignees.
func (s *Docs) Assign(ctx context.Context, orgID string, actor core.Subjects, docID string, assigneeIDs []string, primary string) error {
	if err := s.Store.Assign(ctx, orgID, actor, docID, assigneeIDs, primary); err != nil {
		return err
	}
	s.pushByIDSoft(ctx, orgID, actor, docID)
	return nil
}

// SetParent files a task under another.
func (s *Docs) SetParent(ctx context.Context, orgID string, actor core.Subjects, id, parentID string) error {
	if err := s.Store.SetParent(ctx, orgID, actor, id, parentID); err != nil {
		return err
	}
	s.pushByIDSoft(ctx, orgID, actor, id)
	return nil
}

// AddChecklistItem adds an item and sends the checklist.
func (s *Docs) AddChecklistItem(ctx context.Context, orgID string, actor core.Subjects, docID, text, description string) (*docs.ChecklistItem, error) {
	it, err := s.Store.AddChecklistItem(ctx, orgID, actor, docID, text, description)
	if err != nil {
		return nil, err
	}
	s.pushByIDSoft(ctx, orgID, actor, docID)
	return it, nil
}

// SetChecklistItemDone ticks or unticks an item and sends the checklist at
// once, so EmberOPS shows the tick as soon as the person makes it.
func (s *Docs) SetChecklistItemDone(ctx context.Context, orgID string, actor core.Subjects, itemID string, done bool) error {
	docID, err := s.Store.ChecklistItemDoc(ctx, orgID, itemID)
	if err != nil {
		return err
	}
	if err := s.Store.SetChecklistItemDone(ctx, orgID, actor, itemID, done); err != nil {
		return err
	}
	s.pushByIDSoft(ctx, orgID, actor, docID)
	return nil
}

// RemoveChecklistItem removes an item and sends the checklist at once.
func (s *Docs) RemoveChecklistItem(ctx context.Context, orgID string, actor core.Subjects, itemID string) error {
	docID, err := s.Store.ChecklistItemDoc(ctx, orgID, itemID)
	if err != nil {
		return err
	}
	if err := s.Store.RemoveChecklistItem(ctx, orgID, actor, itemID); err != nil {
		return err
	}
	s.pushByIDSoft(ctx, orgID, actor, docID)
	return nil
}

// RestoreChecklistItem brings an archived item back and sends the checklist at once.
func (s *Docs) RestoreChecklistItem(ctx context.Context, orgID string, actor core.Subjects, itemID string) error {
	if err := s.Store.RestoreChecklistItem(ctx, orgID, actor, itemID); err != nil {
		return err
	}
	docID, err := s.Store.ChecklistItemDoc(ctx, orgID, itemID)
	if err != nil {
		return err
	}
	s.pushByIDSoft(ctx, orgID, actor, docID)
	return nil
}

// ---- reads ----

// Get returns the spine with its operational fields from EmberOPS.
func (s *Docs) Get(ctx context.Context, orgID string, actor core.Subjects, id string) (*docs.Document, error) {
	d, err := s.Store.Get(ctx, orgID, actor, id)
	if err != nil {
		return nil, err
	}
	if err := s.overlay(ctx, orgID, []*docs.Document{d}, true); err != nil {
		return nil, err
	}
	return d, nil
}

// Search runs the query against the spine, which decides what the caller may
// see, and lays EmberOPS's fields over the rows, two calls for the page.
func (s *Docs) Search(ctx context.Context, orgID string, actor core.Subjects, q docs.Query) ([]*docs.Row, error) {
	rows, err := s.Store.Search(ctx, orgID, actor, q)
	if err != nil {
		return nil, err
	}
	ds := make([]*docs.Document, 0, len(rows))
	for _, r := range rows {
		ds = append(ds, r.Document)
	}
	return rows, s.overlay(ctx, orgID, ds, false)
}

// List is Search by another name.
func (s *Docs) List(ctx context.Context, orgID string, actor core.Subjects, p docs.ListParams) ([]*docs.Document, error) {
	ds, err := s.Store.List(ctx, orgID, actor, p)
	if err != nil {
		return nil, err
	}
	return ds, s.overlay(ctx, orgID, ds, false)
}

// ensureSupplier makes sure EmberOPS holds a Supplier for the company a purchase order is for, making it when the CRM sync has not
// (a company with no supplier type yet, or one the sync has not reached). EmberOPS's US compliance pack will not save a Supplier
// without a tax id (IRC 6109, for 1099 reporting), so a company with none is refused here, before anything is written, with what to do.
// The next CRM sync finds the Supplier, adds the supplier type to the company, and never removes it: an order is a transaction on it.
func (s *Docs) ensureSupplier(ctx context.Context, orgID, companyID string) error {
	svc := emberops.WithUser(ctx, nil)
	if _, err := s.C.GetByHearthID(svc, "Supplier", companyID); err == nil {
		return nil
	} else if !errors.Is(err, emberops.ErrNotFound) {
		return err
	}
	if s.Suppliers == nil {
		return fmt.Errorf("%w: EmberOps has no supplier for that company yet", docs.ErrSupplier)
	}
	name, _, taxID, err := s.Suppliers.SupplierOf(ctx, orgID, companyID)
	if err != nil {
		return fmt.Errorf("%w: that company is not on file", docs.ErrSupplier)
	}
	if strings.TrimSpace(taxID) == "" {
		return fmt.Errorf("%w: %s has no tax ID (EIN) on file, and EmberOps will not make a supplier without one: add it to the company, then choose it again", docs.ErrSupplier, name)
	}
	doc := mapping.TZ{}.CompanyDoc(mapping.Rec{"id": companyID, "name": name, "kind": "vendor"})
	delete(doc, "doctype")
	delete(doc, "hearth_id")
	doc["us_ein"] = strings.TrimSpace(taxID)
	if _, err := s.C.Upsert(svc, "Supplier", companyID, doc); err != nil {
		if errors.Is(err, emberops.ErrDuplicate) {
			return fmt.Errorf("%w: EmberOps already has a supplier named %s that Hearth did not make; link it from the CRM sync first", docs.ErrSupplier, name)
		}
		return fmt.Errorf("make the supplier in EmberOps: %w", err)
	}
	return nil
}
