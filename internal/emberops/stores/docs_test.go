package stores_test

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/Embernet-ai/hearth/internal/core"
	"github.com/Embernet-ai/hearth/internal/docs"
	"github.com/Embernet-ai/hearth/internal/emberops/stores"
	"github.com/Embernet-ai/hearth/internal/jobs"
)

// spine stands in for the Postgres docs service: it keeps the spine rows the
// store reads back and records what was asked of it. Methods it does not
// override panic on the nil embedded interface, which is the point: the store
// must not call anything these tests do not account for.
type spine struct {
	docs.Store
	rows    map[string]*docs.Document
	deleted []string
	archive map[string]*docs.Document
	n       int
	parents map[string]string

	marks     map[string]string
	props     map[string]map[string]string
	ensured   int
	applied   []docs.ExternalChange
	appliedID []string
	items     map[string]string // checklist item -> document
	ticked    map[string]bool
	removed   []string
}

func (p *spine) PropertyValuesFor(_ context.Context, _ string, ids []string) (map[string]map[string]string, error) {
	out := map[string]map[string]string{}
	for _, id := range ids {
		if v, ok := p.props[id]; ok {
			out[id] = v
		}
	}
	return out, nil
}

func (p *spine) SetProperties(_ context.Context, _ string, _ core.Subjects, id string, v map[string]string) error {
	p.props[id] = v
	return nil
}

func (p *spine) PropertyDefsFor(_ context.Context, _, kind string) ([]docs.PropertyDef, error) {
	all := []docs.PropertyDef{{ID: "d1", Key: "criticality", Label: "Criticality", DataType: "select", Options: []string{"A", "B"}},
		{ID: "d2", Key: "vendor-tag", Label: "Vendor tag", DataType: "text"}}
	if kind == docs.KindAsset || kind == "" {
		return all, nil
	}
	if kind == docs.KindTask {
		return all[1:], nil
	}
	return nil, nil
}

func (p *spine) EnsureAssetProperties(context.Context, string) error { p.ensured++; return nil }
func (p *spine) Link(context.Context, string, core.Subjects, core.Ref, core.Ref, string) error {
	return nil
}
func (p *spine) Unlink(context.Context, string, core.Subjects, string, string) error { return nil }

func newSpine() *spine {
	return &spine{rows: map[string]*docs.Document{}, marks: map[string]string{}, props: map[string]map[string]string{}, items: map[string]string{}, ticked: map[string]bool{}}
}

func (p *spine) ExternalMarks(_ context.Context, ids []string) (map[string]string, error) {
	out := map[string]string{}
	for _, id := range ids {
		if m, ok := p.marks[id]; ok {
			out[id] = m
		}
	}
	return out, nil
}

func (p *spine) SetExternalMarks(_ context.Context, m map[string]string) error {
	for k, v := range m {
		p.marks[k] = v
	}
	return nil
}

func (p *spine) ApplyExternal(_ context.Context, _ string, id string, c docs.ExternalChange) error {
	p.applied, p.appliedID = append(p.applied, c), append(p.appliedID, id)
	p.marks[id] = c.Modified
	return nil
}

func (p *spine) ChecklistItemDoc(_ context.Context, _, item string) (string, error) {
	if d, ok := p.items[item]; ok {
		return d, nil
	}
	return "", docs.ErrNotFound
}

func (p *spine) SetChecklistItemDone(_ context.Context, _ string, _ core.Subjects, item string, done bool) error {
	p.ticked[item] = done
	return nil
}

func (p *spine) RemoveChecklistItem(_ context.Context, _ string, _ core.Subjects, item string) error {
	p.removed = append(p.removed, item)
	return nil
}

func (p *spine) Create(_ context.Context, _ string, _ core.Subjects, cp docs.CreateParams) (*docs.Document, error) {
	p.n++
	id := fmt.Sprintf("aaaaaaaa-0000-0000-0000-%012d", p.n)
	d := &docs.Document{ID: id, Kind: cp.Kind, Title: cp.Title, Body: cp.Body, BodyFormat: "markdown", SpaceID: cp.SpaceID, Version: 1}
	if docs.HasTaskFields(cp.Kind) {
		t := docs.TaskFields{Status: docs.StatusTodo}
		if cp.Task != nil {
			t = *cp.Task
		}
		d.Task = &t
	}
	p.rows[id] = d
	return d, nil
}

func (p *spine) Get(_ context.Context, _ string, _ core.Subjects, id string) (*docs.Document, error) {
	d, ok := p.rows[id]
	if !ok {
		return nil, docs.ErrNotFound
	}
	cp := *d
	if d.Task != nil {
		t := *d.Task
		cp.Task = &t
	}
	return &cp, nil
}

func (p *spine) GetAsSystem(ctx context.Context, _ string, id string) (*docs.Document, error) {
	return p.Get(ctx, "", core.Subjects{}, id)
}

func (p *spine) Update(ctx context.Context, _ string, _ core.Subjects, id string, up docs.UpdateParams) (*docs.Document, error) {
	d := p.rows[id]
	if up.Task != nil && up.Task.Status != nil {
		// What the real service does inside its transaction: open subtasks
		// follow the new status, finished and cancelled ones stay.
		to := *up.Task.Status
		var ids []string
		for kid, parent := range p.parents {
			if st := p.rows[kid].Task.Status; parent == id && !docs.IsClosedStatus(st) && st != to {
				p.rows[kid].Task.Status = to
				ids = append(ids, kid)
			}
		}
		docs.NoteCascaded(ctx, to, ids)
	}
	if up.Title != nil {
		d.Title = *up.Title
	}
	if up.Task != nil && up.Task.Status != nil {
		d.Task.Status = *up.Task.Status
	}
	d.Version++
	return p.Get(nil, "", core.Subjects{}, id)
}

func (p *spine) Delete(_ context.Context, _ string, _ core.Subjects, id string) error {
	p.deleted = append(p.deleted, id)
	if d, ok := p.rows[id]; ok {
		if p.archive == nil {
			p.archive = map[string]*docs.Document{}
		}
		p.archive[id] = d
	}
	delete(p.rows, id)
	return nil
}

