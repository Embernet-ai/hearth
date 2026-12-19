package mailtools

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/Embernet-ai/hearth/internal/audit"
	"github.com/Embernet-ai/hearth/internal/mail"
	"github.com/Embernet-ai/hearth/internal/moxadmin"
)

var (
	// ErrNotAdmin is a group address change by somebody who is not an admin.
	ErrNotAdmin = errors.New("only an admin does that")
	// ErrInvalid is input that cannot be used; the wrapped text says why.
	ErrInvalid = errors.New("that is not valid")
	// ErrNotFound is a template or list that is not there, or not the person's.
	ErrNotFound = errors.New("not found")
)

func invalid(f string, a ...any) error { return fmt.Errorf("%w: %s", ErrInvalid, fmt.Sprintf(f, a...)) }

// Mailer is the mailbox: it sends as the person and says what their address is.
type Mailer interface {
	Send(ctx context.Context, org, principal string, o mail.Outgoing) error
	Address(ctx context.Context, org, principal string) (string, bool, error)
}

// Directory is where a group address's members come from.
type Directory interface {
	// TeamAddresses is the mailbox address of each member of a team who has connected one.
	TeamAddresses(ctx context.Context, org, teamID string) ([]string, error)
	// AudienceRecipients is the people on a CRM audience list who have an address.
	AudienceRecipients(ctx context.Context, org, key string) ([]Person, error)
}

// Authorizer says whether somebody is an admin.
type Authorizer interface {
	IsAdmin(ctx context.Context, orgID, principalID string) (bool, error)
}

// Service is templates, merge and group addresses.
type Service struct {
	db     *pgxpool.Pool
	mail   Mailer
	mox    *moxadmin.Client
	dir    Directory
	az     Authorizer
	domain string
	pause  time.Duration
}

// New builds the service. mox may be an unconfigured client: group addresses then answer that the mail server app is not installed.
func New(db *pgxpool.Pool, m Mailer, mox *moxadmin.Client, dir Directory, az Authorizer, domain string) *Service {
	return &Service{db: db, mail: m, mox: mox, dir: dir, az: az, domain: strings.ToLower(strings.TrimSpace(domain)), pause: 150 * time.Millisecond}
}

// Domain is the mail domain group addresses are made on.
func (s *Service) Domain() string { return s.domain }

// ListsOn reports whether group addresses can be managed here.
func (s *Service) ListsOn() bool { return s != nil && s.mox.On() && s.domain != "" }

func (s *Service) admin(ctx context.Context, org, who string) error {
	if s.az == nil || who == "" {
		return ErrNotAdmin
	}
	ok, err := s.az.IsAdmin(ctx, org, who)
	if err != nil {
		return err
	}
	if !ok {
		return ErrNotAdmin
	}
	return nil
}

func (s *Service) rec(ctx context.Context, tx pgx.Tx, org, actor, action, typ, id string, after any) error {
	return audit.Record(ctx, tx, audit.Entry{OrgID: org, ActorID: actor, Action: action, EntityType: typ, EntityID: id, After: after})
}

// ---- templates ----------------------------------------------------------------------------------------------------------------

// Template is saved subject and body text, shared with everybody or one person's own.
type Template struct {
	ID, Name, Subject, Body string
	Shared                  bool
	Mine                    bool
	UpdatedAt               time.Time
}

// Templates are the shared ones and the person's own, by name.
func (s *Service) Templates(ctx context.Context, org, who string) ([]Template, error) {
	rows, err := s.db.Query(ctx, `SELECT id, name, subject, body, owner_id IS NULL, owner_id = $2, updated_at FROM mail_templates
		WHERE org_id=$1 AND archived_at IS NULL AND (owner_id IS NULL OR owner_id=$2) ORDER BY lower(name)`, org, who)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Template
	for rows.Next() {
		var t Template
		var mine *bool
		if err := rows.Scan(&t.ID, &t.Name, &t.Subject, &t.Body, &t.Shared, &mine, &t.UpdatedAt); err != nil {
			return nil, err
		}
		t.Mine = mine != nil && *mine
		out = append(out, t)
	}
	return out, rows.Err()
}

