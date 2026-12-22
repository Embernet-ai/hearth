// Package tasks changes many tasks at once, the way the bulk bar of a task list does.
//
// Nothing here is a second way to write a task. Every change goes through the same service call the single-task page uses, as the
// person asking, so a task they may not edit is skipped with the reason and nothing is forced. Each applied change is written to the
// audit log against its own task (it shows in that task's history), and the whole batch is kept with what every task was before, so one
// undo puts them all back.
package tasks

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/Embernet-ai/hearth/internal/audit"
	"github.com/Embernet-ai/hearth/internal/authz"
	"github.com/Embernet-ai/hearth/internal/core"
	"github.com/Embernet-ai/hearth/internal/docs"
	"github.com/Embernet-ai/hearth/internal/notify"
	"github.com/Embernet-ai/hearth/internal/plant"
)

// MaxTasks is the most one change takes, so a runaway select cannot hold a request open.
const MaxTasks = 500

// Mover files a document in a space. plant.Store has it.
type Mover interface {
	MoveDocument(ctx context.Context, orgID string, actor core.Subjects, docID string, spaceID *string) error
}

var _ Mover = plant.Store(nil)

// Service is the bulk change.
type Service struct {
	db    *pgxpool.Pool
	docs  docs.Store
	plant Mover
	inbox *notify.Service
	audit *audit.Service
	az    *authz.Service
}

// New builds it. inbox and plant may be nil: the watcher and space actions then skip every task with a reason.
func New(db *pgxpool.Pool, d docs.Store, p Mover, inbox *notify.Service, a *audit.Service, az *authz.Service) *Service {
	return &Service{db: db, docs: d, plant: p, inbox: inbox, audit: a, az: az}
}

// Op is what to do to every selected task. A field left nil or empty is left alone. Archive and Duplicate are done last.
type Op struct {
	Status          *string           `json:"status,omitempty"`
	Started         *time.Time        `json:"started,omitempty"`
	Completed       *time.Time        `json:"completed,omitempty"`
	Priority        *int16            `json:"priority,omitempty"`
	AssigneesAdd    []string          `json:"assignees_add,omitempty"`
	AssigneesRemove []string          `json:"assignees_remove,omitempty"`
	Due             *string           `json:"due,omitempty"`        // YYYY-MM-DD, or "" to clear
	Parent          *string           `json:"parent,omitempty"`     // a task id to make each one a subtask of, or "" to take them out
	Space           *string           `json:"space,omitempty"`      // a space id, or "" for none
	Properties      map[string]string `json:"properties,omitempty"` // custom field def id -> value, "" clears
	WatchersAdd     []string          `json:"watchers_add,omitempty"`
	WatchersRemove  []string          `json:"watchers_remove,omitempty"`
	BlockedBy       *string           `json:"blocked_by,omitempty"` // a task id that blocks each selected task
	Duplicate       bool              `json:"duplicate,omitempty"`
	Copy            CopyOptions       `json:"copy,omitempty"`
	Type            *string           `json:"type,omitempty"`             // task, milestone, bug, feature or request
	StartOn         *string           `json:"start_on,omitempty"`         // YYYY-MM-DD, or "" to clear
	Estimate        *int              `json:"estimate_minutes,omitempty"` // minutes; 0 clears
	TagsAdd         []string          `json:"tags_add,omitempty"`         // tag names; a new name makes the tag
	TagsRemove      []string          `json:"tags_remove,omitempty"`      // tag names
	ListsAdd        []string          `json:"lists_add,omitempty"`        // space ids to also show the task in
	ListsRemove     []string          `json:"lists_remove,omitempty"`
	MergeInto       *string           `json:"merge_into,omitempty"` // the task to keep; every other selected task is folded into it
	Archive         bool              `json:"archive,omitempty"`
}

// Skip is one thing that was not done and why.
type Skip struct {
	ID     string `json:"id"`
	Title  string `json:"title,omitempty"`
	Field  string `json:"field,omitempty"`
	Reason string `json:"reason"`
}

