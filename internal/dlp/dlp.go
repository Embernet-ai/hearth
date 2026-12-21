// Package dlp keeps documents from carrying what must not leave the company: card numbers, social security numbers, cloud keys, private keys, or
// anything an admin writes a pattern for. A rule either warns (the action goes through and is written to the audit log) or blocks it. Rules may cover the
// whole company or one department's folder and everything in it. A match is reported by rule name only, never by the text that matched.
package dlp

import (
	"context"
	"errors"
	"regexp"
	"strings"
	"time"
	"unicode"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

var (
	ErrNotFound = errors.New("no such rule")
	ErrBad      = errors.New("that rule is not valid")
)

// Detectors an admin can pick, and what each looks for.
var Detectors = map[string]string{
	"card":        "Payment card numbers",
	"ssn":         "US social security numbers",
	"aws_key":     "Cloud access keys",
	"private_key": "Private keys",
	"custom":      "A pattern you write",
}

var (
	cardRe = regexp.MustCompile(`\b(?:\d[ -]?){13,19}\b`)
	ssnRe  = regexp.MustCompile(`\b\d{3}-\d{2}-\d{4}\b`)
	awsRe  = regexp.MustCompile(`\b(?:AKIA|ASIA)[0-9A-Z]{16}\b`)
	keyRe  = regexp.MustCompile(`-----BEGIN (?:[A-Z]+ )?PRIVATE KEY-----`)
)

// luhn is the check every real card number passes, so a long number that is not a card is not reported as one.
func luhn(digits string) bool {
	sum, alt := 0, false
	for i := len(digits) - 1; i >= 0; i-- {
		d := int(digits[i] - '0')
		if alt {
			d *= 2
			if d > 9 {
				d -= 9
			}
		}
		sum += d
		alt = !alt
	}
	return sum%10 == 0
}

func hasCard(text string) bool {
	for _, m := range cardRe.FindAllString(text, -1) {
		var b strings.Builder
		for _, r := range m {
			if unicode.IsDigit(r) {
				b.WriteRune(r)
			}
		}
		if n := b.String(); len(n) >= 13 && len(n) <= 19 && luhn(n) {
			return true
		}
	}
	return false
}

// Rule is one rule.
type Rule struct {
	ID        string    `json:"id"`
	Name      string    `json:"name"`
	Detector  string    `json:"detector"`
	Pattern   string    `json:"pattern"`
	Action    string    `json:"action"`
	SpaceID   *string   `json:"space_id"`
	SpaceName string    `json:"space_name"`
	Enabled   bool      `json:"enabled"`
	CreatedAt time.Time `json:"created_at"`
	re        *regexp.Regexp
}

// Matches says whether the text holds what the rule looks for.
func (r *Rule) Matches(text string) bool {
	switch r.Detector {
	case "card":
		return hasCard(text)
	case "ssn":
		return ssnRe.MatchString(text)
	case "aws_key":
		return awsRe.MatchString(text)
	case "private_key":
		return keyRe.MatchString(text)
	case "custom":
		if r.re == nil {
			re, err := regexp.Compile(r.Pattern)
			if err != nil {
				return false
			}
			r.re = re
		}
		return r.re.MatchString(text)
	}
	return false
}

// Hit is a rule that matched. It carries the name and the action, never the matched text.
type Hit struct {
	Rule   string `json:"rule"`
	Action string `json:"action"`
}

// Service reads and writes rules and scans text.
type Service struct{ db *pgxpool.Pool }

func New(db *pgxpool.Pool) *Service { return &Service{db: db} }

// Params is what a rule is made with.
type Params struct {
	Name, Detector, Pattern, Action, SpaceID string
}

func (p *Params) check() error {
	p.Name = strings.TrimSpace(p.Name)
	if p.Name == "" || len([]rune(p.Name)) > 80 {
		return ErrBad
	}
	if _, ok := Detectors[p.Detector]; !ok {
		return ErrBad
	}
	if p.Action != "warn" && p.Action != "block" {
		return ErrBad
	}
	if p.Detector == "custom" {
		if strings.TrimSpace(p.Pattern) == "" || len(p.Pattern) > 500 {
			return ErrBad
		}
		if _, err := regexp.Compile(p.Pattern); err != nil {
			return ErrBad
		}
	} else {
		p.Pattern = ""
	}
	if p.SpaceID != "" {
		if _, err := uuid.Parse(p.SpaceID); err != nil {
			return ErrBad
		}
	}
	return nil
}

// Create adds a rule.
func (s *Service) Create(ctx context.Context, orgID, actor string, p Params) (*Rule, error) {
	if err := p.check(); err != nil {
		return nil, err
	}
	var space any
	if p.SpaceID != "" {
		var ok bool
		if err := s.db.QueryRow(ctx, `SELECT true FROM spaces WHERE id=$1 AND org_id=$2`, p.SpaceID, orgID).Scan(&ok); err != nil {
			return nil, ErrBad
		}
		space = p.SpaceID
	}
	id := uuid.NewString()
	if _, err := s.db.Exec(ctx, `INSERT INTO dlp_rules (id, org_id, name, detector, pattern, action, space_id, created_by) VALUES ($1,$2,$3,$4,$5,$6,$7,$8)`,
		id, orgID, p.Name, p.Detector, p.Pattern, p.Action, space, actor); err != nil {
		return nil, err
	}
	return s.one(ctx, orgID, id)
}

const cols = `r.id::text, r.name, r.detector, r.pattern, r.action, r.space_id::text, coalesce(sp.name,''), r.enabled, r.created_at`
const from = ` FROM dlp_rules r LEFT JOIN spaces sp ON sp.id = r.space_id`

func scan(row pgx.Row) (*Rule, error) {
	var r Rule
	if err := row.Scan(&r.ID, &r.Name, &r.Detector, &r.Pattern, &r.Action, &r.SpaceID, &r.SpaceName, &r.Enabled, &r.CreatedAt); err != nil {
		return nil, err
	}
	return &r, nil
}

func (s *Service) one(ctx context.Context, orgID, id string) (*Rule, error) {
	if _, err := uuid.Parse(id); err != nil {
		return nil, ErrNotFound
	}
	r, err := scan(s.db.QueryRow(ctx, `SELECT `+cols+from+` WHERE r.id=$1 AND r.org_id=$2 AND r.archived_at IS NULL`, id, orgID))
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, ErrNotFound
	}
	return r, err
}

