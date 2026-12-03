package crm

// Sites: the places a company is worked at, and the customer folders that hold
// its service history.
//
// A site hangs off a company and is seen and changed by whoever may see and
// change the company, so it needs no grants of its own. The service history of
// a customer is a folder in the space tree; the company links to that folder
// through entity_links (kind "service") and the page offers the history of each.

import (
	"context"
	"errors"
	"fmt"
	"github.com/Embernet-ai/hearth/internal/audit"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/Embernet-ai/hearth/internal/core"
	"github.com/Embernet-ai/hearth/internal/jobs"
)

// ServiceLinkKind is the entity_links kind that ties a company to the customer
// folder its service work is filed under.
const ServiceLinkKind = "service"

// Site is one place a company is worked at.
type Site struct {
	ID             string
	CompanyID      string
	Name           string
	Kind           string
	Location       string
	Street         string
	City           string
	State          string
	Postcode       string
	Country        string
	EquipmentNotes string
	Notes          string
	CreatedAt      time.Time
	UpdatedAt      time.Time
}

// Address is the site's address on one line: the split fields when there are
// any, otherwise the line as it was written.
func (s Site) Address() string {
	var parts []string
	for _, p := range []string{s.Street, s.City, s.State, s.Postcode, s.Country} {
		if p = strings.TrimSpace(p); p != "" {
			parts = append(parts, p)
		}
	}
	if len(parts) > 0 {
		return strings.Join(parts, ", ")
	}
	return s.Location
}

// ServiceSpace is a customer folder whose work is this company's service
// history.
type ServiceSpace struct {
	ID   string
	Name string
	Path string
}

func cleanSite(s *Site) error {
	s.Name = strings.Join(strings.Fields(s.Name), " ")
	if s.Name == "" {
		return fmt.Errorf("%w: a site needs a name", ErrInvalid)
	}
	s.Kind = strings.ToLower(strings.TrimSpace(s.Kind))
	if s.Kind == "" {
		s.Kind = "site"
	}
	for _, p := range []*string{&s.Location, &s.Street, &s.City, &s.State, &s.Postcode, &s.Country, &s.EquipmentNotes, &s.Notes} {
		*p = strings.TrimSpace(*p)
	}
	return nil
}

// Sites lists a company's sites, by name.
func (s *Service) Sites(ctx context.Context, orgID string, actor core.Subjects, companyID string) ([]*Site, error) {
	if err := s.authz.Require(ctx, actor, core.Ref{Type: core.EntityCompany, ID: companyID}, core.AccessView); err != nil {
		return nil, ErrNotFound
	}
	rows, err := s.db.Query(ctx, `
		SELECT id::text, company_id::text, name, kind, location, address_street, address_city, address_state,
		       address_postcode, address_country, equipment_notes, notes, created_at, updated_at
		  FROM company_sites WHERE org_id = $1 AND company_id = $2 AND deleted_at IS NULL
		 ORDER BY lower(name)`, orgID, companyID)
	if err != nil {
		return nil, fmt.Errorf("crm: list sites: %w", err)
	}
	defer rows.Close()
	var out []*Site
	for rows.Next() {
		x := &Site{}
		if err := rows.Scan(&x.ID, &x.CompanyID, &x.Name, &x.Kind, &x.Location, &x.Street, &x.City, &x.State,
			&x.Postcode, &x.Country, &x.EquipmentNotes, &x.Notes, &x.CreatedAt, &x.UpdatedAt); err != nil {
			return nil, fmt.Errorf("crm: scan site: %w", err)
		}
		out = append(out, x)
	}
	return out, rows.Err()
}

