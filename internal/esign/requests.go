package esign

import (
	"context"
	"errors"
	"net/mail"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/jackc/pgx/v5"

	"github.com/Embernet-ai/hearth/internal/core"
	"github.com/Embernet-ai/hearth/internal/notify"
)

// Lifetime is how long a request stays open: Google's reminders end at nine days, a link stays good for a month.
const Lifetime = 30 * 24 * time.Hour

func (s *Service) principalFor(ctx context.Context, orgID, email string) string {
	var id string
	_ = s.db.QueryRow(ctx, `SELECT p.id::text FROM principals p WHERE p.org_id = $1 AND p.kind = 'user' AND p.status = 'active'
		AND (EXISTS (SELECT 1 FROM local_credentials lc WHERE lc.principal_id = p.id AND lc.email = $2::citext)
		  OR EXISTS (SELECT 1 FROM user_identities ui WHERE ui.principal_id = p.id AND ui.email = $2::citext)) LIMIT 1`, orgID, email).Scan(&id)
	return id
}

func (s *Service) nameOf(ctx context.Context, principal string) string {
	var n string
	_ = s.db.QueryRow(ctx, `SELECT COALESCE(NULLIF(display_name,''), id::text) FROM principals WHERE id = $1::uuid`, principal).Scan(&n)
	return n
}

// Create freezes the document body, records the request and sends it: to every signer, or to the first when there is an order.
func (s *Service) Create(ctx context.Context, orgID, requester, docID, docTitle, body string, in CreateIn) (*Request, error) {
	if !s.Ready() {
		return nil, ErrNoKey
	}
	in.Title = strings.TrimSpace(in.Title)
	if in.Title == "" {
		in.Title = docTitle
	}
	if utf8.RuneCountInString(in.Title) > 200 || utf8.RuneCountInString(in.Message) > 2000 {
		return nil, invalid("the title or the message is too long")
	}
	if n := len(in.Signers); n < 1 || n > MaxSigners {
		return nil, invalid("a request has one to %d signers", MaxSigners)
	}
	fields, err := Fields(body)
	if err != nil {
		return nil, invalid("open the document in the editor once before asking for signatures")
	}
	if len(fields) > MaxFields {
		return nil, invalid("a document holds at most %d signature fields", MaxFields)
	}
	has := make([]bool, len(in.Signers)+1)
	for _, f := range fields {
		if f.Signer < 1 || f.Signer > len(in.Signers) {
			return nil, invalid("a field is assigned to signer %d, who is not on the request", f.Signer)
		}
		if f.Kind == KindSignature {
			has[f.Signer] = true
		}
	}
	seen := map[string]bool{}
	for i := range in.Signers {
		a, err := mail.ParseAddress(strings.TrimSpace(in.Signers[i].Email))
		if err != nil || !strings.Contains(a.Address, "@") {
			return nil, invalid("signer %d has no valid email address", i+1)
		}
		in.Signers[i].Email = strings.ToLower(a.Address)
		if seen[in.Signers[i].Email] {
			return nil, invalid("%s is on the request twice", in.Signers[i].Email)
		}
		seen[in.Signers[i].Email] = true
		if strings.TrimSpace(in.Signers[i].Name) == "" {
			in.Signers[i].Name = strings.Split(in.Signers[i].Email, "@")[0]
		}
		if !has[i+1] {
			return nil, invalid("signer %d (%s) has no signature field", i+1, in.Signers[i].Email)
		}
	}
	reqID := newID()
	now := s.now()
	tx, err := s.db.Begin(ctx)
	if err != nil {
		return nil, err
	}
	defer func() { _ = tx.Rollback(ctx) }()
	var lockedBy string
	if err := tx.QueryRow(ctx, `SELECT COALESCE((SELECT id::text FROM esign_requests WHERE document_id = $1 AND status = 'pending'), '')`, docID).Scan(&lockedBy); err != nil {
		return nil, err
	}
	if lockedBy != "" {
		return nil, invalid("this document already has a request waiting for signatures; cancel it first")
	}
	if _, err := tx.Exec(ctx, `INSERT INTO esign_requests (id, org_id, document_id, created_by, title, message, ordered, auto_remind, body, body_sha256, expires_at)
		VALUES ($1,$2,$3,NULLIF($4,'')::uuid,$5,$6,$7,$8,$9,$10,$11)`, reqID, orgID, docID, requester, in.Title, in.Message, in.Ordered, in.AutoRemind, body, hx(sha([]byte(body))), now.Add(Lifetime)); err != nil {
		return nil, err
	}
	toks := make([]string, len(in.Signers))
	sids := make([]string, len(in.Signers))
	for i, sg := range in.Signers {
		tok, err := newToken()
		if err != nil {
			return nil, err
		}
		sealed, err := s.sealTok(tok, reqID)
		if err != nil {
			return nil, err
		}
		toks[i] = tok
		sids[i] = newID()
		if _, err := tx.Exec(ctx, `INSERT INTO esign_signers (id, request_id, pos, name, email, principal_id, token_sha256, token_sealed) VALUES ($1,$2,$3,$4,$5,NULLIF($6,'')::uuid,$7,$8)`,
			sids[i], reqID, i+1, strings.TrimSpace(sg.Name), sg.Email, s.principalFor(ctx, orgID, sg.Email), sha([]byte(tok)), sealed); err != nil {
			return nil, err
		}
	}
	who := s.nameOf(ctx, requester)
	if err := event(ctx, tx, reqID, "", "created", who, "", "", "document frozen, SHA-256 "+hx(sha([]byte(body)))); err != nil {
		return nil, err
	}
	if err := tx.Commit(ctx); err != nil {
		return nil, err
	}
	first := len(in.Signers)
	if in.Ordered {
		first = 1
	}
	for i := 0; i < first; i++ {
		s.deliver(ctx, reqID, i+1, "request")
	}
	return s.Get(ctx, orgID, reqID)
}