// Result is what a bulk change did.
type Result struct {
	Batch   string   `json:"batch,omitempty"`
	Applied int      `json:"applied"`
	Skipped []Skip   `json:"skipped"`
	Created []string `json:"created,omitempty"`
}

// snap is what one task was before the change, only for the fields the change touched.
type snap struct {
	ID         string            `json:"id"`
	Status     *string           `json:"status,omitempty"`
	Started    *time.Time        `json:"started,omitempty"`
	Completed  *time.Time        `json:"completed,omitempty"`
	Children   map[string]string `json:"children,omitempty"` // subtasks a status change moved, and what each was
	Priority   *int16            `json:"priority,omitempty"`
	Assignees  *[]string         `json:"assignees,omitempty"`
	Primary    string            `json:"primary,omitempty"`
	Due        **string          `json:"due,omitempty"`
	Parent     **string          `json:"parent,omitempty"`
	Space      **string          `json:"space,omitempty"`
	Props      map[string]string `json:"props,omitempty"`
	Watching   map[string]bool   `json:"watching,omitempty"`
	BlockedBy  *string           `json:"blocked_by,omitempty"`
	Archived   bool              `json:"archived,omitempty"`
	CopyOf     string            `json:"copy_of,omitempty"`
	TypeWas    *string           `json:"type_was,omitempty"`
	StartSet   bool              `json:"start_set,omitempty"`
	StartWas   *string           `json:"start_was,omitempty"`
	EstSet     bool              `json:"est_set,omitempty"`
	EstWas     *int              `json:"est_was,omitempty"`
	TagsAdded  []string          `json:"tags_added,omitempty"`
	TagsGone   []string          `json:"tags_gone,omitempty"`
	ListsAdded []string          `json:"lists_added,omitempty"`
	ListsGone  []string          `json:"lists_gone,omitempty"`
	Merge      *merged           `json:"merge,omitempty"` // set on a duplicate: undo archives it
}

func reasonOf(err error) string {
	switch {
	case errors.Is(err, docs.ErrNotFound):
		return "you cannot see it"
	case errors.Is(err, docs.ErrNotAllowed):
		return "only its creator, a manager of its department or an admin can do that"
	case errors.Is(err, docs.ErrConflict):
		return "someone changed it at the same moment"
	case errors.Is(err, pgx.ErrNoRows):
		return "it is not a task"
	case errors.Is(err, docs.ErrLocked):
		return "it is locked for signatures"
	default:
		return "you cannot edit it"
	}
}

func dayOf(t *time.Time) *string {
	if t == nil {
		return nil
	}
	v := t.Format("2006-01-02")
	return &v
}

