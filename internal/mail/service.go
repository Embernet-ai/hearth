// Package mail is Hearth's mailbox: each person reads and sends mail from their own address on the company's own mail
// server (Mox, the EmberNet mail app, or any server that speaks IMAP and SMTP). The administrator says where the server
// is; each person connects their own mailbox, and their password is sealed with the install's key.
//
// A delete here archives: a message moves to the Archive folder and stays there.
package mail

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/Embernet-ai/hearth/internal/audit"
	"github.com/Embernet-ai/hearth/internal/platform/secret"
)

var (
	// ErrNotAdmin is a server change by somebody who is not an admin.
	ErrNotAdmin = errors.New("only an admin does that")
	// ErrInvalid is input that cannot be used; the wrapped text says why.
	ErrInvalid = errors.New("that is not valid")
	// ErrNotConfigured is an organisation whose administrator has not set a mail server yet.
	ErrNotConfigured = errors.New("mail is not set up yet: an admin adds the mail server in settings")
	// ErrNoMailbox is a person who has not connected a mailbox.
	ErrNoMailbox = errors.New("connect your mailbox first")
)

// Authorizer says whether somebody is an admin.
type Authorizer interface {
	IsAdmin(ctx context.Context, orgID, principalID string) (bool, error)
}

// Service is mail on Postgres.
type Service struct {
	db  *pgxpool.Pool
	az  Authorizer
	box *secret.Box
	// fallback is the server an install is given when it has the mail server app beside it: used until an admin saves their own.
	fallback *Server
}

// New builds the service. The box seals each person's mailbox password.
func New(db *pgxpool.Pool, az Authorizer, box *secret.Box) *Service {
	return &Service{db: db, az: az, box: box}
}

// SetDefault gives the service a server to use when an organisation has saved none (the Mox app installed beside Hearth).
func (s *Service) SetDefault(v Server) { s.fallback = &v }

func invalid(format string, a ...any) error {
	return fmt.Errorf("%w: %s", ErrInvalid, fmt.Sprintf(format, a...))
}

func (s *Service) record(ctx context.Context, tx pgx.Tx, org, actor, action, typ, id string, after any) error {
	return audit.Record(ctx, tx, audit.Entry{OrgID: org, ActorID: actor, Action: action, EntityType: typ, EntityID: id, After: after})
}

func sealCtx(org, principal string) string { return "mail:" + org + ":" + principal }

func validSecurity(v string) bool { return v == "tls" || v == "starttls" || v == "none" }

// SetServer saves where the organisation's mail server is. Admin only, and audited.
func (s *Service) SetServer(ctx context.Context, org, actor string, v Server) error {
	if s.az == nil || actor == "" {
		return ErrNotAdmin
	}
	ok, err := s.az.IsAdmin(ctx, org, actor)
	if err != nil {
		return fmt.Errorf("mail: check who you are: %w", err)
	}
	if !ok {
		return ErrNotAdmin
	}
	v.IMAPHost, v.SMTPHost = strings.TrimSpace(v.IMAPHost), strings.TrimSpace(v.SMTPHost)
	if v.IMAPHost == "" || v.SMTPHost == "" {
		return invalid("give the mail server's name for reading and for sending")
	}
	if v.IMAPPort < 1 || v.IMAPPort > 65535 || v.SMTPPort < 1 || v.SMTPPort > 65535 {
		return invalid("a port is a number from 1 to 65535")
	}
	if !validSecurity(v.IMAPSecurity) || !validSecurity(v.SMTPSecurity) {
		return invalid("security is tls, starttls or none")
	}
	tx, err := s.db.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx) //nolint:errcheck
	if _, err := tx.Exec(ctx, `INSERT INTO mail_settings (org_id, imap_host, imap_port, imap_security, smtp_host, smtp_port, smtp_security, updated_by)
		VALUES ($1,$2,$3,$4,$5,$6,$7,$8)
		ON CONFLICT (org_id) DO UPDATE SET imap_host=$2, imap_port=$3, imap_security=$4, smtp_host=$5, smtp_port=$6, smtp_security=$7, updated_by=$8, updated_at=now()`,
		org, v.IMAPHost, v.IMAPPort, v.IMAPSecurity, v.SMTPHost, v.SMTPPort, v.SMTPSecurity, actor); err != nil {
		return err
	}
	if err := s.record(ctx, tx, org, actor, "mail.server.set", "mail_settings", org, v); err != nil {
		return err
	}
	return tx.Commit(ctx)
}

