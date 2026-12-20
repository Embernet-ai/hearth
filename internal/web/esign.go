package web

// eSignature for Documents (internal/esign): the editor's side (ask for signatures, see the status, remind, cancel, download the signed file) behind the
// session, and the signing page and its verification, which are public: a signer needs no account, the one-time link is the credential.

import (
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"html"
	"net/http"
	"strconv"
	"strings"

	"github.com/Embernet-ai/hearth/internal/auth"
	"github.com/Embernet-ai/hearth/internal/core"
	"github.com/Embernet-ai/hearth/internal/docexport"
	"github.com/Embernet-ai/hearth/internal/docs"
	"github.com/Embernet-ai/hearth/internal/esign"
	"github.com/Embernet-ai/hearth/internal/platform/httpx"
)

func (s *Server) esignErr(w http.ResponseWriter, r *http.Request, err error) {
	switch {
	case errors.Is(err, esign.ErrInvalid):
		s.writeJSON(w, http.StatusBadRequest, map[string]string{"error": strings.TrimPrefix(err.Error(), "esign: invalid: ")})
	case errors.Is(err, esign.ErrNoKey):
		s.writeJSON(w, http.StatusConflict, map[string]string{"error": "signing needs this install's encryption key (HEARTH_ENCRYPTION_KEY)"})
	case errors.Is(err, esign.ErrNotFound):
		s.writeJSON(w, http.StatusNotFound, map[string]string{"error": "no such request"})
	case errors.Is(err, esign.ErrClosed):
		s.writeJSON(w, http.StatusConflict, map[string]string{"error": "that request is no longer open"})
	case errors.Is(err, esign.ErrNotYet):
		s.writeJSON(w, http.StatusConflict, map[string]string{"error": "it is not your turn to sign yet"})
	default:
		s.log.ErrorContext(r.Context(), "esign", "error", err)
		s.writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "that could not be done"})
	}
}

// getDocESign is the panel's state: the latest request with its signers and audit trail, and the link for the signed-in person when it is their turn.
func (s *Server) getDocESign(w http.ResponseWriter, r *http.Request) {
	id := auth.From(r.Context())
	d, can, ok := s.canEditDoc(r, id, r.PathValue("id"))
	if !ok || s.esign == nil {
		s.writeJSON(w, http.StatusNotFound, map[string]string{"error": "no such document"})
		return
	}
	out := map[string]any{"ready": s.esign.Ready(), "canRequest": can, "mailReady": s.orgMail != nil && s.orgMail.Configured(r.Context(), id.OrgID)}
	if req, err := s.esign.Latest(r.Context(), id.OrgID, d.ID); err == nil && req != nil {
		out["request"] = req
		if evs, err := s.esign.Events(r.Context(), req.ID); err == nil {
			out["events"] = evs
		}
		if req.Status == "completed" {
			out["pdf"] = "/documents/" + d.ID + "/esign/" + req.ID + "/signed.pdf"
			out["verify"] = "/sign-verify/" + req.ID
		}
	}
	if m, err := s.esign.MineOn(r.Context(), id.OrgID, id.PrincipalID, d.ID); err == nil && m != nil {
		out["mine"] = map[string]string{"title": m.Title, "requester": m.Requester, "link": m.Link}
	}
	w.Header().Set("Cache-Control", "no-store")
	s.writeJSON(w, http.StatusOK, out)
}

func (s *Server) postDocESign(w http.ResponseWriter, r *http.Request) {
	id := auth.From(r.Context())
	d, can, ok := s.canEditDoc(r, id, r.PathValue("id"))
	if !ok || s.esign == nil {
		s.writeJSON(w, http.StatusNotFound, map[string]string{"error": "no such document"})
		return
	}
	if !can {
		s.writeJSON(w, http.StatusForbidden, map[string]string{"error": "only someone who can edit the document asks for signatures"})
		return
	}
	// The body is read from the document itself and made rich on the spot when it is Markdown: with EmberOps behind Documents, the body that
	// s.docs reads is EmberOps' copy, which lags the editor, and a Markdown import must not need the editor opened before it can be signed.
	st, err := s.collab.RichBody(r.Context(), id.OrgID, id.Subjects, d.ID)
	if err != nil || st.Format != docs.BodyRich {
		s.log.ErrorContext(r.Context(), "esign body", "error", err)
		s.writeJSON(w, http.StatusConflict, map[string]string{"error": "that document could not be prepared for signatures"})
		return
	}
	var b struct {
		Title, Message string
		Ordered        bool
		AutoRemind     bool
		Signers        []struct{ Name, Email string }
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 64<<10)).Decode(&b); err != nil {
		s.writeJSON(w, http.StatusBadRequest, map[string]string{"error": "malformed request"})
		return
	}
	in := esign.CreateIn{Title: b.Title, Message: b.Message, Ordered: b.Ordered, AutoRemind: b.AutoRemind}
	for _, g := range b.Signers {
		in.Signers = append(in.Signers, esign.SignerIn{Name: g.Name, Email: g.Email})
	}
	req, err := s.esign.Create(r.Context(), id.OrgID, id.PrincipalID, d.ID, d.Title, st.Body, in)
	if err != nil {
		s.esignErr(w, r, err)
		return
	}
	s.writeJSON(w, http.StatusOK, map[string]any{"request": req})
}