// Apply runs op over ids as the actor.
func (s *Service) Apply(ctx context.Context, orgID string, actor core.Subjects, ids []string, op Op) (*Result, error) {
	ids = uniq(ids)
	if len(ids) == 0 {
		return nil, errors.New("select at least one task")
	}
	if len(ids) > MaxTasks {
		return nil, fmt.Errorf("select %d tasks or fewer at a time", MaxTasks)
	}
	var due *time.Time
	clearDue := false
	if op.Due != nil {
		if v := strings.TrimSpace(*op.Due); v == "" {
			clearDue = true
		} else if t, err := time.Parse("2006-01-02", v); err == nil {
			due = &t
		} else {
			return nil, errors.New("the due date is not a date")
		}
	}
	var startOn *time.Time
	startSet := op.StartOn != nil
	if startSet {
		if v := strings.TrimSpace(*op.StartOn); v != "" {
			t, err := time.Parse("2006-01-02", v)
			if err != nil {
				return nil, errors.New("the start date is not a date")
			}
			startOn = &t
		}
	}
	if op.Type != nil && !validType(*op.Type) {
		return nil, errors.New("that is not a task type")
	}
	var addTags, dropTags []string
	for _, n := range op.TagsAdd {
		tid, err := s.ensureTag(ctx, orgID, n)
		if err != nil {
			return nil, err
		}
		addTags = append(addTags, tid)
	}
	for _, n := range op.TagsRemove {
		var tid string
		if err := s.db.QueryRow(ctx, `SELECT id::text FROM task_tags WHERE org_id = $1 AND lower(name) = lower($2) AND archived_at IS NULL`, orgID, strings.TrimSpace(n)).Scan(&tid); err == nil {
			dropTags = append(dropTags, tid)
		}
	}
	res := &Result{Skipped: []Skip{}}
	var snaps []snap
	var defs map[string]string // def key -> def id, loaded when custom fields are set
	if len(op.Properties) > 0 {
		ds, err := s.docs.PropertyDefsFor(ctx, orgID, docs.KindTask)
		if err != nil {
			return nil, err
		}
		defs = map[string]string{}
		for _, d := range ds {
			defs[d.ID] = d.Key
		}
	}
	principal := actor.Principal()

	for _, id := range ids {
		d, err := s.docs.Get(ctx, orgID, actor, id)
		if err != nil {
			res.Skipped = append(res.Skipped, Skip{ID: id, Reason: reasonOf(err)})
			continue
		}
		if !docs.HasTaskFields(d.Kind) {
			res.Skipped = append(res.Skipped, Skip{ID: id, Title: d.Title, Reason: "it is not a task"})
			continue
		}
		sn := snap{ID: id}
		changed := false
		skip := func(field string, err error) {
			res.Skipped = append(res.Skipped, Skip{ID: id, Title: d.Title, Field: field, Reason: reasonOf(err)})
		}
		note := func(field string, before, after any) {
			changed = true
			if s.audit != nil {
				_ = s.audit.Access(ctx, audit.Entry{OrgID: orgID, ActorID: principal, Action: "task.bulk." + field,
					EntityType: string(core.EntityDocument), EntityID: id, Before: before, After: after})
			}
		}

		// Status, priority and due are one Update, the same call the row's own controls make.
		if op.Status != nil || op.Priority != nil || due != nil || clearDue {
			patch := &docs.TaskPatch{Status: op.Status, Priority: op.Priority, DueAt: due, ClearDue: clearDue}
			var kids map[string]string
			if op.Status != nil {
				kids = map[string]string{}
				if cs, err := s.docs.Children(ctx, orgID, actor, id); err == nil {
					for _, c := range cs {
						if c.Task != nil {
							kids[c.ID] = c.Task.Status
						}
					}
				}
			}
			cctx, closed := docs.WithClosedSink(ctx)
			if _, err := s.docs.Update(cctx, orgID, actor, id, docs.UpdateParams{Task: patch}); err != nil {
				skip("status, priority or due date", err)
			} else {
				if op.Status != nil {
					st := d.Task.Status
					sn.Status = &st
					sn.Started, sn.Completed = d.Task.StartedAt, d.Task.CompletedAt
					sn.Children = map[string]string{}
					for _, cid := range closed.IDs {
						if was, ok := kids[cid]; ok {
							sn.Children[cid] = was
						}
					}
					note("status", map[string]any{"status": st}, map[string]any{"status": *op.Status})
				}
				if op.Priority != nil {
					p := d.Task.Priority
					sn.Priority = &p
					note("priority", map[string]any{"priority": p}, map[string]any{"priority": *op.Priority})
				}
				if due != nil || clearDue {
					prev := dayOf(d.Task.DueAt)
					sn.Due = &prev
					note("due", map[string]any{"due": prev}, map[string]any{"due": op.Due})
				}
			}
		}

		if len(op.AssigneesAdd) > 0 || len(op.AssigneesRemove) > 0 {
			cur, primary, err := s.docs.AssignedTo(ctx, id)
			if err == nil {
				next := without(uniq(append(append([]string{}, cur...), op.AssigneesAdd...)), op.AssigneesRemove)
				keep := primary
				if err = s.docs.Assign(ctx, orgID, actor, id, next, keep); err == nil {
					sn.Assignees = &cur
					sn.Primary = primary
					note("assignees", map[string]any{"assignees": cur}, map[string]any{"assignees": next})
				}
			}
			if err != nil {
				skip("assignees", err)
			}
		}

		if op.Parent != nil {
			prev := d.ParentID
			if err := s.docs.SetParent(ctx, orgID, actor, id, *op.Parent); err != nil {
				skip("subtask of", err)
			} else {
				sn.Parent = &prev
				note("parent", map[string]any{"parent": prev}, map[string]any{"parent": *op.Parent})
			}
		}

		if op.Space != nil {
			if s.plant == nil {
				skip("space", errors.New("no spaces"))
			} else {
				var to *string
				if *op.Space != "" {
					v := *op.Space
					to = &v
				}
				prev := d.SpaceID
				if err := s.plant.MoveDocument(ctx, orgID, actor, id, to); err != nil {
					skip("space", err)
				} else {
					sn.Space = &prev
					note("space", map[string]any{"space": prev}, map[string]any{"space": to})
				}
			}
		}

		if len(op.Properties) > 0 {
			vals, _ := s.docs.PropertyValuesFor(ctx, orgID, []string{id})
			now := vals[id]
			prev := map[string]string{}
			for defID := range op.Properties {
				prev[defID] = now[defs[defID]]
			}
			if err := s.docs.SetProperties(ctx, orgID, actor, id, op.Properties); err != nil {
				skip("custom fields", err)
			} else {
				sn.Props = prev
				note("fields", prev, op.Properties)
			}
		}

		if len(op.WatchersAdd) > 0 || len(op.WatchersRemove) > 0 {
			if s.inbox == nil {
				skip("watchers", errors.New("no inbox"))
			} else {
				ref := core.Ref{Type: core.EntityDocument, ID: id}
				was := map[string]bool{}
				var firstErr error
				for _, p := range uniq(append(append([]string{}, op.WatchersAdd...), op.WatchersRemove...)) {
					was[p], _ = s.inbox.IsWatching(ctx, p, ref)
				}
				for _, p := range op.WatchersAdd {
					if err := s.inbox.Watch(ctx, p, ref, notify.WatchManual); err != nil && firstErr == nil {
						firstErr = err
					}
				}
				for _, p := range op.WatchersRemove {
					if err := s.inbox.Unwatch(ctx, p, ref); err != nil && firstErr == nil {
						firstErr = err
					}
				}
				if firstErr != nil {
					skip("watchers", firstErr)
				} else {
					sn.Watching = was
					note("watchers", was, map[string]any{"add": op.WatchersAdd, "remove": op.WatchersRemove})
				}
			}
		}

		if op.BlockedBy != nil && *op.BlockedBy != "" && *op.BlockedBy != id {
			from := core.Ref{Type: core.EntityDocument, ID: *op.BlockedBy}
			if err := s.docs.Link(ctx, orgID, actor, from, core.Ref{Type: core.EntityDocument, ID: id}, docs.LinkBlocks); err != nil {
				skip("dependency", err)
			} else {
				b := *op.BlockedBy
				sn.BlockedBy = &b
				note("dependency", nil, map[string]any{"blocked_by": b})
			}
		}

		if op.Type != nil {
			if was, err := s.setType(ctx, orgID, actor, id, *op.Type); err != nil {
				skip("type", err)
			} else {
				sn.TypeWas = &was
				note("type", map[string]any{"type": was}, map[string]any{"type": *op.Type})
			}
		}
		if startSet {
			if was, err := s.setStart(ctx, orgID, actor, id, startOn); err != nil {
				skip("start date", err)
			} else {
				sn.StartSet, sn.StartWas = true, was
				note("start", map[string]any{"start": was}, map[string]any{"start": op.StartOn})
			}
		}
		if op.Estimate != nil {
			var to *int
			if *op.Estimate > 0 {
				to = op.Estimate
			}
			if was, err := s.setEstimate(ctx, orgID, actor, id, to); err != nil {
				skip("time estimate", err)
			} else {
				sn.EstSet, sn.EstWas = true, was
				note("estimate", map[string]any{"minutes": was}, map[string]any{"minutes": to})
			}
		}
		if len(addTags) > 0 || len(dropTags) > 0 {
			a, err1 := s.linkTags(ctx, actor, id, addTags)
			g, err2 := s.unlinkTags(ctx, actor, id, dropTags)
			if err1 != nil || err2 != nil {
				skip("tags", errors.Join(err1, err2))
			}
			if len(a)+len(g) > 0 {
				sn.TagsAdded, sn.TagsGone = a, g
				note("tags", map[string]any{"removed": g}, map[string]any{"added": a})
			}
		}
		if len(op.ListsAdd) > 0 || len(op.ListsRemove) > 0 {
			a, err1 := s.addLists(ctx, orgID, actor, id, op.ListsAdd)
			g, err2 := s.dropLists(ctx, actor, id, op.ListsRemove)
			if err1 != nil || err2 != nil {
				skip("lists", errors.Join(err1, err2))
			}
			if len(a)+len(g) > 0 {
				sn.ListsAdded, sn.ListsGone = a, g
				note("lists", map[string]any{"removed": g}, map[string]any{"added": a})
			}
		}
		if op.MergeInto != nil && *op.MergeInto != "" && *op.MergeInto != id {
			if m, err := s.merge(ctx, orgID, actor, id, *op.MergeInto); err != nil {
				skip("merge", err)
			} else {
				sn.Merge = m
				note("merge", nil, map[string]any{"into": *op.MergeInto})
				if s.audit != nil {
					_ = s.audit.Access(ctx, audit.Entry{OrgID: orgID, ActorID: principal, Action: "task.bulk.merge",
						EntityType: string(core.EntityDocument), EntityID: *op.MergeInto, After: map[string]any{"merged": id}})
				}
			}
		}

		if op.Duplicate {
			made, err := s.duplicateWith(ctx, orgID, actor, d, op.Copy)
			if err != nil {
				skip("duplicate", err)
			} else {
				res.Created = append(res.Created, made[0])
				for _, mid := range made {
					snaps = append(snaps, snap{ID: mid, CopyOf: id})
				}
				note("duplicate", nil, map[string]any{"copy": made[0]})
			}
		}

		if op.Archive {
			if err := s.docs.Delete(ctx, orgID, actor, id); err != nil {
				if errors.Is(err, authz.ErrDenied) {
					res.Skipped = append(res.Skipped, Skip{ID: id, Title: d.Title, Field: "archive", Reason: "only an admin of the task can archive it"})
				} else {
					skip("archive", err)
				}
			} else {
				sn.Archived = true
				changed = true // Delete writes its own audit row
			}
		}

		if changed {
			res.Applied++
			snaps = append(snaps, sn)
		}
	}

	if len(snaps) > 0 {
		raw, err := json.Marshal(snaps)
		if err != nil {
			return res, err
		}
		if err := s.db.QueryRow(ctx, `INSERT INTO task_bulk_batches (org_id, actor_id, summary, snapshot) VALUES ($1, $2, $3, $4) RETURNING id::text`,
			orgID, principal, describe(op), raw).Scan(&res.Batch); err != nil {
			return res, fmt.Errorf("tasks: keep the batch: %w", err)
		}
	}
	return res, nil
}