// Get reads a request with its signers.
func (s *Service) Get(ctx context.Context, orgID, reqID string) (*Request, error) {
	return s.read(ctx, `r.id = $1::uuid AND r.org_id = $2`, reqID, orgID)
}

// Latest is the newest request of a document, or nil.
func (s *Service) Latest(ctx context.Context, orgID, docID string) (*Request, error) {
	r, err := s.read(ctx, `r.document_id = $1::uuid AND r.org_id = $2 ORDER BY r.created_at DESC LIMIT 1`, docID, orgID)
	if errors.Is(err, ErrNotFound) {
		return nil, nil
	}
	return r, err
}

func (s *Service) read(ctx context.Context, where string, args ...any) (*Request, error) {
	var r Request
	var by *string
	err := s.db.QueryRow(ctx, `SELECT r.id::text, r.document_id::text, r.org_id::text, r.title, r.message, r.ordered, r.auto_remind, r.status, r.body_sha256, r.created_at, r.expires_at,
		r.completed_at, r.cancelled_at, COALESCE(r.signed_sha256,''), COALESCE(r.audit_sha256,''), COALESCE(r.seal_alg,''), COALESCE(r.seal_key_id,''), r.created_by::text,
		COALESCE((SELECT display_name FROM principals WHERE id = r.created_by), '')
		FROM esign_requests r WHERE `+where, args...).Scan(&r.ID, &r.DocumentID, &r.OrgID, &r.Title, &r.Message, &r.Ordered, &r.AutoRemind, &r.Status, &r.BodySHA256, &r.CreatedAt,
		&r.ExpiresAt, &r.CompletedAt, &r.CancelledAt, &r.SignedSHA, &r.AuditSHA, &r.SealAlg, &r.SealKeyID, &by, &r.Requester)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	if by != nil {
		r.CreatedBy = *by
	}
	rows, err := s.db.Query(ctx, `SELECT id::text, pos, name, email, principal_id IS NOT NULL, status, sent_at, viewed_at, signed_at, reminders, COALESCE(decline_reason,'')
		FROM esign_signers WHERE request_id = $1::uuid ORDER BY pos`, r.ID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var g Signer
		if err := rows.Scan(&g.ID, &g.Pos, &g.Name, &g.Email, &g.Inside, &g.Status, &g.SentAt, &g.ViewedAt, &g.SignedAt, &g.Reminders, &g.DeclineWhy); err != nil {
			return nil, err
		}
		r.Signers = append(r.Signers, g)
	}
	return &r, rows.Err()
}

