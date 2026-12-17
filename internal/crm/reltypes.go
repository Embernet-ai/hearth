package crm

// Relationship types on people, and the one filter every CRM list shares.
//
// The organisation's list of types (company_types: Customer, Prospect, Vendor, Partner, Reseller or channel, Contractor and
// whatever an admin adds) is for companies and for contacts both. A person carries their own types (contact_type_links),
// and a filter on a person also matches the types of their company, so everybody at a vendor is a vendor person without
// anybody tagging them one by one. A deal or a follow-up is read the same way through the company and the person it is about.

import (
	"context"
	"fmt"
	"strings"

	"github.com/Embernet-ai/hearth/internal/core"
	"github.com/Embernet-ai/hearth/internal/jobs"
)

// typeMatch is the SQL a list adds to keep the rows of one type, or the rows with no type at all when key is "none". companyExpr
// and contactExpr are the SQL that names the row's company and person ("ct.company_id", "ct.id"); either may be "" when the list
// has no such thing. argN is the placeholder number the key was appended at, unused for "none".
func typeMatch(key string, argN int, companyExpr, contactExpr string) string {
	var parts []string
	if companyExpr != "" {
		parts = append(parts, `SELECT 1 FROM company_type_links l JOIN company_types t ON t.id = l.type_id WHERE l.company_id = `+companyExpr+`%s`)
	}
	if contactExpr != "" {
		parts = append(parts, `SELECT 1 FROM contact_type_links l JOIN company_types t ON t.id = l.type_id WHERE l.contact_id = `+contactExpr+`%s`)
	}
	if len(parts) == 0 {
		return ""
	}
	cond := ""
	if key != "none" {
		cond = fmt.Sprintf(" AND t.key = $%d", argN)
	}
	out := make([]string, 0, len(parts))
	for _, p := range parts {
		out = append(out, fmt.Sprintf("EXISTS ("+p+")", cond))
	}
	if key == "none" {
		for i := range out {
			out[i] = "NOT " + out[i]
		}
		return " AND (" + strings.Join(out, " AND ") + ")"
	}
	return " AND (" + strings.Join(out, " OR ") + ")"
}

// typeSearch is the SQL that lets a search box match a type's label ("vendor"), on the same rows typeMatch reads.
func typeSearch(argN int, companyExpr, contactExpr string) string {
	var out []string
	if companyExpr != "" {
		out = append(out, fmt.Sprintf(`EXISTS (SELECT 1 FROM company_type_links l JOIN company_types t ON t.id = l.type_id WHERE l.company_id = %s AND t.label ILIKE $%d)`, companyExpr, argN))
	}
	if contactExpr != "" {
		out = append(out, fmt.Sprintf(`EXISTS (SELECT 1 FROM contact_type_links l JOIN company_types t ON t.id = l.type_id WHERE l.contact_id = %s AND t.label ILIKE $%d)`, contactExpr, argN))
	}
	return strings.Join(out, " OR ")
}

// ContactTypes reads one person's own types, in list order.
func (s *Service) ContactTypes(ctx context.Context, orgID string, actor core.Subjects, contactID string) ([]CompanyType, error) {
	if err := s.authz.Require(ctx, actor, core.Ref{Type: core.EntityContact, ID: contactID}, core.AccessView); err != nil {
		return nil, ErrNotFound
	}
	rows, err := s.db.Query(ctx, `SELECT t.id::text, t.key, t.label, t.erp_role, t.position, t.archived
		FROM contact_type_links k JOIN company_types t ON t.id = k.type_id
		WHERE k.contact_id = $1 AND t.org_id = $2 ORDER BY t.position, t.label`, contactID, orgID)
	if err != nil {
		return nil, fmt.Errorf("crm: contact types: %w", err)
	}
	defer rows.Close()
	out := []CompanyType{}
	for rows.Next() {
		var t CompanyType
		if err := rows.Scan(&t.ID, &t.Key, &t.Label, &t.ERPRole, &t.Position, &t.Archived); err != nil {
			return nil, err
		}
		out = append(out, t)
	}
	return out, rows.Err()
}

