package esign

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"image/png"
	"net/mail"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/jackc/pgx/v5"
)

// FieldVal is what a signer put in one field: typed text, or a drawn picture (PNG).
type FieldVal struct {
	Text string `json:"t,omitempty"`
	PNG  []byte `json:"png,omitempty"`
}

// State of a signer's link.
const (
	StateSign      = "sign"
	StateWait      = "wait"
	StateSigned    = "signed"
	StateDone      = "completed"
	StateCancelled = "cancelled"
	StateExpired   = "expired"
	StateDeclined  = "declined"
)

// View is what the signing page needs.
type View struct {
	State    string
	Request  *Request
	Signer   Signer
	Body     string
	Fields   []Field // this signer's fields
	Filled   map[string]FieldVal
	WaitFor  string
	Today    string
	Token    string
	reqID    string
	signerID string
}

type located struct {
	reqID, signerID string
	status, reqStat string
	expires         time.Time
	pos             int
}

func (s *Service) locate(ctx context.Context, tok string) (*located, error) {
	var l located
	err := s.db.QueryRow(ctx, `SELECT r.id::text, g.id::text, g.status, r.status, r.expires_at, g.pos FROM esign_signers g JOIN esign_requests r ON r.id = g.request_id WHERE g.token_sha256 = $1`,
		sha([]byte(tok))).Scan(&l.reqID, &l.signerID, &l.status, &l.reqStat, &l.expires, &l.pos)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, ErrNotFound
	}
	return &l, err
}

// Open reads what a link shows. The first look is written to the audit trail.
func (s *Service) Open(ctx context.Context, tok, ip, agent string) (*View, error) {
	l, err := s.locate(ctx, tok)
	if err != nil {
		return nil, err
	}
	r, err := s.read(ctx, `r.id = $1::uuid`, l.reqID)
	if err != nil {
		return nil, err
	}
	var body string
	if err := s.db.QueryRow(ctx, `SELECT body FROM esign_requests WHERE id = $1::uuid`, l.reqID).Scan(&body); err != nil {
		return nil, err
	}
	v := &View{Request: r, Body: body, reqID: l.reqID, signerID: l.signerID, Today: s.now().UTC().Format("January 2, 2006"), Token: tok}
	for _, g := range r.Signers {
		if g.ID == l.signerID {
			v.Signer = g
		}
	}
	all, _ := Fields(body)
	for _, f := range all {
		if f.Signer == l.pos {
			v.Fields = append(v.Fields, f)
		}
	}
	v.Filled, _ = s.filled(ctx, l.reqID)
	switch {
	case r.Status == "cancelled":
		v.State = StateCancelled
	case r.Status == "declined":
		v.State = StateDeclined
	case r.Status == "completed":
		v.State = StateDone
	case s.now().After(r.ExpiresAt):
		v.State = StateExpired
	case l.status == "signed":
		v.State = StateSigned
	case l.status == "declined":
		v.State = StateDeclined
	case l.status == "waiting":
		v.State = StateWait
		for _, g := range r.Signers {
			if g.Status != "signed" && g.Pos < l.pos {
				v.WaitFor = g.Name
				break
			}
		}
	default:
		v.State = StateSign
	}
	if v.State == StateSign || v.State == StateSigned || v.State == StateDone {
		if ct, err := s.db.Exec(ctx, `UPDATE esign_signers SET viewed_at = now() WHERE id = $1::uuid AND viewed_at IS NULL`, l.signerID); err == nil && ct.RowsAffected() > 0 {
			_ = event(ctx, s.db, l.reqID, l.signerID, "viewed", v.Signer.Name+" <"+v.Signer.Email+">", ip, agent, "")
		}
	}
	return v, nil
}