func (p *spine) Unarchive(_ context.Context, _ string, _ core.Subjects, id string) (string, error) {
	d, ok := p.archive[id]
	if !ok {
		return "", docs.ErrNotFound
	}
	delete(p.archive, id)
	p.rows[id] = d
	return d.Kind, nil
}

func (p *spine) Assignees(context.Context, string) ([]string, error) { return []string{ann}, nil }
func (p *spine) Checklist(context.Context, string, core.Subjects, string) ([]docs.ChecklistItem, error) {
	return []docs.ChecklistItem{{ID: "c1", Position: 1, Text: "lock out"}}, nil
}

// InstantiateKind: a template whose title starts with "Tasks:" makes tasks, any other a work order, like a template with no kind set.
func (p *spine) InstantiateKind(_ context.Context, _ string, in docs.InstantiateParams) string {
	if d, ok := p.rows[in.TemplateID]; ok && strings.HasPrefix(d.Title, "Tasks:") {
		return docs.KindTask
	}
	return docs.KindWorkOrder
}

func (p *spine) Search(_ context.Context, _ string, _ core.Subjects, _ docs.Query) ([]*docs.Row, error) {
	var out []*docs.Row
	for _, d := range p.rows {
		cp := *d
		t := *d.Task
		cp.Task = &t
		out = append(out, &docs.Row{Document: &cp})
	}
	return out, nil
}

func actor(id string) core.Subjects {
	return core.Subjects{{Kind: core.SubjectPrincipal, ID: id}}
}

func TestDocsCreateWritesTheSpineThenEmberOPS(t *testing.T) {
	e := newEnv(t)
	pg := newSpine()
	s := &stores.Docs{Store: pg, Base: e.base, Dir: e.dir}

	d, err := s.Create(e.as("ann-tok"), org, actor(ann), docs.CreateParams{Kind: docs.KindTask, Title: "Fix belt", Task: &docs.TaskFields{Status: docs.StatusInProgress, Priority: 2}})
	if err != nil {
		t.Fatal(err)
	}
	tasks := e.f.All("Task")
	if len(tasks) != 1 {
		t.Fatalf("tasks in EmberOPS: %v", tasks)
	}
	got := tasks[0]
	if got["hearth_id"] != d.ID || got["subject"] != "Fix belt" || got["status"] != "Working" || got["priority"] != "High" {
		t.Fatalf("task = %v", got)
	}
	// The assignee goes as an email for _assign, and the checklist rides along.
	if as, _ := got["_assign"].([]any); len(as) != 1 || as[0] != "ann@example.com" {
		t.Fatalf("_assign = %v", got["_assign"])
	}
	if cl, _ := got["hearth_checklist"].([]any); len(cl) != 1 {
		t.Fatalf("checklist = %v", got["hearth_checklist"])
	}
	// Written as the person, not the service.
	for i, c := range e.f.Calls {
		if e.f.Seen[i] != "ann-tok" && e.f.Users[i] != "ann@example.com" && !strings.Contains(c, "/api/resource/User") && !strings.Contains(c, "/api/resource/Employee") {
			t.Fatalf("call %q acted as %q", c, e.f.Users[i])
		}
	}
}

func TestDocsCreateIsUndoneWhenEmberOPSRefuses(t *testing.T) {
	e := newEnv(t)
	pg := newSpine()
	s := &stores.Docs{Store: pg, Base: e.base, Dir: e.dir}

	_, err := s.Create(e.as("bad-token"), org, actor(ann), docs.CreateParams{Kind: docs.KindTask, Title: "x"})
	if err == nil {
		t.Fatal("expected EmberOPS to refuse")
	}
	if len(pg.deleted) != 1 || len(pg.rows) != 0 {
		t.Fatalf("spine row left behind: deleted=%v rows=%v", pg.deleted, pg.rows)
	}
}

// cancelSpine writes the row and then cancels the request, the way a client that gives up after 30 seconds does while EmberOPS is
// slow. Its Delete refuses a cancelled context, as the real one does (its access check fails with "context canceled").
type cancelSpine struct {
	*spine
	cancel context.CancelFunc
}

func (c *cancelSpine) Create(ctx context.Context, orgID string, a core.Subjects, p docs.CreateParams) (*docs.Document, error) {
	d, err := c.spine.Create(ctx, orgID, a, p)
	c.cancel()
	return d, err
}

func (c *cancelSpine) Delete(ctx context.Context, orgID string, a core.Subjects, id string) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	return c.spine.Delete(ctx, orgID, a, id)
}

// A create the client gave up on is still undone. On 2026-12-28 EmberOps timed out, the request was cancelled, the undo ran on the
// cancelled context and failed, and the row stayed behind with no external id, so Sentry's retry made another: 289 failed creates, 255
// duplicate tasks.
func TestDocsCreateIsUndoneWhenTheRequestIsCancelled(t *testing.T) {
	e := newEnv(t)
	ctx, cancel := context.WithCancel(e.as("ann-tok"))
	defer cancel()
	pg := &cancelSpine{spine: newSpine(), cancel: cancel}
	s := &stores.Docs{Store: pg, Base: e.base, Dir: e.dir}

	if _, err := s.Create(ctx, org, actor(ann), docs.CreateParams{Kind: docs.KindTask, Title: "x"}); err == nil {
		t.Fatal("expected the cancelled create to fail")
	}
	if len(pg.deleted) != 1 || len(pg.rows) != 0 {
		t.Fatalf("spine row left behind: deleted=%v rows=%v", pg.deleted, pg.rows)
	}
}

func TestDocsUpdateAndDeleteReachEmberOPS(t *testing.T) {
	e := newEnv(t)
	pg := newSpine()
	s := &stores.Docs{Store: pg, Base: e.base, Dir: e.dir}
	ctx := e.as("ann-tok")

	// A work order made before the plant moved still has its spine row, and still updates and deletes through it.
	d, _ := pg.Create(ctx, org, actor(ann), docs.CreateParams{Kind: docs.KindWorkOrder, Title: "PM belt"})
	done := docs.StatusDone
	if _, err := s.Update(ctx, org, actor(ann), d.ID, docs.UpdateParams{Task: &docs.TaskPatch{Status: &done}}); err != nil {
		t.Fatal(err)
	}
	wo := e.f.All("Maintenance Work Order")
	if len(wo) != 1 || wo[0]["status"] != "Completed" || wo[0]["title"] != "PM belt" {
		t.Fatalf("work order = %v", wo)
	}
	if err := s.Delete(ctx, org, actor(ann), d.ID); err != nil {
		t.Fatal(err)
	}
	if wo = e.f.All("Maintenance Work Order"); wo[0]["hearth_deleted_at"] == nil {
		t.Fatalf("not soft-deleted in EmberOPS: %v", wo[0])
	}
}

