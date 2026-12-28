package auth

// Adding a second person to an installation.
//
// This lands with views rather than with roles because a view that can be
// shared needs somebody to share it with, and until now the only way to get a
// second account was to configure an identity provider. A self-hosted
// workspace where the owner cannot add a colleague is not a workspace.
//
// Authority is deliberately crude for the moment: the owner is the principal
// who claimed the installation, identified as the earliest one in the org.
// Phase sixteen replaces this with real roles and teams. It is written as one
// function so that when it does, there is exactly one place to change and no
// scattered "if you are the owner" checks to find.

import (
	"context"
	"errors"
	"fmt"
	"sort"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/Embernet-ai/hearth/internal/audit"
)

var (
	// ErrNotOwner is returned when somebody who is neither the owner nor a
	// super admin tries to administer accounts. A super admin sits one step
	// below the owner: they can do anything to anyone except the owner.
	ErrNotOwner = errors.New("only the owner or a super admin can do that")
	// ErrIsOwner is returned when somebody tries to change the owner's own
	// account. Nobody outranks the owner, so nobody can lock them out.
	ErrIsOwner = errors.New("the owner's account cannot be changed by anybody else")
	// ErrIsGuest is returned when somebody tries to make a guest an ordinary contractor or member. A guest stays a guest.
	ErrIsGuest = errors.New("a guest account stays a guest: it is from outside the company")
	// ErrEmailTaken means that address already signs in here.
	ErrEmailTaken = errors.New("that email address already has an account")
	ErrWeak       = errors.New("a password must be at least 12 characters")
	// ErrNoPerson means no such person in this organisation.
	ErrNoPerson = errors.New("no such person")
)

// minPasswordLength is length rather than a composition rule on purpose. A
// rule that demands a symbol produces Passw0rd!, which is worse than a long
// phrase and much harder to remember.
const minPasswordLength = 12

// Person is somebody with an account here.
type Person struct {
	PrincipalID string
	DisplayName string
	Email       string
	Status      string
	IsOwner     bool
	// Contractor marks an account that reaches what it was given and nothing
	// else: no department, and not the open daily reports one.
	Contractor bool
	// ReportsExempt is somebody who never owes a daily report: The Machine does not chase them and no owing count names them. What they
	// do file still counts as filed.
	ReportsExempt bool
	// ReportsExemptUntil is the first day an exempt person owes reports again; empty means the exemption has no end.
	ReportsExemptUntil string
	// HolidayCountry is the country whose federal holidays excuse this person's daily report: US, MX or AR, empty when an admin has not set it.
	HolidayCountry string
	// ReportSpaceID is the department this person's daily reports file into, set by an admin; empty leaves it to the default rule (hearth_report_home).
	ReportSpaceID string
	// ReportApproverID is who approves this person's daily reports, and ReportAutoApprove says their reports are approved the moment they are filed.
	ReportApproverID  string
	ReportAutoApprove bool
	// Guest marks somebody from outside the company who signed in with the guest role.
	Guest bool
	// Phone is the number on file for reaching them, empty when there is none.
	Phone       string
	LastLoginAt *time.Time
	CreatedAt   time.Time
}

// OwnerID returns the principal who claimed this installation.
//
// The earliest user in the org, which is exactly who Setup created and cannot
// be transferred by accident. A tie is impossible in practice and would resolve
// on the id, which is stable, so this never returns two different answers.
//
// Cached, because every page render asks and the answer cannot change: the
// earliest row stays the earliest row. Ownership becoming transferable is a
// phase sixteen problem, and the cache is the second thing to delete when it is.
func (s *Service) OwnerID(ctx context.Context, orgID string) (string, error) {
	if v, ok := s.owners.Load(orgID); ok {
		return v.(string), nil
	}
	var id string
	err := s.db.QueryRow(ctx, `
		SELECT id::text FROM principals
		WHERE org_id = $1 AND kind = 'user'
		ORDER BY created_at, id
		LIMIT 1`, orgID).Scan(&id)
	switch {
	case errors.Is(err, pgx.ErrNoRows):
		return "", errors.New("auth: this org has no users")
	case err != nil:
		return "", fmt.Errorf("auth: resolve owner: %w", err)
	}
	s.owners.Store(orgID, id)
	return id, nil
}

