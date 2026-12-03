// Package blocklist is the list of people and companies nobody contacts again.
//
// An entry holds a person by name and email address, or a company by name and email domain. It covers every contact,
// company, deal and address that matches it, the ones that exist and the ones made later, because the match is worked
// out when something is read or sent and is never copied onto the record: an import, a mail sync or a person typing
// a new contact cannot get one past it. Every way Hearth reaches somebody asks this package first and refuses a blocked
// target with an error that says plainly they are blocked and by whom.
//
// Removing an entry keeps the row with who took it off and when (every delete in Hearth archives), and every add and
// remove is written to the audit log in the same transaction.
package blocklist

import (
	"context"
	"errors"
	"fmt"
	"net/mail"
	"regexp"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/Embernet-ai/hearth/internal/audit"
)

// Kind says what an entry holds.
type Kind string

const (
	Person  Kind = "person"
	Company Kind = "company"
)

var (
	// ErrNotAdmin is a block list change by somebody who is not an admin.
	ErrNotAdmin = errors.New("only an admin changes the block list")
	// ErrInvalid is an entry that holds nothing to match on.
	ErrInvalid = errors.New("that is not a block list entry")
	// ErrExists is a person or domain that is already on the list.
	ErrExists = errors.New("that is already on the block list")
	// ErrNotFound is an entry that is not on the list.
	ErrNotFound = errors.New("that is not on the block list")
)

// Entry is one person or company on the list.
type Entry struct {
	ID          string
	OrgID       string
	Kind        Kind
	Name        string
	Email       string
	Domain      string
	Reason      string
	AddedBy     string
	AddedByName string
	AddedAt     time.Time
	RemovedAt   *time.Time
	RemovedBy   string
	// RemovedByName is who took it off, for an entry that is no longer active.
	RemovedByName string
}

// Active reports whether the entry still blocks.
func (e Entry) Active() bool { return e.RemovedAt == nil }

// Covers says in a few words what the entry matches, for the page and the message.
func (e Entry) Covers() string {
	if e.Kind == Company {
		switch {
		case e.Name != "" && e.Domain != "":
			return e.Name + " (" + e.Domain + ")"
		case e.Name != "":
			return e.Name
		}
		return e.Domain
	}
	if e.Name != "" {
		return e.Name + " <" + e.Email + ">"
	}
	return e.Email
}

// Target is something Hearth is about to contact, or about to show a page for.
type Target struct {
	// Name is the person's or company's own name.
	Name string
	// Emails are every address it has.
	Emails []string
	// Company is the company a person belongs to, or a company's own name.
	Company string
	// Domain is a company's own email domain.
	Domain string
}

// Matches reports whether the entry covers the target.
//
// A person is matched by email address, never by name: two people share a name, and an address is one person's. A company
// is matched by the domain of any address, a subdomain of it, its own domain, or its name with the legal ending
// (Inc, LLC, Ltd) left off.
func (e Entry) Matches(t Target) bool {
	if !e.Active() {
		return false
	}
	switch e.Kind {
	case Person:
		want := NormalizeEmail(e.Email)
		if want == "" {
			return false
		}
		for _, a := range t.Emails {
			if NormalizeEmail(a) == want {
				return true
			}
		}
	case Company:
		if d := NormalizeDomain(e.Domain); d != "" {
			if inDomain(NormalizeDomain(t.Domain), d) {
				return true
			}
			for _, a := range t.Emails {
				if inDomain(DomainOf(a), d) {
					return true
				}
			}
		}
		if n := normName(e.Name); n != "" && normName(t.Company) == n {
			return true
		}
	}
	return false
}

func inDomain(have, block string) bool {
	return have != "" && (have == block || strings.HasSuffix(have, "."+block))
}

// First returns the first active entry that covers the target, or nil.
func First(entries []Entry, t Target) *Entry {
	for i := range entries {
		if entries[i].Matches(t) {
			return &entries[i]
		}
	}
	return nil
}

// NormalizeEmail lowercases an address and takes the bare address out of "Name <a@b.c>".
func NormalizeEmail(s string) string {
	s = strings.TrimSpace(s)
	if s == "" {
		return ""
	}
	if a, err := mail.ParseAddress(s); err == nil {
		s = a.Address
	}
	return strings.ToLower(strings.TrimSpace(s))
}

// DomainOf is the domain of an address, lowercase.
func DomainOf(email string) string {
	e := NormalizeEmail(email)
	i := strings.LastIndex(e, "@")
	if i < 0 {
		return ""
	}
	return e[i+1:]
}

