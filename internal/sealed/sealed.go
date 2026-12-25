// Package sealed stores encrypted documents. Everything it holds is ciphertext or a public key: the browser makes the keys and seals the
// text, and nothing here can open either. Its job is to keep the envelopes, hand each one only to a person who may open the document, and
// refuse a save that was made against an old revision. The design, including lost keys, is in the codex:
// work/notes/2026-12-25-hearth-encrypted-documents-k36.md.
package sealed

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

// Alg is the one suite: ML-KEM-1024 key exchange, ML-DSA-87 signatures, AES-256-GCM data. There is no classical fallback to select.
const Alg = "ML-KEM-1024+AES-256-GCM+ML-DSA-87"

const (
	// MaxEnvelope is the largest sealed document, pictures included.
	MaxEnvelope = 24 << 20
	maxWraps    = 500
)

var (
	ErrNoKeys   = errors.New("no encryption keys are set up")
	ErrConflict = errors.New("somebody saved a newer revision")
	ErrBad      = errors.New("that is not a valid encrypted document")
	ErrNotFound = errors.New("no such encrypted document")
)

// Keys is one person's encryption record: public keys, and the private keys sealed under a passphrase and a recovery key.
type Keys struct {
	PersonID     string          `json:"person_id,omitempty"`
	KemPublic    string          `json:"kem_public"`
	SigPublic    string          `json:"sig_public"`
	Fingerprint  string          `json:"fingerprint"`
	Alg          string          `json:"alg"`
	PassWrap     json.RawMessage `json:"pass_wrap,omitempty"`
	RecoveryWrap json.RawMessage `json:"recovery_wrap,omitempty"`
	Generation   int             `json:"generation"`
}

// Envelope is the part of a sealed document the server reads: the revision, who saved it, and who has a wrap. The text and the title are
// inside ct and stay unreadable here.
type Envelope struct {
	V      int    `json:"v"`
	Alg    string `json:"alg"`
	Rev    int    `json:"rev"`
	Author string `json:"author"`
	Nonce  string `json:"nonce"`
	Ct     string `json:"ct"`
	Sig    string `json:"sig"`
	Wraps  []struct {
		Pid string `json:"pid"`
	} `json:"wraps"`
}

// Holders returns the people the envelope can be opened by.
func (e *Envelope) Holders() []string {
	out := make([]string, 0, len(e.Wraps))
	for _, w := range e.Wraps {
		out = append(out, w.Pid)
	}
	return out
}

// Parse checks an envelope's shape. It cannot check the cryptography: that is the point.
func Parse(text string) (*Envelope, error) {
	if len(text) == 0 || len(text) > MaxEnvelope {
		return nil, ErrBad
	}
	var e Envelope
	if err := json.Unmarshal([]byte(text), &e); err != nil {
		return nil, ErrBad
	}
	if e.V != 1 || e.Alg != Alg || e.Rev < 1 || e.Author == "" || e.Nonce == "" || e.Ct == "" || e.Sig == "" || len(e.Wraps) == 0 || len(e.Wraps) > maxWraps {
		return nil, ErrBad
	}
	seen := map[string]bool{}
	for _, w := range e.Wraps {
		if w.Pid == "" || seen[w.Pid] {
			return nil, ErrBad
		}
		seen[w.Pid] = true
	}
	if !seen[e.Author] {
		return nil, ErrBad
	}
	return &e, nil
}

// Service reads and writes keys and envelopes.
type Service struct{ db *pgxpool.Pool }

func New(db *pgxpool.Pool) *Service { return &Service{db: db} }

// MyKeys is the record, private wraps included, for the person it belongs to.
func (s *Service) MyKeys(ctx context.Context, orgID, person string) (*Keys, error) {
	var k Keys
	err := s.db.QueryRow(ctx, `SELECT kem_public, sig_public, fingerprint, alg, pass_wrap, recovery_wrap, generation FROM person_keys WHERE org_id=$1 AND person_id=$2`,
		orgID, person).Scan(&k.KemPublic, &k.SigPublic, &k.Fingerprint, &k.Alg, &k.PassWrap, &k.RecoveryWrap, &k.Generation)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, ErrNoKeys
	}
	k.PersonID = person
	return &k, err
}

