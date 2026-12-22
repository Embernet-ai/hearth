package schedule

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/Embernet-ai/hearth/internal/audit"
)

// ActionSiteCreate is the audit action for a location added from Schedule.
const ActionSiteCreate = "site.create"

// DefaultRadiusM is the fence a new location starts with.
const DefaultRadiusM = 150

// validateSite checks a location as it will be saved and says, for each field, how to fix it.
func validateSite(n *Site) FieldErrors {
	fe := FieldErrors{}
	if n.Name == "" {
		fe["name"] = "Give the location a name, for example Cleveland plant."
	} else if len(n.Name) > 120 {
		fe["name"] = "Shorten the name to 120 characters or fewer."
	}
	if n.Timezone != "" {
		if _, err := time.LoadLocation(n.Timezone); err != nil {
			fe["timezone"] = "Pick a time zone from the list, for example America/New_York."
		}
	}
	r := &n.Rules
	if (r.Lat == nil) != (r.Lng == nil) {
		fe["lat"] = "Set the pin again: latitude and longitude go together."
	} else if r.Lat != nil && (*r.Lat < -90 || *r.Lat > 90 || *r.Lng < -180 || *r.Lng > 180) {
		fe["lat"] = "That pin is off the map. Search for the address or drag the pin onto it."
	}
	if r.RadiusM < 25 || r.RadiusM > 1000 {
		fe["radius_m"] = "Use a radius from 25 to 1000 meters."
	}
	if r.GeofenceOn && n.Schedulable && (r.Lat == nil || r.Lng == nil) && len(r.AllowedIPs) == 0 {
		fe["lat"] = "Search for an address or click the map to drop a pin before turning the geofence on."
	}
	return fe
}

// Companies are the companies a location can be added under: every company in the organization, because a location
// always names the company that owns it.
func (s *Service) Companies(ctx context.Context, orgID, actorID string) ([]CompanyRef, error) {
	if err := s.requireManage(ctx, orgID, actorID); err != nil {
		return nil, err
	}
	rows, err := s.db.Query(ctx, `SELECT id::text, name FROM companies WHERE org_id = $1 AND deleted_at IS NULL ORDER BY lower(name)`, orgID)
	if err != nil {
		return nil, fmt.Errorf("schedule: companies: %w", err)
	}
	defer rows.Close()
	out := []CompanyRef{}
	for rows.Next() {
		var c CompanyRef
		if err := rows.Scan(&c.ID, &c.Name); err != nil {
			return nil, err
		}
		out = append(out, c)
	}
	return out, rows.Err()
}

// CreateSite adds a location under a company, with its pin, fence and time zone in one step.
func (s *Service) CreateSite(ctx context.Context, orgID, actorID string, in NewSite) (*Site, error) {
	if err := s.requireManage(ctx, orgID, actorID); err != nil {
		return nil, err
	}
	n := Site{ID: uuid.NewString(), CompanyID: strings.TrimSpace(in.CompanyID), Name: strings.TrimSpace(in.Name),
		Location: strings.TrimSpace(in.Location), Timezone: strings.TrimSpace(in.Timezone), Schedulable: true}
	n.Rules = Rules{Lat: in.Lat, Lng: in.Lng, GeofenceOn: in.Lat != nil, RadiusM: DefaultRadiusM, PassRule: "or", AppliesTo: "in",
		OutsideAction: "flag", EarlyMinutes: 15, AutoOutMins: 60}
	if in.RadiusM != nil {
		n.Rules.RadiusM = *in.RadiusM
	}
	if in.Schedulable != nil {
		n.Schedulable = *in.Schedulable
	}
	if in.GeofenceOn != nil {
		n.Rules.GeofenceOn = *in.GeofenceOn
	}
	fe := validateSite(&n)
	if n.CompanyID == "" {
		fe["company_id"] = "Pick the company that owns this location."
	} else if _, err := uuid.Parse(n.CompanyID); err != nil {
		fe["company_id"] = "Pick the company from the list."
	}
	if len(fe) > 0 {
		return nil, fe
	}
	tx, err := s.db.Begin(ctx)
	if err != nil {
		return nil, err
	}
	defer func() { _ = tx.Rollback(ctx) }()
	if err := tx.QueryRow(ctx, `SELECT name FROM companies WHERE id = $1 AND org_id = $2 AND deleted_at IS NULL`, n.CompanyID, orgID).Scan(&n.Company); err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, FieldErrors{"company_id": "Pick the company from the list. That one is not in this organization."}
		}
		return nil, err
	}
	if _, err := tx.Exec(ctx, `INSERT INTO company_sites (id, org_id, company_id, name, kind, location, created_by, lat, lng, timezone,
		schedulable, geofence_on, radius_m, pass_rule, applies_to, outside_action, early_minutes, auto_out_minutes)
		VALUES ($1,$2,$3,$4,'site',$5,$6,$7,$8,$9,$10,$11,$12,$13,$14,$15,$16,$17)`,
		n.ID, orgID, n.CompanyID, n.Name, n.Location, actorID, n.Rules.Lat, n.Rules.Lng, n.Timezone, n.Schedulable, n.Rules.GeofenceOn,
		n.Rules.RadiusM, n.Rules.PassRule, n.Rules.AppliesTo, n.Rules.OutsideAction, n.Rules.EarlyMinutes, n.Rules.AutoOutMins); err != nil {
		if strings.Contains(err.Error(), "company_sites_name_idx") {
			return nil, FieldErrors{"name": "This company already has a location called " + n.Name + ". Pick another name, or choose that location to edit it."}
		}
		return nil, fmt.Errorf("schedule: create site: %w", err)
	}
	if err := s.record(ctx, tx, audit.Entry{OrgID: orgID, ActorID: actorID, Action: ActionSiteCreate, EntityType: "company_site",
		EntityID: n.ID, After: n}); err != nil {
		return nil, err
	}
	if err := tx.Commit(ctx); err != nil {
		return nil, err
	}
	n.Rules.AllowedIPs = []string{}
	return &n, nil
}
