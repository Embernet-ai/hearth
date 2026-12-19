// Package audience is the named lists a press release or a mailing goes to (industry, trade press, partners, the press list).
//
// A list is a key and a name. Who is on it is the notify_lists field on the contact, a comma list of keys, which is what the website
// signup, the unsubscribe link and the Press Release Send flow already read and write. This package keeps the names, counts who is on
// each list, and puts people on or takes them off, so Eric can add and rename lists in Hearth with no code.
package audience

import (
	"context"
	"errors"
	"fmt"
	"regexp"
	"strings"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/Embernet-ai/hearth/internal/core"
	"github.com/Embernet-ai/hearth/internal/crm"
)

// Field is the contact field that holds the lists a person is on.
const Field = "notify_lists"

// ErrInvalid is a list name or key that cannot be used.
var ErrInvalid = errors.New("audience: that is not a usable list")

// Defaults are the lists every organization starts with: the press list that already exists and the three audiences Eric asked for.
var Defaults = []List{
	{Key: "press-list", Name: "EmberNet press list"},
	{Key: "industry", Name: "Industry"},
	{Key: "trade-press", Name: "Trade press"},
	{Key: "partners", Name: "Partners"},
}

// List is one audience list and how many people are on it.
type List struct {
	Key     string
	Name    string
	Members int
}

// Props is the slice of the CRM custom fields used here.
type Props interface {
	PropertyDefs(ctx context.Context, orgID string, kind core.EntityType) ([]crm.PropertyDef, error)
	PropertyTexts(ctx context.Context, orgID string, kind core.EntityType, ids []string) (map[string]map[string]string, error)
	SetProperties(ctx context.Context, orgID string, actor core.Subjects, ref core.Ref, values map[string]any) error
}

// Service keeps the lists.
type Service struct{ db *pgxpool.Pool }

// New makes the service over the web pool.
func New(db *pgxpool.Pool) *Service { return &Service{db: db} }

var notKey = regexp.MustCompile(`[^a-z0-9]+`)
var keyRe = regexp.MustCompile(`^[a-z0-9][a-z0-9-]{0,62}$`)

// KeyFor makes a list key from a name: lowercase words joined by hyphens.
func KeyFor(name string) string {
	k := strings.Trim(notKey.ReplaceAllString(strings.ToLower(name), "-"), "-")
	if len(k) > 63 {
		k = strings.Trim(k[:63], "-")
	}
	return k
}

// Split reads a notify_lists value into its keys, in order, with no blanks and no repeats.
func Split(v string) []string {
	var out []string
	seen := map[string]bool{}
	for _, p := range strings.Split(v, ",") {
		p = strings.TrimSpace(p)
		if p != "" && !seen[p] {
			seen[p] = true
			out = append(out, p)
		}
	}
	return out
}

// With returns the value with key on it (on) or off it, and whether anything changed.
func With(v, key string, on bool) (string, bool) {
	keys := Split(v)
	have := false
	var rest []string
	for _, k := range keys {
		if k == key {
			have = true
			if !on {
				continue
			}
		}
		rest = append(rest, k)
	}
	if on && !have {
		rest = append(rest, key)
		return strings.Join(rest, ","), true
	}
	if !on && have {
		return strings.Join(rest, ","), true
	}
	return v, false
}

// Lists are the organization's lists with their member counts. An organization with none yet gets the defaults.
func (s *Service) Lists(ctx context.Context, orgID string) ([]List, error) {
	var n int
	if err := s.db.QueryRow(ctx, `SELECT count(*) FROM audience_lists WHERE org_id=$1`, orgID).Scan(&n); err != nil {
		return nil, fmt.Errorf("audience: count lists: %w", err)
	}
	if n == 0 {
		for _, d := range Defaults {
			if _, err := s.db.Exec(ctx, `INSERT INTO audience_lists (org_id, key, name) VALUES ($1,$2,$3) ON CONFLICT DO NOTHING`, orgID, d.Key, d.Name); err != nil {
				return nil, fmt.Errorf("audience: seed: %w", err)
			}
		}
	}
	rows, err := s.db.Query(ctx, `SELECT key, name FROM audience_lists WHERE org_id=$1 ORDER BY created_at, key`, orgID)
	if err != nil {
		return nil, fmt.Errorf("audience: lists: %w", err)
	}
	var out []List
	for rows.Next() {
		var l List
		if err := rows.Scan(&l.Key, &l.Name); err != nil {
			rows.Close()
			return nil, err
		}
		out = append(out, l)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, err
	}
	counts, err := s.counts(ctx, orgID)
	if err != nil {
		return nil, err
	}
	for i := range out {
		out[i].Members = counts[out[i].Key]
	}
	return out, nil
}

// counts is how many people are on each list, by key, read from the notify_lists field with each key matched whole.
func (s *Service) counts(ctx context.Context, orgID string) (map[string]int, error) {
	rows, err := s.db.Query(ctx, `SELECT k, count(*) FROM (
			SELECT DISTINCT v.entity_id, btrim(k) AS k
			FROM property_values v
			JOIN property_defs d ON d.id = v.def_id AND d.deleted_at IS NULL AND d.org_id = $1 AND d.key::text = $2
			JOIN contacts c ON c.id = v.entity_id AND c.org_id = $1 AND c.deleted_at IS NULL
			CROSS JOIN LATERAL unnest(string_to_array(v.value #>> '{}', ',')) AS k
			WHERE v.entity_type = 'contact') t WHERE k <> '' GROUP BY k`, orgID, storedKey())
	if err != nil {
		return nil, fmt.Errorf("audience: counts: %w", err)
	}
	defer rows.Close()
	out := map[string]int{}
	for rows.Next() {
		var k string
		var n int
		if err := rows.Scan(&k, &n); err != nil {
			return nil, err
		}
		out[k] = n
	}
	return out, rows.Err()
}