// PublicKeys returns the public halves for the people asked about. A person with no keys is missing from the answer.
func (s *Service) PublicKeys(ctx context.Context, orgID string, people []string) (map[string]Keys, error) {
	out := map[string]Keys{}
	if len(people) == 0 {
		return out, nil
	}
	rows, err := s.db.Query(ctx, `SELECT person_id, kem_public, sig_public, fingerprint, alg, generation FROM person_keys WHERE org_id=$1 AND person_id = ANY($2::uuid[])`, orgID, people)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var k Keys
		if err := rows.Scan(&k.PersonID, &k.KemPublic, &k.SigPublic, &k.Fingerprint, &k.Alg, &k.Generation); err != nil {
			return nil, err
		}
		out[k.PersonID] = k
	}
	return out, rows.Err()
}

// HasKeys lists which of the people have encryption set up.
func (s *Service) HasKeys(ctx context.Context, orgID string, people []string) (map[string]bool, error) {
	pk, err := s.PublicKeys(ctx, orgID, people)
	out := map[string]bool{}
	for id := range pk {
		out[id] = true
	}
	return out, err
}

// SetKeys stores a person's keys the first time. Replacing them is Reset, which says so.
func (s *Service) SetKeys(ctx context.Context, orgID, person string, k Keys) error {
	if err := checkKeys(k); err != nil {
		return err
	}
	tag, err := s.db.Exec(ctx, `INSERT INTO person_keys (org_id, person_id, kem_public, sig_public, fingerprint, alg, pass_wrap, recovery_wrap)
		VALUES ($1,$2,$3,$4,$5,$6,$7,$8) ON CONFLICT DO NOTHING`, orgID, person, k.KemPublic, k.SigPublic, k.Fingerprint, k.Alg, k.PassWrap, k.RecoveryWrap)
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		return errors.New("encryption keys are already set up")
	}
	return nil
}

// Reset replaces a person's keys after they lost both the passphrase and the recovery key. Documents only they held stay sealed for good.
func (s *Service) Reset(ctx context.Context, orgID, person string, k Keys) error {
	if err := checkKeys(k); err != nil {
		return err
	}
	_, err := s.db.Exec(ctx, `INSERT INTO person_keys (org_id, person_id, kem_public, sig_public, fingerprint, alg, pass_wrap, recovery_wrap)
		VALUES ($1,$2,$3,$4,$5,$6,$7,$8)
		ON CONFLICT (org_id, person_id) DO UPDATE SET kem_public=EXCLUDED.kem_public, sig_public=EXCLUDED.sig_public, fingerprint=EXCLUDED.fingerprint,
		  alg=EXCLUDED.alg, pass_wrap=EXCLUDED.pass_wrap, recovery_wrap=EXCLUDED.recovery_wrap, generation=person_keys.generation+1, updated_at=now()`,
		orgID, person, k.KemPublic, k.SigPublic, k.Fingerprint, k.Alg, k.PassWrap, k.RecoveryWrap)
	return err
}

// ChangePassphrase replaces the passphrase wrap only. The keys, and so every document, stay as they are.
func (s *Service) ChangePassphrase(ctx context.Context, orgID, person string, wrap json.RawMessage) error {
	if !json.Valid(wrap) {
		return ErrBad
	}
	tag, err := s.db.Exec(ctx, `UPDATE person_keys SET pass_wrap=$3, updated_at=now() WHERE org_id=$1 AND person_id=$2`, orgID, person, []byte(wrap))
	if err == nil && tag.RowsAffected() == 0 {
		return ErrNoKeys
	}
	return err
}

func checkKeys(k Keys) error {
	if k.Alg != Alg || k.KemPublic == "" || k.SigPublic == "" || k.Fingerprint == "" || !json.Valid(k.PassWrap) || !json.Valid(k.RecoveryWrap) || len(k.PassWrap) < 2 || len(k.RecoveryWrap) < 2 {
		return fmt.Errorf("%w: keys", ErrBad)
	}
	return nil
}

