package web

// Documents in and out: download a document as docx, odt, rtf, epub, web page, Markdown, text or PDF, and import one of those
// (except epub and PDF) as a new document. The conversion itself is internal/docexport; this file is the permissions and the plumbing.

import (
	"archive/zip"
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"path"
	"regexp"
	"strings"

	"github.com/Embernet-ai/hearth/internal/auth"
	"github.com/Embernet-ai/hearth/internal/docexport"
	"github.com/Embernet-ai/hearth/internal/docs"
)

const maxImport = 32 << 20

var docFileSrc = regexp.MustCompile(`^/documents/([0-9a-f-]{36})/files/([0-9a-f-]{36})`)

// docImages hands the converters the pictures of one document, through the same read check that serves the file to a browser.
type docImages struct {
	s   *Server
	r   *http.Request
	id  *auth.Identity
	max int
}

func (d *docImages) Fetch(src string) ([]byte, string, bool) {
	m := docFileSrc.FindStringSubmatch(src)
	if m == nil || d.max <= 0 {
		return nil, "", false
	}
	if err := d.s.docs.CanReadAttachment(d.r.Context(), d.id.OrgID, d.id.Subjects, m[1], m[2]); err != nil {
		return nil, "", false
	}
	meta, rc, err := d.s.files.Open(d.r.Context(), d.id.OrgID, m[2])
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
	d.max--
	return b, ct, true
}

var exportTypes = map[string]struct{ ext, mime string }{
	"docx": {"docx", "application/vnd.openxmlformats-officedocument.wordprocessingml.document"},
	"odt":  {"odt", "application/vnd.oasis.opendocument.text"},
	"rtf":  {"rtf", "application/rtf"},
	"epub": {"epub", "application/epub+zip"},
	"html": {"html", "text/html; charset=utf-8"},
	"md":   {"md", "text/markdown; charset=utf-8"},
	"txt":  {"txt", "text/plain; charset=utf-8"},
	"pdf":  {"pdf", "application/pdf"},
}

var unsafeName = regexp.MustCompile(`[^A-Za-z0-9._ -]+`)

func fileName(title, ext string) string {
	n := strings.TrimSpace(unsafeName.ReplaceAllString(title, ""))
	if n == "" {
		n = "document"
	}
	if len(n) > 80 {
		n = n[:80]
	}
	return n + "." + ext
}

// exportDoc writes a document in a format. The document comes from the editor (the page as it is on screen, which also covers a
// document that is still Markdown) or from the store when it is rich already.
func (s *Server) exportDoc(w http.ResponseWriter, r *http.Request, d *docs.Document, doc *docexport.Node, format string) {
	out, t, ok, err := s.exportBytes(r, d, doc, format)
	if !ok {
		s.fail(w, r, http.StatusNotFound, "no such format")
		return
	}
	if err != nil {
		s.log.ErrorContext(r.Context(), "export document", "format", format, "error", err)
		s.fail(w, r, http.StatusInternalServerError, "could not make that file")
		return
	}
	w.Header().Set("Content-Type", t.mime)
	w.Header().Set("Content-Disposition", fmt.Sprintf("attachment; filename=%q", fileName(d.Title, t.ext)))
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	_, _ = w.Write(out)
}

// exportBytes makes the file for a format; ok is false for a format that does not exist.
func (s *Server) exportBytes(r *http.Request, d *docs.Document, doc *docexport.Node, format string) ([]byte, struct{ ext, mime string }, bool, error) {
	id := auth.From(r.Context())
	t, ok := exportTypes[format]
	if !ok {
		return nil, t, false, nil
	}
	imgs := &docImages{s: s, r: r, id: id, max: 200}
	var out []byte
	var err error
	switch format {
	case "docx":
		out, err = docexport.DOCX(doc, d.Title, imgs)
	case "odt":
		out, err = docexport.ODT(doc, d.Title, imgs)
	case "rtf":
		out = docexport.RTF(doc, imgs)
	case "epub":
		out, err = docexport.EPUB(doc, d.Title, d.ID, imgs)
	case "html":
		out = docexport.HTML(doc, d.Title, imgs)
	case "md":
		out = []byte(docexport.Markdown(doc))
	case "txt":
		out = []byte(docexport.Text(doc))
	case "pdf":
		out, err = docexport.PDF(doc, d.Title, imgs)
	}
	return out, t, true, err
}