// List is every rule that has not been archived.
func (s *Service) List(ctx context.Context, orgID string) ([]*Rule, error) {
	rows, err := s.db.Query(ctx, `SELECT `+cols+from+` WHERE r.org_id=$1 AND r.archived_at IS NULL ORDER BY r.created_at`, orgID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []*Rule{}
	for rows.Next() {
		r, err := scan(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, r)
	}
	return out, rows.Err()
}

// SetEnabled turns a rule on or off. Archive keeps the row and takes the rule out of the list.
func (s *Service) SetEnabled(ctx context.Context, orgID, id string, on bool) (*Rule, error) {
	ct, err := s.db.Exec(ctx, `UPDATE dlp_rules SET enabled=$3 WHERE id=$1 AND org_id=$2 AND archived_at IS NULL`, id, orgID, on)
	if err != nil {
		return nil, err
	}
	if ct.RowsAffected() == 0 {
		return nil, ErrNotFound
	}
	return s.one(ctx, orgID, id)
}

func (s *Service) Archive(ctx context.Context, orgID, id string) error {
	ct, err := s.db.Exec(ctx, `UPDATE dlp_rules SET archived_at=now(), enabled=false WHERE id=$1 AND org_id=$2 AND archived_at IS NULL`, id, orgID)
	if err != nil {
		return err
	}
	if ct.RowsAffected() == 0 {
		return ErrNotFound
	}
	return nil
}

// ruleFor lists the enabled rules that cover a document: the ones for the whole company, and the ones for the department or folder it is filed under or
// anywhere above that.
func (s *Service) rulesFor(ctx context.Context, orgID, docID string) ([]*Rule, error) {
	rows, err := s.db.Query(ctx, `
		WITH RECURSIVE up AS (
			SELECT s.id, s.parent_id FROM spaces s JOIN documents d ON d.space_id = s.id WHERE d.id = $2 AND d.org_id = $1
			UNION
			SELECT p.id, p.parent_id FROM spaces p JOIN up ON up.parent_id = p.id
		)
		SELECT `+cols+from+` WHERE r.org_id=$1 AND r.enabled AND r.archived_at IS NULL AND (r.space_id IS NULL OR r.space_id IN (SELECT id FROM up))
		ORDER BY r.created_at`, orgID, docID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []*Rule
	for rows.Next() {
		r, err := scan(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, r)
	}
	return out, rows.Err()
}

// Scan checks a document's text against the rules that cover it and returns what matched.
func (s *Service) Scan(ctx context.Context, orgID, docID, text string) ([]Hit, error) {
	rules, err := s.rulesFor(ctx, orgID, docID)
	if err != nil {
		return nil, err
	}
	var hits []Hit
	for _, r := range rules {
		if r.Matches(text) {
			hits = append(hits, Hit{Rule: r.Name, Action: r.Action})
		}
	}
	return hits, nil
}

// Blocks is whether any hit refuses the action.
func Blocks(h []Hit) bool {
	for _, x := range h {
		if x.Action == "block" {
			return true
		}
	}
	return false
}

// Test checks text against one detector or pattern, for the admin's "try it" box, without any rule being saved.
func Test(p Params, text string) (bool, error) {
	p.Name, p.Action = "test", "warn"
	if err := p.check(); err != nil {
		return false, err
	}
	r := &Rule{Detector: p.Detector, Pattern: p.Pattern}
	return r.Matches(text), nil
}