// NormalizeDomain turns "@Example.com", "https://www.example.com/x" and "Example.com" into example.com: a company's mail is not at www.
func NormalizeDomain(s string) string {
	s = strings.ToLower(strings.TrimSpace(s))
	s = strings.TrimPrefix(strings.TrimPrefix(s, "https://"), "http://")
	if i := strings.IndexAny(s, "/?#"); i >= 0 {
		s = s[:i]
	}
	if i := strings.LastIndex(s, "@"); i >= 0 {
		s = s[i+1:]
	}
	return strings.TrimPrefix(strings.Trim(s, ". "), "www.")
}

var (
	nonWord = regexp.MustCompile(`[^a-z0-9]+`)
	ending  = regexp.MustCompile(`( (inc|incorporated|llc|ltd|limited|corp|corporation|co|company|gmbh|plc|lp|llp))+$`)
)

// normName is a company name as a comparison: lowercase, words only, legal ending dropped.
func normName(s string) string {
	s = strings.TrimSpace(nonWord.ReplaceAllString(strings.ToLower(s), " "))
	if t := strings.TrimSpace(ending.ReplaceAllString(s, "")); t != "" {
		s = t
	}
	return s
}

// BlockedError is the refusal. Its message is what a person reads.
type BlockedError struct {
	Entry Entry
	// Who is the address or name that was refused.
	Who string
}

func (e *BlockedError) Error() string {
	by := e.Entry.AddedByName
	if by == "" {
		by = "an admin"
	}
	msg := fmt.Sprintf("Blocked: %s is on the block list, added by %s on %s", e.Who, by, e.Entry.AddedAt.Format("2006-01-02"))
	if e.Entry.Reason != "" {
		msg += " (" + e.Entry.Reason + ")"
	}
	return msg + ". Nobody contacts them."
}

// IsBlocked reports whether err is a refusal from the block list.
func IsBlocked(err error) bool {
	var b *BlockedError
	return errors.As(err, &b)
}

// Authorizer says whether somebody is an admin.
type Authorizer interface {
	IsAdmin(ctx context.Context, orgID, principalID string) (bool, error)
}

// Service reads and keeps the list.
type Service struct {
	db *pgxpool.Pool
	az Authorizer
}

// New builds the service. az decides who may change the list; with none the service only reads, which is what the sync does.
func New(db *pgxpool.Pool, az Authorizer) *Service { return &Service{db: db, az: az} }

const selectEntry = `SELECT b.id::text, b.org_id::text, b.kind, b.name, b.email, b.domain, b.reason,
	coalesce(b.added_by::text,''), coalesce(ab.display_name,''), b.added_at, b.removed_at,
	coalesce(b.removed_by::text,''), coalesce(rb.display_name,'')
	FROM blocklist_entries b
	LEFT JOIN principals ab ON ab.id = b.added_by
	LEFT JOIN principals rb ON rb.id = b.removed_by`

func scanEntries(rows pgx.Rows) ([]Entry, error) {
	defer rows.Close()
	var out []Entry
	for rows.Next() {
		var e Entry
		var k string
		if err := rows.Scan(&e.ID, &e.OrgID, &k, &e.Name, &e.Email, &e.Domain, &e.Reason, &e.AddedBy, &e.AddedByName,
			&e.AddedAt, &e.RemovedAt, &e.RemovedBy, &e.RemovedByName); err != nil {
			return nil, err
		}
		e.Kind = Kind(k)
		out = append(out, e)
	}
	return out, rows.Err()
}

// List returns the entries, newest first. Removed ones come only when asked for.
func (s *Service) List(ctx context.Context, orgID string, withRemoved bool) ([]Entry, error) {
	q := selectEntry + ` WHERE b.org_id = $1`
	if !withRemoved {
		q += ` AND b.removed_at IS NULL`
	}
	rows, err := s.db.Query(ctx, q+` ORDER BY b.added_at DESC, b.id`, orgID)
	if err != nil {
		return nil, fmt.Errorf("blocklist: read the list: %w", err)
	}
	return scanEntries(rows)
}

// Active returns the entries that block now.
func (s *Service) Active(ctx context.Context, orgID string) ([]Entry, error) {
	return s.List(ctx, orgID, false)
}

// ActiveAll returns the entries that block now in every organisation. The marketing app is one for the whole
// installation, so what any organisation blocked is not mailed from it.
func (s *Service) ActiveAll(ctx context.Context) ([]Entry, error) {
	rows, err := s.db.Query(ctx, selectEntry+` WHERE b.removed_at IS NULL ORDER BY b.added_at DESC, b.id`)
	if err != nil {
		return nil, fmt.Errorf("blocklist: read the list: %w", err)
	}
	return scanEntries(rows)
}