// getExport downloads a document that is already rich; a Markdown one is sent to the editor, which converts it and then downloads.
func (s *Server) getExport(w http.ResponseWriter, r *http.Request) {
	id := auth.From(r.Context())
	d, err := s.docs.Get(r.Context(), id.OrgID, id.Subjects, r.PathValue("id"))
	if err != nil || d.Kind != docs.KindDoc {
		s.fail(w, r, http.StatusNotFound, "no such document")
		return
	}
	if d.BodyFormat == docs.BodySealed {
		s.fail(w, r, http.StatusConflict, "this document is encrypted, so Hearth's server cannot export it. Open it and download from your browser.")
		return
	}
	format := r.PathValue("format")
	if _, ok := exportTypes[format]; !ok {
		s.fail(w, r, http.StatusNotFound, "no such format")
		return
	}
	if s.refuseViewerDownload(w, r, id, d) {
		return
	}
	if d.BodyFormat != docs.BodyRich {
		http.Redirect(w, r, "/write/"+d.ID+"?export="+format, http.StatusSeeOther)
		return
	}
	doc, err := docexport.Parse(d.Body)
	if err != nil {
		s.fail(w, r, http.StatusInternalServerError, "this document could not be read")
		return
	}
	s.exportDoc(w, r, d, doc, format)
}

// postExport downloads the document the editor sends, so what is on the screen is what is in the file, saved or not.
func (s *Server) postExport(w http.ResponseWriter, r *http.Request) {
	id := auth.From(r.Context())
	d, err := s.docs.Get(r.Context(), id.OrgID, id.Subjects, r.PathValue("id"))
	if err != nil || d.Kind != docs.KindDoc {
		s.fail(w, r, http.StatusNotFound, "no such document")
		return
	}
	if d.BodyFormat == docs.BodySealed {
		s.fail(w, r, http.StatusConflict, "this document is encrypted, so Hearth's server never receives its text. Download it from your browser.")
		return
	}
	if s.refuseViewerDownload(w, r, id, d) {
		return
	}
	r.Body = http.MaxBytesReader(w, r.Body, 32<<20)
	raw, err := io.ReadAll(r.Body)
	if err != nil {
		s.fail(w, r, http.StatusRequestEntityTooLarge, "that document is too large to export")
		return
	}
	doc, err := docexport.Parse(string(raw))
	if err != nil {
		s.fail(w, r, http.StatusBadRequest, "that is not a document")
		return
	}
	s.exportDoc(w, r, d, doc, r.PathValue("format"))
}

// postImport makes a new document out of an uploaded file.
func (s *Server) postImport(w http.ResponseWriter, r *http.Request) {
	id := auth.From(r.Context())
	r.Body = http.MaxBytesReader(w, r.Body, maxImport+1<<20)
	if err := r.ParseMultipartForm(maxUploadForm); err != nil {
		s.fail(w, r, http.StatusBadRequest, "could not read the upload")
		return
	}
	f, header, err := r.FormFile("file")
	if err != nil {
		s.fail(w, r, http.StatusBadRequest, "no file was sent")
		return
	}
	defer f.Close()
	data, err := io.ReadAll(io.LimitReader(f, maxImport+1))
	if err != nil || len(data) > maxImport {
		s.fail(w, r, http.StatusRequestEntityTooLarge, "that file is too large to import")
		return
	}
	name := header.Filename
	ext := strings.ToLower(strings.TrimPrefix(path.Ext(name), "."))
	title := strings.TrimSpace(strings.TrimSuffix(path.Base(name), path.Ext(name)))
	if title == "" {
		title = "Imported document"
	}

	// Markdown and text open as Hearth's own Markdown documents, and convert to rich the first time they are edited like any other
	if ext == "md" || ext == "markdown" || ext == "txt" || ext == "text" {
		body := strings.ToValidUTF8(string(data), "\uFFFD")
		d, err := s.docs.Create(r.Context(), id.OrgID, id.Subjects, docs.CreateParams{Kind: docs.KindDoc, Title: title, Body: body})
		if err != nil {
			s.log.ErrorContext(r.Context(), "import text", "error", err)
			s.fail(w, r, http.StatusInternalServerError, "could not import that file")
			return
		}
		s.notify(id.OrgID, "documents")
		http.Redirect(w, r, "/write/"+d.ID, http.StatusSeeOther)
		return
	}
	var res *docexport.Result
	switch ext {
	case "docx":
		res, err = docexport.FromDOCX(data)
	case "odt":
		res, err = docexport.FromODT(data)
	case "rtf":
		res, err = docexport.FromRTF(data)
	case "html", "htm":
		res, err = docexport.FromHTML(data)
	case "pdf":
		res, err = docexport.FromPDF(data)
	case "epub":
		res, err = docexport.FromEPUB(data)
	default:
		s.fail(w, r, http.StatusBadRequest, "Hearth opens .docx, .odt, .rtf, .epub, .pdf, .html, .md and .txt files")
		return
	}
	if err != nil {
		s.log.WarnContext(r.Context(), "import file", "ext", ext, "error", err)
		s.fail(w, r, http.StatusBadRequest, "that file could not be read as a "+ext+" document")
		return
	}
	if res.Title != "" && (ext == "odt" || ext == "html" || ext == "htm" || ext == "epub") {
		title = res.Title
	}
	d, err := s.docs.CreateRich(r.Context(), id.OrgID, id.Subjects, title)
	if err != nil {
		s.log.ErrorContext(r.Context(), "import create", "error", err)
		s.fail(w, r, http.StatusInternalServerError, "could not import that file")
		return
	}
	// the pictures are stored and attached, and the document points at them
	srcs := map[string]string{}
	for i, im := range res.Images {
		up, err := s.files.Upload(r.Context(), id.OrgID, id.PrincipalID, im.Name, im.Type, int64(len(im.Data)), bytes.NewReader(im.Data))
		if err != nil {
			s.log.ErrorContext(r.Context(), "import picture", "error", err)
			continue
		}
		if err := s.docs.Attach(r.Context(), id.OrgID, id.Subjects, d.ID, up.ID); err != nil {
			s.log.ErrorContext(r.Context(), "import attach", "error", err)
			continue
		}
		srcs[fmt.Sprintf("import:%d", i)] = "/documents/" + d.ID + "/files/" + up.ID + "?inline=1"
	}
	body := rewriteSrcs(res.Doc, srcs)
	if err := s.docs.SetRichBody(r.Context(), id.OrgID, id.Subjects, d.ID, body); err != nil {
		s.log.ErrorContext(r.Context(), "import body", "error", err)
		s.fail(w, r, http.StatusInternalServerError, "could not import that file")
		return
	}
	s.notify(id.OrgID, "documents")
	http.Redirect(w, r, "/write/"+d.ID, http.StatusSeeOther)
}

