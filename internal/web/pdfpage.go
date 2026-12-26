package web

// PDFs in Files. A PDF is a document of its own kind holding the file as its one attachment, so the folder it is in, who may open it,
// archive and search are the ones every document has, and the viewer reads the bytes through the same permission-checked
// attachment route as any other file (GET /documents/{id}/files/{fid}). The viewer itself (ui/src/views/pages/pdf.svelte) draws the pages in
// the browser with pdf.js, bundled into Hearth; nothing is fetched from outside.

import (
	"bytes"
	"fmt"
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
	if err != nil {
		s.fail(w, r, http.StatusNotFound, "no such PDF")
		return
	}
	atts, err := s.docs.Attachments(r.Context(), id.OrgID, id.Subjects, d.ID)
	if err != nil {
		s.fail(w, r, http.StatusNotFound, "no such PDF")
		return
	}
	// A PDF document is its one file. Any other document (a task, a work order) opens one of its attached PDFs when the address
	// names it with ?file=; the permission is the document's either way, the same one the download route checks.
	var pick []docs.Attachment
	if d.Kind == docs.KindPDF {
		if len(atts) > 0 {
			pick = atts[:1]
		}
	} else if want := r.URL.Query().Get("file"); want != "" {
		for _, a := range atts {
			if a.FileID == want && strings.EqualFold(a.ContentType, "application/pdf") {
				pick = []docs.Attachment{a}
			}
		}
	}
	if len(pick) == 0 {
		s.fail(w, r, http.StatusNotFound, "that PDF has no file")
		return
	}
	d.Body = ""
	s.render(w, r, "pdf", page{Title: d.Title, SpaceID: spaceOf(d), Doc: d, Attachments: pick})
}

// getFileRaw serves a file that is attached to nothing, to administrators only. A file reachable any other way goes through its
// parent's route; this one serves only a file the Unfiled list shows, so it cannot be used to read a chat file, a note, a call
// recording or a picture that belongs to somebody.
func (s *Server) getFileRaw(w http.ResponseWriter, r *http.Request) {
	id := auth.From(r.Context())
	fid := r.PathValue("fid")
	admin := false
	if s.auth != nil {
		admin, _ = s.auth.IsAdmin(r.Context(), id.OrgID, id.PrincipalID)
	}
	if ok, err := s.docs.IsUnfiled(r.Context(), id.OrgID, fid); !admin || err != nil || !ok {
		s.fail(w, r, http.StatusNotFound, "no such file")
		return
	}
	s.flushOfficeFile(r.Context(), id.OrgID, fid)
	meta, rc, err := s.files.Open(r.Context(), id.OrgID, fid)
	if err != nil {
		s.fail(w, r, http.StatusNotFound, "no such file")
		return
	}
	defer rc.Close()
	w.Header().Set("Content-Type", meta.ContentType)
	w.Header().Set("Content-Length", fmt.Sprintf("%d", meta.Size))
	disp := "attachment"
	if r.URL.Query().Get("inline") == "1" && previewTypes[strings.ToLower(meta.ContentType)] {
		disp = "inline"
	}
	w.Header().Set("Content-Disposition", fmt.Sprintf("%s; filename=%q", disp, meta.Filename))
	w.Header().Set("X-Content-SHA256", meta.Digest())
	_, _ = io.Copy(w, rc)
}