func TestDocsSearchShowsEmberOPSStateInTwoCalls(t *testing.T) {
	e := newEnv(t)
	pg := newSpine()
	s := &stores.Docs{Store: pg, Base: e.base, Dir: e.dir}
	ctx := e.as("ann-tok")
	var ids []string
	for _, title := range []string{"a", "b", "c", "d"} {
		d, _ := s.Create(ctx, org, actor(ann), docs.CreateParams{Kind: docs.KindTask, Title: title})
		ids = append(ids, d.ID)
	}
	// Someone finishes one in EmberOPS itself.
	for _, tk := range e.f.All("Task") {
		if tk["hearth_id"] == ids[1] {
			tk["status"] = "Completed"
			tk["subject"] = "b (renamed in EmberOPS)"
		}
	}

	before := len(e.f.Calls)
	rows, err := s.Search(ctx, org, actor(ann), docs.Query{})
	if err != nil {
		t.Fatal(err)
	}
	var seen int
	for _, r := range rows {
		if r.ID == ids[1] {
			seen++
			if r.Task.Status != docs.StatusDone || r.Title != "b (renamed in EmberOPS)" {
				t.Fatalf("EmberOPS state not shown: %+v %+v", r.Document, r.Task)
			}
		} else if r.Task.Status == docs.StatusDone {
			t.Fatalf("%s wrongly done", r.Title)
		}
	}
	if seen != 1 {
		t.Fatal("renamed task missing")
	}
	if calls := len(e.f.Calls) - before; calls > 2 {
		t.Fatalf("a page of 4 tasks took %d calls (want the Task list and the user directory): %v", calls, e.f.Calls[before:])
	}
}

func TestDocsGetOfAMissingDocumentIsNotFound(t *testing.T) {
	e := newEnv(t)
	s := &stores.Docs{Store: newSpine(), Base: e.base, Dir: e.dir}
	if _, err := s.Get(e.ctx, org, actor(ann), "nope"); !errors.Is(err, docs.ErrNotFound) {
		t.Fatalf("got %v", err)
	}
}

func TestDocsEditsMadeInEmberOPSReachTheSpineOnRead(t *testing.T) {
	e := newEnv(t)
	pg := newSpine()
	s := &stores.Docs{Store: pg, Base: e.base, Dir: e.dir}
	ctx := e.as("ann-tok")
	a, _ := s.Create(ctx, org, actor(ann), docs.CreateParams{Kind: docs.KindTask, Title: "a"})
	b, _ := s.Create(ctx, org, actor(ann), docs.CreateParams{Kind: docs.KindTask, Title: "b"})
	for _, d := range []*docs.Document{a, b} {
		if pg.marks[d.ID] == "" {
			t.Fatalf("Hearth's own write left no mark for %s", d.ID)
		}
	}
	// Reading with nothing changed copies nothing.
	if _, err := s.Search(ctx, org, actor(ann), docs.Query{}); err != nil {
		t.Fatal(err)
	}
	if len(pg.applied) != 0 {
		t.Fatalf("an unchanged read wrote to the spine: %+v", pg.applied)
	}

	// Bob edits task a in EmberOPS: new title, body, status, assignee.
	for _, tk := range e.f.All("Task") {
		if tk["hearth_id"] == a.ID {
			tk["subject"], tk["hearth_body"], tk["status"] = "a, reworded", "new body", "Completed"
			tk["hearth_primary_assignee"], tk["_assign"] = "bob@example.com", `["bob@example.com"]`
			tk["modified"], tk["modified_by"] = "2030-01-01 00:00:00", "bob@example.com"
		}
	}
	before := len(e.f.Calls)
	rows, err := s.Search(ctx, org, actor(ann), docs.Query{})
	if err != nil {
		t.Fatal(err)
	}
	if len(pg.applied) != 1 || pg.appliedID[0] != a.ID {
		t.Fatalf("copied into the spine: %v", pg.appliedID)
	}
	c := pg.applied[0]
	if c.Title != "a, reworded" || c.Body != "new body" || c.By != bob || c.Modified != "2030-01-01 00:00:00" ||
		c.Task.Status != docs.StatusDone || c.Task.AssigneeID == nil || *c.Task.AssigneeID != bob ||
		len(c.AssigneeIDs) != 1 || c.AssigneeIDs[0] != bob {
		t.Fatalf("change = %+v task=%+v", c, c.Task)
	}
	for _, r := range rows {
		if r.ID == a.ID && r.Title != "a, reworded" {
			t.Fatalf("page shows %q", r.Title)
		}
	}
	// Batched: the Task list, the directory, and one fetch of the changed bodies.
	if n := len(e.f.Calls) - before; n > 3 {
		t.Fatalf("%d calls for a page with one changed task: %v", n, e.f.Calls[before:])
	}
	// The same state is not copied twice.
	if _, err := s.Search(ctx, org, actor(ann), docs.Query{}); err != nil || len(pg.applied) != 1 {
		t.Fatalf("copied again: %d %v", len(pg.applied), err)
	}
}

func TestDocsSyncIsBoundedPerRead(t *testing.T) {
	e := newEnv(t)
	pg := newSpine()
	s := &stores.Docs{Store: pg, Base: e.base, Dir: e.dir}
	ctx := e.as("ann-tok")
	for i := 0; i < 40; i++ {
		_, _ = s.Create(ctx, org, actor(ann), docs.CreateParams{Kind: docs.KindTask, Title: "t"})
	}
	for _, tk := range e.f.All("Task") {
		tk["subject"], tk["modified"] = "edited", "2031-01-01 00:00:00"
	}
	if _, err := s.Search(ctx, org, actor(ann), docs.Query{}); err != nil {
		t.Fatal(err)
	}
	if len(pg.applied) != 25 {
		t.Fatalf("copied %d, want the bound of 25", len(pg.applied))
	}
	if _, err := s.Search(ctx, org, actor(ann), docs.Query{}); err != nil || len(pg.applied) != 40 {
		t.Fatalf("the rest were not copied on the next read: %d %v", len(pg.applied), err)
	}
}