// GetServer is the organisation's mail server.
func (s *Service) GetServer(ctx context.Context, org string) (Server, error) {
	var v Server
	err := s.db.QueryRow(ctx, `SELECT imap_host, imap_port, imap_security, smtp_host, smtp_port, smtp_security FROM mail_settings WHERE org_id=$1`, org).
		Scan(&v.IMAPHost, &v.IMAPPort, &v.IMAPSecurity, &v.SMTPHost, &v.SMTPPort, &v.SMTPSecurity)
	if errors.Is(err, pgx.ErrNoRows) {
		if s.fallback != nil {
			return *s.fallback, nil
		}
		return v, ErrNotConfigured
	}
	return v, err
}

// Connect signs the person in to their mailbox to prove it, then keeps the address and the sealed password. A person
// has one mailbox; connecting again replaces it, and the old one is archived.
func (s *Service) Connect(ctx context.Context, org, principal, address, password string) error {
	address = strings.TrimSpace(address)
	if !strings.Contains(address, "@") || password == "" {
		return invalid("give your address and its password")
	}
	srv, err := s.GetServer(ctx, org)
	if err != nil {
		return err
	}
	if err := srv.Check(address, password); err != nil {
		return err
	}
	sealed, err := s.box.SealString(password, sealCtx(org, principal))
	if err != nil {
		return fmt.Errorf("mail: seal the password: %w", err)
	}
	tx, err := s.db.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx) //nolint:errcheck
	if _, err := tx.Exec(ctx, `UPDATE mail_accounts SET archived_at=now() WHERE org_id=$1 AND principal_id=$2 AND archived_at IS NULL`, org, principal); err != nil {
		return err
	}
	id := uuid.NewString()
	if _, err := tx.Exec(ctx, `INSERT INTO mail_accounts (id, org_id, principal_id, address, secret) VALUES ($1,$2,$3,$4,$5)`, id, org, principal, address, sealed); err != nil {
		return err
	}
	if err := s.record(ctx, tx, org, principal, "mail.connect", "mail_account", id, map[string]string{"address": address}); err != nil {
		return err
	}
	return tx.Commit(ctx)
}

// Disconnect archives the person's mailbox connection. The mail itself stays on the server.
func (s *Service) Disconnect(ctx context.Context, org, principal string) error {
	tx, err := s.db.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx) //nolint:errcheck
	tag, err := tx.Exec(ctx, `UPDATE mail_accounts SET archived_at=now() WHERE org_id=$1 AND principal_id=$2 AND archived_at IS NULL`, org, principal)
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		return ErrNoMailbox
	}
	if err := s.record(ctx, tx, org, principal, "mail.disconnect", "mail_account", principal, nil); err != nil {
		return err
	}
	return tx.Commit(ctx)
}

// Address is the person's connected address, and whether they have one.
func (s *Service) Address(ctx context.Context, org, principal string) (string, bool, error) {
	var a string
	err := s.db.QueryRow(ctx, `SELECT address FROM mail_accounts WHERE org_id=$1 AND principal_id=$2 AND archived_at IS NULL`, org, principal).Scan(&a)
	if errors.Is(err, pgx.ErrNoRows) {
		return "", false, nil
	}
	return a, err == nil, err
}

// creds is the server and the person's own sign-in.
func (s *Service) creds(ctx context.Context, org, principal string) (Server, string, string, error) {
	srv, err := s.GetServer(ctx, org)
	if err != nil {
		return srv, "", "", err
	}
	var addr string
	var sealed []byte
	err = s.db.QueryRow(ctx, `SELECT address, secret FROM mail_accounts WHERE org_id=$1 AND principal_id=$2 AND archived_at IS NULL`, org, principal).Scan(&addr, &sealed)
	if errors.Is(err, pgx.ErrNoRows) {
		return srv, "", "", ErrNoMailbox
	}
	if err != nil {
		return srv, "", "", err
	}
	pw, err := s.box.OpenString(sealed, sealCtx(org, principal))
	if err != nil {
		return srv, "", "", fmt.Errorf("mail: open the saved password: %w", err)
	}
	return srv, addr, pw, nil
}