// SaveTemplate makes a template, or changes one by id. A shared template is an admin's to make and change; a person's own is theirs.
func (s *Service) SaveTemplate(ctx context.Context, org, who, id string, t Template) (string, error) {
	t.Name = strings.TrimSpace(t.Name)
	if t.Name == "" {
		return "", invalid("give the template a name")
	}
	if u := Unknown(t.Subject + " " + t.Body); len(u) > 0 {
		return "", invalid("{{%s}} is not a field; use %s", u[0], "{{"+strings.Join(Fields, "}}, {{")+"}}")
	}
	if t.Shared {
		if err := s.admin(ctx, org, who); err != nil {
			return "", err
		}
	}
	owner := who
	if t.Shared {
		owner = ""
	}
	tx, err := s.db.Begin(ctx)
	if err != nil {
		return "", err
	}
	defer tx.Rollback(ctx) //nolint:errcheck
	if id == "" {
		id = uuid.NewString()
		_, err = tx.Exec(ctx, `INSERT INTO mail_templates (id, org_id, owner_id, name, subject, body, created_by) VALUES ($1,$2,NULLIF($3,'')::uuid,$4,$5,$6,$7)`,
			id, org, owner, t.Name, t.Subject, t.Body, who)
	} else {
		var tag pgconn.CommandTag
		tag, err = tx.Exec(ctx, `UPDATE mail_templates SET name=$3, subject=$4, body=$5, updated_at=now()
			WHERE id=$1 AND org_id=$2 AND archived_at IS NULL AND (owner_id=$6 OR (owner_id IS NULL AND $7))`, id, org, t.Name, t.Subject, t.Body, who, t.Shared)
		if err == nil && tag.RowsAffected() == 0 {
			return "", ErrNotFound
		}
	}
	if err != nil {
		return "", err
	}
	if err := s.rec(ctx, tx, org, who, "mail.template.save", "mail_template", id, map[string]any{"name": t.Name, "shared": t.Shared}); err != nil {
		return "", err
	}
	return id, tx.Commit(ctx)
}

// ArchiveTemplate takes a template away from the pickers; the row stays.
func (s *Service) ArchiveTemplate(ctx context.Context, org, who, id string) error {
	admin := s.admin(ctx, org, who) == nil
	tag, err := s.db.Exec(ctx, `UPDATE mail_templates SET archived_at=now() WHERE id=$1 AND org_id=$2 AND archived_at IS NULL AND (owner_id=$3 OR (owner_id IS NULL AND $4))`, id, org, who, admin)
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		return ErrNotFound
	}
	return nil
}

func (s *Service) template(ctx context.Context, org, who, id string) (*Template, error) {
	ts, err := s.Templates(ctx, org, who)
	if err != nil {
		return nil, err
	}
	for i := range ts {
		if ts[i].ID == id {
			return &ts[i], nil
		}
	}
	return nil, ErrNotFound
}

// ---- merge --------------------------------------------------------------------------------------------------------------------

// MergeResult is what a merge did.
type MergeResult struct {
	Sent   int
	Failed []string
}