func TestDocsGetReadsTheBodyFromEmberOPS(t *testing.T) {
	e := newEnv(t)
	pg := newSpine()
	s := &stores.Docs{Store: pg, Base: e.base, Dir: e.dir}
	ctx := e.as("ann-tok")
	d, _ := s.Create(ctx, org, actor(ann), docs.CreateParams{Kind: docs.KindDoc, Title: "SOP", Body: "old"})
	for _, h := range e.f.All("Hearth Document") {
		h["body"], h["title"] = "edited in EmberOPS", "SOP v2"
	}
	got, err := s.Get(ctx, org, actor(ann), d.ID)
	if err != nil || got.Body != "edited in EmberOPS" || got.Title != "SOP v2" {
		t.Fatalf("%+v %v", got, err)
	}
}

func TestChecklistTickAndRemovePushAtOnce(t *testing.T) {
	e := newEnv(t)
	pg := newSpine()
	s := &stores.Docs{Store: pg, Base: e.base, Dir: e.dir}
	ctx := e.as("ann-tok")
	d, _ := s.Create(ctx, org, actor(ann), docs.CreateParams{Kind: docs.KindTask, Title: "x"})
	pg.items["c1"] = d.ID
	before := len(e.f.Calls)
	if err := s.SetChecklistItemDone(ctx, org, actor(ann), "c1", true); err != nil {
		t.Fatal(err)
	}
	if !pg.ticked["c1"] {
		t.Fatal("spine not ticked")
	}
	if n := e.f.CallCount("emberops_hearth.api.upsert"); n != 2 {
		t.Fatalf("upserts after the tick = %d (create + tick): %v", n, e.f.Calls[before:])
	}
	if err := s.RemoveChecklistItem(ctx, org, actor(ann), "c1"); err != nil || len(pg.removed) != 1 {
		t.Fatalf("%v %v", err, pg.removed)
	}
	if n := e.f.CallCount("emberops_hearth.api.upsert"); n != 3 {
		t.Fatalf("upserts after the remove = %d", n)
	}
	if err := s.SetChecklistItemDone(ctx, org, actor(ann), "nope", true); !errors.Is(err, docs.ErrNotFound) {
		t.Fatalf("unknown item: %v", err)
	}
}

func TestPropertyValuesTravelWithTheDocumentAndDefinitionsAreCopiedOnce(t *testing.T) {
	e := newEnv(t)
	pg := newSpine()
	s := &stores.Docs{Store: pg, Base: e.base, Dir: e.dir}
	ctx := e.as("ann-tok")
	d, _ := pg.Create(ctx, org, actor(ann), docs.CreateParams{Kind: docs.KindAsset, Title: "Press"})
	if err := s.SetProperties(ctx, org, actor(ann), d.ID, map[string]string{"criticality": "A"}); err != nil {
		t.Fatal(err)
	}
	a := e.f.All("Asset")[0]
	if a["hearth_properties"] != `{"criticality":"A"}` {
		t.Fatalf("asset properties = %v", a["hearth_properties"])
	}

	for i := 0; i < 3; i++ { // a page load each
		if err := s.EnsureAssetProperties(ctx, org); err != nil {
			t.Fatal(err)
		}
	}
	defs := e.f.All("Hearth Property Def")
	if len(defs) != 2 || e.f.CallCount("bulk_upsert") != 1 {
		t.Fatalf("defs = %v, bulk calls %d", defs, e.f.CallCount("bulk_upsert"))
	}
	for _, def := range defs {
		if def["prop_key"] == "criticality" && (def["applies_to"] != "asset" || def["options_json"] != `["A","B"]`) {
			t.Fatalf("def = %v", def)
		}
		if def["prop_key"] == "vendor-tag" && def["applies_to"] != "task,asset" && def["applies_to"] != "asset,task" {
			t.Fatalf("def = %v", def)
		}
	}
}

func TestLinksAreCopiedWithADerivedIdAndRemoved(t *testing.T) {
	e := newEnv(t)
	pg := newSpine()
	s := &stores.Docs{Store: pg, Base: e.base, Dir: e.dir}
	ctx := e.as("ann-tok")
	wo, _ := pg.Create(ctx, org, actor(ann), docs.CreateParams{Kind: docs.KindWorkOrder, Title: "PM"})
	as, _ := pg.Create(ctx, org, actor(ann), docs.CreateParams{Kind: docs.KindAsset, Title: "Press"})
	from, to := core.Ref{Type: core.EntityDocument, ID: wo.ID}, core.Ref{Type: core.EntityDocument, ID: as.ID}
	for i := 0; i < 2; i++ { // linking twice is one link
		if err := s.Link(ctx, org, actor(ann), from, to, docs.LinkConcerns); err != nil {
			t.Fatal(err)
		}
	}
	links := e.f.All("Hearth Entity Link")
	if len(links) != 1 || links[0]["from_doctype"] != "Maintenance Work Order" || links[0]["to_doctype"] != "Asset" ||
		links[0]["link_kind"] != "concerns" || links[0]["from_name"] != wo.ID && links[0]["from_name"] == "" {
		t.Fatalf("links = %v", links)
	}
	// A link to a file has no EmberOPS equivalent and is not copied.
	if err := s.Link(ctx, org, actor(ann), from, core.Ref{Type: core.EntityFile, ID: "f1"}, docs.LinkMention); err != nil {
		t.Fatal(err)
	}
	if len(e.f.All("Hearth Entity Link")) != 1 {
		t.Fatal("a file link was copied")
	}
	if err := s.Unlink(ctx, org, actor(ann), as.ID, wo.ID); err != nil {
		t.Fatal(err)
	}
	if n := len(e.f.All("Hearth Entity Link")); n != 0 {
		t.Fatalf("%d links left after unlink", n)
	}
}

