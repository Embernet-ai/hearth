package crmsync

// The sync keeps its place between runs.
//
// A run over every company has a deadline (hearthctl crm-sync, 35 minutes). On a slow path to the database or to EmberOps it can need longer, and a run that
// begins again at the first company every hour stops at the same place every hour and never reaches the end. So a whole writing run that is stopped by its
// deadline writes down the company it was about to take up and the step it was in, and the next run begins there. The place is one row in crm_sync_state
// per organisation. It is dropped when the people of the Leads have been gone through, which is the last long step, and it is not used when it is older than
// placeTTL or names a company that is gone: the run then begins at the start, as it always did.

import (
	"context"
	"strings"
	"time"
)

const (
	placeKey       = "place"
	placeCompanies = "companies"
	placeLeads     = "leads"
	placeTTL       = 6 * time.Hour
)

// place is where a stopped run left off: the step, and the id of the first company of that step it had not done.
type place struct {
	Step      string
	CompanyID string
}

func indexOfCompany(cos []company, id string) int {
	for i, c := range cos {
		if c.ID == id {
			return i
		}
	}
	return -1
}

// loadPlace reads the place, or the zero place when there is none, it is too old, or it cannot be read (a run that cannot read it goes through everything,
// which is always right).
func (s *Syncer) loadPlace(ctx context.Context) place {
	var v string
	var at time.Time
	err := s.db.QueryRow(ctx, `SELECT value, updated_at FROM crm_sync_state WHERE org_id=$1 AND key=$2`, s.org, placeKey).Scan(&v, &at)
	if err != nil || time.Since(at) > placeTTL {
		return place{}
	}
	step, id, ok := strings.Cut(v, "|")
	if !ok || id == "" || (step != placeCompanies && step != placeLeads) {
		return place{}
	}
	return place{Step: step, CompanyID: id}
}

// savePlace writes down where the run stopped. It uses a context of its own, because the one the run had has ended.
func (s *Syncer) savePlace(ctx context.Context, step, companyID string) {
	c, cancel := context.WithTimeout(context.WithoutCancel(ctx), 15*time.Second)
	defer cancel()
	_, err := s.db.Exec(c, `INSERT INTO crm_sync_state (org_id, key, value, updated_at) VALUES ($1,$2,$3, now())
		ON CONFLICT (org_id, key) DO UPDATE SET value = EXCLUDED.value, updated_at = now()`, s.org, placeKey, step+"|"+companyID)
	if err != nil {
		s.say("could not write down where the run stopped, the next one begins at the start: %v", err)
		return
	}
	s.say("stopped at its deadline in the %s step; the next run takes up there", step)
}

// clearPlace drops the place once the long steps are done.
func (s *Syncer) clearPlace(ctx context.Context) {
	c, cancel := context.WithTimeout(context.WithoutCancel(ctx), 15*time.Second)
	defer cancel()
	_, _ = s.db.Exec(c, `DELETE FROM crm_sync_state WHERE org_id=$1 AND key=$2`, s.org, placeKey)
}

// rebuildLeads sets, for the companies a resumed run did not go through, the Lead each one already has in EmberOps, which is what the pass over the people of
// the Leads goes by. It reads from the one list of Leads the run holds, so it costs no call per company.
func (s *Syncer) rebuildLeads(ctx context.Context, cos []company) {
	if !s.prospects {
		return
	}
	for _, c := range cos {
		if len(c.Roles) > 0 || unnamed(c.Name, c.Domain) {
			continue
		}
		if row, ok, err := s.known(ctx, "Lead", c.ID); err == nil && ok {
			s.leadOf[c.ID] = nameOf(row)
		}
	}
}

func nameOf(row map[string]any) string {
	n, _ := row["name"].(string)
	return n
}

// loadContacts reads every contact that belongs to a company, once, grouped by company in the order the per-company query used (name, then id).
func (s *Syncer) loadContacts(ctx context.Context) error {
	rows, err := s.db.Query(ctx, `SELECT c.company_id::text, c.id::text, c.name, c.email, c.phone, c.title, c.notes,
		       coalesce((SELECT p.display_name FROM principals p WHERE p.id = c.owner_id), ''), c.marketing_opt_out_at IS NOT NULL
		FROM contacts c WHERE c.org_id=$1 AND c.company_id IS NOT NULL AND c.deleted_at IS NULL ORDER BY c.name, c.id`, s.org)
	if err != nil {
		return err
	}
	defer rows.Close()
	by := map[string][]contact{}
	for rows.Next() {
		var c contact
		if err := rows.Scan(&c.CompanyID, &c.ID, &c.Name, &c.Email, &c.Phone, &c.Title, &c.Notes, &c.Owner, &c.OptOut); err != nil {
			return err
		}
		by[c.CompanyID] = append(by[c.CompanyID], c)
	}
	if err := rows.Err(); err != nil {
		return err
	}
	s.contactsBy = by
	return nil
}