func (s *Service) duplicate(ctx context.Context, orgID string, actor core.Subjects, d *docs.Document) (*docs.Document, error) {
	p := docs.CreateParams{Kind: d.Kind, Title: d.Title, Body: d.Body, BodyFormat: d.BodyFormat, SpaceID: d.SpaceID}
	if d.ParentID != nil {
		p.ParentID = d.ParentID
	}
	if d.Task != nil {
		p.Task = &docs.TaskFields{Status: d.Task.Status, Priority: d.Task.Priority, DueAt: d.Task.DueAt}
	}
	return s.docs.Create(ctx, orgID, actor, p)
}

// Undo puts every task in a batch back the way it was, as the person who made the change, once.
func (s *Service) Undo(ctx context.Context, orgID string, actor core.Subjects, batch string) (*Result, error) {
	principal := actor.Principal()
	var raw []byte
	err := s.db.QueryRow(ctx, `
		UPDATE task_bulk_batches SET undone_at = now()
		 WHERE id::text = $1 AND org_id = $2 AND actor_id::text = $3 AND undone_at IS NULL
		RETURNING snapshot`, batch, orgID, principal).Scan(&raw)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, errors.New("that change was already undone, or is not yours")
	}
	if err != nil {
		return nil, err
	}
	var snaps []snap
	if err := json.Unmarshal(raw, &snaps); err != nil {
		return nil, err
	}
	res := &Result{Skipped: []Skip{}}
	for _, sn := range snaps {
		ok := true
		fail := func(field string, err error) {
			ok = false
			res.Skipped = append(res.Skipped, Skip{ID: sn.ID, Field: field, Reason: reasonOf(err)})
		}
		note := func(field string) {
			if s.audit != nil {
				_ = s.audit.Access(ctx, audit.Entry{OrgID: orgID, ActorID: principal, Action: "task.bulk.undo",
					EntityType: string(core.EntityDocument), EntityID: sn.ID, After: map[string]any{"field": field, "batch": batch}})
			}
		}
		if sn.CopyOf != "" {
			if err := s.docs.Delete(ctx, orgID, actor, sn.ID); err != nil {
				fail("duplicate", err)
			} else {
				note("duplicate")
			}
			if ok {
				res.Applied++
			}
			continue
		}
		if sn.Merge != nil {
			if f := s.unmerge(ctx, orgID, actor, sn.Merge); len(f) > 0 {
				fail("merge", errors.New("part of it"))
			} else {
				note("merge")
			}
			if ok {
				res.Applied++
			}
			continue
		}
		if sn.TypeWas != nil {
			if _, err := s.setType(ctx, orgID, actor, sn.ID, *sn.TypeWas); err != nil {
				fail("type", err)
			} else {
				note("type")
			}
		}
		if sn.StartSet {
			var to *time.Time
			if sn.StartWas != nil {
				if t, err := time.Parse("2006-01-02", *sn.StartWas); err == nil {
					to = &t
				}
			}
			if _, err := s.setStart(ctx, orgID, actor, sn.ID, to); err != nil {
				fail("start date", err)
			} else {
				note("start date")
			}
		}
		if sn.EstSet {
			if _, err := s.setEstimate(ctx, orgID, actor, sn.ID, sn.EstWas); err != nil {
				fail("time estimate", err)
			} else {
				note("time estimate")
			}
		}
		if len(sn.TagsAdded)+len(sn.TagsGone) > 0 {
			_, e1 := s.unlinkTags(ctx, actor, sn.ID, sn.TagsAdded)
			_, e2 := s.linkTags(ctx, actor, sn.ID, sn.TagsGone)
			if e1 != nil || e2 != nil {
				fail("tags", errors.Join(e1, e2))
			} else {
				note("tags")
			}
		}
		if len(sn.ListsAdded)+len(sn.ListsGone) > 0 {
			_, e1 := s.dropLists(ctx, actor, sn.ID, sn.ListsAdded)
			_, e2 := s.addLists(ctx, orgID, actor, sn.ID, sn.ListsGone)
			if e1 != nil || e2 != nil {
				fail("lists", errors.Join(e1, e2))
			} else {
				note("lists")
			}
		}
		if sn.Archived {
			if _, err := s.docs.Unarchive(ctx, orgID, actor, sn.ID); err != nil {
				fail("archive", err)
			} else {
				note("archive")
			}
		}
		if sn.Status != nil || sn.Priority != nil || sn.Due != nil {
			patch := &docs.TaskPatch{Status: sn.Status, Priority: sn.Priority}
			if sn.Due != nil {
				if *sn.Due == nil {
					patch.ClearDue = true
				} else if t, err := time.Parse("2006-01-02", **sn.Due); err == nil {
					patch.DueAt = &t
				}
			}
			if sn.Status != nil {
				// The start and the finish go back too, so a task reopened from done is not left with a finish time from the change.
				patch.StartedAt, patch.CompletedAt = sn.Started, sn.Completed
				patch.ClearStarted = sn.Started == nil
				patch.KeepSubtasks = true // the subtasks are put back one by one below
			}
			if _, err := s.docs.Update(ctx, orgID, actor, sn.ID, docs.UpdateParams{Task: patch}); err != nil {
				fail("status, priority or due date", err)
			} else {
				note("status, priority or due date")
				for cid, was := range sn.Children {
					w := was
					if _, err := s.docs.Update(ctx, orgID, actor, cid, docs.UpdateParams{Task: &docs.TaskPatch{Status: &w, KeepSubtasks: true}}); err != nil {
						fail("subtask status", err)
					}
				}
			}
		}
		if sn.Assignees != nil {
			if err := s.docs.Assign(ctx, orgID, actor, sn.ID, *sn.Assignees, sn.Primary); err != nil {
				fail("assignees", err)
			} else {
				note("assignees")
			}
		}
		if sn.Parent != nil {
			to := ""
			if *sn.Parent != nil {
				to = **sn.Parent
			}
			if err := s.docs.SetParent(ctx, orgID, actor, sn.ID, to); err != nil {
				fail("subtask of", err)
			} else {
				note("subtask of")
			}
		}
		if sn.Space != nil && s.plant != nil {
			if err := s.plant.MoveDocument(ctx, orgID, actor, sn.ID, *sn.Space); err != nil {
				fail("space", err)
			} else {
				note("space")
			}
		}
		if len(sn.Props) > 0 {
			if err := s.docs.SetProperties(ctx, orgID, actor, sn.ID, sn.Props); err != nil {
				fail("custom fields", err)
			} else {
				note("custom fields")
			}
		}
		if len(sn.Watching) > 0 && s.inbox != nil {
			ref := core.Ref{Type: core.EntityDocument, ID: sn.ID}
			for p, was := range sn.Watching {
				var err error
				if was {
					err = s.inbox.Watch(ctx, p, ref, notify.WatchManual)
				} else {
					err = s.inbox.Unwatch(ctx, p, ref)
				}
				if err != nil {
					fail("watchers", err)
				}
			}
			note("watchers")
		}
		if sn.BlockedBy != nil {
			from := core.Ref{Type: core.EntityDocument, ID: *sn.BlockedBy}
			if err := s.docs.UnlinkRefs(ctx, orgID, actor, from, core.Ref{Type: core.EntityDocument, ID: sn.ID}, docs.LinkBlocks); err != nil {
				fail("dependency", err)
			} else {
				note("dependency")
			}
		}
		if ok {
			res.Applied++
		}
	}
	return res, nil
}

