package esign

import (
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/go-pdf/fpdf"
	"github.com/jackc/pgx/v5"

	"github.com/Embernet-ai/hearth/internal/docexport"
)

// fill puts each signer's values in the places the fields were. A typed signature is set in bold italic, a drawn one is a picture.
func fillBody(body string, vals map[string]FieldVal, picks map[string]FieldVal) (*docexport.Node, error) {
	var walk func(n *docexport.Node)
	walk = func(n *docexport.Node) {
		for i, c := range n.Content {
			if c.Type != "signField" {
				walk(c)
				continue
			}
			id, _ := c.Attrs["id"].(string)
			kind, _ := c.Attrs["kind"].(string)
			v, ok := vals[id]
			switch {
			case ok && len(v.PNG) > 0:
				picks[id] = v
				n.Content[i] = &docexport.Node{Type: "image", Attrs: map[string]any{"src": "esign:" + id, "alt": "signature", "width": "28%"}}
			case ok:
				t := &docexport.Node{Type: "text", Text: v.Text}
				if kind == KindSignature || kind == KindInitials {
					t.Marks = []docexport.Mark{{Type: "bold"}, {Type: "italic"}}
				}
				n.Content[i] = t
			default:
				n.Content[i] = &docexport.Node{Type: "text", Text: "[unsigned]"}
			}
		}
	}
	return docexport.ParseWith(body, walk)
}

type pngs map[string]FieldVal

func (p pngs) Fetch(src string) ([]byte, string, bool) {
	v, ok := p[strings.TrimPrefix(src, "esign:")]
	if !ok || len(v.PNG) == 0 {
		return nil, "", false
	}
	return v.PNG, "image/png", true
}

// complete is run when the last signer has signed: render, seal, lock.
func (s *Service) complete(ctx context.Context, reqID string) error {
	tx, err := s.db.Begin(ctx)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback(ctx) }()
	var org, title, body string
	err = tx.QueryRow(ctx, `SELECT org_id::text, title, body FROM esign_requests WHERE id = $1::uuid AND status = 'pending' FOR UPDATE`, reqID).Scan(&org, &title, &body)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil // someone else completed it
	}
	if err != nil {
		return err
	}
	var left int
	if err := tx.QueryRow(ctx, `SELECT count(*) FROM esign_signers WHERE request_id = $1::uuid AND status <> 'signed'`, reqID).Scan(&left); err != nil || left > 0 {
		return err
	}
	if err := event(ctx, tx, reqID, "", "completed", "all signers have signed", "", "", ""); err != nil {
		return err
	}
	if err := tx.Commit(ctx); err != nil {
		return err
	}
	// the events are final now: everything below reads them back, so the seal and the page agree to the microsecond
	r, err := s.Get(ctx, org, reqID)
	if err != nil {
		return err
	}
	vals, err := s.filled(ctx, reqID)
	if err != nil {
		return err
	}
	picks := map[string]FieldVal{}
	doc, err := fillBody(body, vals, picks)
	if err != nil {
		return err
	}
	contentSHA, auditSHA, err := s.hashes(ctx, reqID)
	if err != nil {
		return err
	}
	k, err := s.sealKey(ctx, org)
	if err != nil {
		return err
	}
	seal, err := s.sealJSON(reqID, contentSHA, auditSHA, k)
	if err != nil {
		return err
	}
	evs, _ := s.Events(ctx, reqID)
	sj, _ := json.MarshalIndent(seal, "", "  ")
	pdf, err := docexport.PDFWith(doc, title, pngs(picks), docexport.PDFExtras{
		Appendix: func(p *fpdf.Fpdf) { drawAudit(p, r, evs, seal, s.signerFacts(ctx, reqID)) },
		Attach:   []fpdf.Attachment{{Content: sj, Filename: "hearth-esign-seal.json", Description: "ML-DSA-87 seal over this document and its audit trail"}},
		Author:   r.Requester, Keywords: "hearth-esign " + reqID + " " + contentSHA,
	})
	if err != nil {
		return fmt.Errorf("esign: signed pdf: %w", err)
	}
	h := sha256.Sum256(pdf)
	sig, _ := base64Dec(seal.Signature)
	if _, err := s.db.Exec(ctx, `UPDATE esign_requests SET status = 'completed', completed_at = now(), signed_pdf = $2, signed_sha256 = $3, audit_sha256 = $4, seal_alg = $5, seal_key_id = $6, seal_sig = $7
		WHERE id = $1::uuid AND status = 'pending'`, reqID, pdf, fmt.Sprintf("%x", h), auditSHA, SealAlg, seal.KeyID, sig); err != nil {
		return err
	}
	for _, g := range r.Signers {
		var tok string
		if t, err := s.tokenOf(ctx, g.ID, reqID); err == nil {
			tok = t
		}
		s.sendMail(ctx, org, g.Email, "Signed by everyone: "+title,
			"Everyone has signed \""+title+"\". Download the signed copy, with its audit page, here:\n"+s.base+"/sign/"+tok+"\n")
	}
	s.notifyInside(ctx, org, r.CreatedBy, "", r.DocumentID, reqID, "Everyone signed \""+title+"\"", "completed")
	for _, g := range r.Signers {
		var p string
		_ = s.db.QueryRow(ctx, `SELECT COALESCE(principal_id::text,'') FROM esign_signers WHERE id = $1::uuid`, g.ID).Scan(&p)
		if p != "" && p != r.CreatedBy {
			s.notifyInside(ctx, org, p, "", r.DocumentID, reqID, "Everyone signed \""+title+"\"", "completed"+g.ID)
		}
	}
	return nil
}