// Input is what an admin fills in to block somebody.
type Input struct {
	Kind   Kind
	Name   string
	Email  string
	Domain string
	Reason string
}

func (in Input) clean() (Input, error) {
	in.Name, in.Reason = strings.TrimSpace(in.Name), strings.TrimSpace(in.Reason)
	switch in.Kind {
	case Person:
		in.Email = NormalizeEmail(in.Email)
		in.Domain = ""
		if in.Name == "" || !strings.Contains(in.Email, "@") || strings.HasSuffix(in.Email, "@") || strings.HasPrefix(in.Email, "@") {
			return in, fmt.Errorf("%w: a person needs a name and an email address", ErrInvalid)
		}
	case Company:
		in.Domain = NormalizeDomain(in.Domain)
		in.Email = ""
		if in.Name == "" && in.Domain == "" {
			return in, fmt.Errorf("%w: a company needs a name or an email domain", ErrInvalid)
		}
		if in.Domain != "" && !strings.Contains(in.Domain, ".") {
			return in, fmt.Errorf("%w: the domain should look like example.com", ErrInvalid)
		}
	default:
		return in, fmt.Errorf("%w: choose a person or a company", ErrInvalid)
	}
	return in, nil
}

func (s *Service) mayChange(ctx context.Context, orgID, actor string) error {
	if s.az == nil {
		return ErrNotAdmin
	}
	ok, err := s.az.IsAdmin(ctx, orgID, actor)
	if err != nil {
		return fmt.Errorf("blocklist: check who you are: %w", err)
	}
	if !ok {
		return ErrNotAdmin
	}
	return nil
}

func detail(e Entry) map[string]any {
	return map[string]any{"kind": string(e.Kind), "name": e.Name, "email": e.Email, "domain": e.Domain, "reason": e.Reason}
}

// Add puts a person or a company on the list. An admin does it, and the audit log says who.
func (s *Service) Add(ctx context.Context, orgID, actor string, in Input) (*Entry, error) {
	if err := s.mayChange(ctx, orgID, actor); err != nil {
		return nil, err
	}
	in, err := in.clean()
	if err != nil {
		return nil, err
	}
	id := uuid.NewString()
	err = pgx.BeginFunc(ctx, s.db, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, `INSERT INTO blocklist_entries (id, org_id, kind, name, email, domain, reason, added_by)
			VALUES ($1,$2,$3,$4,$5,$6,$7,$8)`, id, orgID, string(in.Kind), in.Name, in.Email, in.Domain, in.Reason, actor); err != nil {
			return err
		}
		return audit.Record(ctx, tx, audit.Entry{OrgID: orgID, ActorID: actor, Action: audit.ActionBlocklistAdd,
			EntityType: "blocklist_entry", EntityID: id,
			After: detail(Entry{Kind: in.Kind, Name: in.Name, Email: in.Email, Domain: in.Domain, Reason: in.Reason})})
	})
	var pe *pgconn.PgError
	if errors.As(err, &pe) && pe.Code == "23505" {
		return nil, ErrExists
	}
	if err != nil {
		return nil, fmt.Errorf("blocklist: add: %w", err)
	}
	return s.Get(ctx, orgID, id)
}

// Get reads one entry, active or removed.
func (s *Service) Get(ctx context.Context, orgID, id string) (*Entry, error) {
	if _, err := uuid.Parse(id); err != nil {
		return nil, ErrNotFound
	}
	rows, err := s.db.Query(ctx, selectEntry+` WHERE b.org_id = $1 AND b.id = $2`, orgID, id)
	if err != nil {
		return nil, err
	}
	list, err := scanEntries(rows)
	if err != nil {
		return nil, err
	}
	if len(list) == 0 {
		return nil, ErrNotFound
	}
	return &list[0], nil
}

// Remove takes an entry off the list. The row stays, with who removed it and when.
func (s *Service) Remove(ctx context.Context, orgID, actor, id string) error {
	if err := s.mayChange(ctx, orgID, actor); err != nil {
		return err
	}
	e, err := s.Get(ctx, orgID, id)
	if err != nil {
		return err
	}
	if !e.Active() {
		return ErrNotFound
	}
	return pgx.BeginFunc(ctx, s.db, func(tx pgx.Tx) error {
		tag, err := tx.Exec(ctx, `UPDATE blocklist_entries SET removed_at = now(), removed_by = $3
			WHERE org_id = $1 AND id = $2 AND removed_at IS NULL`, orgID, id, actor)
		if err != nil {
			return err
		}
		if tag.RowsAffected() == 0 {
			return ErrNotFound
		}
		return audit.Record(ctx, tx, audit.Entry{OrgID: orgID, ActorID: actor, Action: audit.ActionBlocklistRemove,
			EntityType: "blocklist_entry", EntityID: id, Before: detail(*e)})
	})
}