func describe(op Op) string {
	var parts []string
	add := func(c bool, v string) {
		if c {
			parts = append(parts, v)
		}
	}
	add(op.Status != nil, "status")
	add(op.Priority != nil, "priority")
	add(len(op.AssigneesAdd)+len(op.AssigneesRemove) > 0, "assignees")
	add(op.Due != nil, "due date")
	add(op.Parent != nil, "subtask of")
	add(op.Space != nil, "space")
	add(len(op.Properties) > 0, "custom fields")
	add(len(op.WatchersAdd)+len(op.WatchersRemove) > 0, "watchers")
	add(op.BlockedBy != nil, "dependency")
	add(op.Duplicate, "duplicate")
	add(op.Type != nil, "type")
	add(op.StartOn != nil, "start date")
	add(op.Estimate != nil, "time estimate")
	add(len(op.TagsAdd)+len(op.TagsRemove) > 0, "tags")
	add(len(op.ListsAdd)+len(op.ListsRemove) > 0, "lists")
	add(op.MergeInto != nil, "merge")
	add(op.Archive, "archive")
	return strings.Join(parts, ", ")
}

func uniq(in []string) []string {
	seen := map[string]bool{}
	var out []string
	for _, v := range in {
		if v = strings.TrimSpace(v); v != "" && !seen[v] {
			seen[v] = true
			out = append(out, v)
		}
	}
	return out
}

func without(in, drop []string) []string {
	d := map[string]bool{}
	for _, v := range drop {
		d[v] = true
	}
	var out []string
	for _, v := range in {
		if !d[v] {
			out = append(out, v)
		}
	}
	return out
}