// A close that took subtasks with it reaches EmberOPS for each of them, as the
// service client, or the next read would show them open and copy that back.
func TestDocsClosingATaskSendsItsClosedSubtasksToEmberOPS(t *testing.T) {
	e := newEnv(t)
	pg := newSpine()
	pg.parents = map[string]string{}
	s := &stores.Docs{Store: pg, Base: e.base, Dir: e.dir}
	ctx := e.as("ann-tok")

	parent, _ := s.Create(ctx, org, actor(ann), docs.CreateParams{Kind: docs.KindTask, Title: "Ignition"})
	kid, _ := s.Create(ctx, org, actor(ann), docs.CreateParams{Kind: docs.KindTask, Title: "Alice"})
	pg.parents[kid.ID] = parent.ID

	cctx, sink := docs.WithClosedSink(ctx)
	done := docs.StatusDone
	if _, err := s.Update(cctx, org, actor(ann), parent.ID, docs.UpdateParams{Task: &docs.TaskPatch{Status: &done}}); err != nil {
		t.Fatal(err)
	}
	if len(sink.IDs) != 1 || sink.IDs[0] != kid.ID {
		t.Fatalf("the caller's sink should name the subtask: %v", sink.IDs)
	}
	got := map[string]any{}
	for _, tk := range e.f.All("Task") {
		got[tk["hearth_id"].(string)] = tk["status"]
	}
	if got[parent.ID] != "Completed" || got[kid.ID] != "Completed" {
		t.Fatalf("EmberOPS statuses: %v", got)
	}
}

// Every status a parent is given reaches EmberOPS for its open subtasks, a
// finished one is not sent again, and a subtask's own change sends nothing for
// its parent.
func TestDocsAnyStatusOnAParentSendsItsOpenSubtasksToEmberOPS(t *testing.T) {
	for _, tc := range []struct{ to, ops string }{
		{docs.StatusCancelled, "Cancelled"}, {docs.StatusInProgress, "Working"}, {docs.StatusBlocked, "Blocked"},
	} {
		t.Run(tc.to, func(t *testing.T) {
			e := newEnv(t)
			pg := newSpine()
			pg.parents = map[string]string{}
			s := &stores.Docs{Store: pg, Base: e.base, Dir: e.dir}
			ctx := e.as("ann-tok")

			parent, _ := s.Create(ctx, org, actor(ann), docs.CreateParams{Kind: docs.KindTask, Title: "Ignition"})
			open, _ := s.Create(ctx, org, actor(ann), docs.CreateParams{Kind: docs.KindTask, Title: "Alice"})
			finished, _ := s.Create(ctx, org, actor(ann), docs.CreateParams{Kind: docs.KindTask, Title: "Dave"})
			pg.parents[open.ID], pg.parents[finished.ID] = parent.ID, parent.ID
			done := docs.StatusDone
			if _, err := s.Update(ctx, org, actor(ann), finished.ID, docs.UpdateParams{Task: &docs.TaskPatch{Status: &done}}); err != nil {
				t.Fatal(err)
			}

			cctx, sink := docs.WithClosedSink(ctx)
			to := tc.to
			if _, err := s.Update(cctx, org, actor(ann), parent.ID, docs.UpdateParams{Task: &docs.TaskPatch{Status: &to}}); err != nil {
				t.Fatal(err)
			}
			if len(sink.IDs) != 1 || sink.IDs[0] != open.ID || sink.Status != tc.to {
				t.Fatalf("the sink should name the open subtask and %s: %v %q", tc.to, sink.IDs, sink.Status)
			}
			got := map[string]any{}
			for _, tk := range e.f.All("Task") {
				got[tk["hearth_id"].(string)] = tk["status"]
			}
			if got[parent.ID] != tc.ops || got[open.ID] != tc.ops || got[finished.ID] != "Completed" {
				t.Fatalf("EmberOPS statuses: %v", got)
			}

			// A subtask's own change: its parent is not sent, so EmberOPS keeps
			// the parent's status as it was.
			back := docs.StatusTodo
			if _, err := s.Update(ctx, org, actor(ann), open.ID, docs.UpdateParams{Task: &docs.TaskPatch{Status: &back}}); err != nil {
				t.Fatal(err)
			}
			got = map[string]any{}
			for _, tk := range e.f.All("Task") {
				got[tk["hearth_id"].(string)] = tk["status"]
			}
			if got[open.ID] != "Open" || got[parent.ID] != tc.ops || got[finished.ID] != "Completed" {
				t.Fatalf("a subtask's change moved something else: %v", got)
			}
		})
	}
}

// A read made by a member of staff can come back without anyone's hearth_id (staff hold only Select on User). Copying such
// a task into the spine cleared its assignees, so tasks vanished from "assigned to me". An edit that names someone this read
// cannot identify is shown, and copied on a read that can.
func TestDocsEditNamingSomeoneUnknownIsNotCopiedIntoTheSpine(t *testing.T) {
	e := newEnv(t)
	pg := newSpine()
	s := &stores.Docs{Store: pg, Base: e.base, Dir: e.dir}
	ctx := e.as("ann-tok")
	a, _ := s.Create(ctx, org, actor(ann), docs.CreateParams{Kind: docs.KindTask, Title: "a"})
	for _, tk := range e.f.All("Task") {
		if tk["hearth_id"] == a.ID {
			tk["subject"] = "a, reworded"
			tk["hearth_primary_assignee"], tk["_assign"] = "ghost@example.com", `["ghost@example.com"]`
			tk["modified"] = "2030-01-01 00:00:00"
		}
	}
	mark := pg.marks[a.ID]
	rows, err := s.Search(ctx, org, actor(ann), docs.Query{})
	if err != nil {
		t.Fatal(err)
	}
	if len(pg.applied) != 0 || pg.marks[a.ID] != mark {
		t.Fatalf("an edit naming an unknown person was copied (it would clear the assignees): %+v", pg.applied)
	}
	if len(rows) != 1 || rows[0].Title != "a, reworded" {
		t.Fatalf("the page must still show EmberOps's state: %+v", rows)
	}
}

