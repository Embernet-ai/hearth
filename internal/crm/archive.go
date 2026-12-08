package crm

// Archive and restore for the CRM. Deleting any of these has always been a soft
// delete; this is the way back and the list of what is archived. Restoring takes
// the same authority as archiving it, and writes the audit row that says who.

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"

	"github.com/Embernet-ai/hearth/internal/audit"
	"github.com/Embernet-ai/hearth/internal/core"
)

// EntityActivity, EntitySite, EntityFollowup and EntityPart name the CRM rows
// that are not grant-bearing entities, for Archiver.
const (
	EntityActivity core.EntityType = "crm_activity"
	EntitySite     core.EntityType = "company_site"
	EntityFollowup core.EntityType = "crm_followup"
	EntityPart     core.EntityType = "part"
)

// ArchivedRow is one archived record.
type ArchivedRow struct {
	ID         string
	Kind       core.EntityType
	Name       string
	ParentID   string // a site's company
	ArchivedAt time.Time
}

// Archiver is the way back for everything the CRM can archive.
type Archiver interface {
	Restore(ctx context.Context, orgID string, actor core.Subjects, kind core.EntityType, id string) error
	Archived(ctx context.Context, orgID string, actor core.Subjects, kind core.EntityType, limit int) ([]ArchivedRow, error)
}

var _ Archiver = (*Service)(nil)

// archiveSpec says, per kind, which table holds it, how to name it, and what the
// archiving needed (so restoring needs the same).
type archiveSpec struct {
	table, name string
	level       core.AccessLevel
}

var archiveSpecs = map[core.EntityType]archiveSpec{
	core.EntityCompany: {"companies", "name", core.AccessAdmin},
	core.EntityContact: {"contacts", "name", core.AccessAdmin},
	core.EntityDeal:    {"deals", "name", core.AccessAdmin},
	EntityActivity:     {"crm_activities", "coalesce(nullif(title,''), kind)", core.AccessEdit},
	EntitySite:         {"company_sites", "name", core.AccessEdit},
	EntityFollowup:     {"crm_followups", "coalesce(nullif(title,''), 'follow-up')", core.AccessEdit},
	EntityPart:         {"parts", "name", core.AccessEdit},
}