// esignOwn finds the request in the URL and checks it belongs to the document in the URL and the person can edit it.
func (s *Server) esignOwn(w http.ResponseWriter, r *http.Request, needEdit bool) (*esign.Request, *auth.Identity, bool) {
	id := auth.From(r.Context())
	d, can, ok := s.canEditDoc(r, id, r.PathValue("id"))
	if !ok || s.esign == nil {
		s.writeJSON(w, http.StatusNotFound, map[string]string{"error": "no such document"})
		return nil, nil, false
	}
	req, err := s.esign.Get(r.Context(), id.OrgID, r.PathValue("req"))
	if err != nil || req.DocumentID != d.ID {
		s.writeJSON(w, http.StatusNotFound, map[string]string{"error": "no such request"})
		return nil, nil, false
	}
	if needEdit && !can {
		s.writeJSON(w, http.StatusForbidden, map[string]string{"error": "only someone who can edit the document does this"})
		return nil, nil, false
	}
	return req, id, true
}

func (s *Server) postDocESignCancel(w http.ResponseWriter, r *http.Request) {
	req, id, ok := s.esignOwn(w, r, true)
	if !ok {
		return
	}
	if err := s.esign.Cancel(r.Context(), id.OrgID, req.ID, id.PrincipalID); err != nil {
		s.esignErr(w, r, err)
		return
	}
	s.writeJSON(w, http.StatusOK, map[string]bool{"cancelled": true})
}

func (s *Server) postDocESignRemind(w http.ResponseWriter, r *http.Request) {
	req, id, ok := s.esignOwn(w, r, true)
	if !ok {
		return
	}
	n, err := s.esign.Remind(r.Context(), id.OrgID, req.ID, id.PrincipalID)
	if err != nil {
		s.esignErr(w, r, err)
		return
	}
	s.writeJSON(w, http.StatusOK, map[string]int{"reminded": n})
}

func (s *Server) getDocESignPDF(w http.ResponseWriter, r *http.Request) {
	req, id, ok := s.esignOwn(w, r, false)
	if !ok {
		return
	}
	if s.az.Require(r.Context(), id.Subjects, core.Ref{Type: core.EntityDocument, ID: req.DocumentID}, core.AccessView) != nil {
		s.fail(w, r, http.StatusNotFound, "no such document")
		return
	}
	b, title, err := s.esign.SignedPDF(r.Context(), req.ID)
	if err != nil {
		s.fail(w, r, http.StatusNotFound, "that request is not signed yet")
		return
	}
	sendPDF(w, b, title+" (signed)")
}

func sendPDF(w http.ResponseWriter, b []byte, title string) {
	w.Header().Set("Content-Type", "application/pdf")
	w.Header().Set("Content-Disposition", fmt.Sprintf("attachment; filename=%q", fileName(title, "pdf")))
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	_, _ = w.Write(b)
}

// ---- the public side -------------------------------------------------------------------------------------------------

func signHeaders(w http.ResponseWriter, nonce string) {
	h := w.Header()
	h.Set("Cache-Control", "no-store")
	h.Set("Referrer-Policy", "no-referrer")
	h.Set("X-Content-Type-Options", "nosniff")
	h.Set("X-Robots-Tag", "noindex, nofollow")
	h.Set("Content-Security-Policy", "default-src 'none'; script-src 'nonce-"+nonce+"'; style-src 'nonce-"+nonce+"'; img-src 'self' data:; connect-src 'self'; base-uri 'none'; form-action 'none'; frame-ancestors 'none'")
}

func nonce() string {
	b := make([]byte, 16)
	_, _ = rand.Read(b)
	return base64.RawURLEncoding.EncodeToString(b)
}

type signImages struct {
	pub    *publicImages
	filled map[string]esign.FieldVal
}

