package web

// Publishing a document to the web, and the limits for people who only view it. The people who can edit a document turn its public link on and off and set the limits;
// anyone with the link reads the document in a plain page with no sign-in. The link is the only credential, so it is long and secret, and stopping removes it.

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"

	"github.com/Embernet-ai/hearth/internal/auth"
	"github.com/Embernet-ai/hearth/internal/core"
	"github.com/Embernet-ai/hearth/internal/docexport"
	"github.com/Embernet-ai/hearth/internal/docs"
	"github.com/Embernet-ai/hearth/internal/mail"
)

// canEditDoc says whether the person can edit the document, and that it is one they can open.
func (s *Server) canEditDoc(r *http.Request, id *auth.Identity, docID string) (*docs.Document, bool, bool) {
	d, err := s.docs.Get(r.Context(), id.OrgID, id.Subjects, docID)
	if err != nil || d.Kind != docs.KindDoc || d.BodyFormat == docs.BodySealed {
		// an encrypted document is closed to every server-side feature (assistant, translate, listen, email, e-sign, publish): the server cannot read it
		return nil, false, false
	}
	return d, s.az.Require(r.Context(), id.Subjects, core.Ref{Type: core.EntityDocument, ID: d.ID}, core.AccessEdit) == nil, true
}

func (s *Server) docWebState(w http.ResponseWriter, r *http.Request, set bool) {
	id := auth.From(r.Context())
	d, can, ok := s.canEditDoc(r, id, r.PathValue("id"))
	if !ok {
		s.writeJSON(w, http.StatusNotFound, map[string]string{"error": "no such document"})
		return
	}
	if set {
		if !can {
			s.writeJSON(w, http.StatusForbidden, map[string]string{"error": "only someone who can edit the document changes this"})
			return
		}
		var b struct {
			Published  *bool `json:"published"`
			NoDownload *bool `json:"noDownload"`
			NoCopy     *bool `json:"noCopy"`
		}
		if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 4<<10)).Decode(&b); err != nil {
			s.writeJSON(w, http.StatusBadRequest, map[string]string{"error": "malformed request"})
			return
		}
		if b.Published != nil && *b.Published && d.BodyFormat != docs.BodyRich {
			s.writeJSON(w, http.StatusConflict, map[string]string{"error": "open the document in the editor once before publishing it"})
			return
		}
		if b.Published != nil && *b.Published && s.dlpCheck(w, r, id, d, "publish") {
			return
		}
		if _, err := s.docs.SetWeb(r.Context(), id.OrgID, d.ID, id.PrincipalID, docs.WebPatch{Published: b.Published, NoDownload: b.NoDownload, NoCopy: b.NoCopy}); err != nil {
			s.log.ErrorContext(r.Context(), "doc web settings", "error", err)
			s.writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "that could not be saved"})
			return
		}
	}
	cur, err := s.docs.Web(r.Context(), id.OrgID, d.ID)
	if err != nil {
		s.writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "that could not be read"})
		return
	}
	out := map[string]any{"published": cur.Token != "", "noDownload": cur.NoDownload, "noCopy": cur.NoCopy, "canManage": can}
	if cur.Token != "" {
		out["path"] = "/p/docs/" + cur.Token
	}
	w.Header().Set("Cache-Control", "no-store")
	s.writeJSON(w, http.StatusOK, out)
}

func (s *Server) getDocWeb(w http.ResponseWriter, r *http.Request)  { s.docWebState(w, r, false) }
func (s *Server) postDocWeb(w http.ResponseWriter, r *http.Request) { s.docWebState(w, r, true) }

// refuseViewerDownload stops an export when the document's owner has turned downloads off for viewers. Editors are never stopped.
func (s *Server) refuseViewerDownload(w http.ResponseWriter, r *http.Request, id *auth.Identity, d *docs.Document) bool {
	if s.az.Require(r.Context(), id.Subjects, core.Ref{Type: core.EntityDocument, ID: d.ID}, core.AccessEdit) == nil {
		return false
	}
	cur, err := s.docs.Web(r.Context(), id.OrgID, d.ID)
	if err == nil && cur.NoDownload {
		s.fail(w, r, http.StatusForbidden, "downloading is turned off for people who can only view this document")
		return true
	}
	return false
}

// publicImages gives a published page the pictures attached to its own document and nothing else.
type publicImages struct {
	s      *Server
	r      *http.Request
	doc    *docs.PublishedDoc
	budget int
}

func (p *publicImages) Fetch(src string) ([]byte, string, bool) {
	m := docFileSrc.FindStringSubmatch(src)
	if m == nil || p.budget <= 0 || m[1] != p.doc.ID || !p.s.docs.AttachedToDoc(p.r.Context(), p.doc.OrgID, p.doc.ID, m[2]) {
		return nil, "", false
	}
	meta, rc, err := p.s.files.Open(p.r.Context(), p.doc.OrgID, m[2])
	if err != nil {
		return nil, "", false
	}
	defer rc.Close()
	ct := strings.ToLower(meta.ContentType)
	if !inlineTypes[ct] {
		return nil, "", false
	}
	b, err := io.ReadAll(io.LimitReader(rc, 16<<20))
	if err != nil {
		return nil, "", false
	}
	p.budget--
	return b, ct, true
}