// Deleting a task or a document in Hearth archives it: the record stays in EmberOPS,
// marked deleted, and Unarchive clears the mark. Nothing is ever removed.
func TestDeletingATaskOrDocumentArchivesItInEmberOPS(t *testing.T) {
	e := newEnv(t)
	pg := newSpine()
	s := &stores.Docs{Store: pg, Base: e.base, Dir: e.dir}
	ctx := e.as("ann-tok")

	task, err := s.Create(ctx, org, actor(ann), docs.CreateParams{Kind: docs.KindTask, Title: "Fix belt"})
	if err != nil {
		t.Fatal(err)
	}
	doc, err := s.Create(ctx, org, actor(ann), docs.CreateParams{Kind: docs.KindDoc, Title: "Notes"})
	if err != nil {
		t.Fatal(err)
	}
	if len(e.f.All("Task")) != 1 || len(e.f.All("Hearth Document")) != 1 {
		t.Fatalf("before: tasks %d, documents %d", len(e.f.All("Task")), len(e.f.All("Hearth Document")))
	}
	for _, id := range []string{task.ID, doc.ID} {
		if err := s.Delete(ctx, org, actor(ann), id); err != nil {
			t.Fatal(err)
		}
	}
	if n := len(e.f.All("Task")); n != 1 {
		t.Errorf("%d tasks in EmberOPS after the archive, want the one record kept", n)
	}
	if n := len(e.f.All("Hearth Document")); n != 1 {
		t.Errorf("%d documents in EmberOPS after the archive, want the one record kept", n)
	}
	for _, r := range e.f.All("Task") {
		if r["hearth_deleted_at"] == nil || r["hearth_deleted_at"] == "" {
			t.Errorf("the archived task is not marked deleted: %v", r)
		}
	}
	for _, r := range e.f.All("Hearth Document") {
		if r["deleted_at"] == nil || r["deleted_at"] == "" {
			t.Errorf("the archived document is not marked deleted: %v", r)
		}
	}
	for _, id := range []string{task.ID, doc.ID} {
		if _, err := s.Unarchive(ctx, org, actor(ann), id); err != nil {
			t.Fatal(err)
		}
	}
	for _, r := range e.f.All("Task") {
		if r["hearth_deleted_at"] != nil && r["hearth_deleted_at"] != "" {
			t.Errorf("a restored task is still marked deleted: %v", r)
		}
	}
	for _, r := range e.f.All("Hearth Document") {
		if r["deleted_at"] != nil && r["deleted_at"] != "" {
			t.Errorf("a restored document is still marked deleted: %v", r)
		}
	}
}

// queue records what was asked to be sent again.
type queue struct{ ids []string }

func (q *queue) Enqueue(_ context.Context, s jobs.Spec) (int64, error) {
	q.ids = append(q.ids, s.Kind+":"+s.UniqueKey)
	return 1, nil
}

// Live 2026-12-04: marking a task done answered "could not update" because the task it sits under was
// never sent to EmberOPS. The save is Hearth's and stands; the parent is sent first and the copy lands.
func TestDocsUpdateSendsAMissingParentFirst(t *testing.T) {
	e := newEnv(t)
	pg := newSpine()
	q := &queue{}
	s := &stores.Docs{Store: pg, Base: e.base, Dir: e.dir, Retry: q}
	ctx := e.as("ann-tok")

	parent := &docs.Document{ID: "40d35c3a-073d-440c-91b2-fbdb1a112ea8", Kind: docs.KindTask, Title: "Shepherd boy dashboard", BodyFormat: "markdown", Version: 1,
		Task: &docs.TaskFields{Status: docs.StatusTodo}}
	pid := parent.ID
	child := &docs.Document{ID: "1475f28c-1ae4-48c7-966d-fd6ae2bba706", Kind: docs.KindTask, Title: "Graphics layout", BodyFormat: "markdown", Version: 1,
		ParentID: &pid, Task: &docs.TaskFields{Status: docs.StatusTodo}}
	pg.rows[parent.ID], pg.rows[child.ID] = parent, child

	done := docs.StatusDone
	if _, err := s.Update(ctx, org, actor(ann), child.ID, docs.UpdateParams{Task: &docs.TaskPatch{Status: &done}}); err != nil {
		t.Fatalf("a status change must save: %v", err)
	}
	if n := len(e.f.All("Task")); n != 2 {
		t.Fatalf("EmberOPS holds %d tasks, want the parent and the child", n)
	}
	if len(q.ids) != 0 {
		t.Fatalf("nothing should need a retry, queued %v", q.ids)
	}
}

// A copy EmberOPS cannot take at all is queued and the save still stands.
func TestDocsUpdateQueuesACopyEmberOPSRefuses(t *testing.T) {
	e := newEnv(t)
	pg := newSpine()
	q := &queue{}
	s := &stores.Docs{Store: pg, Base: e.base, Dir: e.dir, Retry: q}
	ctx := e.as("ann-tok")

	gone := "99999999-0000-0000-0000-000000000000" // a parent the spine cannot read either
	child := &docs.Document{ID: "34fbaf79-3467-4017-a4ae-9f84b234d78b", Kind: docs.KindTask, Title: "Task 10", BodyFormat: "markdown", Version: 1,
		ParentID: &gone, Task: &docs.TaskFields{Status: docs.StatusTodo}}
	pg.rows[child.ID] = child

	done := docs.StatusDone
	if _, err := s.Update(ctx, org, actor(ann), child.ID, docs.UpdateParams{Task: &docs.TaskPatch{Status: &done}}); err != nil {
		t.Fatalf("a status change must save: %v", err)
	}
	if pg.rows[child.ID].Task.Status != docs.StatusDone {
		t.Fatal("the spine did not keep the change")
	}
	if len(q.ids) != 1 || q.ids[0] != "emberops.push:"+child.ID {
		t.Fatalf("queued = %v", q.ids)
	}
}