func (p *signImages) Fetch(src string) ([]byte, string, bool) {
	if strings.HasPrefix(src, "esign:") {
		if v, ok := p.filled[strings.TrimPrefix(src, "esign:")]; ok && len(v.PNG) > 0 {
			return v.PNG, "image/png", true
		}
		return nil, "", false
	}
	return p.pub.Fetch(src)
}

func (s *Server) getSign(w http.ResponseWriter, r *http.Request) {
	if s.esign == nil {
		http.NotFound(w, r)
		return
	}
	v, err := s.esign.Open(r.Context(), r.PathValue("token"), httpx.ClientIP(r.Context()), r.UserAgent())
	if err != nil {
		n := nonce()
		signHeaders(w, n)
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		w.WriteHeader(http.StatusNotFound)
		_, _ = fmt.Fprintf(w, signShell, "Link not found", signCSS(n), `<main class="card"><h1>This link does not work</h1><p>It may be mistyped, or the request was cancelled. Ask the person who sent it for a new one.</p></main>`)
		return
	}
	n := nonce()
	signHeaders(w, n)
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	doc, err := docexport.ParseWith(v.Body, func(root *docexport.Node) { placeFields(root, v) })
	if err != nil {
		s.fail(w, r, http.StatusInternalServerError, "this document could not be read")
		return
	}
	pub := &publicImages{s: s, r: r, doc: &docs.PublishedDoc{ID: v.Request.DocumentID, OrgID: v.Request.OrgID}, budget: 200}
	page := string(docexport.HTMLBody(doc, &signImages{pub: pub, filled: v.Filled}))
	page = fillMarkers(page, v)
	_, _ = fmt.Fprintf(w, signShell, html.EscapeString(v.Request.Title), signCSS(n), signBody(v, page, n))
}

const (
	mkOpen  = "\u2063\u2063F:"
	mkClose = "\u2063\u2063"
)

// placeFields turns each signature field into a marker the page swaps for the right widget: a filled value, a field to fill (this signer's), or a greyed one.
func placeFields(root *docexport.Node, v *esign.View) {
	var walk func(n *docexport.Node)
	walk = func(n *docexport.Node) {
		for i, c := range n.Content {
			if c.Type == "signField" {
				id, _ := c.Attrs["id"].(string)
				kind, _ := c.Attrs["kind"].(string)
				signer, _ := c.Attrs["signer"].(string)
				if fv, ok := v.Filled[id]; ok && len(fv.PNG) > 0 {
					n.Content[i] = &docexport.Node{Type: "image", Attrs: map[string]any{"src": "esign:" + id, "alt": "signature", "width": "28%"}}
					continue
				}
				n.Content[i] = &docexport.Node{Type: "text", Text: mkOpen + id + "|" + kind + "|" + signer + mkClose}
				continue
			}
			walk(c)
		}
	}
	walk(root)
}

func fillMarkers(page string, v *esign.View) string {
	mine := map[string]esign.Field{}
	for _, f := range v.Fields {
		mine[f.ID] = f
	}
	var out strings.Builder
	for {
		i := strings.Index(page, mkOpen)
		if i < 0 {
			break
		}
		j := strings.Index(page[i+len(mkOpen):], mkClose)
		if j < 0 {
			break
		}
		spec := page[i+len(mkOpen) : i+len(mkOpen)+j]
		out.WriteString(page[:i])
		page = page[i+len(mkOpen)+j+len(mkClose):]
		p := strings.SplitN(spec, "|", 3)
		if len(p) != 3 {
			continue
		}
		id, kind, signer := html.UnescapeString(p[0]), html.UnescapeString(p[1]), html.UnescapeString(p[2])
		label := map[string]string{"signature": "Signature", "initials": "Initials", "name": "Name", "text": "Text", "date": "Date signed"}[kind]
		ea := html.EscapeString
		if fv, ok := v.Filled[id]; ok {
			cls := "fv"
			if kind == "signature" || kind == "initials" {
				cls = "fv sig"
			}
			fmt.Fprintf(&out, `<span class="%s">%s</span>`, cls, ea(fv.Text))
			continue
		}
		if f, ok := mine[id]; ok && v.State == esign.StateSign {
			fmt.Fprintf(&out, `<span class="fld c%s" data-id="%s" data-kind="%s" tabindex="0" role="button" aria-label="%s: click to fill">%s</span>`, ea(signer), ea(id), ea(kind), ea(label), ea(strings.ToLower(label)))
			if f.Kind == "text" && f.Hint != "" {
				_ = f
			}
			continue
		}
		who := "Signer " + signer
		if n, err := strconv.Atoi(signer); err == nil && n >= 1 && n <= len(v.Request.Signers) {
			who = v.Request.Signers[n-1].Name
		}
		fmt.Fprintf(&out, `<span class="fld off c%s" aria-label="%s for %s, not yet signed" title="Waiting for %s">%s &middot; %s</span>`, ea(signer), ea(label), ea(who), ea(who), ea(who), ea(strings.ToLower(label)))
	}
	out.WriteString(page)
	return out.String()
}