// Merge sends the subject and body to each person with their own fields filled in, from the sender's own mailbox, one message each.
// A template id may stand in for the subject and body. The send is written to the audit log once, with the count.
func (s *Service) Merge(ctx context.Context, org, who, templateID, subject, body string, people []Person) (*MergeResult, error) {
	if templateID != "" {
		t, err := s.template(ctx, org, who, templateID)
		if err != nil {
			return nil, err
		}
		subject, body = t.Subject, t.Body
	}
	if strings.TrimSpace(subject) == "" || strings.TrimSpace(body) == "" {
		return nil, invalid("a merge needs a subject and a message")
	}
	if u := Unknown(subject + " " + body); len(u) > 0 {
		return nil, invalid("{{%s}} is not a field; use %s", u[0], "{{"+strings.Join(Fields, "}}, {{")+"}}")
	}
	if len(people) == 0 {
		return nil, invalid("give at least one person to send to")
	}
	if len(people) > MaxMerge {
		return nil, invalid("a merge sends to %d people at most", MaxMerge)
	}
	if _, ok, err := s.mail.Address(ctx, org, who); err != nil {
		return nil, err
	} else if !ok {
		return nil, mail.ErrNoMailbox
	}
	res := &MergeResult{}
	for _, p := range people {
		err := s.mail.Send(ctx, org, who, mail.Outgoing{To: []string{p.Email}, Subject: Render(subject, p), Body: Render(body, p)})
		if err != nil {
			if errors.Is(err, mail.ErrNoMailbox) || errors.Is(err, mail.ErrNotConfigured) {
				return res, err
			}
			res.Failed = append(res.Failed, p.Email)
			continue
		}
		res.Sent++
		select {
		case <-ctx.Done():
			return res, ctx.Err()
		case <-time.After(s.pause):
		}
	}
	tx, err := s.db.Begin(ctx)
	if err != nil {
		return res, err
	}
	defer tx.Rollback(ctx) //nolint:errcheck
	if err := s.rec(ctx, tx, org, who, "mail.merge", "mail_account", who, map[string]any{"subject": subject, "sent": res.Sent, "failed": len(res.Failed)}); err != nil {
		return res, err
	}
	return res, tx.Commit(ctx)
}

// ---- group addresses ----------------------------------------------------------------------------------------------------------

// List is a group address Hearth keeps and Mox serves.
type List struct {
	ID, Address, Name, Source string
	Members                   []string
	PostPublic                bool
	Archived                  bool
	SyncedAt                  *time.Time
}

// Lists are the group addresses, newest first, with the archived ones at the end.
func (s *Service) Lists(ctx context.Context, org string) ([]List, error) {
	rows, err := s.db.Query(ctx, `SELECT id, address, name, source, members, post_public, archived_at IS NOT NULL, synced_at FROM mail_lists
		WHERE org_id=$1 ORDER BY archived_at IS NOT NULL, address`, org)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []List
	for rows.Next() {
		var l List
		if err := rows.Scan(&l.ID, &l.Address, &l.Name, &l.Source, &l.Members, &l.PostPublic, &l.Archived, &l.SyncedAt); err != nil {
			return nil, err
		}
		out = append(out, l)
	}
	return out, rows.Err()
}

// Members resolves a source to addresses: team:<id>, audience:<key>, or addresses typed in.
func (s *Service) members(ctx context.Context, org, source, typed string) ([]string, error) {
	switch {
	case strings.HasPrefix(source, "team:"):
		return s.dir.TeamAddresses(ctx, org, strings.TrimPrefix(source, "team:"))
	case strings.HasPrefix(source, "audience:"):
		ps, err := s.dir.AudienceRecipients(ctx, org, strings.TrimPrefix(source, "audience:"))
		if err != nil {
			return nil, err
		}
		var out []string
		for _, p := range ps {
			out = append(out, p.Email)
		}
		return out, nil
	}
	ps, bad := Parse(typed)
	if len(bad) > 0 {
		return nil, invalid("%q is not an address", bad[0])
	}
	var out []string
	for _, p := range ps {
		out = append(out, p.Email)
	}
	return out, nil
}

