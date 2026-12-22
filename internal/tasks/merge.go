package tasks

// Merge folds a task into another: its subtasks, assignees, comments, checklist and tags move to the target and the task itself is archived,
// so nothing is lost and one undo gives every piece back.

import (
	"context"
	"errors"
	"fmt"

	"github.com/Embernet-ai/hearth/internal/core"
	"github.com/Embernet-ai/hearth/internal/docs"
)

// merged is what one merge moved, so undo can move it back.
type merged struct {
	Source       string            `json:"source"`
	Target       string            `json:"target"`
	Children     map[string]string `json:"children,omitempty"` // child id -> the parent it had (the source)
	TargetPeople []string          `json:"target_people,omitempty"`
	TargetFirst  string            `json:"target_primary,omitempty"`
	PeopleMoved  bool              `json:"people_moved,omitempty"`
	Messages     []string          `json:"messages,omitempty"`
	Checklist    []string          `json:"checklist,omitempty"`
	Tags         []string          `json:"tags,omitempty"` // tags the target did not have, now added
}

func (s *Service) merge(ctx context.Context, orgID string, actor core.Subjects, source, target string) (*merged, error) {
	if source == target {
		return nil, errors.New("a task cannot merge into itself")
	}
	if err := s.mayEdit(ctx, actor, target); err != nil {
		return nil, fmt.Errorf("the task to keep: %w", err)
	}
	if err := s.mayEdit(ctx, actor, source); err != nil {
		return nil, err
	}
	td, err := s.docs.Get(ctx, orgID, actor, target)
	if err != nil || !docs.HasTaskFields(td.Kind) {
		return nil, errors.New("the task to keep is not a task you can see")
	}
	m := &merged{Source: source, Target: target, Children: map[string]string{}}
	if kids, err := s.docs.Children(ctx, orgID, actor, source); err == nil {
		for _, c := range kids {
			if c.ID == target {
				continue
			}
			if err := s.docs.SetParent(ctx, orgID, actor, c.ID, target); err == nil {
				m.Children[c.ID] = source
			}
		}
	}
	if src, prim, err := s.docs.AssignedTo(ctx, source); err == nil && len(src) > 0 {
		tp, tprim, _ := s.docs.AssignedTo(ctx, target)
		if err := s.docs.Assign(ctx, orgID, actor, target, uniq(append(append([]string{}, tp...), src...)), firstOf(tprim, prim)); err == nil {
			m.TargetPeople, m.TargetFirst, m.PeopleMoved = tp, tprim, true
		}
	}
	m.Messages = s.moveIDs(ctx, `UPDATE messages SET entity_id = $2 WHERE entity_type = 'document' AND entity_id = $1 AND org_id = $3 RETURNING id::text`, source, target, orgID)
	m.Checklist = s.moveIDs(ctx, `UPDATE checklist_items SET document_id = $2 WHERE document_id = $1 AND $3::uuid IS NOT NULL RETURNING id::text`, source, target, orgID)
	m.Tags = s.moveIDs(ctx, `INSERT INTO task_tag_links (document_id, tag_id) SELECT $2, tag_id FROM task_tag_links WHERE document_id = $1 AND $3::uuid IS NOT NULL ON CONFLICT DO NOTHING RETURNING tag_id::text`, source, target, orgID)
	if err := s.docs.Delete(ctx, orgID, actor, source); err != nil {
		s.unmerge(ctx, orgID, actor, m)
		return nil, err
	}
	return m, nil
}

func (s *Service) moveIDs(ctx context.Context, q, a, b, org string) []string {
	rows, err := s.db.Query(ctx, q, a, b, org)
	if err != nil {
		return nil
	}
	defer rows.Close()
	var out []string
	for rows.Next() {
		var id string
		if rows.Scan(&id) == nil {
			out = append(out, id)
		}
	}
	return out
}