func TestPlantRecordsAreMadeInEmberOPSAndLeaveNoHearthRow(t *testing.T) {
	e := newEnv(t)
	pg := newSpine()
	s := &stores.Docs{Store: pg, Base: e.base, Dir: e.dir}
	ctx := e.as("ann-tok")

	wo, err := s.Create(ctx, org, actor(ann), docs.CreateParams{Kind: docs.KindWorkOrder, Title: "Replace mixer seal"})
	if err != nil {
		t.Fatal(err)
	}
	asset, err := s.Create(ctx, org, actor(ann), docs.CreateParams{Kind: docs.KindAsset, Title: "Mixer 2"})
	if err != nil {
		t.Fatal(err)
	}
	if len(pg.rows) != 0 {
		t.Fatalf("a plant record landed in Hearth: %v", pg.rows)
	}
	got := e.f.All("Maintenance Work Order")
	if len(got) != 1 || got[0]["hearth_id"] != wo.ID || got[0]["title"] != "Replace mixer seal" {
		t.Fatalf("work order in EmberOPS = %v", got)
	}
	if as := e.f.All("Asset"); len(as) != 1 || as[0]["hearth_id"] != asset.ID || as[0]["asset_name"] != "Mixer 2" {
		t.Fatalf("asset in EmberOPS = %v", as)
	}
	// A rule's work order, with no kind named, is made there too.
	if _, err := s.CreateAsSystem(ctx, org, docs.RuleActor{PrincipalID: ann}, docs.CreateParams{Title: "Rule raised"}, core.Ref{Type: core.EntityDocument, ID: "src"}); err != nil {
		t.Fatal(err)
	}
	if len(e.f.All("Maintenance Work Order")) != 2 || len(pg.rows) != 0 {
		t.Fatalf("rule work order: %v rows=%v", e.f.All("Maintenance Work Order"), pg.rows)
	}
	// The same sync key lands on the same record: the id is given, so a repeat updates rather than duplicates.
	id := "11111111-1111-1111-1111-111111111111"
	for i := 0; i < 2; i++ {
		if _, err := s.Create(ctx, org, actor(ann), docs.CreateParams{Kind: docs.KindWorkOrder, Title: "Synced", PlantID: id}); err != nil {
			t.Fatal(err)
		}
	}
	if n := len(e.f.All("Maintenance Work Order")); n != 3 {
		t.Fatalf("a repeated sync made %d work orders, want 3 in all", n)
	}
	// A task still goes through the spine.
	if _, err := s.Create(ctx, org, actor(ann), docs.CreateParams{Kind: docs.KindTask, Title: "Fix belt"}); err != nil || len(pg.rows) != 1 {
		t.Fatalf("task: %v rows=%v", err, pg.rows)
	}
}

func TestAWorkOrderMadeFromATemplateIsMadeInEmberOPS(t *testing.T) {
	e := newEnv(t)
	pg := newSpine()
	s := &stores.Docs{Store: pg, Base: e.base, Dir: e.dir}
	ctx := e.as("ann-tok")
	pg.rows["tpl"] = &docs.Document{ID: "tpl", Kind: docs.KindTemplate, Title: "Quarterly service", Body: "Check the drive."}

	d, err := s.Instantiate(ctx, org, actor(ann), docs.InstantiateParams{TemplateID: "tpl", Title: "Quarterly service: Conveyor 3"})
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := pg.rows[d.ID]; ok {
		t.Fatal("the work order landed in Hearth")
	}
	got := e.f.All("Maintenance Work Order")
	if len(got) != 1 || got[0]["hearth_id"] != d.ID || got[0]["title"] != "Quarterly service: Conveyor 3" {
		t.Fatalf("work order in EmberOPS = %v", got)
	}
	if cl, _ := got[0]["hearth_checklist"].([]any); len(cl) != 1 {
		t.Fatalf("the template's checklist did not come along: %v", got[0]["hearth_checklist"])
	}
	// The same for a schedule or rule, which has no person with a checklist to read.
	if _, err := s.InstantiateAsSystem(ctx, org, docs.RuleActor{PrincipalID: ann}, docs.InstantiateParams{TemplateID: "tpl"}, core.Ref{Type: core.EntityDocument, ID: "src"}); err != nil {
		t.Fatal(err)
	}
	if len(e.f.All("Maintenance Work Order")) != 2 || len(pg.rows) != 1 {
		t.Fatalf("system work order: %v rows=%d", e.f.All("Maintenance Work Order"), len(pg.rows))
	}
}

// The editor's body is not overwritten by EmberOps' copy: a rich body is never edited in EmberOps, and a body Hearth wrote after EmberOps'
// stamp is the newer one. An EmberOps edit that is newer still wins, as TestDocsGetReadsTheBodyFromEmberOPS shows.
func TestDocsGetKeepsTheEditorsBodyWhenEmberOPSLags(t *testing.T) {
	e := newEnv(t)
	pg := newSpine()
	s := &stores.Docs{Store: pg, Base: e.base, Dir: e.dir}
	ctx := e.as("ann-tok")
	d, _ := s.Create(ctx, org, actor(ann), docs.CreateParams{Kind: docs.KindDoc, Title: "Agreement", Body: "old"})
	for _, h := range e.f.All("Hearth Document") {
		h["body"], h["modified"] = "the copy EmberOps holds", "2026-12-20 10:00:00"
	}
	pg.rows[d.ID].Body, pg.rows[d.ID].BodyFormat = `{"type":"doc","content":[]}`, docs.BodyRich
	pg.rows[d.ID].UpdatedAt = time.Date(2026, 12, 20, 11, 0, 0, 0, time.UTC)
	got, err := s.Get(ctx, org, actor(ann), d.ID)
	if err != nil || got.Body != `{"type":"doc","content":[]}` {
		t.Fatalf("a rich body was read from EmberOps: %+v %v", got, err)
	}
	pg.rows[d.ID].Body, pg.rows[d.ID].BodyFormat = "typed in Hearth", "markdown"
	if got, _ = s.Get(ctx, org, actor(ann), d.ID); got.Body != "typed in Hearth" {
		t.Fatalf("a newer Hearth body was replaced by EmberOps' older copy: %q", got.Body)
	}
	for _, h := range e.f.All("Hearth Document") {
		h["body"], h["modified"] = "edited in EmberOps later", "2026-12-20 12:00:00"
	}
	if got, _ = s.Get(ctx, org, actor(ann), d.ID); got.Body != "edited in EmberOps later" {
		t.Fatalf("a newer EmberOps edit was not read: %q", got.Body)
	}
}