// Doc is a stored envelope.
type Doc struct {
	DocumentID string
	Rev        int
	Envelope   string
	SavedBy    string
}

// Get reads the newest envelope of a document.
func (s *Service) Get(ctx context.Context, orgID, docID string) (*Doc, error) {
	var d Doc
	err := s.db.QueryRow(ctx, `SELECT document_id, rev, envelope, saved_by FROM sealed_documents WHERE org_id=$1 AND document_id=$2`, orgID, docID).Scan(&d.DocumentID, &d.Rev, &d.Envelope, &d.SavedBy)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, ErrNotFound
	}
	return &d, err
}

// Revisions lists the revisions kept, newest first, with who saved each.
func (s *Service) Revisions(ctx context.Context, orgID, docID string) ([]Doc, error) {
	rows, err := s.db.Query(ctx, `SELECT h.document_id, h.rev, '', h.saved_by FROM sealed_history h JOIN documents d ON d.id=h.document_id WHERE d.org_id=$1 AND h.document_id=$2 ORDER BY h.rev DESC LIMIT 200`, orgID, docID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Doc
	for rows.Next() {
		var d Doc
		if err := rows.Scan(&d.DocumentID, &d.Rev, &d.Envelope, &d.SavedBy); err != nil {
			return nil, err
		}
		out = append(out, d)
	}
	return out, rows.Err()
}

// Revision reads one kept envelope.
func (s *Service) Revision(ctx context.Context, orgID, docID string, rev int) (*Doc, error) {
	var d Doc
	err := s.db.QueryRow(ctx, `SELECT h.document_id, h.rev, h.envelope, h.saved_by FROM sealed_history h JOIN documents x ON x.id=h.document_id WHERE x.org_id=$1 AND h.document_id=$2 AND h.rev=$3`, orgID, docID, rev).Scan(&d.DocumentID, &d.Rev, &d.Envelope, &d.SavedBy)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, ErrNotFound
	}
	return &d, err
}

// Save stores revision base+1. base 0 makes the first one. A second saver working from an older revision gets ErrConflict and keeps
// their text on screen.
func (s *Service) Save(ctx context.Context, orgID, docID, person string, base int, envelope string) (*Envelope, error) {
	e, err := Parse(envelope)
	if err != nil {
		return nil, err
	}
	if e.Rev != base+1 || e.Author != person {
		return nil, ErrBad
	}
	tx, err := s.db.Begin(ctx)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback(ctx) //nolint:errcheck
	var cur int
	err = tx.QueryRow(ctx, `SELECT rev FROM sealed_documents WHERE org_id=$1 AND document_id=$2 FOR UPDATE`, orgID, docID).Scan(&cur)
	switch {
	case errors.Is(err, pgx.ErrNoRows):
		if base != 0 {
			return nil, ErrConflict
		}
		if _, err := tx.Exec(ctx, `INSERT INTO sealed_documents (document_id, org_id, rev, envelope, saved_by) VALUES ($1,$2,$3,$4,$5)`, docID, orgID, e.Rev, envelope, person); err != nil {
			return nil, err
		}
	case err != nil:
		return nil, err
	default:
		if cur != base {
			return nil, ErrConflict
		}
		if _, err := tx.Exec(ctx, `UPDATE sealed_documents SET rev=$3, envelope=$4, saved_by=$5, saved_at=now() WHERE org_id=$1 AND document_id=$2`, orgID, docID, e.Rev, envelope, person); err != nil {
			return nil, err
		}
	}
	// Autosave sends a revision every few seconds, so history keeps one per ten minutes of work by the same person, and every change of hands.
	if _, err := tx.Exec(ctx, `INSERT INTO sealed_history (document_id, rev, envelope, saved_by)
		SELECT $1,$2,$3,$4 WHERE NOT EXISTS (SELECT 1 FROM sealed_history h WHERE h.document_id=$1 AND h.saved_by=$4 AND h.saved_at > now() - interval '10 minutes'
		  AND h.rev = (SELECT max(rev) FROM sealed_history WHERE document_id=$1))`, docID, e.Rev, envelope, person); err != nil {
		return nil, err
	}
	return e, tx.Commit(ctx)
}