// filled reads the values of every signer who has signed, keyed by field id.
func (s *Service) filled(ctx context.Context, reqID string) (map[string]FieldVal, error) {
	rows, err := s.db.Query(ctx, `SELECT vals FROM esign_signers WHERE request_id = $1::uuid AND status = 'signed' ORDER BY pos`, reqID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[string]FieldVal{}
	for rows.Next() {
		var raw []byte
		if err := rows.Scan(&raw); err != nil {
			return nil, err
		}
		m := map[string]FieldVal{}
		_ = json.Unmarshal(raw, &m)
		for k, v := range m {
			out[k] = v
		}
	}
	return out, rows.Err()
}

// Signed is a signer's answer: a value for each of their fields that is not filled in for them.
type SignIn map[string]FieldVal

const maxPNG = 200 << 10

func checkVal(f Field, v FieldVal) (FieldVal, error) {
	v.Text = strings.TrimSpace(v.Text)
	limit := 120
	if f.Kind == KindText {
		limit = 300
	}
	if utf8.RuneCountInString(v.Text) > limit {
		return v, invalid("a field is too long")
	}
	if len(v.PNG) > 0 {
		if f.Kind != KindSignature && f.Kind != KindInitials {
			return v, invalid("only a signature or initials can be drawn")
		}
		if len(v.PNG) > maxPNG {
			return v, invalid("the drawing is too large")
		}
		cfg, err := png.DecodeConfig(bytes.NewReader(v.PNG))
		if err != nil || cfg.Width < 1 || cfg.Height < 1 || cfg.Width > 1200 || cfg.Height > 600 {
			return v, invalid("the drawing is not a usable picture")
		}
		v.Text = ""
	}
	return v, nil
}

// Sign records a signer's signature. Date fields take the moment of signing and name fields default to the signer's name.
func (s *Service) Sign(ctx context.Context, tok, ip, agent string, in SignIn) error {
	l, err := s.locate(ctx, tok)
	if err != nil {
		return err
	}
	tx, err := s.db.Begin(ctx)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback(ctx) }()
	var status, body, title, org, doc string
	var expires time.Time
	if err := tx.QueryRow(ctx, `SELECT status, body, title, org_id::text, document_id::text, expires_at FROM esign_requests WHERE id = $1::uuid FOR UPDATE`, l.reqID).Scan(&status, &body, &title, &org, &doc, &expires); err != nil {
		return err
	}
	if status != "pending" || s.now().After(expires) {
		return ErrClosed
	}
	var gstat, name, email string
	if err := tx.QueryRow(ctx, `SELECT status, name, email FROM esign_signers WHERE id = $1::uuid FOR UPDATE`, l.signerID).Scan(&gstat, &name, &email); err != nil {
		return err
	}
	switch gstat {
	case "waiting":
		return ErrNotYet
	case "sent":
	default:
		return ErrClosed
	}
	all, _ := Fields(body)
	vals := map[string]FieldVal{}
	today := s.now().UTC().Format("January 2, 2006")
	for _, f := range all {
		if f.Signer != l.pos {
			continue
		}
		v := in[f.ID]
		switch f.Kind {
		case KindDate:
			v = FieldVal{Text: today}
		case KindName:
			if strings.TrimSpace(v.Text) == "" {
				v.Text = name
			}
		}
		v, err := checkVal(f, v)
		if err != nil {
			return err
		}
		if v.Text == "" && len(v.PNG) == 0 {
			return invalid("every field assigned to you needs a value")
		}
		vals[f.ID] = v
	}
	raw, _ := json.Marshal(vals)
	if _, err := tx.Exec(ctx, `UPDATE esign_signers SET status = 'signed', signed_at = now(), sign_ip = $2, sign_agent = $3, vals = $4 WHERE id = $1::uuid`, l.signerID, ip, trunc(agent, 300), raw); err != nil {
		return err
	}
	if err := event(ctx, tx, l.reqID, l.signerID, "signed", name+" <"+email+">", ip, trunc(agent, 300), ""); err != nil {
		return err
	}
	var left int
	if err := tx.QueryRow(ctx, `SELECT count(*) FROM esign_signers WHERE request_id = $1::uuid AND status <> 'signed'`, l.reqID).Scan(&left); err != nil {
		return err
	}
	if err := tx.Commit(ctx); err != nil {
		return err
	}
	r, _ := s.Get(ctx, org, l.reqID)
	if r != nil {
		s.notifyInside(ctx, org, r.CreatedBy, "", doc, l.reqID, name+" signed \""+title+"\"", "signed"+l.signerID)
	}
	if left == 0 {
		return s.complete(ctx, l.reqID)
	}
	if r != nil && r.Ordered {
		for _, g := range r.Signers {
			if g.Status == "waiting" {
				s.deliver(ctx, l.reqID, g.Pos, "request")
				break
			}
		}
	}
	return nil
}

// Decline lets a signer refuse. The request ends, the document is released and the requester is told.
func (s *Service) Decline(ctx context.Context, tok, ip, agent, why string) error {
	l, err := s.locate(ctx, tok)
	if err != nil {
		return err
	}
	why = trunc(strings.TrimSpace(why), 500)
	tx, err := s.db.Begin(ctx)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback(ctx) }()
	var org, doc, title string
	err = tx.QueryRow(ctx, `UPDATE esign_requests SET status = 'declined' WHERE id = $1::uuid AND status = 'pending' AND expires_at > now() RETURNING org_id::text, document_id::text, title`, l.reqID).Scan(&org, &doc, &title)
	if errors.Is(err, pgx.ErrNoRows) {
		return ErrClosed
	}
	if err != nil {
		return err
	}
	var name, email string
	if err := tx.QueryRow(ctx, `UPDATE esign_signers SET status = 'declined', decline_reason = $2 WHERE id = $1::uuid AND status IN ('sent','waiting') RETURNING name, email`, l.signerID, why).Scan(&name, &email); err != nil {
		return ErrClosed
	}
	if err := event(ctx, tx, l.reqID, l.signerID, "declined", name+" <"+email+">", ip, trunc(agent, 300), why); err != nil {
		return err
	}
	if err := tx.Commit(ctx); err != nil {
		return err
	}
	r, _ := s.Get(ctx, org, l.reqID)
	if r != nil {
		s.notifyInside(ctx, org, r.CreatedBy, "", doc, l.reqID, name+" declined to sign \""+title+"\"", "declined")
		for _, g := range r.Signers {
			if g.ID != l.signerID && g.Status != "signed" {
				s.sendMail(ctx, org, g.Email, "Signature request ended: "+title, name+" declined to sign \""+title+"\", so the request has ended. Nothing more is needed from you.")
			}
		}
	}
	return nil
}