// An edit made in the editor reaches EmberOps' copy: PushBody sends the body as Hearth holds it, and EmberOps down does not lose it, because the
// copy is queued and the body that is read is Hearth's.
func TestDocsPushBodyBringsEmberOPSUpToTheEditor(t *testing.T) {
	e := newEnv(t)
	pg := newSpine()
	s := &stores.Docs{Store: pg, Base: e.base, Dir: e.dir}
	ctx := e.as("ann-tok")
	d, _ := s.Create(ctx, org, actor(ann), docs.CreateParams{Kind: docs.KindDoc, Title: "Agreement", Body: "first"})
	copyOf := func() string {
		for _, h := range e.f.All("Hearth Document") {
			if h["hearth_id"] == d.ID {
				b, _ := h["body"].(string)
				return b
			}
		}
		return "(no copy)"
	}
	if copyOf() != "first" {
		t.Fatalf("the first copy: %q", copyOf())
	}
	// The editor writes without telling EmberOps: the copy lags.
	pg.rows[d.ID].Body = "typed in the editor"
	if copyOf() != "first" {
		t.Fatal("the test setup should leave EmberOps behind")
	}
	s.PushBody(ctx, org, actor(ann), d.ID)
	if copyOf() != "typed in the editor" {
		t.Fatalf("EmberOps' copy after the push: %q", copyOf())
	}
	// A sheet or a deck is not copied.
	pg.rows[d.ID].Kind = docs.KindSheet
	pg.rows[d.ID].Body = "not sent"
	s.PushBody(ctx, org, actor(ann), d.ID)
	if copyOf() != "typed in the editor" {
		t.Fatalf("a sheet's body was sent: %q", copyOf())
	}
}

// EmberOps' Hearth Document refuses a body format of "rich" (417 "Body Format cannot be rich"), which made every push of a rich document fail
// and queue for a day. The copy it gets is the document read as Markdown, and the format says so.
func TestDocsPushOfARichDocumentSendsMarkdownNotRich(t *testing.T) {
	e := newEnv(t)
	pg := newSpine()
	s := &stores.Docs{Store: pg, Base: e.base, Dir: e.dir}
	ctx := e.as("ann-tok")
	d, _ := s.Create(ctx, org, actor(ann), docs.CreateParams{Kind: docs.KindDoc, Title: "Agreement", Body: "first"})
	pg.rows[d.ID].BodyFormat = docs.BodyRich
	pg.rows[d.ID].Body = `{"type":"doc","content":[{"type":"heading","attrs":{"level":1},"content":[{"type":"text","text":"Agreement"}]},{"type":"paragraph","content":[{"type":"text","text":"I agree to the terms."}]}]}`
	s.PushBody(ctx, org, actor(ann), d.ID)
	found := false
	for _, h := range e.f.All("Hearth Document") {
		if h["hearth_id"] != d.ID {
			continue
		}
		found = true
		if f, _ := h["body_format"].(string); f == "rich" {
			t.Fatalf("EmberOps was sent a rich body format")
		}
		b, _ := h["body"].(string)
		if !strings.Contains(b, "# Agreement") || !strings.Contains(b, "I agree to the terms.") || strings.Contains(b, `"type":"doc"`) {
			t.Fatalf("EmberOps' copy is not the document as Markdown: %q", b)
		}
	}
	if !found {
		t.Fatal("no copy reached EmberOps")
	}
}

// A document that exists only in Hearth's own store (never copied to EmberOPS) is archived in Hearth and the EmberOPS side has nothing to mark:
// it used to try to create the record with the one field and fail on the missing subject, so the delete reported an error.
func TestDeletingATaskEmberOPSNeverHadArchivesWithoutCreatingIt(t *testing.T) {
	e := newEnv(t)
	pg := newSpine()
	s := &stores.Docs{Store: pg, Base: e.base, Dir: e.dir}
	ctx := e.as("ann-tok")
	task, err := pg.Create(ctx, org, actor(ann), docs.CreateParams{Kind: docs.KindTask, Title: "Training: a course"})
	if err != nil {
		t.Fatal(err)
	}
	if err := s.Delete(ctx, org, actor(ann), task.ID); err != nil {
		t.Fatalf("the delete failed for a task EmberOPS never had: %v", err)
	}
	if n := len(e.f.All("Task")); n != 0 {
		t.Errorf("%d tasks were made in EmberOPS by the archive, want none", n)
	}
}

// A Hearth Document's copy in EmberOPS is written as the Hearth service, so a person who holds no EmberOPS role can still make one; a task
// stays the person's own.
func TestAHearthDocumentIsSavedAsTheServiceAndATaskAsThePerson(t *testing.T) {
	e := newEnv(t)
	s := &stores.Docs{Store: newSpine(), Base: e.base, Dir: e.dir}
	if _, err := s.Create(e.as("ann-tok"), org, actor(ann), docs.CreateParams{Kind: docs.KindDoc, Title: "Plant notes"}); err != nil {
		t.Fatal(err)
	}
	upserted := func() string {
		for i, c := range e.f.Calls {
			if strings.Contains(c, "emberops_hearth.api.upsert") {
				return e.f.Users[i]
			}
		}
		return ""
	}
	if got := upserted(); got != "svc@example.com" {
		t.Fatalf("the Hearth Document was saved as %q, want the service", got)
	}
	e2 := newEnv(t)
	s2 := &stores.Docs{Store: newSpine(), Base: e2.base, Dir: e2.dir}
	if _, err := s2.Create(e2.as("ann-tok"), org, actor(ann), docs.CreateParams{Kind: docs.KindTask, Title: "Fix belt", Task: &docs.TaskFields{Status: docs.StatusTodo}}); err != nil {
		t.Fatal(err)
	}
	for i, c := range e2.f.Calls {
		if strings.Contains(c, "emberops_hearth.api.upsert") && e2.f.Users[i] != "ann@example.com" {
			t.Fatalf("the task was saved as %q, want the person", e2.f.Users[i])
		}
	}
}
