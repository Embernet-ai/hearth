package api

// Files over the API, for installed clients (Halyard) that browse and open what Files holds without a sync folder: each
// document carries its author and size in the list, a PDF's bytes are read and replaced through the same permission checks the
// page uses (access is resolved through the parent document, never the file id), a PDF is added to a folder, and a document is
// moved between folders. Nothing here is a second path around the permission model: every call is the page's own service call.

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"path"
	"strings"

	"github.com/Embernet-ai/hearth/internal/core"
	"github.com/Embernet-ai/hearth/internal/docs"
	"github.com/Embernet-ai/hearth/internal/files"
)

// FileStore is the file service the file routes reach.
type FileStore interface {
	Upload(ctx context.Context, orgID, uploaderID, filename, contentType string, size int64, content io.Reader) (*files.File, error)
	Open(ctx context.Context, orgID, id string) (*files.File, io.ReadCloser, error)
}

// Attacher is the part of the document service that files a stored file under a document and reads it back.
type Attacher interface {
	Attach(ctx context.Context, orgID string, actor core.Subjects, docID, fileID string) error
	CanAttach(ctx context.Context, actor core.Subjects, docID string) error
	CanReadAttachment(ctx context.Context, orgID string, actor core.Subjects, docID, fileID string) error
}

// WithFiles switches the file routes on. Nil leaves them answering 404.
func (s *Service) WithFiles(f FileStore, a Attacher) *Service {
	s.fileStore, s.attacher = f, a
	return s
}

// maxPDF bounds one uploaded PDF over the API (the page's own form limit is larger; clients send the file whole).
const maxPDF = 256 << 20

func (s *Service) fileRoutes(mux *http.ServeMux) {
	mux.HandleFunc("POST /v1/files", s.uploadFile)
	mux.HandleFunc("GET /v1/documents/{id}/file", s.downloadDocFile)
	mux.HandleFunc("PUT /v1/documents/{id}/file", s.replaceDocFile)
	mux.HandleFunc("POST /v1/documents/{id}/move", s.moveDoc)
	mux.HandleFunc("GET /v1/files/attached", s.attachedFiles)
	mux.HandleFunc("GET /v1/documents/{id}/attachments/{fid}", s.downloadAttachment)
}

// attachedLister is the part of the document service that lists every stored file through the thing it hangs on, which is how the Files
// page shows them. It is asked for by type so the Spine every fake implements does not grow.
type attachedLister interface {
	AttachedFiles(ctx context.Context, orgID string, actor core.Subjects) ([]docs.AttachedFile, error)
}

// principalNames names each person by id, in one query.
func (s *Service) principalNames(ctx context.Context, orgID string, ids []string) map[string]string {
	names := map[string]string{}
	if s.db == nil || len(ids) == 0 {
		return names
	}
	if rows, err := s.db.Query(ctx, `SELECT id::text, display_name FROM principals WHERE org_id=$1 AND id = ANY($2::uuid[])`, orgID, ids); err == nil {
		defer rows.Close()
		for rows.Next() {
			var id, n string
			if rows.Scan(&id, &n) == nil {
				names[id] = n
			}
		}
	}
	return names
}

// attachedFiles lists every stored file the caller may see, each with who put it there, what it is attached to and the folder that is
// filed in. Access is the parent's, in the query itself, exactly as on the Files page. The pages ClickUp's sign-in left in place of
// attachments are left out unless stand_in=1 asks for them.
func (s *Service) attachedFiles(w http.ResponseWriter, r *http.Request) {
	l, ok := s.docs.(attachedLister)
	if !ok {
		writeErr(w, http.StatusNotFound, "no such route")
		return
	}
	c := from(r)
	list, err := l.AttachedFiles(r.Context(), c.OrgID, c.Subjects)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "could not list the files")
		return
	}
	withStandIns := r.URL.Query().Get("stand_in") == "1"
	ids := make([]string, 0, len(list))
	for _, a := range list {
		ids = append(ids, a.UploadedBy)
	}
	names := s.principalNames(r.Context(), c.OrgID, ids)
	out := make([]map[string]any, 0, len(list))
	for _, a := range list {
		if a.StandIn && !withStandIns {
			continue
		}
		m := map[string]any{
			"id": a.FileID, "filename": a.Filename, "content_type": a.ContentType, "size": a.Size,
			"uploaded_by": a.UploadedBy, "author": names[a.UploadedBy], "created_at": a.CreatedAt,
			"parent":   map[string]any{"id": a.ParentID, "title": a.ParentTitle, "kind": a.ParentKind},
			"stand_in": a.StandIn,
		}
		if a.SpaceID != nil {
			m["space_id"] = *a.SpaceID
		}
		out = append(out, m)
	}
	writeJSON(w, http.StatusOK, map[string]any{"files": out})
}