// Folders lists the person's folders.
func (s *Service) Folders(ctx context.Context, org, principal string) ([]Folder, error) {
	srv, a, p, err := s.creds(ctx, org, principal)
	if err != nil {
		return nil, err
	}
	return srv.Folders(a, p)
}

// List is one page of a folder, newest first, and the folder's total.
func (s *Service) List(ctx context.Context, org, principal, folder string, offset, limit int) ([]Summary, int, error) {
	srv, a, p, err := s.creds(ctx, org, principal)
	if err != nil {
		return nil, 0, err
	}
	if folder == "" {
		folder = "Inbox"
	}
	return srv.List(a, p, folder, offset, limit)
}

// Peek opens one message for somebody other than its owner's eyes, and leaves it as unread as it was.
func (s *Service) Peek(ctx context.Context, org, principal, folder string, uid uint32) (Message, error) {
	srv, a, p, err := s.creds(ctx, org, principal)
	if err != nil {
		return Message{}, err
	}
	if folder == "" {
		folder = "Inbox"
	}
	return srv.Peek(a, p, folder, uid)
}

// Read opens one message and marks it seen.
func (s *Service) Read(ctx context.Context, org, principal, folder string, uid uint32) (Message, error) {
	srv, a, p, err := s.creds(ctx, org, principal)
	if err != nil {
		return Message{}, err
	}
	if folder == "" {
		folder = "Inbox"
	}
	return srv.Read(a, p, folder, uid)
}

// Archive moves a message to the Archive folder.
func (s *Service) Archive(ctx context.Context, org, principal, folder string, uid uint32) error {
	srv, a, p, err := s.creds(ctx, org, principal)
	if err != nil {
		return err
	}
	if folder == "" {
		folder = "Inbox"
	}
	return srv.Archive(a, p, folder, uid)
}

// Send submits a message as the person and writes it to the audit log, by address and subject, never the body.
func (s *Service) Send(ctx context.Context, org, principal string, o Outgoing) error {
	srv, a, p, err := s.creds(ctx, org, principal)
	if err != nil {
		return err
	}
	if err := srv.Send(a, p, o); err != nil {
		return err
	}
	tx, err := s.db.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx) //nolint:errcheck
	if err := s.record(ctx, tx, org, principal, "mail.send", "mail_account", principal, map[string]any{"from": a, "to": o.To, "cc": o.Cc, "subject": o.Subject}); err != nil {
		return err
	}
	return tx.Commit(ctx)
}

// Append files a raw RFC 822 message in the person's mailbox, in the folder named, as received at when. It is how an
// import from another suite lands, and the person sees it the way they see any mail.
func (s *Service) Append(ctx context.Context, org, principal, folder string, raw []byte, when time.Time, seen bool) error {
	srv, a, p, err := s.creds(ctx, org, principal)
	if err != nil {
		return err
	}
	if folder == "" {
		folder = "Inbox"
	}
	return srv.Append(a, p, folder, raw, when, seen)
}

// Search finds mail in the person's mailbox by text and date, newest first.
func (s *Service) Search(ctx context.Context, org, principal, folder, text string, from, to time.Time, limit int) ([]Summary, error) {
	srv, a, p, err := s.creds(ctx, org, principal)
	if err != nil {
		return nil, err
	}
	if folder == "" {
		folder = "Inbox"
	}
	return srv.Search(a, p, folder, text, from, to, limit)
}

// FolderHit is a message found by SearchAll, with the folder it sits in.
type FolderHit struct {
	Folder string
	Summary
}

// SearchAll finds mail in every folder of the person's mailbox, Archive, Drafts, Sent, Junk, Trash and any folder they made
// included, because a search for everything a person has on a subject has to look everywhere it could be. A folder the server
// does not hold is skipped.
func (s *Service) SearchAll(ctx context.Context, org, principal, text string, from, to time.Time, limit int) ([]FolderHit, error) {
	srv, a, p, err := s.creds(ctx, org, principal)
	if err != nil {
		return nil, err
	}
	folders, err := srv.Folders(a, p)
	if err != nil {
		return nil, err
	}
	var out []FolderHit
	for _, f := range folders {
		found, err := srv.Search(a, p, f.Name, text, from, to, limit)
		if errors.Is(err, ErrNoFolder) {
			continue
		}
		if err != nil {
			return nil, err
		}
		for _, h := range found {
			out = append(out, FolderHit{Folder: f.Name, Summary: h})
		}
	}
	return out, nil
}