// IsOwner reports whether this principal claimed the installation.
func (s *Service) IsOwner(ctx context.Context, orgID, principalID string) (bool, error) {
	owner, err := s.OwnerID(ctx, orgID)
	if err != nil {
		return false, err
	}
	return owner == principalID, nil
}

// IsAdmin reports whether this principal may administer the installation: the
// owner, or a super admin. The two differ in exactly one place -- a super admin
// cannot act on the owner's own account -- and that is checked where it
// applies, not here.
func (s *Service) IsAdmin(ctx context.Context, orgID, principalID string) (bool, error) {
	owner, err := s.IsOwner(ctx, orgID, principalID)
	if err != nil || owner {
		return owner, err
	}
	if s.subjects == nil {
		return false, nil
	}
	sub, err := s.subjects.SubjectsFor(ctx, orgID, principalID)
	if err != nil {
		return false, err
	}
	return sub.Super(), nil
}

// AddPerson creates a colleague with a local account.
//
// The whole thing is one transaction. A principal with no credential is a row
// nobody can sign in as and nothing cleans up, and it is exactly what a partial
// failure here would leave behind.
func (s *Service) AddPerson(ctx context.Context, orgID, actorID, displayName, email, password string) (string, error) {
	admin, err := s.IsAdmin(ctx, orgID, actorID)
	if err != nil {
		return "", err
	}
	if !admin {
		return "", ErrNotOwner
	}

	displayName = strings.TrimSpace(displayName)
	email = strings.TrimSpace(strings.ToLower(email))
	if email == "" || !strings.Contains(email, "@") {
		return "", errors.New("auth: a valid email address is required")
	}
	if displayName == "" {
		// Better than an empty row in every assignee dropdown.
		displayName, _, _ = strings.Cut(email, "@")
	}
	if len(password) < minPasswordLength {
		return "", ErrWeak
	}
	hash, err := HashPassword(password)
	if err != nil {
		return "", err
	}

	tx, err := s.db.Begin(ctx)
	if err != nil {
		return "", fmt.Errorf("auth: begin: %w", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()

	var taken bool
	if err := tx.QueryRow(ctx,
		`SELECT EXISTS (SELECT 1 FROM local_credentials WHERE email = $1)`, email).Scan(&taken); err != nil {
		return "", fmt.Errorf("auth: check email: %w", err)
	}
	if taken {
		return "", ErrEmailTaken
	}

	principalID := uuid.NewString()
	if _, err := tx.Exec(ctx,
		`INSERT INTO principals (id, org_id, kind, display_name) VALUES ($1,$2,'user',$3)`,
		principalID, orgID, displayName); err != nil {
		return "", fmt.Errorf("auth: create principal: %w", err)
	}
	// must_change_password is set because the owner chose this password and now
	// knows it. The account is usable immediately either way; the flag is what
	// the sign-in path reads to insist on a new one.
	if _, err := tx.Exec(ctx, `
		INSERT INTO local_credentials (principal_id, org_id, email, password_hash, must_change_password)
		VALUES ($1,$2,$3,$4,true)`, principalID, orgID, email, hash); err != nil {
		return "", fmt.Errorf("auth: create credential: %w", err)
	}

	if err := audit.Record(ctx, tx, audit.Entry{
		OrgID: orgID, ActorID: actorID, Action: audit.ActionPersonAdd,
		EntityType: "principal", EntityID: principalID,
		After: map[string]any{"name": displayName, "email": email},
	}); err != nil {
		return "", err
	}

	if err := tx.Commit(ctx); err != nil {
		return "", fmt.Errorf("auth: commit: %w", err)
	}
	return principalID, nil
}

// SetPersonStatus suspends or reinstates an account.
//
// Being able to add a colleague and never remove one is a half-feature, and the
// half that is missing is the one that matters on the day somebody leaves.
// Suspension rather than deletion, because a principal is the foreign key on
// every "who did this" in the database and deleting one would take the history
// with it.
func (s *Service) SetPersonStatus(ctx context.Context, orgID, actorID, principalID, status string) error {
	admin, err := s.IsAdmin(ctx, orgID, actorID)
	if err != nil {
		return err
	}
	if !admin {
		return ErrNotOwner
	}
	if status != "active" && status != "suspended" {
		return fmt.Errorf("auth: %q is not an account status", status)
	}
	// Locking yourself out of your own installation is not a thing anybody
	// means to do, and there is nobody else who could undo it.
	if principalID == actorID {
		return errors.New("auth: you cannot suspend your own account")
	}
	// The one thing a super admin cannot do: touch the owner. The owner is
	// the account that can undo anything else, so it must never be the one
	// that gets locked out.
	ownerID, err := s.OwnerID(ctx, orgID)
	if err != nil {
		return err
	}
	if principalID == ownerID {
		return ErrIsOwner
	}

	return s.setStatus(ctx, orgID, actorID, principalID, status)
}

// setStatus is the part with no owner check in it, so the directory can suspend
// somebody without being the owner. Unexported, and the two callers above and
// in the provisioning path are the only ones: an exported version of this is a
// way to change an account's status with no authority at all.
func (s *Service) setStatus(ctx context.Context, orgID, actorID, principalID, status string) error {
	tx, err := s.db.Begin(ctx)
	if err != nil {
		return fmt.Errorf("auth: begin: %w", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()

	// Read what it was first, in the same transaction. A subquery inside
	// RETURNING would also give the old value, for reasons about snapshots that
	// nobody should have to know to read this.
	var was string
	err = tx.QueryRow(ctx,
		`SELECT status FROM principals
		  WHERE id = $1 AND org_id = $2 AND kind = 'user' FOR UPDATE`,
		principalID, orgID).Scan(&was)
	switch {
	case errors.Is(err, pgx.ErrNoRows):
		return errors.New("auth: no such account")
	case err != nil:
		return fmt.Errorf("auth: read account status: %w", err)
	}
	if _, err := tx.Exec(ctx,
		`UPDATE principals SET status = $1, updated_at = now() WHERE id = $2`,
		status, principalID); err != nil {
		return fmt.Errorf("auth: set account status: %w", err)
	}
	// Suspension has to take effect now rather than in up to thirty days, which
	// is how long an existing session would otherwise keep working.
	var offTeams, offCaps []string
	if status == "suspended" {
		// And off every team in the same step. A team is a grant subject, so a
		// suspended account that stays in one keeps counting everywhere grants
		// are read without a sign-in. Reinstating does NOT put them back: that
		// was an admin's removal, so restoring it is an admin's act, and the
		// names are in the audit entry below for exactly that.
		rows, err := tx.Query(ctx, `
			DELETE FROM team_members m USING teams t
			 WHERE m.team_id = t.id AND m.principal_id = $1 AND t.org_id = $2
			RETURNING t.name`, principalID, orgID)
		if err != nil {
			return fmt.Errorf("auth: take off teams: %w", err)
		}
		for rows.Next() {
			var name string
			if err := rows.Scan(&name); err != nil {
				rows.Close()
				return fmt.Errorf("auth: read removed team: %w", err)
			}
			offTeams = append(offTeams, name)
		}
		rows.Close()
		if err := rows.Err(); err != nil {
			return fmt.Errorf("auth: take off teams: %w", err)
		}
		sort.Strings(offTeams)
		// And every capability grant, in the same step, so a suspended proof admin or
		// leaver cannot leave a super_admin row behind (hcl-a, 2026-12-22). The one
		// grant kept is the last super_admin of an active person: an installation with
		// none has nobody who can appoint one. Reinstating does not restore them; the
		// names are in the audit entry.
		crows, err := tx.Query(ctx, `
			DELETE FROM capability_grants g
			 WHERE g.principal_id = $1 AND g.org_id = $2
			   AND NOT (g.capability = 'super_admin' AND NOT EXISTS (
			        SELECT 1 FROM capability_grants o JOIN principals op ON op.id = o.principal_id
			         WHERE o.org_id = $2 AND o.capability = 'super_admin' AND o.principal_id <> $1 AND op.status = 'active'))
			RETURNING g.capability::text`, principalID, orgID)
		if err != nil {
			return fmt.Errorf("auth: drop capabilities: %w", err)
		}
		for crows.Next() {
			var c string
			if err := crows.Scan(&c); err != nil {
				crows.Close()
				return fmt.Errorf("auth: read dropped capability: %w", err)
			}
			offCaps = append(offCaps, c)
		}
		crows.Close()
		if err := crows.Err(); err != nil {
			return fmt.Errorf("auth: drop capabilities: %w", err)
		}
		sort.Strings(offCaps)
		if _, err := tx.Exec(ctx,
			// impersonated_by too: suspending somebody must also end any
			// playground session they are in, which belongs to their
			// playground self and so would otherwise outlive them.
			`DELETE FROM sessions WHERE principal_id = $1 OR impersonated_by = $1`, principalID); err != nil {
			return fmt.Errorf("auth: revoke sessions: %w", err)
		}
	}
	if err := audit.Record(ctx, tx, audit.Entry{
		OrgID: orgID, ActorID: actorID, Action: audit.ActionPersonStatus,
		EntityType: "principal", EntityID: principalID,
		Before: map[string]any{"status": was},
		After:  afterStatus(status, offTeams, offCaps),
	}); err != nil {
		return err
	}
	return tx.Commit(ctx)
}

// afterStatus is the audit entry's after: the status, and the teams the account
// was taken off when it was suspended.
func afterStatus(status string, offTeams, offCaps []string) map[string]any {
	after := map[string]any{"status": status}
	if len(offCaps) > 0 {
		after["removed_capabilities"] = offCaps
	}
	if len(offTeams) > 0 {
		after["removed_from_teams"] = offTeams
	}
	return after
}

// ChangeOwnPassword lets somebody replace their own password, having proved
// they know the current one.
//
// Requiring the old password is not theatre. Without it, an unattended laptop
// becomes a permanent account takeover instead of a session somebody can
// revoke.
func (s *Service) ChangeOwnPassword(ctx context.Context, principalID, current, next string) error {
	if len(next) < minPasswordLength {
		return ErrWeak
	}
	var hash string
	err := s.db.QueryRow(ctx,
		`SELECT password_hash FROM local_credentials WHERE principal_id = $1`, principalID).Scan(&hash)
	switch {
	case errors.Is(err, pgx.ErrNoRows):
		// A federated account has no password here to change.
		return errors.New("auth: this account signs in through your identity provider")
	case err != nil:
		return fmt.Errorf("auth: load credential: %w", err)
	}

	ok, err := VerifyPassword(hash, current)
	if err != nil {
		return fmt.Errorf("auth: verify password: %w", err)
	}
	if !ok {
		return ErrBadCredentials
	}
	return s.SetPassword(ctx, principalID, next)
}

// MustChangePassword reports whether this account is still on a password
// somebody else chose.
func (s *Service) MustChangePassword(ctx context.Context, principalID string) (bool, error) {
	var must bool
	err := s.db.QueryRow(ctx,
		`SELECT must_change_password FROM local_credentials WHERE principal_id = $1`,
		principalID).Scan(&must)
	switch {
	case errors.Is(err, pgx.ErrNoRows):
		return false, nil
	case err != nil:
		return false, fmt.Errorf("auth: read password state: %w", err)
	}
	return must, nil
}

// People lists everybody with an account, for the owner's admin page.
//
// Federated accounts appear with no email, because their address belongs to the
// identity provider and is only recorded when it has been seen at least once.
func (s *Service) People(ctx context.Context, orgID string) ([]Person, error) {
	owner, err := s.OwnerID(ctx, orgID)
	if err != nil {
		return nil, err
	}
	// last_login_at only ever moves on a local password sign-in -- an SSO
	// login never touches local_credentials at all. What it does touch is
	// user_identities.updated_at, bumped on every federated callback (see
	// oidc.go's link()), so a federated-only account's real activity was
	// already being recorded, just never read here. GREATEST of the two
	// (Postgres skips a NULL side rather than propagating it) is "whichever
	// happened more recently", which is what "last seen" is supposed to mean
	// regardless of which door somebody came in. DISTINCT ON picks the single
	// most recently touched identity per principal, so a person who has
	// linked more than one issuer still produces one row here, not a fan-out.
	rows, err := s.db.Query(ctx, `
		SELECT p.id::text, p.display_name, p.status, p.created_at,
		       COALESCE(lc.email::text, ui.email::text, ''),
		       GREATEST(lc.last_login_at, ui.last_seen), p.contractor, p.guest, p.reports_exempt, COALESCE(to_char(p.reports_exempt_until, 'YYYY-MM-DD'), ''), p.phone, COALESCE(p.report_space_id::text, ''), COALESCE(p.report_approver_id::text, ''), p.report_auto_approve, p.holiday_country
		FROM principals p
		LEFT JOIN local_credentials lc ON lc.principal_id = p.id
		LEFT JOIN (
		    SELECT DISTINCT ON (principal_id) principal_id, email, updated_at AS last_seen
		      FROM user_identities
		     ORDER BY principal_id, updated_at DESC
		) ui ON ui.principal_id = p.id
		WHERE p.org_id = $1 AND p.kind = 'user'
		ORDER BY p.created_at`, orgID)
	if err != nil {
		return nil, fmt.Errorf("auth: list people: %w", err)
	}
	defer rows.Close()

	var out []Person
	for rows.Next() {
		var p Person
		if err := rows.Scan(&p.PrincipalID, &p.DisplayName, &p.Status,
			&p.CreatedAt, &p.Email, &p.LastLoginAt, &p.Contractor, &p.Guest, &p.ReportsExempt, &p.ReportsExemptUntil, &p.Phone, &p.ReportSpaceID, &p.ReportApproverID, &p.ReportAutoApprove, &p.HolidayCountry); err != nil {
			return nil, fmt.Errorf("auth: scan person: %w", err)
		}
		p.IsOwner = p.PrincipalID == owner
		out = append(out, p)
	}
	return out, rows.Err()
}

// SetContractor marks an account as a contractor's, or clears it. A contractor
// account is for somebody outside the company who is given one folder: it is in
// no department and the open daily reports one does not reach it, so what it
// sees is what it was granted. Owner or super admin only, and the owner's own
// account cannot be changed by anybody else.
func (s *Service) SetContractor(ctx context.Context, orgID, actorID, principalID string, on bool) error {
	admin, err := s.IsAdmin(ctx, orgID, actorID)
	if err != nil {
		return err
	}
	if !admin {
		return ErrNotOwner
	}
	owner, err := s.OwnerID(ctx, orgID)
	if err != nil {
		return err
	}
	if principalID == owner && actorID != owner {
		return ErrIsOwner
	}
	tx, err := s.db.Begin(ctx)
	if err != nil {
		return fmt.Errorf("auth: begin: %w", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()
	var before, guest bool
	err = tx.QueryRow(ctx, `
		SELECT contractor, guest FROM principals
		 WHERE id = $1::uuid AND org_id = $2 AND kind = 'user' FOR UPDATE`,
		principalID, orgID).Scan(&before, &guest)
	if errors.Is(err, pgx.ErrNoRows) {
		return ErrNoPerson
	}
	if err != nil {
		return fmt.Errorf("auth: read contractor: %w", err)
	}
	if guest && !on {
		return ErrIsGuest
	}
	if before == on {
		return tx.Commit(ctx)
	}
	if _, err := tx.Exec(ctx, `UPDATE principals SET contractor = $3, updated_at = now()
		 WHERE id = $1::uuid AND org_id = $2`, principalID, orgID, on); err != nil {
		return fmt.Errorf("auth: set contractor: %w", err)
	}
	if err := audit.Record(ctx, tx, audit.Entry{
		OrgID: orgID, ActorID: actorID, Action: audit.ActionPersonContractor,
		EntityType: "principal", EntityID: principalID,
		Before: map[string]any{"contractor": before}, After: map[string]any{"contractor": on},
	}); err != nil {
		return err
	}
	return tx.Commit(ctx)
}

// SetReviewer marks an account as a store reviewer's, or clears it. A store reviewer account is for the Play and App Store reviewers: it sees
// no company location, no company-wide channel and no company meeting, only the chat and meetings it was put in and its own calendar,
// and the web layer closes every other page to it. Owner or super admin only, and the owner's own account cannot be changed by anybody else.
func (s *Service) SetReviewer(ctx context.Context, orgID, actorID, principalID string, on bool) error {
	admin, err := s.IsAdmin(ctx, orgID, actorID)
	if err != nil {
		return err
	}
	if !admin {
		return ErrNotOwner
	}
	owner, err := s.OwnerID(ctx, orgID)
	if err != nil {
		return err
	}
	if principalID == owner && actorID != owner {
		return ErrIsOwner
	}
	tx, err := s.db.Begin(ctx)
	if err != nil {
		return fmt.Errorf("auth: begin: %w", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()
	var before, guest bool
	err = tx.QueryRow(ctx, `
		SELECT reviewer, guest FROM principals
		 WHERE id = $1::uuid AND org_id = $2 AND kind = 'user' FOR UPDATE`,
		principalID, orgID).Scan(&before, &guest)
	if errors.Is(err, pgx.ErrNoRows) {
		return ErrNoPerson
	}
	if err != nil {
		return fmt.Errorf("auth: read reviewer: %w", err)
	}
	if before == on {
		return tx.Commit(ctx)
	}
	if _, err := tx.Exec(ctx, `UPDATE principals SET reviewer = $3, updated_at = now()
		 WHERE id = $1::uuid AND org_id = $2`, principalID, orgID, on); err != nil {
		return fmt.Errorf("auth: set reviewer: %w", err)
	}
	if err := audit.Record(ctx, tx, audit.Entry{
		OrgID: orgID, ActorID: actorID, Action: audit.ActionPersonReviewer,
		EntityType: "principal", EntityID: principalID,
		Before: map[string]any{"reviewer": before}, After: map[string]any{"reviewer": on},
	}); err != nil {
		return err
	}
	return tx.Commit(ctx)
}

// ReportsExempt says whether a person owes no daily report on a day: they are marked exempt and the exemption has no end date or has not
// reached it yet.
func (s *Service) ReportsExempt(ctx context.Context, orgID, principalID string, day time.Time) (bool, error) {
	var on bool
	err := s.db.QueryRow(ctx, `SELECT reports_exempt AND (reports_exempt_until IS NULL OR $3::date < reports_exempt_until)
		  FROM principals WHERE id = $1::uuid AND org_id = $2`, principalID, orgID, day.Format("2006-01-02")).Scan(&on)
	if errors.Is(err, pgx.ErrNoRows) {
		return false, nil
	}
	return on, err
}

// ErrExemptUntil is an end date that is not a date.
var ErrExemptUntil = errors.New("auth: that is not a date")

// SetReportsExempt sets or clears a person's exemption from daily reports. An exempt person is never listed as owing one, and what they
// file still counts as filed. until is empty for no end, or YYYY-MM-DD, the first day they owe reports again. Owner or super admin only.
func (s *Service) SetReportsExempt(ctx context.Context, orgID, actorID, principalID string, on bool, until string) error {
	admin, err := s.IsAdmin(ctx, orgID, actorID)
	if err != nil {
		return err
	}
	if !admin {
		return ErrNotOwner
	}
	until = strings.TrimSpace(until)
	if !on {
		until = ""
	}
	var untilArg any
	if until != "" {
		if _, perr := time.Parse("2006-01-02", until); perr != nil {
			return ErrExemptUntil
		}
		untilArg = until
	}
	tx, err := s.db.Begin(ctx)
	if err != nil {
		return fmt.Errorf("auth: begin: %w", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()
	var before bool
	var beforeUntil string
	err = tx.QueryRow(ctx, `
		SELECT reports_exempt, COALESCE(to_char(reports_exempt_until, 'YYYY-MM-DD'), '') FROM principals
		 WHERE id = $1::uuid AND org_id = $2 AND kind = 'user' FOR UPDATE`,
		principalID, orgID).Scan(&before, &beforeUntil)
	if errors.Is(err, pgx.ErrNoRows) {
		return ErrNoPerson
	}
	if err != nil {
		return fmt.Errorf("auth: read reports exempt: %w", err)
	}
	if before == on && beforeUntil == until {
		return tx.Commit(ctx)
	}
	if _, err := tx.Exec(ctx, `UPDATE principals SET reports_exempt = $3, reports_exempt_until = $4::date, updated_at = now()
		 WHERE id = $1::uuid AND org_id = $2`, principalID, orgID, on, untilArg); err != nil {
		return fmt.Errorf("auth: set reports exempt: %w", err)
	}
	if err := audit.Record(ctx, tx, audit.Entry{
		OrgID: orgID, ActorID: actorID, Action: audit.ActionPersonReportsExempt,
		EntityType: "principal", EntityID: principalID,
		Before: map[string]any{"reports_exempt": before, "reports_exempt_until": beforeUntil},
		After:  map[string]any{"reports_exempt": on, "reports_exempt_until": until},
	}); err != nil {
		return err
	}
	return tx.Commit(ctx)
}

// ErrHolidayCountry is a country that is not one a person can be based in.
var ErrHolidayCountry = errors.New("auth: that is not a country people are based in")

// HolidayCountry is the country a person is based in for holidays: US, MX or AR, or "" when none is set.
func (s *Service) HolidayCountry(ctx context.Context, orgID, principalID string) (string, error) {
	var c string
	err := s.db.QueryRow(ctx, `SELECT holiday_country FROM principals WHERE id = $1::uuid AND org_id = $2`, principalID, orgID).Scan(&c)
	if errors.Is(err, pgx.ErrNoRows) {
		return "", nil
	}
	return c, err
}

// SetHolidayCountry sets the country whose federal holidays excuse a person's daily report (US, MX or AR), or "" to clear it. Owner or super
// admin only, and written to the audit log with the old and new country.
func (s *Service) SetHolidayCountry(ctx context.Context, orgID, actorID, principalID, country string) error {
	admin, err := s.IsAdmin(ctx, orgID, actorID)
	if err != nil {
		return err
	}
	if !admin {
		return ErrNotOwner
	}
	country = strings.ToUpper(strings.TrimSpace(country))
	if country != "" && country != "US" && country != "MX" && country != "AR" {
		return ErrHolidayCountry
	}
	tx, err := s.db.Begin(ctx)
	if err != nil {
		return fmt.Errorf("auth: begin: %w", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()
	var before string
	err = tx.QueryRow(ctx, `SELECT holiday_country FROM principals WHERE id = $1::uuid AND org_id = $2 AND kind = 'user' FOR UPDATE`,
		principalID, orgID).Scan(&before)
	if errors.Is(err, pgx.ErrNoRows) {
		return ErrNoPerson
	}
	if err != nil {
		return fmt.Errorf("auth: read holiday country: %w", err)
	}
	if before == country {
		return tx.Commit(ctx)
	}
	if _, err := tx.Exec(ctx, `UPDATE principals SET holiday_country = $3, updated_at = now() WHERE id = $1::uuid AND org_id = $2`,
		principalID, orgID, country); err != nil {
		return fmt.Errorf("auth: set holiday country: %w", err)
	}
	if err := audit.Record(ctx, tx, audit.Entry{
		OrgID: orgID, ActorID: actorID, Action: audit.ActionPersonHolidayCountry,
		EntityType: "principal", EntityID: principalID,
		Before: map[string]any{"holiday_country": before}, After: map[string]any{"holiday_country": country},
	}); err != nil {
		return err
	}
	return tx.Commit(ctx)
}

// ErrReportSpace is a department that is not one in this organisation.
var ErrReportSpace = errors.New("auth: that is not a department")

// SetReportSpace sets the department a person's daily reports file into, or clears it (spaceID empty) so the default rule decides. Owner
// or super admin only, and written to the audit log with the old and new department.
func (s *Service) SetReportSpace(ctx context.Context, orgID, actorID, principalID, spaceID string) error {
	admin, err := s.IsAdmin(ctx, orgID, actorID)
	if err != nil {
		return err
	}
	if !admin {
		return ErrNotOwner
	}
	spaceID = strings.TrimSpace(spaceID)
	if spaceID != "" {
		var ok bool
		if err := s.db.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM spaces WHERE id = $1::uuid AND org_id = $2 AND deleted_at IS NULL)`, spaceID, orgID).Scan(&ok); err != nil || !ok {
			return ErrReportSpace
		}
	}
	tx, err := s.db.Begin(ctx)
	if err != nil {
		return fmt.Errorf("auth: begin: %w", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()
	var before string
	err = tx.QueryRow(ctx, `SELECT COALESCE(report_space_id::text, '') FROM principals WHERE id = $1::uuid AND org_id = $2 AND kind = 'user' FOR UPDATE`,
		principalID, orgID).Scan(&before)
	if errors.Is(err, pgx.ErrNoRows) {
		return ErrNoPerson
	}
	if err != nil {
		return fmt.Errorf("auth: read report department: %w", err)
	}
	if before == spaceID {
		return tx.Commit(ctx)
	}
	var arg any
	if spaceID != "" {
		arg = spaceID
	}
	if _, err := tx.Exec(ctx, `UPDATE principals SET report_space_id = $3::uuid, updated_at = now() WHERE id = $1::uuid AND org_id = $2`, principalID, orgID, arg); err != nil {
		return fmt.Errorf("auth: set report department: %w", err)
	}
	if err := audit.Record(ctx, tx, audit.Entry{
		OrgID: orgID, ActorID: actorID, Action: audit.ActionPersonReportSpace,
		EntityType: "principal", EntityID: principalID,
		Before: map[string]any{"report_space_id": before}, After: map[string]any{"report_space_id": spaceID},
	}); err != nil {
		return err
	}
	return tx.Commit(ctx)
}

// ErrPhone is a phone number that cannot be one.
var ErrPhone = errors.New("auth: that is not a phone number")

// TidyPhone keeps the digits and the marks people write numbers with (a leading plus, spaces, dashes, dots, brackets and an x for an extension),
// collapses the spaces, and refuses anything with fewer than seven or more than twenty digits (an extension counts). Empty is allowed and means no number.
func TidyPhone(in string) (string, error) {
	in = strings.TrimSpace(in)
	if in == "" {
		return "", nil
	}
	var b strings.Builder
	digits := 0
	for i, r := range in {
		switch {
		case r >= '0' && r <= '9':
			digits++
			b.WriteRune(r)
		case r == '+' && i == 0, r == ' ', r == '-', r == '.', r == '(', r == ')', r == 'x', r == 'X':
			b.WriteRune(r)
		default:
			return "", ErrPhone
		}
	}
	if digits < 7 || digits > 20 || b.Len() > 32 {
		return "", ErrPhone
	}
	return strings.Join(strings.Fields(b.String()), " "), nil
}

// SetPhone puts a phone number on somebody's profile, or takes it off when phone is empty. A person sets their own; an owner or super admin sets anybody's.
func (s *Service) SetPhone(ctx context.Context, orgID, actorID, principalID, phone string) error {
	phone, err := TidyPhone(phone)
	if err != nil {
		return err
	}
	if principalID != actorID {
		admin, err := s.IsAdmin(ctx, orgID, actorID)
		if err != nil {
			return err
		}
		if !admin {
			return ErrNotOwner
		}
	}
	tx, err := s.db.Begin(ctx)
	if err != nil {
		return fmt.Errorf("auth: begin: %w", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()
	var before string
	err = tx.QueryRow(ctx, `
		SELECT phone FROM principals
		 WHERE id = $1::uuid AND org_id = $2 AND kind = 'user' FOR UPDATE`,
		principalID, orgID).Scan(&before)
	if errors.Is(err, pgx.ErrNoRows) {
		return ErrNoPerson
	}
	if err != nil {
		return fmt.Errorf("auth: read phone: %w", err)
	}
	if before == phone {
		return tx.Commit(ctx)
	}
	if _, err := tx.Exec(ctx, `UPDATE principals SET phone = $3, updated_at = now() WHERE id = $1::uuid AND org_id = $2`, principalID, orgID, phone); err != nil {
		return fmt.Errorf("auth: set phone: %w", err)
	}
	if err := audit.Record(ctx, tx, audit.Entry{
		OrgID: orgID, ActorID: actorID, Action: audit.ActionPersonPhone,
		EntityType: "principal", EntityID: principalID,
		Before: map[string]any{"phone": before}, After: map[string]any{"phone": phone},
	}); err != nil {
		return err
	}
	return tx.Commit(ctx)
}

// SetAvatar puts a picture on somebody's own profile, or takes it off when
// fileID is empty. The file is one the caller already stored (files.Upload);
// this only records which one is theirs, in the avatar_key column that has
// been waiting for it since the first migration.
func (s *Service) SetAvatar(ctx context.Context, orgID, principalID, fileID string) error {
	tag, err := s.db.Exec(ctx, `
		UPDATE principals SET avatar_key = NULLIF($3, ''), updated_at = now()
		WHERE id = $1 AND org_id = $2`, principalID, orgID, fileID)
	if err != nil {
		return fmt.Errorf("auth: set avatar: %w", err)
	}
	if tag.RowsAffected() == 0 {
		return ErrNoPerson
	}
	return nil
}

// Avatar is what a picture of somebody needs: their name, for the initials
// when there is no picture, and the file that is their picture, if any.
func (s *Service) Avatar(ctx context.Context, orgID, principalID string) (name, fileID string, err error) {
	err = s.db.QueryRow(ctx, `
		SELECT display_name, coalesce(avatar_key, '')
		FROM principals WHERE id = $1 AND org_id = $2`, principalID, orgID).Scan(&name, &fileID)
	if errors.Is(err, pgx.ErrNoRows) {
		return "", "", ErrNoPerson
	}
	if err != nil {
		return "", "", fmt.Errorf("auth: avatar: %w", err)
	}
	return name, fileID, nil
}