// downloadAttachment sends one file attached to a document, by the document's own permission: the file id alone opens nothing.
func (s *Service) downloadAttachment(w http.ResponseWriter, r *http.Request) {
	if !s.filesOn(w) {
		return
	}
	c := from(r)
	docID, fileID := r.PathValue("id"), r.PathValue("fid")
	if _, err := s.docs.Get(r.Context(), c.OrgID, c.Subjects, docID); err != nil {
		writeErr(w, http.StatusNotFound, "no such file")
		return
	}
	if err := s.attacher.CanReadAttachment(r.Context(), c.OrgID, c.Subjects, docID, fileID); err != nil {
		writeErr(w, http.StatusNotFound, "no such file")
		return
	}
	meta, rc, err := s.fileStore.Open(r.Context(), c.OrgID, fileID)
	if err != nil {
		writeErr(w, http.StatusNotFound, "no such file")
		return
	}
	defer rc.Close()
	w.Header().Set("Content-Type", meta.ContentType)
	w.Header().Set("Content-Length", fmt.Sprintf("%d", meta.Size))
	w.Header().Set("Content-Disposition", fmt.Sprintf("attachment; filename=%q", meta.Filename))
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("X-Content-SHA256", meta.Digest())
	_, _ = io.Copy(w, rc)
}

// authorsAndSizes names each document's owner and says what it weighs: a PDF its file, anything else the text it holds.
func (s *Service) authorsAndSizes(ctx context.Context, orgID string, list []*docs.Document) (map[string]string, map[string]int64) {
	names, sizes := map[string]string{}, map[string]int64{}
	if s.db == nil || len(list) == 0 {
		return names, sizes
	}
	owners, ids := make([]string, 0, len(list)), make([]string, 0, len(list))
	for _, d := range list {
		owners = append(owners, d.OwnerID)
		ids = append(ids, d.ID)
	}
	if rows, err := s.db.Query(ctx, `SELECT id::text, display_name FROM principals WHERE org_id=$1 AND id = ANY($2::uuid[])`, orgID, owners); err == nil {
		for rows.Next() {
			var id, n string
			if rows.Scan(&id, &n) == nil {
				names[id] = n
			}
		}
		rows.Close()
	}
	if rows, err := s.db.Query(ctx, `
		SELECT d.id::text,
		       CASE WHEN d.kind = 'pdf' THEN COALESCE((SELECT f.size_bytes FROM entity_links l JOIN files f ON f.id = l.to_id
		            WHERE l.from_type = 'document' AND l.from_id = d.id AND l.to_type = 'file' AND l.kind = 'attachment' AND f.deleted_at IS NULL
		            ORDER BY f.created_at LIMIT 1), 0)
		            ELSE octet_length(d.body) END
		  FROM documents d WHERE d.org_id = $1 AND d.id = ANY($2::uuid[])`, orgID, ids); err == nil {
		for rows.Next() {
			var id string
			var n int64
			if rows.Scan(&id, &n) == nil {
				sizes[id] = n
			}
		}
		rows.Close()
	}
	return names, sizes
}

func (s *Service) filesOn(w http.ResponseWriter) bool {
	if s.fileStore == nil || s.attacher == nil {
		writeErr(w, http.StatusNotFound, "no such route")
		return false
	}
	return true
}

// readPDF reads an uploaded body and checks it says %PDF- in its first bytes, whatever the name or type claims.
func readPDF(r io.Reader) ([]byte, error) {
	b, err := io.ReadAll(io.LimitReader(r, maxPDF+1))
	if err != nil {
		return nil, err
	}
	if len(b) > maxPDF {
		return nil, errors.New("that file is too large")
	}
	head := b
	if len(head) > 1024 {
		head = head[:1024]
	}
	if !bytes.Contains(head, []byte("%PDF-")) {
		return nil, errors.New("that does not look like a PDF")
	}
	return b, nil
}

// uploadFile adds a PDF to a folder: multipart with file, and optionally title and space_id.
func (s *Service) uploadFile(w http.ResponseWriter, r *http.Request) {
	if !s.filesOn(w) {
		return
	}
	c := from(r)
	if !c.Can(ScopeWrite) {
		writeErr(w, http.StatusForbidden, "this token cannot write")
		return
	}
	r.Body = http.MaxBytesReader(w, r.Body, maxPDF+(1<<20))
	if err := r.ParseMultipartForm(32 << 20); err != nil {
		writeErr(w, http.StatusBadRequest, "that file could not be read")
		return
	}
	f, hdr, err := r.FormFile("file")
	if err != nil {
		writeErr(w, http.StatusBadRequest, "send the file as the form field file")
		return
	}
	defer f.Close()
	b, err := readPDF(f)
	if err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	title := strings.TrimSpace(r.FormValue("title"))
	if title == "" {
		title = strings.TrimSuffix(hdr.Filename, path.Ext(hdr.Filename))
	}
	p := docs.CreateParams{Kind: docs.KindPDF, Title: title, BodyFormat: docs.FormatPlain}
	if sp := r.FormValue("space_id"); sp != "" {
		p.SpaceID = &sp
	}
	d, err := s.docs.Create(r.Context(), c.OrgID, c.Subjects, p)
	if err != nil {
		writeErr(w, http.StatusForbidden, "you cannot add to that folder")
		return
	}
	up, err := s.fileStore.Upload(r.Context(), c.OrgID, c.PrincipalID, hdr.Filename, "application/pdf", int64(len(b)), bytes.NewReader(b))
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "the PDF could not be stored")
		return
	}
	if err := s.attacher.Attach(r.Context(), c.OrgID, c.Subjects, d.ID, up.ID); err != nil {
		writeErr(w, http.StatusInternalServerError, "the PDF was stored but could not be filed")
		return
	}
	out := render(d)
	out["owner_id"], out["size"] = d.OwnerID, int64(len(b))
	writeJSON(w, http.StatusCreated, out)
}

