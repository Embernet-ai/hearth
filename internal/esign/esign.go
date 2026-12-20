// Package esign is eSignature for Documents. A request freezes the document as it stands, names up to ten signers (inside the company or not) and an
// optional order, and mails each a one-time link. A signer needs no account: the link is the credential, and it is kept only as a SHA-256 and a sealed copy
// (so a reminder sends the same link). When the last signer has signed, the document is rendered with the signatures in place, an audit page is added at the
// end, and the whole is sealed with ML-DSA-87 (FIPS 204, the same strength as the rest of the house). The signed PDF is locked to the request.
package esign

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"time"

	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/Embernet-ai/hearth/internal/notify"
	"github.com/Embernet-ai/hearth/internal/platform/secret"
)

var (
	ErrNotFound = errors.New("esign: no such request")
	ErrClosed   = errors.New("esign: this request is no longer open")
	ErrNotYet   = errors.New("esign: it is not this signer's turn")
	ErrNoKey    = errors.New("esign: signing needs the install's encryption key")
	// ErrInvalid wraps a message fit to show the person.
	ErrInvalid = errors.New("esign: invalid")
)

func invalid(f string, a ...any) error { return fmt.Errorf("%w: %s", ErrInvalid, fmt.Sprintf(f, a...)) }

// Mailer is the install's own mail sending (internal/mailsettings): the org's relay, or the env one.
type Mailer interface {
	Configured(ctx context.Context, orgID string) bool
	Send(ctx context.Context, orgID, to, subject, body string) error
}

// Service holds the requests.
type Service struct {
	db   *pgxpool.Pool
	box  *secret.Box
	mail Mailer
	note *notify.Service
	base string
	log  *slog.Logger
	now  func() time.Time
}

func New(db *pgxpool.Pool, box *secret.Box, m Mailer, n *notify.Service, base string, log *slog.Logger) *Service {
	if log == nil {
		log = slog.Default()
	}
	return &Service{db: db, box: box, mail: m, note: n, base: strings.TrimRight(base, "/"), log: log, now: time.Now}
}

// Ready says whether signing can run here: the seal key needs the install's encryption key.
func (s *Service) Ready() bool { return s != nil && s.box != nil }

// SignerIn is a person asked to sign.
type SignerIn struct{ Name, Email string }

// CreateIn is a request to sign.
type CreateIn struct {
	Title      string
	Message    string
	Ordered    bool
	AutoRemind bool
	Signers    []SignerIn
}

// Signer is one signer as the requester sees them.
type Signer struct {
	ID         string     `json:"id"`
	Pos        int        `json:"pos"`
	Name       string     `json:"name"`
	Email      string     `json:"email"`
	Inside     bool       `json:"inside"`
	Status     string     `json:"status"`
	SentAt     *time.Time `json:"sentAt,omitempty"`
	ViewedAt   *time.Time `json:"viewedAt,omitempty"`
	SignedAt   *time.Time `json:"signedAt,omitempty"`
	Reminders  int        `json:"reminders"`
	DeclineWhy string     `json:"declineReason,omitempty"`
}

// Event is one line of the audit trail.
type Event struct {
	At     time.Time `json:"at"`
	Kind   string    `json:"kind"`
	Who    string    `json:"who"`
	IP     string    `json:"ip,omitempty"`
	Agent  string    `json:"agent,omitempty"`
	Detail string    `json:"detail,omitempty"`
}

// Request is one request with its signers.
type Request struct {
	ID          string     `json:"id"`
	DocumentID  string     `json:"documentId"`
	OrgID       string     `json:"-"`
	Title       string     `json:"title"`
	Message     string     `json:"message"`
	Ordered     bool       `json:"ordered"`
	AutoRemind  bool       `json:"autoRemind"`
	Status      string     `json:"status"`
	BodySHA256  string     `json:"bodySha256"`
	CreatedAt   time.Time  `json:"createdAt"`
	ExpiresAt   time.Time  `json:"expiresAt"`
	CompletedAt *time.Time `json:"completedAt,omitempty"`
	CancelledAt *time.Time `json:"cancelledAt,omitempty"`
	SignedSHA   string     `json:"signedSha256,omitempty"`
	AuditSHA    string     `json:"auditSha256,omitempty"`
	SealAlg     string     `json:"sealAlg,omitempty"`
	SealKeyID   string     `json:"sealKeyId,omitempty"`
	CreatedBy   string     `json:"-"`
	Requester   string     `json:"requester"`
	Signers     []Signer   `json:"signers"`
}

func newToken() (string, error) {
	b := make([]byte, 32)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	return base64.RawURLEncoding.EncodeToString(b), nil
}

func sha(b []byte) []byte { h := sha256.Sum256(b); return h[:] }
func hx(b []byte) string  { return hex.EncodeToString(b) }

func (s *Service) sealTok(tok, reqID string) ([]byte, error) {
	return s.box.SealString(tok, "esign:"+reqID)
}

type execer interface {
	Exec(ctx context.Context, sql string, args ...any) (pgconn.CommandTag, error)
}

func event(ctx context.Context, q execer, reqID, signerID, kind, who, ip, agent, detail string) error {
	_, err := q.Exec(ctx, `INSERT INTO esign_events (request_id, signer_id, kind, who, ip, agent, detail) VALUES ($1, NULLIF($2,'')::uuid, $3, $4, $5, $6, $7)`,
		reqID, signerID, kind, who, ip, agent, detail)
	return err
}

func newID() string {
	b := make([]byte, 16)
	_, _ = rand.Read(b)
	b[6] = b[6]&0x0f | 0x40
	b[8] = b[8]&0x3f | 0x80
	h := hex.EncodeToString(b)
	return h[:8] + "-" + h[8:12] + "-" + h[12:16] + "-" + h[16:20] + "-" + h[20:]
}