// rewriteSrcs swaps the import:N placeholders for the stored pictures' addresses, and drops a picture that could not be stored.
func rewriteSrcs(doc *docexport.Node, srcs map[string]string) string {
	var walk func(n *docexport.Node)
	walk = func(n *docexport.Node) {
		kept := n.Content[:0]
		for _, c := range n.Content {
			if c.Type == "image" {
				src, _ := c.Attrs["src"].(string)
				to, ok := srcs[src]
				if !ok {
					continue
				}
				c.Attrs["src"] = to
			}
			walk(c)
			kept = append(kept, c)
		}
		n.Content = kept
		// a paragraph that only held a lost picture stays as an empty paragraph, which the editor allows
	}
	walk(doc)
	b, _ := json.Marshal(doc)
	return string(b)
}

// getExportAll downloads every document the person owns as one zip, each in the format asked for (Word by default), so a person can take all their
// writing with them. It is the whole of what they own, never what others shared with them; every file goes through the same converter as a single download.
func (s *Server) getExportAll(w http.ResponseWriter, r *http.Request) {
	id := auth.From(r.Context())
	format := r.URL.Query().Get("format")
	if format == "" {
		format = "docx"
	}
	t, ok := exportTypes[format]
	if !ok {
		s.fail(w, r, http.StatusNotFound, "no such format")
		return
	}
	ids, err := s.docs.OwnedDocumentIDs(r.Context(), id.OrgID, id.PrincipalID, 0)
	if err != nil {
		s.log.ErrorContext(r.Context(), "export all", "error", err)
		s.fail(w, r, http.StatusInternalServerError, "could not list your documents")
		return
	}
	w.Header().Set("Content-Type", "application/zip")
	w.Header().Set("Content-Disposition", `attachment; filename="my-documents.zip"`)
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	zw := zip.NewWriter(w)
	used := map[string]bool{}
	var skipped []string
	for _, did := range ids {
		if r.Context().Err() != nil {
			return
		}
		d, err := s.docs.Get(r.Context(), id.OrgID, id.Subjects, did)
		if err != nil || d.Kind != docs.KindDoc || d.BodyFormat == docs.BodySealed {
			continue
		}
		var doc *docexport.Node
		if d.BodyFormat == docs.BodyRich {
			doc, err = docexport.Parse(d.Body)
		} else if res := docexport.FromMarkdown([]byte(d.Body)); res != nil {
			doc = res.Doc
		}
		if err != nil || doc == nil {
			skipped = append(skipped, d.Title+": could not be read")
			continue
		}
		out, _, _, err := s.exportBytes(r, d, doc, format)
		if err != nil {
			skipped = append(skipped, d.Title+": could not be converted")
			continue
		}
		name := fileName(d.Title, t.ext)
		for n := 2; used[strings.ToLower(name)]; n++ {
			name = fileName(fmt.Sprintf("%s (%d)", strings.TrimSuffix(fileName(d.Title, t.ext), "."+t.ext), n), t.ext)
		}
		used[strings.ToLower(name)] = true
		f, err := zw.Create(name)
		if err != nil {
			return
		}
		if _, err := f.Write(out); err != nil {
			return
		}
	}
	if len(skipped) > 0 {
		if f, err := zw.Create("not-exported.txt"); err == nil {
			_, _ = f.Write([]byte("These documents could not be put in the zip:\n" + strings.Join(skipped, "\n") + "\n"))
		}
	}
	_ = zw.Close()
}