func (s *Service) tokenOf(ctx context.Context, signerID, reqID string) (string, error) {
	var sealed []byte
	if err := s.db.QueryRow(ctx, `SELECT token_sealed FROM esign_signers WHERE id = $1::uuid`, signerID).Scan(&sealed); err != nil {
		return "", err
	}
	return s.box.OpenString(sealed, "esign:"+reqID)
}

type signerFact struct {
	Pos         int
	Name, Email string
	Inside      bool
	SignedAt    time.Time
	IP, Agent   string
}

func (s *Service) signerFacts(ctx context.Context, reqID string) []signerFact {
	rows, err := s.db.Query(ctx, `SELECT pos, name, email, principal_id IS NOT NULL, COALESCE(signed_at,'epoch'::timestamptz), COALESCE(sign_ip,''), COALESCE(sign_agent,'') FROM esign_signers WHERE request_id = $1::uuid ORDER BY pos`, reqID)
	if err != nil {
		return nil
	}
	defer rows.Close()
	var out []signerFact
	for rows.Next() {
		var f signerFact
		if rows.Scan(&f.Pos, &f.Name, &f.Email, &f.Inside, &f.SignedAt, &f.IP, &f.Agent) == nil {
			out = append(out, f)
		}
	}
	return out
}

func clean(s string) string {
	var b strings.Builder
	for _, r := range s {
		if r >= 0x20 && r < 0x2500 {
			b.WriteRune(r)
		} else {
			b.WriteRune('?')
		}
	}
	return b.String()
}

// drawAudit adds the audit trail page(s) to the end of the PDF: who, when, from where, the document hash and what sealed it.
func drawAudit(p *fpdf.Fpdf, r *Request, evs []Event, seal Seal, signers []signerFact) {
	p.AddPage()
	l, _, rm, _ := p.GetMargins()
	pw, _ := p.GetPageSize()
	w := pw - l - rm
	head := func(t string) {
		p.Ln(6)
		p.SetFont("Go", "B", 11)
		p.SetTextColor(0, 0, 0)
		p.SetX(l)
		p.CellFormat(w, 16, t, "B", 1, "L", false, 0, "")
		p.Ln(3)
	}
	kv := func(k, v string) {
		p.SetFont("Go", "B", 9)
		p.SetX(l)
		p.CellFormat(110, 12, clean(k), "", 0, "L", false, 0, "")
		p.SetFont("Go", "", 9)
		p.MultiCell(w-110, 12, clean(v), "", "L", false)
	}
	p.SetFont("Go", "B", 18)
	p.SetTextColor(0, 0, 0)
	p.SetX(l)
	p.CellFormat(w, 26, "Audit trail", "", 1, "L", false, 0, "")
	p.SetFont("Go", "", 9)
	p.SetTextColor(95, 99, 104)
	p.MultiCell(w, 12, clean("Signed with Hearth eSignature. Everything below is covered by the seal at the end of this page."), "", "L", false)
	p.SetTextColor(0, 0, 0)
	head("Document")
	kv("Title", r.Title)
	kv("Requested by", r.Requester)
	kv("Request", r.ID)
	kv("Sent", r.CreatedAt.UTC().Format("2006-01-02 15:04:05 UTC"))
	if r.CompletedAt != nil {
		kv("Completed", r.CompletedAt.UTC().Format("2006-01-02 15:04:05 UTC"))
	}
	kv("Signing order", map[bool]string{true: "In order, one signer at a time", false: "All signers at once"}[r.Ordered])
	kv("Document hash (SHA-256)", r.BodySHA256+" (the document as frozen when sent)")
	kv("Signed content hash (SHA-256)", seal.Document+" (that text with every signature)")
	head("Signers")
	for _, g := range signers {
		where := "outside the company"
		if g.Inside {
			where = "inside the company"
		}
		kv(fmt.Sprintf("%d. %s", g.Pos, g.Name), g.Email+", "+where)
		kv("   signed", g.SignedAt.UTC().Format("2006-01-02 15:04:05 UTC")+" from "+g.IP)
		kv("   device", trunc(g.Agent, 140))
	}
	head("Events")
	p.SetFont("Go", "", 8)
	for _, e := range evs {
		line := e.At.UTC().Format("2006-01-02 15:04:05") + "  " + e.Kind + "  " + e.Who
		if e.IP != "" {
			line += "  " + e.IP
		}
		if e.Detail != "" && e.Kind != "created" {
			line += "  " + e.Detail
		}
		p.SetX(l)
		p.MultiCell(w, 10.5, clean(line), "", "L", false)
	}
	head("Seal")
	kv("Algorithm", seal.Algorithm+" (FIPS 204, post-quantum), context "+seal.Context)
	kv("Key", seal.KeyID)
	kv("Audit hash (SHA-256)", seal.Audit)
	kv("Signature", trunc(seal.Signature, 96)+"... (full signature and public key: the attached hearth-esign-seal.json)")
	p.SetFont("Go", "", 8)
	p.SetTextColor(95, 99, 104)
	p.SetX(l)
	p.MultiCell(w, 10.5, clean("Verify at "+"/sign-verify/"+r.ID+" on the server that made this file, or check the signature in hearth-esign-seal.json against the message \"hearth-esign-v1\" lines it describes with any ML-DSA-87 verifier."), "", "L", false)
}

func base64Dec(s string) ([]byte, error) { return base64.StdEncoding.DecodeString(s) }
