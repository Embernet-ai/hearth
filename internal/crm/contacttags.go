package crm

// Tags on contacts, the same free labels companies have. A tag set is replaced whole (SetContactTags) or changed by name
// (TagContact), and the second is what a flow or an integration uses: it adds embernet-work-waitlist to a person without
// reading and rewriting every other tag they carry.

import (
	"context"
	"fmt"

	"github.com/Embernet-ai/hearth/internal/core"
)

// ContactTags reads a person's tags, sorted ignoring case.
func (s *Service) ContactTags(ctx context.Context, orgID string, actor core.Subjects, contactID string) ([]string, error) {
	if err := s.authz.Require(ctx, actor, core.Ref{Type: core.EntityContact, ID: contactID}, core.AccessView); err != nil {
		return nil, ErrNotFound
	}
	rows, err := s.db.Query(ctx, `SELECT g.tag FROM contact_tags g JOIN contacts c ON c.id = g.contact_id
		WHERE g.contact_id = $1::uuid AND c.org_id = $2 AND c.deleted_at IS NULL ORDER BY lower(g.tag)`, contactID, orgID)
	if err != nil {
		return nil, fmt.Errorf("crm: contact tags: %w", err)
	}
	defer rows.Close()
	out := []string{}
	for rows.Next() {
		var t string
		if err := rows.Scan(&t); err != nil {
			return nil, err
		}
		out = append(out, t)
	}
	return out, rows.Err()
}

// SetContactTags replaces a person's tags with exactly these.
func (s *Service) SetContactTags(ctx context.Context, orgID string, actor core.Subjects, contactID string, tags []string) error {
	return s.changeContactTags(ctx, orgID, actor, contactID, tags, nil, true)
}

// TagContact adds some tags and removes others by name, leaving every other tag alone. Adding a tag already there, or removing
// one that is not, is not an error.
func (s *Service) TagContact(ctx context.Context, orgID string, actor core.Subjects, contactID string, add, remove []string) error {
	return s.changeContactTags(ctx, orgID, actor, contactID, add, remove, false)
}

func (s *Service) changeContactTags(ctx context.Context, orgID string, actor core.Subjects, contactID string, add, remove []string, replace bool) error {
	if err := s.authz.Require(ctx, actor, core.Ref{Type: core.EntityContact, ID: contactID}, core.AccessEdit); err != nil {
		return err
	}
	addN, err := normaliseTags(add)
	if err != nil {
		return err
	}
	removeN, err := normaliseTags(remove)
	if err != nil {
		return err
	}
	tx, err := s.db.Begin(ctx)
	if err != nil {
		return fmt.Errorf("crm: begin: %w", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()
	var n int
	if err := tx.QueryRow(ctx, `SELECT count(*) FROM contacts WHERE id=$1::uuid AND org_id=$2 AND deleted_at IS NULL`, contactID, orgID).Scan(&n); err != nil || n == 0 {
		return ErrNotFound
	}
	if replace {
		if _, err := tx.Exec(ctx, `DELETE FROM contact_tags WHERE contact_id=$1::uuid`, contactID); err != nil {
			return fmt.Errorf("crm: clear tags: %w", err)
		}
	}
	for _, t := range removeN {
		if _, err := tx.Exec(ctx, `DELETE FROM contact_tags WHERE contact_id=$1::uuid AND lower(tag)=lower($2)`, contactID, t); err != nil {
			return fmt.Errorf("crm: remove tag: %w", err)
		}
	}
	for _, t := range addN {
		if _, err := tx.Exec(ctx, `INSERT INTO contact_tags (contact_id, tag) VALUES ($1::uuid,$2) ON CONFLICT DO NOTHING`, contactID, t); err != nil {
			return fmt.Errorf("crm: add tag: %w", err)
		}
	}
	if _, err := tx.Exec(ctx, `UPDATE contacts SET updated_at=now() WHERE id=$1::uuid`, contactID); err != nil {
		return err
	}
	return tx.Commit(ctx)
}

// ContactTagsInUse is the tags on contacts the caller can see, most used first, for a picker.
func (s *Service) ContactTagsInUse(ctx context.Context, orgID string, actor core.Subjects) ([]string, error) {
	rows, err := s.db.Query(ctx, `SELECT min(g.tag), count(*) FROM contact_tags g JOIN contacts ct ON ct.id = g.contact_id
		WHERE ct.org_id = $1 AND ct.deleted_at IS NULL AND `+visible("contact", "ct", 2)+`
		GROUP BY lower(g.tag) ORDER BY count(*) DESC, lower(g.tag) LIMIT 200`, orgID, keysOf(actor))
	if err != nil {
		return nil, fmt.Errorf("crm: contact tags in use: %w", err)
	}
	defer rows.Close()
	out := []string{}
	for rows.Next() {
		var t string
		var n int
		if err := rows.Scan(&t, &n); err != nil {
			return nil, err
		}
		out = append(out, t)
	}
	return out, rows.Err()
}