// CreateList makes a group address on the mail domain from a team, an audience list or typed addresses. Admin only.
func (s *Service) CreateList(ctx context.Context, org, who, localpart, name, source, typed string, postPublic bool) (*List, error) {
	if err := s.admin(ctx, org, who); err != nil {
		return nil, err
	}
	if !s.ListsOn() {
		return nil, moxadmin.ErrOff
	}
	localpart = strings.ToLower(strings.TrimSpace(localpart))
	if localpart == "" || strings.ContainsAny(localpart, " @<>,;\"") {
		return nil, invalid("the address before the @ is letters, numbers and dots")
	}
	name = strings.TrimSpace(name)
	if name == "" {
		name = localpart
	}
	ms, err := s.members(ctx, org, source, typed)
	if err != nil {
		return nil, err
	}
	if len(ms) == 0 {
		return nil, invalid("that source has nobody with an address yet")
	}
	addr := localpart + "@" + s.domain
	if err := s.mox.AddList(ctx, addr, ms, postPublic); err != nil {
		return nil, mapMox(err)
	}
	l := &List{ID: uuid.NewString(), Address: addr, Name: name, Source: source, Members: ms, PostPublic: postPublic}
	tx, err := s.db.Begin(ctx)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback(ctx) //nolint:errcheck
	if _, err := tx.Exec(ctx, `INSERT INTO mail_lists (id, org_id, address, name, source, members, post_public, created_by, synced_at) VALUES ($1,$2,$3,$4,$5,$6,$7,$8,now())`,
		l.ID, org, addr, name, source, ms, postPublic, who); err != nil {
		_ = s.mox.RemoveList(ctx, addr)
		return nil, err
	}
	if err := s.rec(ctx, tx, org, who, "mail.list.create", "mail_list", l.ID, map[string]any{"address": addr, "source": source, "members": len(ms)}); err != nil {
		return nil, err
	}
	return l, tx.Commit(ctx)
}

// SyncList makes the Mox group address match its source again: a team that gained somebody, an audience list that grew.
func (s *Service) SyncList(ctx context.Context, org, who, id string) error {
	if err := s.admin(ctx, org, who); err != nil {
		return err
	}
	if !s.ListsOn() {
		return moxadmin.ErrOff
	}
	var l List
	if err := s.db.QueryRow(ctx, `SELECT address, source, members FROM mail_lists WHERE id=$1 AND org_id=$2 AND archived_at IS NULL`, id, org).Scan(&l.Address, &l.Source, &l.Members); err != nil {
		return ErrNotFound
	}
	ms := l.Members
	if strings.HasPrefix(l.Source, "team:") || strings.HasPrefix(l.Source, "audience:") {
		var err error
		if ms, err = s.members(ctx, org, l.Source, ""); err != nil {
			return err
		}
	}
	if err := s.mox.SetMembers(ctx, l.Address, ms); err != nil {
		return mapMox(err)
	}
	_, err := s.db.Exec(ctx, `UPDATE mail_lists SET members=$3, synced_at=now() WHERE id=$1 AND org_id=$2`, id, org, ms)
	return err
}

// ArchiveList takes the group address off the mail server; Hearth keeps the record and members so RestoreList puts it back.
func (s *Service) ArchiveList(ctx context.Context, org, who, id string) error {
	if err := s.admin(ctx, org, who); err != nil {
		return err
	}
	if !s.ListsOn() {
		return moxadmin.ErrOff
	}
	var addr string
	if err := s.db.QueryRow(ctx, `SELECT address FROM mail_lists WHERE id=$1 AND org_id=$2 AND archived_at IS NULL`, id, org).Scan(&addr); err != nil {
		return ErrNotFound
	}
	if err := s.mox.RemoveList(ctx, addr); err != nil {
		return mapMox(err)
	}
	tx, err := s.db.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx) //nolint:errcheck
	if _, err := tx.Exec(ctx, `UPDATE mail_lists SET archived_at=now() WHERE id=$1 AND org_id=$2`, id, org); err != nil {
		return err
	}
	if err := s.rec(ctx, tx, org, who, "mail.list.archive", "mail_list", id, map[string]any{"address": addr}); err != nil {
		return err
	}
	return tx.Commit(ctx)
}

