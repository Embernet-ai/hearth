// Package reportappr is the approval step of a daily report. A report is submitted when it is filed and approved when its approver
// says so, unless the person is auto-approved or the department it was filed into auto-approves, in which case it is approved the
// moment it is filed. The deciding at filing time is a database trigger (migration 00161), so every way of filing agrees; this package
// is the approver's side (the waiting list and Approve) and the admin's side (who approves whom, who is auto-approved, which
// departments auto-approve). Every change is written to the audit log.
package reportappr

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/Embernet-ai/hearth/internal/audit"
	"github.com/Embernet-ai/hearth/internal/auth"
)

var (
	// ErrNotApprover is returned when somebody who is neither the report's approver nor an admin tries to approve it.
	ErrNotApprover = errors.New("only the approver or an admin can approve that report")
	// ErrNothingToApprove is returned for a report that is not waiting.
	ErrNothingToApprove = errors.New("that report is not waiting for approval")
	// ErrNoPerson is a person or department that is not in this organization.
	ErrNoPerson = errors.New("no such person or department")
)

type Service struct {
	db   *pgxpool.Pool
	auth *auth.Service
}

func New(db *pgxpool.Pool, a *auth.Service) *Service { return &Service{db: db, auth: a} }

// Waiting is one report waiting for approval.
type Waiting struct {
	DocID, Title, Author, AuthorID, Approver, ApproverID, Day string
	FiledAt                                                   time.Time
}

// Pending is the reports waiting for approval that this person may approve: theirs to approve, or all of them for an admin.
func (s *Service) Pending(ctx context.Context, orgID, principalID string) ([]Waiting, bool, error) {
	admin, err := s.auth.IsAdmin(ctx, orgID, principalID)
	if err != nil {
		return nil, false, err
	}
	rows, err := s.db.Query(ctx, `
		SELECT a.doc_id::text, d.title, COALESCE(d.report_date::text, ''), a.author_id::text, COALESCE(au.display_name, ''),
		       COALESCE(a.approver_id::text, ''), COALESCE(ap.display_name, ''), d.created_at
		  FROM report_approvals a
		  JOIN documents d ON d.id = a.doc_id AND d.deleted_at IS NULL
		  LEFT JOIN principals au ON au.id = a.author_id
		  LEFT JOIN principals ap ON ap.id = a.approver_id
		 WHERE a.org_id = $1 AND a.status = 'submitted' AND ($3 OR a.approver_id = $2::uuid)
		 ORDER BY d.created_at DESC LIMIT 200`, orgID, principalID, admin)
	if err != nil {
		return nil, admin, fmt.Errorf("reportappr: pending: %w", err)
	}
	defer rows.Close()
	var out []Waiting
	for rows.Next() {
		var w Waiting
		if err := rows.Scan(&w.DocID, &w.Title, &w.Day, &w.AuthorID, &w.Author, &w.ApproverID, &w.Approver, &w.FiledAt); err != nil {
			return nil, admin, err
		}
		out = append(out, w)
	}
	return out, admin, rows.Err()
}

// StatusOf is a report's status for the person who reads it: "approved", "submitted", or "" when it has none.
func (s *Service) StatusOf(ctx context.Context, docID string) (string, error) {
	var st string
	err := s.db.QueryRow(ctx, `SELECT status FROM report_approvals WHERE doc_id = $1::uuid`, docID).Scan(&st)
	if errors.Is(err, pgx.ErrNoRows) {
		return "", nil
	}
	return st, err
}

// Approve approves one waiting report, as its approver or an admin, and tells the author.
func (s *Service) Approve(ctx context.Context, orgID, actorID, docID string) error {
	admin, err := s.auth.IsAdmin(ctx, orgID, actorID)
	if err != nil {
		return err
	}
	tx, err := s.db.Begin(ctx)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback(ctx) }()
	var author, title string
	var approver *string
	err = tx.QueryRow(ctx, `SELECT a.author_id::text, a.approver_id::text, d.title FROM report_approvals a JOIN documents d ON d.id = a.doc_id
		 WHERE a.doc_id = $1::uuid AND a.org_id = $2 AND a.status = 'submitted' FOR UPDATE OF a`, docID, orgID).Scan(&author, &approver, &title)
	if errors.Is(err, pgx.ErrNoRows) {
		return ErrNothingToApprove
	}
	if err != nil {
		return fmt.Errorf("reportappr: read: %w", err)
	}
	if !admin && (approver == nil || *approver != actorID) {
		return ErrNotApprover
	}
	if _, err := tx.Exec(ctx, `UPDATE report_approvals SET status = 'approved', decided_by = $2::uuid, decided_at = now() WHERE doc_id = $1::uuid`, docID, actorID); err != nil {
		return fmt.Errorf("reportappr: approve: %w", err)
	}
	if author != actorID {
		if _, err := tx.Exec(ctx, `
			INSERT INTO notifications (id, org_id, principal_id, reason, entity_type, entity_id, title, excerpt, actor_id, dedupe_key)
			VALUES (gen_random_uuid(), $1, $2::uuid, 'answered', 'document', $3::uuid, $4, '', $5::uuid, $6)
			ON CONFLICT (principal_id, dedupe_key) DO NOTHING`,
			orgID, author, docID, "Your daily report was approved", actorID, "report-approved:"+docID); err != nil {
			return fmt.Errorf("reportappr: tell the author: %w", err)
		}
	}
	if err := audit.Record(ctx, tx, audit.Entry{OrgID: orgID, ActorID: actorID, Action: audit.ActionReportApprove,
		EntityType: "document", EntityID: docID, After: map[string]any{"author": author, "title": title}}); err != nil {
		return err
	}
	return tx.Commit(ctx)
}

