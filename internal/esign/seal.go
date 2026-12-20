package esign

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"sort"
	"time"

	"github.com/cloudflare/circl/sign/mldsa/mldsa87"
	"github.com/jackc/pgx/v5"
)

// The seal is an ML-DSA-87 signature (FIPS 204, CNSA 2.0), one key pair per org, its seed sealed with the install's encryption key. It covers the request,
// the hash of the frozen document with every signer's values, and the hash of the audit trail, so a changed word, signature or log line no longer verifies.
const (
	SealAlg     = "ML-DSA-87"
	sealContext = "hearth-esign-v1"
)

func keyIDOf(pub *mldsa87.PublicKey) string {
	h := sha256.Sum256(pub.Bytes())
	return hex.EncodeToString(h[:8])
}

func (s *Service) sealKey(ctx context.Context, org string) (*mldsa87.PrivateKey, error) {
	read := func() (*mldsa87.PrivateKey, error) {
		var sealed []byte
		err := s.db.QueryRow(ctx, `SELECT seed FROM esign_seal_keys WHERE org_id = $1::uuid`, org).Scan(&sealed)
		if err != nil {
			return nil, err
		}
		seed, err := s.box.Open(sealed, "esign-seal:"+org)
		if err != nil || len(seed) != mldsa87.SeedSize {
			return nil, errors.New("esign: the seal key cannot be opened")
		}
		var sd [mldsa87.SeedSize]byte
		copy(sd[:], seed)
		_, sk := mldsa87.NewKeyFromSeed(&sd)
		return sk, nil
	}
	k, err := read()
	if err == nil {
		return k, nil
	}
	if !errors.Is(err, pgx.ErrNoRows) {
		return nil, err
	}
	var sd [mldsa87.SeedSize]byte
	if _, err := rand.Read(sd[:]); err != nil {
		return nil, err
	}
	pk, _ := mldsa87.NewKeyFromSeed(&sd)
	sealed, err := s.box.Seal(sd[:], "esign-seal:"+org)
	if err != nil {
		return nil, err
	}
	if _, err := s.db.Exec(ctx, `INSERT INTO esign_seal_keys (org_id, seed, pub, key_id) VALUES ($1::uuid,$2,$3,$4) ON CONFLICT (org_id) DO NOTHING`, org, sealed, pk.Bytes(), keyIDOf(pk)); err != nil {
		return nil, err
	}
	return read()
}

type canonSigner struct {
	Pos      int                 `json:"pos"`
	Name     string              `json:"name"`
	Email    string              `json:"email"`
	Status   string              `json:"status"`
	SignedAt string              `json:"signedAt"`
	IP       string              `json:"ip"`
	Agent    string              `json:"agent"`
	Vals     map[string]FieldVal `json:"vals"`
}

type canonEvent struct {
	At     string `json:"at"`
	Kind   string `json:"kind"`
	Who    string `json:"who"`
	IP     string `json:"ip"`
	Agent  string `json:"agent"`
	Detail string `json:"detail"`
}

// hashes computes the two hashes the seal covers, from what the database holds: the document hash (the frozen body and every signer's values) and the
// audit hash (the signers' facts and every event). The same function runs at completion and at verification.
func (s *Service) hashes(ctx context.Context, reqID string) (contentSHA, auditSHA string, err error) {
	var body string
	if err = s.db.QueryRow(ctx, `SELECT body FROM esign_requests WHERE id = $1::uuid`, reqID).Scan(&body); err != nil {
		return
	}
	rows, err := s.db.Query(ctx, `SELECT pos, name, email, status, COALESCE(signed_at, 'epoch'::timestamptz), COALESCE(sign_ip,''), COALESCE(sign_agent,''), vals FROM esign_signers WHERE request_id = $1::uuid ORDER BY pos`, reqID)
	if err != nil {
		return
	}
	var cs []canonSigner
	for rows.Next() {
		var c canonSigner
		var at time.Time
		var raw []byte
		if err = rows.Scan(&c.Pos, &c.Name, &c.Email, &c.Status, &at, &c.IP, &c.Agent, &raw); err != nil {
			rows.Close()
			return
		}
		c.SignedAt = at.UTC().Format(time.RFC3339Nano)
		_ = json.Unmarshal(raw, &c.Vals)
		cs = append(cs, c)
	}
	rows.Close()
	valsOnly := make([]map[string]FieldVal, len(cs))
	for i, c := range cs {
		valsOnly[i] = c.Vals
	}
	vj, _ := json.Marshal(valsOnly) // map keys marshal sorted
	h := sha256.New()
	h.Write([]byte(body))
	h.Write([]byte("\n"))
	h.Write(vj)
	contentSHA = hex.EncodeToString(h.Sum(nil))
	evs, err := s.Events(ctx, reqID)
	if err != nil {
		return
	}
	ce := make([]canonEvent, len(evs))
	for i, e := range evs {
		ce[i] = canonEvent{e.At.UTC().Format(time.RFC3339Nano), e.Kind, e.Who, e.IP, e.Agent, e.Detail}
	}
	sort.SliceStable(cs, func(i, j int) bool { return cs[i].Pos < cs[j].Pos })
	aj, _ := json.Marshal(map[string]any{"signers": cs, "events": ce})
	a := sha256.Sum256(aj)
	auditSHA = hex.EncodeToString(a[:])
	return
}

