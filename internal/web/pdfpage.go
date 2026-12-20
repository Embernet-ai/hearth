package web

// PDFs in Files. A PDF is a document of its own kind holding the file as its one attachment, so the folder it is in, who may open it,
// archive and search are the ones every document has, and the viewer reads the bytes through the same permission-checked
// attachment route as any other file (GET /documents/{id}/files/{fid}). The viewer itself (ui/src/views/pages/pdf.svelte) draws the pages in
// the browser with pdf.js, bundled into Hearth; nothing is fetched from outside.

import (
	"bytes"
	"io"
	"net/http"
	"path"
	"strings"

	"github.com/Embernet-ai/hearth/internal/auth"
	"github.com/Embernet-ai/hearth/internal/docs"
)

// postPDFImport keeps an uploaded PDF as a PDF and opens it in the viewer.
func (s *Server) postPDFImport(w http.ResponseWriter, r *http.Request) {
	id := auth.From(r.Context())
	if err := r.ParseMultipartForm(maxUploadForm); err != nil {
		s.filesList(w, r, "That file could not be read.")
		return
	}
	f, hdr, err := r.FormFile("file")
	if err != nil {
		s.filesList(w, r, "Choose a file first.")
		return
	}
	defer f.Close()
	// A PDF says so in its first bytes, whatever the name or the browser's idea of its type.
	head := make([]byte, 1024)
	n, _ := io.ReadFull(f, head)
	if !bytes.Contains(head[:n], []byte("%PDF-")) {
		s.filesList(w, r, "That does not look like a PDF.")
		return
	}
	if _, err := f.Seek(0, io.SeekStart); err != nil {
		s.filesList(w, r, "That file could not be read.")
		return
	}
	title := strings.TrimSpace(r.FormValue("title"))
	if title == "" {
		title = strings.TrimSuffix(hdr.Filename, path.Ext(hdr.Filename))
	}
	p := docs.CreateParams{Kind: docs.KindPDF, Title: title, BodyFormat: docs.FormatPlain}
	if sp := r.FormValue("space"); sp != "" {
		p.SpaceID = &sp
	}
	d, err := s.docs.Create(r.Context(), id.OrgID, id.Subjects, p)
	if err != nil {
		s.log.ErrorContext(r.Context(), "create pdf", "error", err)
		s.filesList(w, r, "The PDF could not be saved. Check that you may add to that folder.")
		return
	}
	up, err := s.files.Upload(r.Context(), id.OrgID, id.PrincipalID, hdr.Filename, "application/pdf", hdr.Size, f)
	if err != nil {
		s.log.ErrorContext(r.Context(), "upload pdf", "error", err)
		s.filesList(w, r, "The PDF could not be stored.")
		return
	}
	if err := s.docs.Attach(r.Context(), id.OrgID, id.Subjects, d.ID, up.ID); err != nil {
		s.log.ErrorContext(r.Context(), "attach pdf", "error", err)
		s.filesList(w, r, "The PDF was stored but could not be filed.")
		return
	}
	s.notify(id.OrgID, "documents")
	http.Redirect(w, r, "/pdf/"+d.ID, http.StatusSeeOther)
}

// getPDF is the viewer's page: the document (its title and folder) and the file to draw. Somebody who may not open the document gets
// the same "no such" a document page gives, so a PDF cannot be told apart from one that is not there.
func (s *Server) getPDF(w http.ResponseWriter, r *http.Request) {
	id := auth.From(r.Context())
	d, err := s.docs.Get(r.Context(), id.OrgID, id.Subjects, r.PathValue("id"))
	if err != nil || d.Kind != docs.KindPDF {
		s.fail(w, r, http.StatusNotFound, "no such PDF")
		return
	}
	atts, err := s.docs.Attachments(r.Context(), id.OrgID, id.Subjects, d.ID)
	if err != nil || len(atts) == 0 {
		s.fail(w, r, http.StatusNotFound, "that PDF has no file")
		return
	}
	d.Body = ""
	s.render(w, r, "pdf", page{Title: d.Title, SpaceID: spaceOf(d), Doc: d, Attachments: atts[:1]})
}