// storedKey is the key the notify_lists field is stored under for a contact.
func storedKey() string { return "crm_contact_" + Field }

// Add makes a new list from a name. A name that makes a key already in use is refused.
func (s *Service) Add(ctx context.Context, orgID, name string) (*List, error) {
	name = strings.TrimSpace(name)
	key := KeyFor(name)
	if name == "" || len(name) > 120 || !keyRe.MatchString(key) {
		return nil, fmt.Errorf("%w: give it a name with letters or numbers", ErrInvalid)
	}
	if _, err := s.Lists(ctx, orgID); err != nil {
		return nil, err
	}
	tag, err := s.db.Exec(ctx, `INSERT INTO audience_lists (org_id, key, name) VALUES ($1,$2,$3) ON CONFLICT DO NOTHING`, orgID, key, name)
	if err != nil {
		return nil, fmt.Errorf("audience: add: %w", err)
	}
	if tag.RowsAffected() == 0 {
		return nil, fmt.Errorf("%w: there is already a list called that", ErrInvalid)
	}
	return &List{Key: key, Name: name}, nil
}

// Rename changes a list's name. Its key does not change, so nothing that sends to it breaks.
func (s *Service) Rename(ctx context.Context, orgID, key, name string) error {
	name = strings.TrimSpace(name)
	if name == "" || len(name) > 120 {
		return fmt.Errorf("%w: give it a name", ErrInvalid)
	}
	tag, err := s.db.Exec(ctx, `UPDATE audience_lists SET name=$3 WHERE org_id=$1 AND key=$2`, orgID, key, name)
	if err != nil {
		return fmt.Errorf("audience: rename: %w", err)
	}
	if tag.RowsAffected() == 0 {
		return fmt.Errorf("%w: no such list", ErrInvalid)
	}
	return nil
}

// Has says whether the organization has a list with this key.
func (s *Service) Has(ctx context.Context, orgID, key string) (bool, error) {
	var n int
	if err := s.db.QueryRow(ctx, `SELECT count(*) FROM audience_lists WHERE org_id=$1 AND key=$2`, orgID, key).Scan(&n); err != nil {
		return false, fmt.Errorf("audience: find list: %w", err)
	}
	return n > 0, nil
}

// Result says what putting people on or off a list did.
type Result struct {
	Changed int
	Already int
	Failed  []string
}

// SetMembers puts each contact on the list (on) or takes them off. A person already as asked counts as Already. A contact the actor may
// not edit is named in Failed. The notify_lists field must exist, which the website signup creates; it is not made here.
func (s *Service) SetMembers(ctx context.Context, p Props, orgID string, actor core.Subjects, contactIDs []string, key string, on bool) (*Result, error) {
	if ok, err := s.Has(ctx, orgID, key); err != nil {
		return nil, err
	} else if !ok {
		return nil, fmt.Errorf("%w: no such list", ErrInvalid)
	}
	defs, err := p.PropertyDefs(ctx, orgID, core.EntityContact)
	if err != nil {
		return nil, err
	}
	found := false
	for _, d := range defs {
		if d.Key == Field {
			found = true
		}
	}
	if !found {
		return nil, fmt.Errorf("%w: the %s field is not defined on contacts yet", ErrInvalid, Field)
	}
	cur, err := p.PropertyTexts(ctx, orgID, core.EntityContact, contactIDs)
	if err != nil {
		return nil, err
	}
	res := &Result{}
	for _, id := range contactIDs {
		next, changed := With(cur[id][Field], key, on)
		if !changed {
			res.Already++
			continue
		}
		var val any = next
		if next == "" {
			val = nil
		}
		if err := p.SetProperties(ctx, orgID, actor, core.Ref{Type: core.EntityContact, ID: id}, map[string]any{Field: val}); err != nil {
			res.Failed = append(res.Failed, id)
			continue
		}
		res.Changed++
	}
	return res, nil
}

// Recipient is one person on a list: the name and the address a mailing goes to.
type Recipient struct{ Name, Email string }

// Recipients are the people on a list who have an address, each once, by the list key. A mail merge and a group address both read
// the same notify_lists field the press release send reads.
func (s *Service) Recipients(ctx context.Context, orgID, key string) ([]Recipient, error) {
	rows, err := s.db.Query(ctx, `SELECT DISTINCT ON (lower(c.email)) c.name, c.email
		FROM property_values v
		JOIN property_defs d ON d.id = v.def_id AND d.deleted_at IS NULL AND d.org_id = $1 AND d.key::text = $2
		JOIN contacts c ON c.id = v.entity_id AND c.org_id = $1 AND c.deleted_at IS NULL AND btrim(c.email) <> ''
		WHERE v.entity_type = 'contact' AND $3 = ANY (SELECT btrim(k) FROM unnest(string_to_array(v.value #>> '{}', ',')) AS k)
		ORDER BY lower(c.email), c.name`, orgID, storedKey(), key)
	if err != nil {
		return nil, fmt.Errorf("audience: recipients: %w", err)
	}
	defer rows.Close()
	var out []Recipient
	for rows.Next() {
		var r Recipient
		if err := rows.Scan(&r.Name, &r.Email); err != nil {
			return nil, err
		}
		out = append(out, r)
	}
	return out, rows.Err()
}