// firstFile is the document's one attachment, read through the document's own permission.
func (s *Service) firstFile(ctx context.Context, c *Caller, id string) (*docs.Document, *docs.Attachment, error) {
	d, err := s.docs.Get(ctx, c.OrgID, c.Subjects, id)
	if err != nil {
		return nil, nil, ErrNotFound
	}
	atts, err := s.docs.Attachments(ctx, c.OrgID, c.Subjects, d.ID)
	if err != nil || len(atts) == 0 {
		return d, nil, ErrNotFound
	}
	return d, &atts[0], nil
}

func (s *Service) downloadDocFile(w http.ResponseWriter, r *http.Request) {
	if !s.filesOn(w) {
		return
	}
	c := from(r)
	d, a, err := s.firstFile(r.Context(), c, r.PathValue("id"))
	if err != nil {
		writeErr(w, http.StatusNotFound, "no such file")
		return
	}
	if err := s.attacher.CanReadAttachment(r.Context(), c.OrgID, c.Subjects, d.ID, a.FileID); err != nil {
		writeErr(w, http.StatusNotFound, "no such file")
		return
	}
	meta, rc, err := s.fileStore.Open(r.Context(), c.OrgID, a.FileID)
	if err != nil {
		writeErr(w, http.StatusNotFound, "no such file")
		return
	}
	defer rc.Close()
	w.Header().Set("Content-Type", meta.ContentType)
	w.Header().Set("Content-Length", fmt.Sprintf("%d", meta.Size))
	w.Header().Set("Content-Disposition", fmt.Sprintf("attachment; filename=%q", meta.Filename))
	w.Header().Set("X-Content-SHA256", meta.Digest())
	_, _ = io.Copy(w, rc)
}

// replaceDocFile saves a PDF back: the new bytes become the document's file and the old one is taken off it (kept, restorable, as
// every removed attachment is).
func (s *Service) replaceDocFile(w http.ResponseWriter, r *http.Request) {
	if !s.filesOn(w) {
		return
	}
	c := from(r)
	if !c.Can(ScopeWrite) {
		writeErr(w, http.StatusForbidden, "this token cannot write")
		return
	}
	d, old, err := s.firstFile(r.Context(), c, r.PathValue("id"))
	if err != nil || d.Kind != docs.KindPDF {
		writeErr(w, http.StatusNotFound, "no such PDF")
		return
	}
	if err := s.attacher.CanAttach(r.Context(), c.Subjects, d.ID); err != nil {
		writeErr(w, http.StatusForbidden, "you cannot change this")
		return
	}
	b, err := readPDF(http.MaxBytesReader(w, r.Body, maxPDF+1))
	if err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	name := strings.TrimSpace(r.URL.Query().Get("name"))
	if name == "" {
		name = d.Title + ".pdf"
	}
	up, err := s.fileStore.Upload(r.Context(), c.OrgID, c.PrincipalID, name, "application/pdf", int64(len(b)), bytes.NewReader(b))
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "the PDF could not be stored")
		return
	}
	if err := s.attacher.Attach(r.Context(), c.OrgID, c.Subjects, d.ID, up.ID); err != nil {
		writeErr(w, http.StatusForbidden, "you cannot change this")
		return
	}
	if err := s.docs.RemoveAttachment(r.Context(), c.OrgID, c.Subjects, d.ID, old.FileID); err != nil {
		writeErr(w, http.StatusInternalServerError, "the old file could not be taken off")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"id": d.ID, "size": int64(len(b)), "file_id": up.ID})
}

// moveDoc files a document in a folder, or takes it out when space_id is empty.
func (s *Service) moveDoc(w http.ResponseWriter, r *http.Request) {
	if s.spaces == nil {
		writeErr(w, http.StatusNotFound, "no such route")
		return
	}
	c := from(r)
	if !c.Can(ScopeWrite) {
		writeErr(w, http.StatusForbidden, "this token cannot write")
		return
	}
	var body struct {
		SpaceID string `json:"space_id"`
	}
	if err := decode(r, &body); err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	var to *string
	if body.SpaceID != "" {
		to = &body.SpaceID
	}
	if err := s.spaces.MoveDocument(r.Context(), c.OrgID, c.Subjects, r.PathValue("id"), to); err != nil {
		writeErr(w, http.StatusForbidden, "you cannot move that there")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"id": r.PathValue("id"), "space_id": body.SpaceID})
}
