// Package sheetnotify sends the email of a sheet's conditional notification rules and keeps the trigger history. A rule
// (internal/sheets/notifyrules.go) watches a range; after every committed edit this package asks the sheet which rules
// fired, mails each recipient, and records the run for 30 days.
package sheetnotify

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"strings"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/Embernet-ai/hearth/internal/collab"
	"github.com/Embernet-ai/hearth/internal/docs"
	"github.com/Embernet-ai/hearth/internal/sheets"
)

// Mailer is the slice of sending this package needs.
type Mailer interface {
	Send(ctx context.Context, orgID, to, subject, body string) error
	Configured(ctx context.Context, orgID string) bool
}

// Service sends the notifications.
type Service struct {
	db   *pgxpool.Pool
	mail Mailer
	log  *slog.Logger
}

func New(db *pgxpool.Pool, mail Mailer, log *slog.Logger) *Service {
	return &Service{db: db, mail: mail, log: log}
}

// Keep is how long the history is kept.
const Keep = 30 * 24 * time.Hour

// Run is one line of the trigger history.
type Run struct {
	RuleID     string    `json:"rule_id"`
	Rule       string    `json:"rule"`
	Status     string    `json:"status"` // successful, failed or partial
	Detail     string    `json:"detail,omitempty"`
	Recipients []string  `json:"recipients"`
	Cells      string    `json:"cells"`
	At         time.Time `json:"at"`
}

// Committed is the hook the collab engine calls after each committed edit.
func (s *Service) Committed(c collab.Commit) {
	if c.Kind != docs.KindSheet {
		return
	}
	var op sheets.Op
	if err := json.Unmarshal(c.Op, &op); err != nil {
		return
	}
	oldG, err := sheets.Parse(c.Old)
	if err != nil {
		return
	}
	newG, err := sheets.Parse(c.New)
	if err != nil {
		return
	}
	notices := sheets.NoticesFor(oldG, newG, op)
	if len(notices) == 0 {
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	editor := s.nameOf(ctx, c.By)
	s.send(ctx, c, notices, editor)
	_, _ = s.db.Exec(ctx, `DELETE FROM sheet_notify_runs WHERE at < now() - $1::interval`, fmt.Sprintf("%d seconds", int(Keep.Seconds())))
}

func (s *Service) nameOf(ctx context.Context, principal string) string {
	var n string
	if err := s.db.QueryRow(ctx, `SELECT display_name FROM principals WHERE id=$1`, principal).Scan(&n); err != nil || n == "" {
		return "Someone"
	}
	return n
}

// send mails each person one message for the edit, whatever number of rules fired for them, and records one history
// line per rule with the addresses that did not get it.
func (s *Service) send(ctx context.Context, c collab.Commit, ns []sheets.Notice, editor string) {
	failedBy := map[string][]string{} // rule id -> addresses that were not reached
	configured := s.mail.Configured(ctx, c.OrgID)
	if configured {
		for _, d := range sheets.Digests(ns) {
			if err := s.mail.Send(ctx, c.OrgID, d.To, d.Subject(c.Title), d.Text(editor, c.Title)); err != nil {
				s.log.Warn("sheet notification not sent", "doc", c.DocID, "to", d.To, "error", err)
				for _, n := range d.Notices {
					failedBy[n.RuleID] = append(failedBy[n.RuleID], d.To)
				}
			}
		}
	}
	for _, n := range ns {
		cells := make([]string, 0, len(n.Changes))
		for _, ch := range n.Changes {
			cells = append(cells, ch.Cell)
		}
		status, detail := "successful", ""
		failed := failedBy[n.RuleID]
		switch {
		case !configured:
			status, detail = "failed", "no email relay is set up for this organization"
		case len(failed) == len(n.To):
			status, detail = "failed", "the mail relay refused every address"
		case len(failed) > 0:
			status, detail = "partial", "not delivered to "+strings.Join(failed, ", ")
		}
		if _, err := s.db.Exec(ctx, `INSERT INTO sheet_notify_runs (org_id, document_id, rule_id, rule_name, status, detail, recipients, cells) VALUES ($1,$2,$3,$4,$5,$6,$7,$8)`,
			c.OrgID, c.DocID, n.RuleID, n.Rule, status, detail, n.To, strings.Join(cells, " ")); err != nil {
			s.log.Warn("sheet notification history not written", "error", err)
		}
	}
}

// History is the runs of the last 30 days for a sheet, newest first, optionally of one rule's name or one status.
func (s *Service) History(ctx context.Context, orgID, docID, rule, status string) ([]Run, error) {
	rows, err := s.db.Query(ctx, `SELECT rule_id, rule_name, status, detail, recipients, cells, at FROM sheet_notify_runs
		WHERE org_id=$1 AND document_id=$2 AND at > now() - interval '30 days' AND ($3 = '' OR rule_name ILIKE '%'||$3||'%') AND ($4 = '' OR status = $4)
		ORDER BY at DESC LIMIT 500`, orgID, docID, rule, status)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Run{}
	for rows.Next() {
		var r Run
		if err := rows.Scan(&r.RuleID, &r.Rule, &r.Status, &r.Detail, &r.Recipients, &r.Cells, &r.At); err != nil {
			return nil, err
		}
		out = append(out, r)
	}
	return out, rows.Err()
}