// Events is the audit trail, oldest first.
func (s *Service) Events(ctx context.Context, reqID string) ([]Event, error) {
	rows, err := s.db.Query(ctx, `SELECT at, kind, who, ip, agent, detail FROM esign_events WHERE request_id = $1::uuid ORDER BY id`, reqID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Event
	for rows.Next() {
		var e Event
		if err := rows.Scan(&e.At, &e.Kind, &e.Who, &e.IP, &e.Agent, &e.Detail); err != nil {
			return nil, err
		}
		out = append(out, e)
	}
	return out, rows.Err()
}

// Locked says whether the document is held for a request: while one waits for signatures and after one is signed.
func (s *Service) Locked(ctx context.Context, docID string) (bool, error) {
	var locked bool
	err := s.db.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM esign_requests WHERE document_id = $1::uuid AND status IN ('pending','completed'))`, docID).Scan(&locked)
	return locked, err
}

// Cancel stops a request that is waiting. Its links stop working and the signers are told.
func (s *Service) Cancel(ctx context.Context, orgID, reqID, actor string) error {
	tx, err := s.db.Begin(ctx)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback(ctx) }()
	var title string
	err = tx.QueryRow(ctx, `UPDATE esign_requests SET status = 'cancelled', cancelled_at = now() WHERE id = $1::uuid AND org_id = $2 AND status = 'pending' RETURNING title`, reqID, orgID).Scan(&title)
	if errors.Is(err, pgx.ErrNoRows) {
		return ErrClosed
	}
	if err != nil {
		return err
	}
	if err := event(ctx, tx, reqID, "", "cancelled", s.nameOf(ctx, actor), "", "", ""); err != nil {
		return err
	}
	if err := tx.Commit(ctx); err != nil {
		return err
	}
	r, err := s.Get(ctx, orgID, reqID)
	if err == nil {
		for _, g := range r.Signers {
			if g.Status == "sent" || g.Status == "waiting" {
				s.sendMail(ctx, orgID, g.Email, "Signature request cancelled: "+r.Title,
					r.Requester+" cancelled the request to sign \""+r.Title+"\". The link you were sent no longer works. Nothing more is needed from you.")
			}
		}
	}
	return nil
}

// Remind sends the waiting signers their link again. A person is reminded at most once in ten minutes.
func (s *Service) Remind(ctx context.Context, orgID, reqID, actor string) (int, error) {
	r, err := s.Get(ctx, orgID, reqID)
	if err != nil {
		return 0, err
	}
	if r.Status != "pending" {
		return 0, ErrClosed
	}
	n := 0
	for _, g := range r.Signers {
		if g.Status != "sent" {
			continue
		}
		ct, err := s.db.Exec(ctx, `UPDATE esign_signers SET reminders = reminders + 1, reminded_at = now() WHERE id = $1::uuid AND status = 'sent' AND (reminded_at IS NULL OR reminded_at < now() - interval '10 minutes')`, g.ID)
		if err != nil {
			return n, err
		}
		if ct.RowsAffected() == 0 {
			continue
		}
		_ = event(ctx, s.db, reqID, g.ID, "reminded", s.nameOf(ctx, actor), "", "", g.Email)
		s.deliver(ctx, reqID, g.Pos, "reminder")
		n++
	}
	return n, nil
}

// RemindDue sends the automatic reminders: 72 hours after the request, then every 3 days, up to 9 days (Google's schedule).
func (s *Service) RemindDue(ctx context.Context) (int, error) {
	rows, err := s.db.Query(ctx, `SELECT g.request_id::text, g.pos, g.id::text, r.org_id::text FROM esign_signers g JOIN esign_requests r ON r.id = g.request_id
		WHERE r.status = 'pending' AND r.auto_remind AND g.status = 'sent' AND g.reminders < 3 AND g.sent_at IS NOT NULL
		  AND now() >= COALESCE(g.reminded_at, g.sent_at) + CASE WHEN g.reminders = 0 THEN interval '72 hours' ELSE interval '3 days' END`)
	if err != nil {
		return 0, err
	}
	type due struct {
		req, id string
		pos     int
	}
	var ds []due
	for rows.Next() {
		var d due
		var org string
		if err := rows.Scan(&d.req, &d.pos, &d.id, &org); err != nil {
			rows.Close()
			return 0, err
		}
		ds = append(ds, d)
	}
	rows.Close()
	n := 0
	for _, d := range ds {
		ct, err := s.db.Exec(ctx, `UPDATE esign_signers SET reminders = reminders + 1, reminded_at = now() WHERE id = $1::uuid AND status = 'sent' AND reminders < 3`, d.id)
		if err != nil || ct.RowsAffected() == 0 {
			continue
		}
		_ = event(ctx, s.db, d.req, d.id, "reminded", "automatic reminder", "", "", "")
		s.deliver(ctx, d.req, d.pos, "reminder")
		n++
	}
	return n, nil
}

// Awaiting lists the open requests a signed-in person has been asked to sign and whose turn it is, newest first.
type Awaiting struct {
	RequestID, DocumentID, Title, Requester string
	Link                                    string
}

// MineOn is the link for the signed-in person on a document's open request, when it is their turn.
func (s *Service) MineOn(ctx context.Context, orgID, principal, docID string) (*Awaiting, error) {
	var a Awaiting
	var sealed []byte
	err := s.db.QueryRow(ctx, `SELECT r.id::text, r.document_id::text, r.title, COALESCE((SELECT display_name FROM principals WHERE id = r.created_by),''), g.token_sealed
		FROM esign_signers g JOIN esign_requests r ON r.id = g.request_id
		WHERE r.org_id = $1 AND r.document_id = $2::uuid AND r.status = 'pending' AND g.principal_id = $3::uuid AND g.status = 'sent' AND r.expires_at > now() LIMIT 1`,
		orgID, docID, principal).Scan(&a.RequestID, &a.DocumentID, &a.Title, &a.Requester, &sealed)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	tok, err := s.box.OpenString(sealed, "esign:"+a.RequestID)
	if err != nil {
		return nil, err
	}
	a.Link = s.base + "/sign/" + tok
	return &a, nil
}

func (s *Service) notifyInside(ctx context.Context, orgID, principal, actor, docID, reqID, title, kind string) {
	if s.note == nil || principal == "" {
		return
	}
	_, _ = s.note.Deliver(ctx, notify.Delivery{OrgID: orgID, PrincipalID: principal, Reason: notify.ReasonChanged,
		Ref: core.Ref{Type: core.EntityDocument, ID: docID}, Title: title, ActorID: actor, DedupeKey: "esign:" + reqID + ":" + kind + ":" + principal + ":" + s.now().Format("20060102150405")})
}