// PersonSetting is one person's approver and auto-approve flag.
type PersonSetting struct {
	ApproverID  string
	AutoApprove bool
}

// Person reads one person's settings.
func (s *Service) Person(ctx context.Context, orgID, principalID string) (PersonSetting, error) {
	var p PersonSetting
	err := s.db.QueryRow(ctx, `SELECT COALESCE(report_approver_id::text, ''), report_auto_approve FROM principals WHERE id = $1::uuid AND org_id = $2`,
		principalID, orgID).Scan(&p.ApproverID, &p.AutoApprove)
	if errors.Is(err, pgx.ErrNoRows) {
		return p, ErrNoPerson
	}
	return p, err
}

// SetPerson sets who approves a person's reports (empty for nobody) and whether they are auto-approved. Admins only.
func (s *Service) SetPerson(ctx context.Context, orgID, actorID, principalID, approverID string, auto bool) error {
	if admin, err := s.auth.IsAdmin(ctx, orgID, actorID); err != nil {
		return err
	} else if !admin {
		return auth.ErrNotOwner
	}
	approverID = strings.TrimSpace(approverID)
	if approverID == principalID {
		return errors.New("a person cannot approve their own reports")
	}
	before, err := s.Person(ctx, orgID, principalID)
	if err != nil {
		return err
	}
	var arg any
	if approverID != "" {
		var ok bool
		if err := s.db.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM principals WHERE id = $1::uuid AND org_id = $2 AND kind = 'user')`, approverID, orgID).Scan(&ok); err != nil || !ok {
			return ErrNoPerson
		}
		arg = approverID
	}
	if before.ApproverID == approverID && before.AutoApprove == auto {
		return nil
	}
	tx, err := s.db.Begin(ctx)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback(ctx) }()
	if _, err := tx.Exec(ctx, `UPDATE principals SET report_approver_id = $3::uuid, report_auto_approve = $4, updated_at = now() WHERE id = $1::uuid AND org_id = $2`,
		principalID, orgID, arg, auto); err != nil {
		return fmt.Errorf("reportappr: set person: %w", err)
	}
	if err := audit.Record(ctx, tx, audit.Entry{OrgID: orgID, ActorID: actorID, Action: audit.ActionPersonReportApproval,
		EntityType: "principal", EntityID: principalID,
		Before: map[string]any{"approver": before.ApproverID, "auto_approve": before.AutoApprove},
		After:  map[string]any{"approver": approverID, "auto_approve": auto}}); err != nil {
		return err
	}
	return tx.Commit(ctx)
}

// Department is a department and whether reports filed into it are approved on filing.
type Department struct {
	ID, Name    string
	AutoApprove bool
}

// Departments lists the top-level departments with their setting.
func (s *Service) Departments(ctx context.Context, orgID string) ([]Department, error) {
	rows, err := s.db.Query(ctx, `SELECT id::text, name, reports_auto_approve FROM spaces WHERE org_id = $1 AND parent_id IS NULL AND deleted_at IS NULL AND kind <> 'project' ORDER BY name`, orgID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Department
	for rows.Next() {
		var d Department
		if err := rows.Scan(&d.ID, &d.Name, &d.AutoApprove); err != nil {
			return nil, err
		}
		out = append(out, d)
	}
	return out, rows.Err()
}

// SetDepartment turns auto-approval on or off for every report filed into a department or a folder inside it. Admins only.
func (s *Service) SetDepartment(ctx context.Context, orgID, actorID, spaceID string, auto bool) error {
	if admin, err := s.auth.IsAdmin(ctx, orgID, actorID); err != nil {
		return err
	} else if !admin {
		return auth.ErrNotOwner
	}
	tx, err := s.db.Begin(ctx)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback(ctx) }()
	var before bool
	err = tx.QueryRow(ctx, `SELECT reports_auto_approve FROM spaces WHERE id = $1::uuid AND org_id = $2 AND deleted_at IS NULL FOR UPDATE`, spaceID, orgID).Scan(&before)
	if errors.Is(err, pgx.ErrNoRows) {
		return ErrNoPerson
	}
	if err != nil {
		return err
	}
	if before == auto {
		return nil
	}
	if _, err := tx.Exec(ctx, `UPDATE spaces SET reports_auto_approve = $3 WHERE id = $1::uuid AND org_id = $2`, spaceID, orgID, auto); err != nil {
		return err
	}
	if err := audit.Record(ctx, tx, audit.Entry{OrgID: orgID, ActorID: actorID, Action: audit.ActionDepartmentReportApproval,
		EntityType: "space", EntityID: spaceID, Before: map[string]any{"auto_approve": before}, After: map[string]any{"auto_approve": auto}}); err != nil {
		return err
	}
	return tx.Commit(ctx)
}