func sealMessage(reqID, contentSHA, auditSHA string) []byte {
	return []byte(sealContext + "\nrequest " + reqID + "\ndocument " + contentSHA + "\naudit " + auditSHA + "\n")
}

// Seal is what the audit page and the attached seal.json carry, enough to verify the seal with no Hearth at all.
type Seal struct {
	Version   string `json:"version"`
	Algorithm string `json:"algorithm"`
	Context   string `json:"context"`
	Request   string `json:"request"`
	Document  string `json:"documentSha256"`
	Audit     string `json:"auditSha256"`
	KeyID     string `json:"keyId"`
	PublicKey string `json:"publicKey"`
	Signature string `json:"signature"`
}

// Verification is the answer to "is this seal good", recomputed from the database.
type Verification struct {
	Valid      bool   `json:"valid"`
	Request    string `json:"request"`
	Title      string `json:"title"`
	Algorithm  string `json:"algorithm"`
	KeyID      string `json:"keyId"`
	Document   string `json:"documentSha256"`
	Audit      string `json:"auditSha256"`
	SignedPDF  string `json:"signedPdfSha256"`
	PDFMatches bool   `json:"pdfMatches"`
	PublicKey  string `json:"publicKey"`
	Completed  string `json:"completedAt"`
}

// Verify recomputes the document and audit hashes from the stored request, checks the ML-DSA-87 signature over them with the org's public key, and checks the
// stored PDF still has the hash recorded when it was made.
func (s *Service) Verify(ctx context.Context, reqID string) (*Verification, error) {
	var org, title, status, pdfSha, keyID string
	var sig, pdf, pub []byte
	var done *time.Time
	err := s.db.QueryRow(ctx, `SELECT r.org_id::text, r.title, r.status, COALESCE(r.signed_sha256,''), COALESCE(r.seal_key_id,''), r.seal_sig, r.signed_pdf, r.completed_at
		FROM esign_requests r WHERE r.id = $1::uuid`, reqID).Scan(&org, &title, &status, &pdfSha, &keyID, &sig, &pdf, &done)
	if errors.Is(err, pgx.ErrNoRows) || status != "completed" {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	if err := s.db.QueryRow(ctx, `SELECT pub FROM esign_seal_keys WHERE org_id = $1::uuid`, org).Scan(&pub); err != nil {
		return nil, err
	}
	v := &Verification{Request: reqID, Title: title, Algorithm: SealAlg, KeyID: keyID, SignedPDF: pdfSha, PublicKey: base64.StdEncoding.EncodeToString(pub)}
	if done != nil {
		v.Completed = done.UTC().Format(time.RFC3339)
	}
	h := sha256.Sum256(pdf)
	v.PDFMatches = hex.EncodeToString(h[:]) == pdfSha
	c, a, err := s.hashes(ctx, reqID)
	if err != nil {
		return nil, err
	}
	v.Document, v.Audit = c, a
	var pk mldsa87.PublicKey
	if err := pk.UnmarshalBinary(pub); err != nil {
		return v, nil
	}
	v.Valid = v.PDFMatches && mldsa87.Verify(&pk, sealMessage(reqID, c, a), []byte(sealContext), sig)
	return v, nil
}

func (s *Service) sealJSON(reqID, c, a string, k *mldsa87.PrivateKey) (Seal, error) {
	sig := make([]byte, mldsa87.SignatureSize)
	if err := mldsa87.SignTo(k, sealMessage(reqID, c, a), []byte(sealContext), true, sig); err != nil {
		return Seal{}, fmt.Errorf("esign: seal: %w", err)
	}
	return Seal{Version: sealContext, Algorithm: SealAlg, Context: sealContext, Request: reqID, Document: c, Audit: a, KeyID: keyIDOf(k.Public().(*mldsa87.PublicKey)),
		PublicKey: base64.StdEncoding.EncodeToString(k.Public().(*mldsa87.PublicKey).Bytes()), Signature: base64.StdEncoding.EncodeToString(sig)}, nil
}