func trunc(s string, n int) string {
	if utf8.RuneCountInString(s) <= n {
		return s
	}
	return string([]rune(s)[:n])
}

// SignedPDF returns the signed file of a completed request.
func (s *Service) SignedPDF(ctx context.Context, reqID string) ([]byte, string, error) {
	var b []byte
	var title string
	err := s.db.QueryRow(ctx, `SELECT signed_pdf, title FROM esign_requests WHERE id = $1::uuid AND status = 'completed'`, reqID).Scan(&b, &title)
	if errors.Is(err, pgx.ErrNoRows) || len(b) == 0 {
		return nil, "", ErrNotFound
	}
	return b, title, err
}

// SignedPDFFor lets a signer download the signed file with their own link, once the request is complete.
func (s *Service) SignedPDFFor(ctx context.Context, tok string) ([]byte, string, error) {
	l, err := s.locate(ctx, tok)
	if err != nil {
		return nil, "", err
	}
	return s.SignedPDF(ctx, l.reqID)
}

// ---- mail ------------------------------------------------------------------------------------------------------------

func (s *Service) sendMail(ctx context.Context, org, to, subject, body string) {
	if s.mail == nil || !s.mail.Configured(ctx, org) {
		return
	}
	if _, err := mail.ParseAddress(to); err != nil {
		return
	}
	if err := s.mail.Send(ctx, org, to, subject, body); err != nil {
		s.log.Warn("esign mail", "error", err)
	}
}

// deliver sends a signer their link, as the first request or a reminder: an email through the install's mail, and a Hearth notification when the signer is a
// person in the company. The first send marks the signer as sent, whose turn it now is.
func (s *Service) deliver(ctx context.Context, reqID string, pos int, kind string) {
	var org, doc, title, msg, requester, creator, name, email, sid, principal string
	var sealed []byte
	var first bool
	err := s.db.QueryRow(ctx, `SELECT r.org_id::text, r.document_id::text, r.title, r.message, COALESCE((SELECT display_name FROM principals WHERE id = r.created_by),''), COALESCE(r.created_by::text,''),
		g.name, g.email, g.id::text, COALESCE(g.principal_id::text,''), g.token_sealed, g.sent_at IS NULL
		FROM esign_signers g JOIN esign_requests r ON r.id = g.request_id WHERE g.request_id = $1::uuid AND g.pos = $2`, reqID, pos).
		Scan(&org, &doc, &title, &msg, &requester, &creator, &name, &email, &sid, &principal, &sealed, &first)
	if err != nil {
		s.log.Warn("esign deliver", "error", err)
		return
	}
	tok, err := s.box.OpenString(sealed, "esign:"+reqID)
	if err != nil {
		s.log.Warn("esign deliver", "error", err)
		return
	}
	if first {
		_, _ = s.db.Exec(ctx, `UPDATE esign_signers SET status = 'sent', sent_at = now() WHERE id = $1::uuid`, sid)
		_ = event(ctx, s.db, reqID, sid, "sent", requester, "", "", name+" <"+email+">")
	}
	link := s.base + "/sign/" + tok
	subject, lead := requester+" asked you to sign: "+title, requester+" asked you to review and sign \""+title+"\"."
	if kind == "reminder" {
		subject, lead = "Reminder: "+requester+" is waiting for your signature on "+title, "A reminder: "+requester+" is still waiting for you to sign \""+title+"\"."
	}
	body := "Hello " + name + ",\n\n" + lead + "\n"
	if strings.TrimSpace(msg) != "" {
		body += "\n" + strings.TrimSpace(msg) + "\n"
	}
	body += "\nOpen the document and sign here:\n" + link + "\n\nThe link is yours alone: you need no account, and it stops working once you have signed or the request is cancelled.\n"
	s.sendMail(ctx, org, email, subject, body)
	s.notifyInside(ctx, org, principal, creator, doc, reqID, "Signature requested: "+title, kind+sid)
}