// getPublicDoc shows a published document to anyone with its link.
func (s *Server) getPublicDoc(w http.ResponseWriter, r *http.Request) {
	p, err := s.docs.ByWebToken(r.Context(), r.PathValue("token"))
	if err != nil || p.BodyFormat != docs.BodyRich {
		http.NotFound(w, r)
		return
	}
	doc, err := docexport.Parse(p.Body)
	if err != nil {
		http.NotFound(w, r)
		return
	}
	page := string(docexport.HTML(doc, p.Title, &publicImages{s: s, r: r, doc: p, budget: 200}))
	extra := `<meta name="robots" content="noindex,nofollow">`
	if p.NoCopy {
		extra += `<style>body{user-select:none;-webkit-user-select:none}@media print{body{display:none}}</style>`
	}
	page = strings.Replace(page, "</head>", extra+"</head>", 1)
	h := w.Header()
	h.Set("Content-Type", "text/html; charset=utf-8")
	h.Set("Cache-Control", "no-store")
	h.Set("Referrer-Policy", "no-referrer")
	h.Set("X-Content-Type-Options", "nosniff")
	h.Set("Content-Security-Policy", "default-src 'none'; img-src data:; style-src 'unsafe-inline'; base-uri 'none'; form-action 'none'; frame-ancestors 'none'")
	fmt.Fprint(w, page)
}

// postDocEmail sends the document to people as an attachment, from the sender's own mailbox.
func (s *Server) postDocEmail(w http.ResponseWriter, r *http.Request) {
	id := auth.From(r.Context())
	d, _, ok := s.canEditDoc(r, id, r.PathValue("id"))
	if !ok {
		s.writeJSON(w, http.StatusNotFound, map[string]string{"error": "no such document"})
		return
	}
	if s.mbx == nil {
		s.writeJSON(w, http.StatusNotFound, map[string]string{"error": "this deployment does not have mail"})
		return
	}
	if s.refuseViewerDownload(w, r, id, d) {
		return
	}
	var b struct {
		To, Cc, Subject, Message, Format string
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 64<<10)).Decode(&b); err != nil {
		s.writeJSON(w, http.StatusBadRequest, map[string]string{"error": "malformed request"})
		return
	}
	if b.Format == "" {
		b.Format = "pdf"
	}
	if d.BodyFormat != docs.BodyRich {
		s.writeJSON(w, http.StatusConflict, map[string]string{"error": "open the document in the editor once before emailing it"})
		return
	}
	if s.dlpCheck(w, r, id, d, "email") {
		return
	}
	doc, err := docexport.Parse(d.Body)
	if err != nil {
		s.writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "this document could not be read"})
		return
	}
	out, t, known, err := s.exportBytes(r, d, doc, b.Format)
	if !known || err != nil {
		s.writeJSON(w, http.StatusBadRequest, map[string]string{"error": "that file could not be made"})
		return
	}
	subject := strings.TrimSpace(b.Subject)
	if subject == "" {
		subject = d.Title
	}
	err = s.mbx.Send(r.Context(), id.OrgID, id.PrincipalID, mail.Outgoing{To: addrList(b.To), Cc: addrList(b.Cc), Subject: subject, Body: b.Message,
		Attachments: []mail.Attachment{{Name: fileName(d.Title, t.ext), ContentType: strings.SplitN(t.mime, ";", 2)[0], Data: out}}})
	if err != nil {
		s.writeJSON(w, http.StatusBadRequest, map[string]string{"error": s.mxText(r, err)})
		return
	}
	s.writeJSON(w, http.StatusOK, map[string]bool{"sent": true})
}

// getDocLastEdit says who changed the document last and when, for the editor's status line.
func (s *Server) getDocLastEdit(w http.ResponseWriter, r *http.Request) {
	id := auth.From(r.Context())
	d, _, ok := s.canEditDoc(r, id, r.PathValue("id"))
	if !ok {
		s.writeJSON(w, http.StatusNotFound, map[string]string{"error": "no such document"})
		return
	}
	name, at, err := s.docs.LastEdit(r.Context(), id.OrgID, d.ID)
	if err != nil {
		s.writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "that could not be read"})
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	s.writeJSON(w, http.StatusOK, map[string]any{"by": name, "at": at})
}

// getTemplatesJSON lists the templates the person may use, for the editor's gallery.
func (s *Server) getTemplatesJSON(w http.ResponseWriter, r *http.Request) {
	id := auth.From(r.Context())
	list, err := s.docs.Templates(r.Context(), id.OrgID, id.Subjects)
	if err != nil {
		s.writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "could not load the templates"})
		return
	}
	type t struct {
		ID    string `json:"id"`
		Title string `json:"title"`
	}
	out := []t{}
	for _, x := range list {
		if x.Produces == "" || x.Produces == docs.KindDoc {
			out = append(out, t{x.ID, x.Title})
		}
	}
	s.writeJSON(w, http.StatusOK, map[string]any{"templates": out})
}
