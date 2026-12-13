// Package workspace is the part of Hearth that replaces the rest of a hosted office suite: retention and legal hold with an
// eDiscovery export, the usage report, the device list, booking pages and rooms, and the team wiki.
//
// Everything here follows the house rules: a delete archives and restores, every change an admin makes is written to the audit
// log in the same transaction, and a feature is on the moment it is installed.
package workspace

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/Embernet-ai/hearth/internal/audit"
)

var (
	// ErrNotAdmin is an admin-only change by somebody who is not an admin.
	ErrNotAdmin = errors.New("only an admin does that")
	// ErrInvalid is input that cannot be used; the wrapped text says why.
	ErrInvalid = errors.New("that is not valid")
	// ErrNotFound is something that does not exist in this organisation.
	ErrNotFound = errors.New("not found")
	// ErrConflict is something that is already taken, such as a slot or a slug.
	ErrConflict = errors.New("that is already taken")
)

// Authorizer says whether somebody is an admin.
type Authorizer interface {
	IsAdmin(ctx context.Context, orgID, principalID string) (bool, error)
}

// Blocker refuses a blocked address. The block list satisfies it.
type Blocker interface {
	CheckEmails(ctx context.Context, orgID string, addrs ...string) error
}

// Service is the workspace suite on Postgres.
type Service struct {
	db     *pgxpool.Pool
	az     Authorizer
	blocks Blocker
	mail   MailSearcher
}

// MailSearcher searches one person's mailbox on the company's own mail server. A matter's search uses it to reach mail that is not
// stored in Hearth's own tables, so the search returns every email and not only the copies Hearth keeps. Nil leaves mail out.
type MailSearcher interface {
	SearchMail(ctx context.Context, orgID, principalID, text string, from, to time.Time, limit int) ([]MailHit, error)
}

// MailHit is one message a mailbox search found.
type MailHit struct {
	ID      string
	From    string
	Subject string
	When    time.Time
}

// WithMail lets a matter's search reach the mailboxes on the company's mail server.
func (s *Service) WithMail(m MailSearcher) *Service { s.mail = m; return s }

// New builds the service. Blocks may be nil.
func New(db *pgxpool.Pool, az Authorizer, blocks Blocker) *Service {
	return &Service{db: db, az: az, blocks: blocks}
}

func invalid(format string, a ...any) error {
	return fmt.Errorf("%w: %s", ErrInvalid, fmt.Sprintf(format, a...))
}

func (s *Service) admin(ctx context.Context, orgID, actor string) error {
	if s.az == nil || actor == "" {
		return ErrNotAdmin
	}
	ok, err := s.az.IsAdmin(ctx, orgID, actor)
	if err != nil {
		return fmt.Errorf("workspace: check who you are: %w", err)
	}
	if !ok {
		return ErrNotAdmin
	}
	return nil
}

// IsAdmin reports whether the person is an admin.
func (s *Service) IsAdmin(ctx context.Context, orgID, actor string) bool {
	return s.admin(ctx, orgID, actor) == nil
}

// tx runs f in a transaction.
func (s *Service) tx(ctx context.Context, f func(tx pgx.Tx) error) error {
	tx, err := s.db.Begin(ctx)
	if err != nil {
		return fmt.Errorf("workspace: begin: %w", err)
	}
	defer tx.Rollback(ctx) //nolint:errcheck
	if err := f(tx); err != nil {
		return err
	}
	return tx.Commit(ctx)
}

func record(ctx context.Context, tx pgx.Tx, orgID, actor, action, entityType, entityID string, after any) error {
	return audit.Record(ctx, tx, audit.Entry{OrgID: orgID, ActorID: actor, Action: action, EntityType: entityType, EntityID: entityID, After: after})
}

func clean(s string) string { return strings.TrimSpace(s) }