// RestoreList puts an archived group address back on the mail server with the members it had.
func (s *Service) RestoreList(ctx context.Context, org, who, id string) error {
	if err := s.admin(ctx, org, who); err != nil {
		return err
	}
	if !s.ListsOn() {
		return moxadmin.ErrOff
	}
	var l List
	if err := s.db.QueryRow(ctx, `SELECT address, members, post_public FROM mail_lists WHERE id=$1 AND org_id=$2 AND archived_at IS NOT NULL`, id, org).Scan(&l.Address, &l.Members, &l.PostPublic); err != nil {
		return ErrNotFound
	}
	if err := s.mox.AddList(ctx, l.Address, l.Members, l.PostPublic); err != nil {
		return mapMox(err)
	}
	tx, err := s.db.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx) //nolint:errcheck
	if _, err := tx.Exec(ctx, `UPDATE mail_lists SET archived_at=NULL, synced_at=now() WHERE id=$1 AND org_id=$2`, id, org); err != nil {
		return err
	}
	if err := s.rec(ctx, tx, org, who, "mail.list.restore", "mail_list", id, map[string]any{"address": l.Address}); err != nil {
		return err
	}
	return tx.Commit(ctx)
}

// ---- mailbox aliases ----------------------------------------------------------------------------------------------------------

// Aliases are the extra addresses on the person's own mailbox.
func (s *Service) Aliases(ctx context.Context, org, who string) (account string, aliases []string, err error) {
	account, err = s.account(ctx, org, who)
	if err != nil {
		return "", nil, err
	}
	all, err := s.mox.Aliases(ctx, account)
	if err != nil {
		return account, nil, mapMox(err)
	}
	own, _, _ := s.mail.Address(ctx, org, who)
	for _, a := range all {
		if !strings.EqualFold(a, own) {
			aliases = append(aliases, a)
		}
	}
	return account, aliases, nil
}

// AddAlias gives the person's mailbox another address on the mail domain. Admin only: an address that delivers to somebody is the
// company's to hand out.
func (s *Service) AddAlias(ctx context.Context, org, who, forPerson, localpart string) error {
	if err := s.admin(ctx, org, who); err != nil {
		return err
	}
	if !s.ListsOn() {
		return moxadmin.ErrOff
	}
	localpart = strings.ToLower(strings.TrimSpace(localpart))
	if localpart == "" || strings.ContainsAny(localpart, " @<>,;\"") {
		return invalid("the address before the @ is letters, numbers and dots")
	}
	account, err := s.account(ctx, org, forPerson)
	if err != nil {
		return err
	}
	addr := localpart + "@" + s.domain
	if err := s.mox.AddAlias(ctx, addr, account); err != nil {
		return mapMox(err)
	}
	return s.auditOnly(ctx, org, who, "mail.alias.add", forPerson, map[string]any{"address": addr, "account": account})
}

// RemoveAlias takes an extra address off a mailbox. The mailbox's own login address cannot be removed here.
func (s *Service) RemoveAlias(ctx context.Context, org, who, forPerson, address string) error {
	if err := s.admin(ctx, org, who); err != nil {
		return err
	}
	if !s.ListsOn() {
		return moxadmin.ErrOff
	}
	own, _, _ := s.mail.Address(ctx, org, forPerson)
	if strings.EqualFold(strings.TrimSpace(address), own) {
		return invalid("that is the mailbox's own address")
	}
	if err := s.mox.RemoveAlias(ctx, address); err != nil {
		return mapMox(err)
	}
	return s.auditOnly(ctx, org, who, "mail.alias.remove", forPerson, map[string]any{"address": address})
}

// account is a person's Mox account name: the part of their connected address before the @.
func (s *Service) account(ctx context.Context, org, who string) (string, error) {
	a, ok, err := s.mail.Address(ctx, org, who)
	if err != nil {
		return "", err
	}
	if !ok {
		return "", mail.ErrNoMailbox
	}
	return a[:strings.LastIndex(a, "@")], nil
}

func (s *Service) auditOnly(ctx context.Context, org, who, action, entity string, after any) error {
	tx, err := s.db.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx) //nolint:errcheck
	if err := s.rec(ctx, tx, org, who, action, "mail_account", entity, after); err != nil {
		return err
	}
	return tx.Commit(ctx)
}

// mapMox turns the mail server's refusal into ours, so the page shows its words.
func mapMox(err error) error {
	var me *moxadmin.Error
	if errors.As(err, &me) {
		return invalid("%s", me.Message)
	}
	return err
}