// Restore un-archives one record. A record that is not archived answers
// ErrNotFound, a person who may not restore it gets the same refusal as for the
// archive, and a record whose unique name or domain has since been taken answers
// ErrDuplicate.
func (s *Service) Restore(ctx context.Context, orgID string, actor core.Subjects, kind core.EntityType, id string) error {
	spec, ok := archiveSpecs[kind]
	if !ok {
		return fmt.Errorf("%w: cannot restore a %s", ErrInvalid, kind)
	}
	if actor.Principal() == "" {
		return errors.New("crm: no acting principal")
	}
	// Who may restore is who may archive. For the kinds that hang off another
	// record, that record's grant decides.
	gate, err := s.restoreGate(ctx, orgID, kind, id)
	if err != nil {
		return err
	}
	if gate.Type != "" {
		if err := s.requireArchive(ctx, actor, gate, spec.level); err != nil {
			return err
		}
	}
	if kind == EntityActivity {
		if err := s.activityMay(ctx, orgID, actor, id); err != nil {
			return err
		}
	}

	tx, err := s.db.Begin(ctx)
	if err != nil {
		return fmt.Errorf("crm: begin: %w", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()

	var name string
	err = tx.QueryRow(ctx, fmt.Sprintf(`UPDATE %s SET deleted_at=NULL, updated_at=now()
		WHERE id=$1 AND org_id=$2 AND deleted_at IS NOT NULL RETURNING %s`, spec.table, spec.name), id, orgID).Scan(&name)
	switch {
	case errors.Is(err, pgx.ErrNoRows):
		return ErrNotFound
	case isUnique(err):
		return fmt.Errorf("%w: another record took its name or address while it was archived", ErrDuplicate)
	case err != nil:
		return fmt.Errorf("crm: restore %s: %w", kind, err)
	}
	if kind == core.EntityCompany {
		// The people who were at the company when it was archived go back to it.
		if _, err := tx.Exec(ctx, `UPDATE contacts SET company_id=archived_company_id, archived_company_id=NULL, updated_at=now()
			WHERE archived_company_id=$1 AND company_id IS NULL AND deleted_at IS NULL`, id); err != nil {
			return fmt.Errorf("crm: reattach contacts: %w", err)
		}
	}
	if err := audit.Record(ctx, tx, audit.Entry{
		OrgID: orgID, ActorID: actor.Principal(), Action: audit.ActionCRMRestore,
		EntityType: string(kind), EntityID: id, After: map[string]any{"name": name},
	}); err != nil {
		return err
	}
	return tx.Commit(ctx)
}

func isUnique(err error) bool {
	var pe *pgconn.PgError
	return errors.As(err, &pe) && pe.Code == "23505"
}

// restoreGate is the record whose grant decides, read with the archive included.
func (s *Service) restoreGate(ctx context.Context, orgID string, kind core.EntityType, id string) (core.Ref, error) {
	switch kind {
	case core.EntityCompany, core.EntityContact, core.EntityDeal:
		return core.Ref{Type: kind, ID: id}, nil
	case EntitySite:
		var cid string
		err := s.db.QueryRow(ctx, `SELECT company_id::text FROM company_sites WHERE id=$1 AND org_id=$2`, id, orgID).Scan(&cid)
		return core.Ref{Type: core.EntityCompany, ID: cid}, notFound(err)
	case EntityFollowup:
		var t, tid string
		err := s.db.QueryRow(ctx, `SELECT target_type, target_id::text FROM crm_followups WHERE id=$1 AND org_id=$2`, id, orgID).Scan(&t, &tid)
		return core.Ref{Type: core.EntityType(t), ID: tid}, notFound(err)
	case EntityActivity:
		// Checked by activityMay: the author, or edit on everything it is about.
		return core.Ref{}, nil
	case EntityPart:
		return core.Ref{}, nil
	}
	return core.Ref{}, ErrNotFound
}

// activityMay is the activity's own rule: its author, or anybody with edit on
// every record it is about.
func (s *Service) activityMay(ctx context.Context, orgID string, actor core.Subjects, id string) error {
	var author string
	if err := s.db.QueryRow(ctx, `SELECT created_by::text FROM crm_activities WHERE id=$1 AND org_id=$2`, id, orgID).Scan(&author); err != nil {
		return notFound(err)
	}
	if author == actor.Principal() {
		return nil
	}
	rows, err := s.db.Query(ctx, `SELECT target_type, target_id::text FROM crm_activity_targets WHERE activity_id=$1`, id)
	if err != nil {
		return fmt.Errorf("crm: activity targets: %w", err)
	}
	var refs []core.Ref
	for rows.Next() {
		var t, tid string
		if err := rows.Scan(&t, &tid); err != nil {
			rows.Close()
			return err
		}
		refs = append(refs, core.Ref{Type: core.EntityType(t), ID: tid})
	}
	rows.Close()
	for _, r := range refs {
		if err := s.authz.Require(ctx, actor, r, core.AccessEdit); err != nil {
			return err
		}
	}
	return nil
}

func notFound(err error) error {
	if err == nil {
		return nil
	}
	if errors.Is(err, pgx.ErrNoRows) {
		return ErrNotFound
	}
	return err
}

// Archived lists what the caller could restore of one kind, newest first.
func (s *Service) Archived(ctx context.Context, orgID string, actor core.Subjects, kind core.EntityType, limit int) ([]ArchivedRow, error) {
	spec, ok := archiveSpecs[kind]
	if !ok {
		return nil, fmt.Errorf("%w: no archive for %s", ErrInvalid, kind)
	}
	if limit <= 0 || limit > 100 {
		limit = 50
	}
	parent := "''"
	if kind == EntitySite {
		parent = "company_id::text"
	}
	rows, err := s.db.Query(ctx, fmt.Sprintf(`SELECT id::text, %s, %s, deleted_at FROM %s
		WHERE org_id=$1 AND deleted_at IS NOT NULL ORDER BY deleted_at DESC LIMIT 500`, spec.name, parent, spec.table), orgID)
	if err != nil {
		return nil, fmt.Errorf("crm: list archived %s: %w", kind, err)
	}
	var cands []ArchivedRow
	for rows.Next() {
		r := ArchivedRow{Kind: kind}
		if err := rows.Scan(&r.ID, &r.Name, &r.ParentID, &r.ArchivedAt); err != nil {
			rows.Close()
			return nil, err
		}
		cands = append(cands, r)
	}
	rows.Close()
	var out []ArchivedRow
	for _, r := range cands {
		if len(out) == limit {
			break
		}
		gate, err := s.restoreGate(ctx, orgID, kind, r.ID)
		if err != nil {
			continue
		}
		if gate.Type != "" && s.requireArchive(ctx, actor, gate, spec.level) != nil {
			continue
		}
		if kind == EntityActivity && s.activityMay(ctx, orgID, actor, r.ID) != nil {
			continue
		}
		out = append(out, r)
	}
	return out, nil
}
