package tasks

// The task attributes a bulk change can set beyond the core fields: tags, a planned start date, a task type (a milestone is a type), a time
// estimate, and showing a task in more than one list. Each write needs edit on the task, the same as the single-task controls.

import (
	"context"
	"errors"
	"strings"
	"time"

	"github.com/Embernet-ai/hearth/internal/core"
)

// Types are the task types, in the order they are offered. A milestone marks a point in time, with no work of its own.
var Types = []string{"task", "milestone", "bug", "feature", "request"}

// Tag is one task tag.
type Tag struct {
	ID    string `json:"id"`
	Name  string `json:"name"`
	Color string `json:"color,omitempty"`
}

// Meta is what a task carries beyond its core fields.
type Meta struct {
	Type     string   `json:"type"`
	StartOn  *string  `json:"start_on,omitempty"`
	Estimate *int     `json:"estimate_minutes,omitempty"`
	Tags     []Tag    `json:"tags"`
	Lists    []string `json:"lists"` // ids of the other spaces it shows in
}

// Of reads the meta of many tasks in three queries.
func (s *Service) Of(ctx context.Context, orgID string, ids []string) (map[string]*Meta, error) {
	out := make(map[string]*Meta, len(ids))
	if len(ids) == 0 {
		return out, nil
	}
	rows, err := s.db.Query(ctx, `
		SELECT t.document_id::text, t.task_type, to_char(t.start_on, 'YYYY-MM-DD'), t.estimate_minutes
		  FROM task_fields t JOIN documents d ON d.id = t.document_id
		 WHERE d.org_id = $1 AND t.document_id = ANY($2::uuid[])`, orgID, ids)
	if err != nil {
		return nil, err
	}
	for rows.Next() {
		var id string
		m := &Meta{Tags: []Tag{}, Lists: []string{}}
		if err := rows.Scan(&id, &m.Type, &m.StartOn, &m.Estimate); err != nil {
			rows.Close()
			return nil, err
		}
		out[id] = m
	}
	rows.Close()
	tr, err := s.db.Query(ctx, `
		SELECT l.document_id::text, g.id::text, g.name, g.color
		  FROM task_tag_links l JOIN task_tags g ON g.id = l.tag_id
		 WHERE g.org_id = $1 AND l.document_id = ANY($2::uuid[]) ORDER BY g.name`, orgID, ids)
	if err != nil {
		return nil, err
	}
	for tr.Next() {
		var id string
		var t Tag
		if err := tr.Scan(&id, &t.ID, &t.Name, &t.Color); err != nil {
			tr.Close()
			return nil, err
		}
		if m := out[id]; m != nil {
			m.Tags = append(m.Tags, t)
		}
	}
	tr.Close()
	lr, err := s.db.Query(ctx, `SELECT document_id::text, space_id::text FROM task_extra_spaces WHERE document_id = ANY($1::uuid[])`, ids)
	if err != nil {
		return nil, err
	}
	defer lr.Close()
	for lr.Next() {
		var id, sp string
		if err := lr.Scan(&id, &sp); err != nil {
			return nil, err
		}
		if m := out[id]; m != nil {
			m.Lists = append(m.Lists, sp)
		}
	}
	return out, lr.Err()
}