// SaveSite adds a site to a company, or changes one (ID set). A second site of
// the same name on a company is refused as a duplicate.
func (s *Service) SaveSite(ctx context.Context, orgID string, actor core.Subjects, st Site) (*Site, error) {
	if err := s.authz.Require(ctx, actor, core.Ref{Type: core.EntityCompany, ID: st.CompanyID}, core.AccessEdit); err != nil {
		return nil, err
	}
	if err := cleanSite(&st); err != nil {
		return nil, err
	}
	principal := actor.Principal()
	if principal == "" {
		return nil, errors.New("crm: no acting principal")
	}
	tx, err := s.db.Begin(ctx)
	if err != nil {
		return nil, fmt.Errorf("crm: begin: %w", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()
	if st.ID == "" {
		st.ID = uuid.NewString()
		err = tx.QueryRow(ctx, `
			INSERT INTO company_sites (id, org_id, company_id, name, kind, location, address_street, address_city,
			       address_state, address_postcode, address_country, equipment_notes, notes, created_by)
			VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13,$14) RETURNING created_at, updated_at`,
			st.ID, orgID, st.CompanyID, st.Name, st.Kind, st.Location, st.Street, st.City, st.State, st.Postcode,
			st.Country, st.EquipmentNotes, st.Notes, principal).Scan(&st.CreatedAt, &st.UpdatedAt)
	} else {
		err = tx.QueryRow(ctx, `
			UPDATE company_sites SET name=$4, kind=$5, location=$6, address_street=$7, address_city=$8, address_state=$9,
			       address_postcode=$10, address_country=$11, equipment_notes=$12, notes=$13, updated_at=now()
			 WHERE id=$1 AND org_id=$2 AND company_id=$3 AND deleted_at IS NULL RETURNING created_at, updated_at`,
			st.ID, orgID, st.CompanyID, st.Name, st.Kind, st.Location, st.Street, st.City, st.State, st.Postcode,
			st.Country, st.EquipmentNotes, st.Notes).Scan(&st.CreatedAt, &st.UpdatedAt)
	}
	switch {
	case errors.Is(err, pgx.ErrNoRows):
		return nil, ErrNotFound
	case isUniqueViolation(err):
		return nil, fmt.Errorf("%w: this company already has a site called %q", ErrDuplicate, st.Name)
	case err != nil:
		return nil, fmt.Errorf("crm: save site: %w", err)
	}
	if err := jobs.Publish(ctx, tx, jobs.EventSpec{
		OrgID: orgID, EntityType: string(core.EntityCompany), EntityID: st.CompanyID,
		Event: jobs.EventUpdated, ActorID: principal,
	}); err != nil {
		return nil, err
	}
	if err := tx.Commit(ctx); err != nil {
		return nil, fmt.Errorf("crm: commit: %w", err)
	}
	return &st, nil
}

// DeleteSite removes a site from its company.
func (s *Service) DeleteSite(ctx context.Context, orgID string, actor core.Subjects, companyID, id string) error {
	if err := s.authz.Require(ctx, actor, core.Ref{Type: core.EntityCompany, ID: companyID}, core.AccessEdit); err != nil {
		return err
	}
	ct, err := s.db.Exec(ctx, `UPDATE company_sites SET deleted_at = now(), updated_at = now()
		WHERE id=$1 AND org_id=$2 AND company_id=$3 AND deleted_at IS NULL`, id, orgID, companyID)
	if err != nil {
		return fmt.Errorf("crm: delete site: %w", err)
	}
	if ct.RowsAffected() == 0 {
		return ErrNotFound
	}
	return audit.Record(ctx, s.db, audit.Entry{OrgID: orgID, ActorID: actor.Principal(), Action: audit.ActionCRMArchive,
		EntityType: string(EntitySite), EntityID: id})
}

// ServiceSpaces lists the customer folders linked to a company as its service
// history, with the path each sits under.
func (s *Service) ServiceSpaces(ctx context.Context, orgID string, actor core.Subjects, companyID string) ([]ServiceSpace, error) {
	if err := s.authz.Require(ctx, actor, core.Ref{Type: core.EntityCompany, ID: companyID}, core.AccessView); err != nil {
		return nil, ErrNotFound
	}
	rows, err := s.db.Query(ctx, `
		WITH RECURSIVE up AS (
		    SELECT sp.id AS leaf, sp.id, sp.parent_id, sp.name, sp.name::text AS path
		      FROM spaces sp JOIN entity_links l ON l.to_type = 'space' AND l.to_id = sp.id
		     WHERE l.org_id = $1 AND l.from_type = 'company' AND l.from_id = $2 AND l.kind = $3 AND sp.deleted_at IS NULL
		  UNION ALL
		    SELECT up.leaf, p.id, p.parent_id, p.name, p.name || ' / ' || up.path
		      FROM up JOIN spaces p ON p.id = up.parent_id
		)
		SELECT leaf::text, (SELECT name FROM spaces WHERE id = up.leaf), path FROM up
		 WHERE parent_id IS NULL ORDER BY path`, orgID, companyID, ServiceLinkKind)
	if err != nil {
		return nil, fmt.Errorf("crm: service spaces: %w", err)
	}
	defer rows.Close()
	var out []ServiceSpace
	for rows.Next() {
		var x ServiceSpace
		if err := rows.Scan(&x.ID, &x.Name, &x.Path); err != nil {
			return nil, fmt.Errorf("crm: scan service space: %w", err)
		}
		out = append(out, x)
	}
	return out, rows.Err()
}

// ServiceItem is one piece of recent service work for the home page.
type ServiceItem struct {
	ID       string
	Title    string
	Customer string
	Status   string
	At       time.Time
}

// CustomerSummary is what the home page shows about customers: how many, where
// they are worked, and the service work under their folders.
type CustomerSummary struct {
	Customers     int
	Sites         int
	Contacts      int
	OpenService   int
	DoneThisMonth int
	Recent        []ServiceItem
}

// CustomerSummary counts what the caller can see: the customers, their sites
// and people, and the work filed under the folders linked to them as service
// history. A count never says more than the pages behind it would show.
func (s *Service) CustomerSummary(ctx context.Context, orgID string, actor core.Subjects, monthFrom time.Time) (*CustomerSummary, error) {
	out := &CustomerSummary{}
	keys := keysOf(actor)
	if err := s.db.QueryRow(ctx, `SELECT count(*) FROM companies c WHERE c.org_id=$1 AND c.kind='customer' AND c.deleted_at IS NULL AND `+
		visible("company", "c", 2), orgID, keys).Scan(&out.Customers); err != nil {
		return nil, fmt.Errorf("crm: customers: %w", err)
	}
	if err := s.db.QueryRow(ctx, `SELECT count(*) FROM company_sites x JOIN companies c ON c.id = x.company_id
		WHERE x.org_id=$1 AND x.deleted_at IS NULL AND c.deleted_at IS NULL AND `+visible("company", "c", 2), orgID, keys).Scan(&out.Sites); err != nil {
		return nil, fmt.Errorf("crm: sites: %w", err)
	}
	if err := s.db.QueryRow(ctx, `SELECT count(*) FROM contacts x JOIN companies c ON c.id = x.company_id
		WHERE x.org_id=$1 AND x.deleted_at IS NULL AND c.kind='customer' AND c.deleted_at IS NULL AND `+visible("company", "c", 2), orgID, keys).Scan(&out.Contacts); err != nil {
		return nil, fmt.Errorf("crm: customer contacts: %w", err)
	}
	rows, err := s.db.Query(ctx, `
		WITH RECURSIVE svc AS (
		    SELECT sp.id, c.name AS customer FROM spaces sp
		      JOIN entity_links l ON l.to_type = 'space' AND l.to_id = sp.id AND l.kind = 'service' AND l.from_type = 'company'
		      JOIN companies c ON c.id = l.from_id AND c.deleted_at IS NULL
		     WHERE l.org_id = $1 AND sp.deleted_at IS NULL AND `+visible("company", "c", 2)+`
		  UNION
		    SELECT ch.id, svc.customer FROM spaces ch JOIN svc ON ch.parent_id = svc.id
		)
		SELECT d.id::text, d.title, svc.customer, t.status, d.updated_at, t.completed_at
		  FROM documents d
		  JOIN svc ON svc.id = d.space_id
		  JOIN task_fields t ON t.document_id = d.id
		 WHERE d.org_id = $1 AND d.deleted_at IS NULL
		   AND (`+"$2::text[]"+` @> ARRAY['`+superKey+`'] OR EXISTS (SELECT 1 FROM grants g
		        WHERE g.entity_type = 'document' AND g.entity_id = d.id AND g.subject_key = ANY($2)
		          AND (g.expires_at IS NULL OR g.expires_at > now())))
		 ORDER BY d.updated_at DESC`, orgID, keys)
	if err != nil {
		return nil, fmt.Errorf("crm: service work: %w", err)
	}
	defer rows.Close()
	for rows.Next() {
		var it ServiceItem
		var completed *time.Time
		if err := rows.Scan(&it.ID, &it.Title, &it.Customer, &it.Status, &it.At, &completed); err != nil {
			return nil, fmt.Errorf("crm: scan service work: %w", err)
		}
		switch it.Status {
		case "todo", "in_progress", "blocked":
			out.OpenService++
		case "done":
			if completed != nil && !completed.Before(monthFrom) {
				out.DoneThisMonth++
			}
		}
		if len(out.Recent) < 5 {
			out.Recent = append(out.Recent, it)
		}
	}
	return out, rows.Err()
}