// unmerge puts a merge back: the source returns from the archive and everything moves home.
func (s *Service) unmerge(ctx context.Context, orgID string, actor core.Subjects, m *merged) []string {
	var failed []string
	_, _ = s.docs.Unarchive(ctx, orgID, actor, m.Source)
	for c := range m.Children {
		if err := s.docs.SetParent(ctx, orgID, actor, c, m.Source); err != nil {
			failed = append(failed, "subtask")
		}
	}
	if m.PeopleMoved {
		if err := s.docs.Assign(ctx, orgID, actor, m.Target, m.TargetPeople, m.TargetFirst); err != nil {
			failed = append(failed, "assignees")
		}
	}
	for _, id := range m.Messages {
		_, _ = s.db.Exec(ctx, `UPDATE messages SET entity_id = $2 WHERE id = $1 AND entity_type = 'document'`, id, m.Source)
	}
	for _, id := range m.Checklist {
		_, _ = s.db.Exec(ctx, `UPDATE checklist_items SET document_id = $2 WHERE id = $1`, id, m.Source)
	}
	for _, t := range m.Tags {
		_, _ = s.db.Exec(ctx, `DELETE FROM task_tag_links WHERE document_id = $1 AND tag_id = $2`, m.Target, t)
	}
	return failed
}

func firstOf(a, b string) string {
	if a != "" {
		return a
	}
	return b
}

// CopyOptions are what a duplicate takes along besides the task itself.
type CopyOptions struct {
	Subtasks    bool `json:"subtasks,omitempty"`
	Comments    bool `json:"comments,omitempty"`
	Attachments bool `json:"attachments,omitempty"`
}

// duplicateWith copies a task and, when asked, its subtasks, comments and attachments. It returns every document it made, the copy first.
func (s *Service) duplicateWith(ctx context.Context, orgID string, actor core.Subjects, d *docs.Document, o CopyOptions) ([]string, error) {
	cp, err := s.duplicate(ctx, orgID, actor, d)
	if err != nil {
		return nil, err
	}
	made := []string{cp.ID}
	// The type, planned start, estimate and tags come along; the copy is the same task.
	_, _ = s.db.Exec(ctx, `UPDATE task_fields c SET task_type = o.task_type, start_on = o.start_on, estimate_minutes = o.estimate_minutes
		FROM task_fields o WHERE o.document_id = $1 AND c.document_id = $2`, d.ID, cp.ID)
	_, _ = s.db.Exec(ctx, `INSERT INTO task_tag_links (document_id, tag_id) SELECT $2, tag_id FROM task_tag_links WHERE document_id = $1 ON CONFLICT DO NOTHING`, d.ID, cp.ID)
	if o.Comments {
		_, _ = s.db.Exec(ctx, `
			INSERT INTO messages (id, org_id, entity_type, entity_id, author_id, body, created_at)
			SELECT gen_random_uuid(), org_id, 'document', $2, author_id, body, created_at
			  FROM messages WHERE entity_type = 'document' AND entity_id = $1 AND org_id = $3 AND deleted_at IS NULL AND parent_id IS NULL`, d.ID, cp.ID, orgID)
	}
	if o.Attachments {
		if as, err := s.docs.Attachments(ctx, orgID, actor, d.ID); err == nil {
			for _, a := range as {
				_ = s.docs.Attach(ctx, orgID, actor, cp.ID, a.FileID)
			}
		}
	}
	if o.Subtasks {
		s.copyKids(ctx, orgID, actor, d.ID, cp.ID, o, &made, 0)
	}
	return made, nil
}

func (s *Service) copyKids(ctx context.Context, orgID string, actor core.Subjects, from, to string, o CopyOptions, made *[]string, depth int) {
	if depth > 6 {
		return
	}
	kids, err := s.docs.Children(ctx, orgID, actor, from)
	if err != nil {
		return
	}
	for _, k := range kids {
		p := docs.CreateParams{Kind: k.Kind, Title: k.Title, Body: k.Body, BodyFormat: k.BodyFormat, SpaceID: k.SpaceID, ParentID: &to}
		if k.Task != nil {
			p.Task = &docs.TaskFields{Status: k.Task.Status, Priority: k.Task.Priority, DueAt: k.Task.DueAt}
		}
		nk, err := s.docs.Create(ctx, orgID, actor, p)
		if err != nil {
			continue
		}
		*made = append(*made, nk.ID)
		s.copyKids(ctx, orgID, actor, k.ID, nk.ID, o, made, depth+1)
	}
}