// Check refuses a target that is on the list. It returns a *BlockedError naming who is blocked, or nil.
func (s *Service) Check(ctx context.Context, orgID string, t Target) error {
	entries, err := s.Active(ctx, orgID)
	if err != nil {
		return err
	}
	return refusal(entries, t)
}

func refusal(entries []Entry, t Target) error {
	if e := First(entries, t); e != nil {
		who := ""
		if len(t.Emails) > 0 {
			who = t.Emails[0]
			for _, a := range t.Emails {
				if (Entry{Kind: e.Kind, Email: e.Email, Domain: e.Domain, Name: e.Name}).Matches(Target{Emails: []string{a}}) {
					who = NormalizeEmail(a)
					break
				}
			}
		}
		if who == "" {
			who = t.Name
		}
		if who == "" {
			who = e.Covers()
		}
		return &BlockedError{Entry: *e, Who: who}
	}
	return nil
}

// CheckEmails refuses a send when any recipient is blocked. Nothing is sent to the others either: one message, one answer.
func (s *Service) CheckEmails(ctx context.Context, orgID string, addrs ...string) error {
	entries, err := s.Active(ctx, orgID)
	if err != nil || len(entries) == 0 {
		return err
	}
	for _, a := range addrs {
		if a = strings.TrimSpace(a); a == "" {
			continue
		}
		if err := refusal(entries, Target{Emails: []string{a}}); err != nil {
			return err
		}
	}
	return nil
}

// CheckEmailsAll is CheckEmails against every organisation's list, for the one marketing app the installation shares.
func (s *Service) CheckEmailsAll(ctx context.Context, addrs ...string) error {
	entries, err := s.ActiveAll(ctx)
	if err != nil || len(entries) == 0 {
		return err
	}
	for _, a := range addrs {
		if err := refusal(entries, Target{Emails: []string{a}}); err != nil {
			return err
		}
	}
	return nil
}

// ForContact is the entry that covers a contact, through its address, its other addresses, or its company. Nil when none.
func (s *Service) ForContact(ctx context.Context, orgID, contactID string) (*Entry, error) {
	if _, err := uuid.Parse(contactID); err != nil {
		return nil, nil
	}
	var name, email, company, domain string
	var extra []string
	err := s.db.QueryRow(ctx, `SELECT c.name, c.email, c.extra_emails, coalesce(co.name,''), coalesce(co.domain,'')
		FROM contacts c
		LEFT JOIN companies co ON co.id = c.company_id AND co.deleted_at IS NULL
		WHERE c.org_id = $1 AND c.id = $2`, orgID, contactID).Scan(&name, &email, &extra, &company, &domain)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("blocklist: read the contact: %w", err)
	}
	entries, err := s.Active(ctx, orgID)
	if err != nil || len(entries) == 0 {
		return nil, err
	}
	return First(entries, Target{Name: name, Emails: append([]string{email}, extra...), Company: company, Domain: domain}), nil
}

// ForCompany is the entry that covers a company, through its domain or its name, or the address of any person on it.
func (s *Service) ForCompany(ctx context.Context, orgID, companyID string) (*Entry, error) {
	if _, err := uuid.Parse(companyID); err != nil {
		return nil, nil
	}
	var name, domain string
	err := s.db.QueryRow(ctx, `SELECT name, domain FROM companies WHERE org_id = $1 AND id = $2`, orgID, companyID).Scan(&name, &domain)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("blocklist: read the company: %w", err)
	}
	entries, err := s.Active(ctx, orgID)
	if err != nil || len(entries) == 0 {
		return nil, err
	}
	// A company is blocked as a company, by name or domain. A person on it who is blocked by name or address
	// is blocked as a person and is not the company's mark.
	return First(entries, Target{Name: name, Company: name, Domain: domain}), nil
}

// ForDeal is the entry that covers the deal's company or its contact.
func (s *Service) ForDeal(ctx context.Context, orgID, dealID string) (*Entry, error) {
	if _, err := uuid.Parse(dealID); err != nil {
		return nil, nil
	}
	var company, contact *string
	err := s.db.QueryRow(ctx, `SELECT company_id::text, contact_id::text FROM deals WHERE org_id = $1 AND id = $2`, orgID, dealID).Scan(&company, &contact)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("blocklist: read the deal: %w", err)
	}
	if company != nil {
		if e, err := s.ForCompany(ctx, orgID, *company); err != nil || e != nil {
			return e, err
		}
	}
	if contact != nil {
		return s.ForContact(ctx, orgID, *contact)
	}
	return nil, nil
}