// SetContactTypes replaces a person's types (by key) with exactly these. A key that is not on the list is refused, and an
// archived type may stay on a person who has it but not be added.
func (s *Service) SetContactTypes(ctx context.Context, orgID string, actor core.Subjects, contactID string, typeKeys []string) error {
	if err := s.authz.Require(ctx, actor, core.Ref{Type: core.EntityContact, ID: contactID}, core.AccessEdit); err != nil {
		return err
	}
	all, err := s.Types(ctx, orgID, true)
	if err != nil {
		return err
	}
	byKey := map[string]CompanyType{}
	for _, t := range all {
		byKey[t.Key] = t
	}
	tx, err := s.db.Begin(ctx)
	if err != nil {
		return fmt.Errorf("crm: begin: %w", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()
	var exists bool
	if err := tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM contacts WHERE id=$1::uuid AND org_id=$2 AND deleted_at IS NULL)`,
		contactID, orgID).Scan(&exists); err != nil || !exists {
		return ErrNotFound
	}
	have := map[string]bool{}
	rows, err := tx.Query(ctx, `SELECT t.key FROM contact_type_links l JOIN company_types t ON t.id = l.type_id WHERE l.contact_id = $1::uuid`, contactID)
	if err != nil {
		return fmt.Errorf("crm: read types: %w", err)
	}
	for rows.Next() {
		var k string
		if err := rows.Scan(&k); err != nil {
			rows.Close()
			return err
		}
		have[k] = true
	}
	rows.Close()
	want := map[string]bool{}
	for _, k := range typeKeys {
		k = strings.TrimSpace(k)
		t, ok := byKey[k]
		switch {
		case !ok:
			return fmt.Errorf("%w: %q is not a relationship type here", ErrInvalid, k)
		case t.Archived && !have[k]:
			return fmt.Errorf("%w: the %q type is archived", ErrInvalid, t.Label)
		}
		want[k] = true
	}
	if _, err := tx.Exec(ctx, `DELETE FROM contact_type_links WHERE contact_id = $1::uuid`, contactID); err != nil {
		return fmt.Errorf("crm: clear types: %w", err)
	}
	for k := range want {
		if _, err := tx.Exec(ctx, `INSERT INTO contact_type_links (contact_id, type_id) VALUES ($1::uuid, $2::uuid)`, contactID, byKey[k].ID); err != nil {
			return fmt.Errorf("crm: set type: %w", err)
		}
	}
	if _, err := tx.Exec(ctx, `UPDATE contacts SET updated_at = now() WHERE id = $1::uuid`, contactID); err != nil {
		return fmt.Errorf("crm: touch contact: %w", err)
	}
	if err := jobs.Publish(ctx, tx, jobs.EventSpec{
		OrgID: orgID, EntityType: string(core.EntityContact), EntityID: contactID,
		Event: jobs.EventUpdated, ActorID: actor.Principal(),
	}); err != nil {
		return err
	}
	return tx.Commit(ctx)
}

// TypeCounts is how many companies and how many people carry each type (a person counts for their own types only), for the
// one-click type chips above the lists. The counts are of what the caller can see.
type TypeCount struct {
	Type      CompanyType
	Companies int
	Contacts  int
}

func (s *Service) TypeCounts(ctx context.Context, orgID string, actor core.Subjects) ([]TypeCount, error) {
	types, err := s.Types(ctx, orgID, false)
	if err != nil {
		return nil, err
	}
	rows, err := s.db.Query(ctx, `
		SELECT t.key,
		  (SELECT count(*) FROM company_type_links l JOIN companies c ON c.id = l.company_id
		     WHERE l.type_id = t.id AND c.deleted_at IS NULL AND `+visible("company", "c", 2)+`)::int,
		  (SELECT count(*) FROM contacts ct WHERE ct.org_id = t.org_id AND ct.deleted_at IS NULL AND `+visible("contact", "ct", 2)+`
		     AND (EXISTS (SELECT 1 FROM contact_type_links l WHERE l.contact_id = ct.id AND l.type_id = t.id)
		       OR EXISTS (SELECT 1 FROM company_type_links l WHERE l.company_id = ct.company_id AND l.type_id = t.id)))::int
		FROM company_types t WHERE t.org_id = $1 AND NOT t.archived`, orgID, keysOf(actor))
	if err != nil {
		return nil, fmt.Errorf("crm: type counts: %w", err)
	}
	defer rows.Close()
	n := map[string][2]int{}
	for rows.Next() {
		var k string
		var a, b int
		if err := rows.Scan(&k, &a, &b); err != nil {
			return nil, err
		}
		n[k] = [2]int{a, b}
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	out := make([]TypeCount, 0, len(types))
	for _, t := range types {
		out = append(out, TypeCount{Type: t, Companies: n[t.Key][0], Contacts: n[t.Key][1]})
	}
	return out, nil
}
