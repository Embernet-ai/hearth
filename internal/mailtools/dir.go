package mailtools

import (
	"context"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/Embernet-ai/hearth/internal/audience"
	"github.com/Embernet-ai/hearth/internal/teams"
)

// PeopleDirectory reads group address sources from Hearth's own teams, mailboxes and CRM audience lists.
type PeopleDirectory struct {
	DB       *pgxpool.Pool
	Teams    *teams.Service
	Audience *audience.Service
}

// TeamAddresses is the connected mailbox address of each member of the team.
func (d PeopleDirectory) TeamAddresses(ctx context.Context, org, teamID string) ([]string, error) {
	ms, err := d.Teams.Members(ctx, org, teamID)
	if err != nil {
		return nil, err
	}
	ids := make([]string, 0, len(ms))
	for _, m := range ms {
		ids = append(ids, m.PrincipalID)
	}
	rows, err := d.DB.Query(ctx, `SELECT address FROM mail_accounts WHERE org_id=$1 AND principal_id = ANY($2::uuid[]) AND archived_at IS NULL ORDER BY address`, org, ids)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []string
	for rows.Next() {
		var a string
		if err := rows.Scan(&a); err != nil {
			return nil, err
		}
		out = append(out, a)
	}
	return out, rows.Err()
}

// AudienceRecipients are the people on a CRM audience list who have an address.
func (d PeopleDirectory) AudienceRecipients(ctx context.Context, org, key string) ([]Person, error) {
	rs, err := d.Audience.Recipients(ctx, org, key)
	if err != nil {
		return nil, err
	}
	out := make([]Person, 0, len(rs))
	for _, r := range rs {
		out = append(out, Person{Name: r.Name, Email: r.Email})
	}
	return out, nil
}

// Mailbox is a person with a connected mailbox, for the admin's alias picker.
type Mailbox struct{ PrincipalID, Name, Address string }

// Mailboxes are the people in the org with a connected mailbox.
func (s *Service) Mailboxes(ctx context.Context, org string) ([]Mailbox, error) {
	rows, err := s.db.Query(ctx, `SELECT a.principal_id, p.display_name, a.address FROM mail_accounts a JOIN principals p ON p.id=a.principal_id
		WHERE a.org_id=$1 AND a.archived_at IS NULL AND p.status='active' ORDER BY p.display_name`, org)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Mailbox
	for rows.Next() {
		var m Mailbox
		if err := rows.Scan(&m.PrincipalID, &m.Name, &m.Address); err != nil {
			return nil, err
		}
		out = append(out, m)
	}
	return out, rows.Err()
}