type signPost struct {
	Values map[string]struct {
		Text string `json:"t"`
		PNG  string `json:"png"`
	} `json:"values"`
}

func (s *Server) postSign(w http.ResponseWriter, r *http.Request) {
	if s.esign == nil {
		http.NotFound(w, r)
		return
	}
	var b signPost
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 2<<20)).Decode(&b); err != nil {
		s.writeJSON(w, http.StatusBadRequest, map[string]string{"error": "malformed request"})
		return
	}
	in := esign.SignIn{}
	for k, v := range b.Values {
		fv := esign.FieldVal{Text: v.Text}
		if v.PNG != "" {
			raw, err := base64.StdEncoding.DecodeString(strings.TrimPrefix(v.PNG, "data:image/png;base64,"))
			if err != nil {
				s.writeJSON(w, http.StatusBadRequest, map[string]string{"error": "the drawing is not a usable picture"})
				return
			}
			fv.PNG = raw
		}
		in[k] = fv
	}
	if err := s.esign.Sign(r.Context(), r.PathValue("token"), httpx.ClientIP(r.Context()), r.UserAgent(), in); err != nil {
		s.esignErr(w, r, err)
		return
	}
	s.writeJSON(w, http.StatusOK, map[string]bool{"signed": true})
}

func (s *Server) postSignDecline(w http.ResponseWriter, r *http.Request) {
	if s.esign == nil {
		http.NotFound(w, r)
		return
	}
	var b struct{ Reason string }
	_ = json.NewDecoder(http.MaxBytesReader(w, r.Body, 8<<10)).Decode(&b)
	if err := s.esign.Decline(r.Context(), r.PathValue("token"), httpx.ClientIP(r.Context()), r.UserAgent(), b.Reason); err != nil {
		s.esignErr(w, r, err)
		return
	}
	s.writeJSON(w, http.StatusOK, map[string]bool{"declined": true})
}

func (s *Server) getSignPDF(w http.ResponseWriter, r *http.Request) {
	if s.esign == nil {
		http.NotFound(w, r)
		return
	}
	b, title, err := s.esign.SignedPDFFor(r.Context(), r.PathValue("token"))
	if err != nil {
		http.NotFound(w, r)
		return
	}
	sendPDF(w, b, title+" (signed)")
}

// getSignVerify answers whether a completed request's seal still verifies, recomputed from the stored request. The request id is the only input.
func (s *Server) getSignVerify(w http.ResponseWriter, r *http.Request) {
	if s.esign == nil {
		http.NotFound(w, r)
		return
	}
	v, err := s.esign.Verify(r.Context(), r.PathValue("id"))
	if err != nil {
		http.NotFound(w, r)
		return
	}
	if strings.Contains(r.Header.Get("Accept"), "application/json") || r.URL.Query().Get("format") == "json" {
		w.Header().Set("Cache-Control", "no-store")
		s.writeJSON(w, http.StatusOK, v)
		return
	}
	n := nonce()
	signHeaders(w, n)
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	state, cls := "The seal is valid", "ok"
	if !v.Valid {
		state, cls = "The seal does not verify", "bad"
	}
	body := fmt.Sprintf(`<main class="card"><h1 class="%s">%s</h1><p>%s</p><dl><dt>Algorithm</dt><dd>%s (FIPS 204, post-quantum)</dd><dt>Key</dt><dd>%s</dd><dt>Document hash (SHA-256)</dt><dd class="mono">%s</dd><dt>Audit hash (SHA-256)</dt><dd class="mono">%s</dd><dt>Signed PDF hash (SHA-256)</dt><dd class="mono">%s</dd><dt>Completed</dt><dd>%s</dd></dl></main>`,
		cls, state, html.EscapeString(v.Title), v.Algorithm, v.KeyID, v.Document, v.Audit, v.SignedPDF, html.EscapeString(v.Completed))
	_, _ = fmt.Fprintf(w, signShell, "Verify a signed document", signCSS(n), body)
}