// Tags is the org's live tags.
func (s *Service) Tags(ctx context.Context, orgID string) ([]Tag, error) {
	rows, err := s.db.Query(ctx, `SELECT id::text, name, color FROM task_tags WHERE org_id = $1 AND archived_at IS NULL ORDER BY lower(name)`, orgID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Tag{}
	for rows.Next() {
		var t Tag
		if err := rows.Scan(&t.ID, &t.Name, &t.Color); err != nil {
			return nil, err
		}
		out = append(out, t)
	}
	return out, rows.Err()
}

// ensureTag finds a tag by name, or makes it.
func (s *Service) ensureTag(ctx context.Context, orgID, name string) (string, error) {
	name = strings.TrimSpace(name)
	if name == "" || len(name) > 60 {
		return "", errors.New("a tag name is 1 to 60 characters")
	}
	var id string
	err := s.db.QueryRow(ctx, `
		INSERT INTO task_tags (org_id, name) VALUES ($1, $2)
		ON CONFLICT (org_id, lower(name)) WHERE archived_at IS NULL DO UPDATE SET name = task_tags.name
		RETURNING id::text`, orgID, name).Scan(&id)
	return id, err
}

func (s *Service) mayEdit(ctx context.Context, actor core.Subjects, id string) error {
	return s.az.Require(ctx, actor, core.Ref{Type: core.EntityDocument, ID: id}, core.AccessEdit)
}

func validType(t string) bool {
	for _, v := range Types {
		if v == t {
			return true
		}
	}
	return false
}

// setType, setStart and setEstimate write one field and return what it was.
func (s *Service) setType(ctx context.Context, orgID string, actor core.Subjects, id, to string) (string, error) {
	if !validType(to) {
		return "", errors.New("that is not a task type")
	}
	if err := s.mayEdit(ctx, actor, id); err != nil {
		return "", err
	}
	var was string
	err := s.db.QueryRow(ctx, `
		UPDATE task_fields t SET task_type = $3 FROM task_fields o, documents d
		 WHERE t.document_id = $1::uuid AND o.document_id = t.document_id AND d.id = t.document_id AND d.org_id = $2
		RETURNING o.task_type`, id, orgID, to).Scan(&was)
	return was, err
}

func (s *Service) setStart(ctx context.Context, orgID string, actor core.Subjects, id string, to *time.Time) (*string, error) {
	if err := s.mayEdit(ctx, actor, id); err != nil {
		return nil, err
	}
	var was *string
	err := s.db.QueryRow(ctx, `
		UPDATE task_fields t SET start_on = $3 FROM task_fields o, documents d
		 WHERE t.document_id = $1::uuid AND o.document_id = t.document_id AND d.id = t.document_id AND d.org_id = $2
		RETURNING to_char(o.start_on, 'YYYY-MM-DD')`, id, orgID, to).Scan(&was)
	return was, err
}

func (s *Service) setEstimate(ctx context.Context, orgID string, actor core.Subjects, id string, to *int) (*int, error) {
	if err := s.mayEdit(ctx, actor, id); err != nil {
		return nil, err
	}
	var was *int
	err := s.db.QueryRow(ctx, `
		UPDATE task_fields t SET estimate_minutes = $3 FROM task_fields o, documents d
		 WHERE t.document_id = $1::uuid AND o.document_id = t.document_id AND d.id = t.document_id AND d.org_id = $2
		RETURNING o.estimate_minutes`, id, orgID, to).Scan(&was)
	return was, err
}

// linkTags adds tags (by id) to a task and returns the ones that were new; unlinkTags returns the ones that were there.
func (s *Service) linkTags(ctx context.Context, actor core.Subjects, id string, tagIDs []string) ([]string, error) {
	if err := s.mayEdit(ctx, actor, id); err != nil {
		return nil, err
	}
	var added []string
	for _, t := range tagIDs {
		var got string
		err := s.db.QueryRow(ctx, `INSERT INTO task_tag_links (document_id, tag_id) VALUES ($1, $2) ON CONFLICT DO NOTHING RETURNING tag_id::text`, id, t).Scan(&got)
		if err == nil {
			added = append(added, got)
		}
	}
	return added, nil
}

func (s *Service) unlinkTags(ctx context.Context, actor core.Subjects, id string, tagIDs []string) ([]string, error) {
	if err := s.mayEdit(ctx, actor, id); err != nil {
		return nil, err
	}
	var gone []string
	for _, t := range tagIDs {
		var got string
		if err := s.db.QueryRow(ctx, `DELETE FROM task_tag_links WHERE document_id = $1 AND tag_id = $2 RETURNING tag_id::text`, id, t).Scan(&got); err == nil {
			gone = append(gone, got)
		}
	}
	return gone, nil
}

// addLists shows a task in more lists (edit on the task and on each list); dropLists takes it out of them.
func (s *Service) addLists(ctx context.Context, orgID string, actor core.Subjects, id string, spaces []string) ([]string, error) {
	if err := s.mayEdit(ctx, actor, id); err != nil {
		return nil, err
	}
	var added []string
	for _, sp := range spaces {
		if err := s.az.Require(ctx, actor, core.Ref{Type: core.EntitySpace, ID: sp}, core.AccessEdit); err != nil {
			return added, err
		}
		var got string
		err := s.db.QueryRow(ctx, `
			INSERT INTO task_extra_spaces (document_id, space_id) SELECT $1, sp.id FROM spaces sp WHERE sp.id = $2 AND sp.org_id = $3
			ON CONFLICT DO NOTHING RETURNING space_id::text`, id, sp, orgID).Scan(&got)
		if err == nil {
			added = append(added, got)
		}
	}
	return added, nil
}

func (s *Service) dropLists(ctx context.Context, actor core.Subjects, id string, spaces []string) ([]string, error) {
	if err := s.mayEdit(ctx, actor, id); err != nil {
		return nil, err
	}
	var gone []string
	for _, sp := range spaces {
		var got string
		if err := s.db.QueryRow(ctx, `DELETE FROM task_extra_spaces WHERE document_id = $1 AND space_id = $2 RETURNING space_id::text`, id, sp).Scan(&got); err == nil {
			gone = append(gone, got)
		}
	}
	return gone, nil
}
