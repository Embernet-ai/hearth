package web

// Editing an uploaded Word, Excel or PowerPoint file in place (Patrick 2026-12-26, matching Halyard, which edits the file itself).
//
// A file in Files or on a task opens straight into Documents, Sheets or Slides. The editor works on a working copy kept in Hearth's own store, which
// is saved on every change and has the usual version history, and the working copy is written back to the uploaded file: a minute after an edit, and
// again after every change that follows. Reading the file (a download, a preview) writes any change back first, so what comes out is never behind what
// is on the screen. Every earlier content of the file is kept (file_versions), so a write-back never loses what was there.

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"path"
	"strings"
	"time"

	"github.com/Embernet-ai/hearth/internal/auth"
	"github.com/Embernet-ai/hearth/internal/core"
	"github.com/Embernet-ai/hearth/internal/docexport"
	"github.com/Embernet-ai/hearth/internal/docs"
	"github.com/Embernet-ai/hearth/internal/files"
	"github.com/Embernet-ai/hearth/internal/platform/blob"
	"github.com/Embernet-ai/hearth/internal/sheets"
	"github.com/Embernet-ai/hearth/internal/slides"
)

// officeWriteBackAfter is how long a change waits before it is written to its file.
const officeWriteBackAfter = time.Minute

// officeKind says which editor edits a file, from its name: "" when none does.
func officeKind(name string) string {
	switch strings.ToLower(path.Ext(name)) {
	case ".docx":
		return docs.KindDoc
	case ".xlsx":
		return docs.KindSheet
	case ".pptx":
		return docs.KindDeck
	}
	return ""
}

func officeEditorPath(kind, docID string) string {
	switch kind {
	case docs.KindSheet:
		return "/sheets/" + docID
	case docs.KindDeck:
		return "/slides/" + docID
	}
	return "/write/" + docID
}

// getAttachedFileEdit opens a file attached to a document in its editor.
func (s *Server) getAttachedFileEdit(w http.ResponseWriter, r *http.Request) {
	id := auth.From(r.Context())
	docID, fid := r.PathValue("id"), r.PathValue("fid")
	if err := s.docs.CanReadAttachment(r.Context(), id.OrgID, id.Subjects, docID, fid); err != nil {
		s.fail(w, r, http.StatusNotFound, "no such file")
		return
	}
	if s.az.Require(r.Context(), id.Subjects, core.Ref{Type: core.EntityDocument, ID: docID}, core.AccessEdit) != nil {
		s.fail(w, r, http.StatusForbidden, "you can read this file but not change it")
		return
	}
	s.openFileInPlace(w, r, id, fid)
}

// getFileEdit opens a file in Files that is attached to nothing; as with the raw file, only an administrator reaches it.
func (s *Server) getFileEdit(w http.ResponseWriter, r *http.Request) {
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
	s.openFileInPlace(w, r, id, fid)
}

func (s *Server) openFileInPlace(w http.ResponseWriter, r *http.Request, id *auth.Identity, fid string) {
	ctx := r.Context()
	meta, err := s.files.Get(ctx, id.OrgID, fid)
	if err != nil || officeKind(meta.Filename) == "" {
		s.fail(w, r, http.StatusNotFound, "Hearth edits .docx, .xlsx and .pptx files in place")
		return
	}
	if l, err := s.files.LinkByFile(ctx, id.OrgID, fid); err == nil {
		s.openLinked(w, r, id, l)
		return
	}
	_, rc, err := s.files.Open(ctx, id.OrgID, fid)
	if err != nil {
		if filesAway(err) {
			s.fail(w, r, http.StatusServiceUnavailable, blob.UnavailableMessage)
			return
		}
		s.fail(w, r, http.StatusNotFound, "no such file")
		return
	}
	buf := &bytes.Buffer{}
	_, err = buf.ReadFrom(io.LimitReader(rc, maxImport+1))
	rc.Close()
	if err != nil || buf.Len() > maxImport {
		s.fail(w, r, http.StatusRequestEntityTooLarge, "that file is too large to open here")
		return
	}
	d, err := s.importOfficeFile(ctx, id, meta.Filename, buf.Bytes())
	if err != nil {
		s.log.WarnContext(ctx, "open file in place", "file", fid, "error", err)
		s.fail(w, r, http.StatusBadRequest, "that file could not be read")
		return
	}
	l, err := s.files.CreateLink(ctx, id.OrgID, fid, d.ID, id.PrincipalID)
	if err != nil {
		s.fail(w, r, http.StatusInternalServerError, "could not open that file")
		return
	}
	if l.DocID != d.ID { // somebody opened it at the same moment: theirs is the working copy
		_ = s.docs.Delete(ctx, id.OrgID, id.Subjects, d.ID)
		s.openLinked(w, r, id, l)
		return
	}
	s.notify(id.OrgID, "documents")
	http.Redirect(w, r, officeEditorPath(d.Kind, d.ID), http.StatusSeeOther)
}

// openLinked opens a file's existing working copy. Whoever may edit what the file hangs on (the caller has just been checked) co-edits the working
// copy, as with a shared file in a drive: they are given edit access to it the first time they open it.
func (s *Server) openLinked(w http.ResponseWriter, r *http.Request, id *auth.Identity, l *files.Link) {
	ctx := r.Context()
	ref := core.Ref{Type: core.EntityDocument, ID: l.DocID}
	if s.az.Require(ctx, id.Subjects, ref, core.AccessEdit) != nil {
		if err := s.az.GrantShared(ctx, id.OrgID, ref, core.Subject{Kind: core.SubjectPrincipal, ID: id.PrincipalID}, core.AccessEdit, id.PrincipalID, nil); err != nil {
			s.log.WarnContext(ctx, "share working copy", "doc", l.DocID, "error", err)
		}
		// the grant is in the database; the person's subjects are read again so this request sees it
		if subj, err := s.az.SubjectsFor(ctx, id.OrgID, id.PrincipalID); err == nil {
			id = &auth.Identity{PrincipalID: id.PrincipalID, OrgID: id.OrgID, Subjects: subj}
		}
	}
	d, err := s.docs.Get(ctx, id.OrgID, id.Subjects, l.DocID)
	if err != nil {
		s.fail(w, r, http.StatusForbidden, "you cannot open this file's working copy")
		return
	}
	http.Redirect(w, r, officeEditorPath(d.Kind, d.ID), http.StatusSeeOther)
}

// importOfficeFile makes the working copy: a document, sheet or deck made from the file's bytes.
func (s *Server) importOfficeFile(ctx context.Context, id *auth.Identity, name string, data []byte) (*docs.Document, error) {
	title := strings.TrimSuffix(path.Base(name), path.Ext(name))
	if title == "" {
		title = "Untitled"
	}
	switch officeKind(name) {
	case docs.KindSheet:
		g, err := sheets.FromXLSX(bytes.NewReader(data))
		if err != nil {
			return nil, err
		}
		return s.docs.Create(ctx, id.OrgID, id.Subjects, docs.CreateParams{Kind: docs.KindSheet, Title: title, Body: g.String(), BodyFormat: docs.FormatPlain})
	case docs.KindDeck:
		dk, _, err := slides.FromPPTX(data)
		if err != nil {
			return nil, err
		}
		return s.docs.Create(ctx, id.OrgID, id.Subjects, docs.CreateParams{Kind: docs.KindDeck, Title: title, Body: dk.String(), BodyFormat: docs.FormatPlain})
	case docs.KindDoc:
		res, err := docexport.FromDOCX(data)
		if err != nil {
			return nil, err
		}
		d, err := s.docs.CreateRich(ctx, id.OrgID, id.Subjects, title)
		if err != nil {
			return nil, err
		}
		srcs := map[string]string{}
		for i, im := range res.Images {
			up, err := s.files.Upload(ctx, id.OrgID, id.PrincipalID, im.Name, im.Type, int64(len(im.Data)), bytes.NewReader(im.Data))
			if err != nil {
				continue
			}
			if err := s.docs.Attach(ctx, id.OrgID, id.Subjects, d.ID, up.ID); err != nil {
				continue
			}
			srcs[fmt.Sprintf("import:%d", i)] = "/documents/" + d.ID + "/files/" + up.ID + "?inline=1"
		}
		if err := s.docs.SetRichBody(ctx, id.OrgID, id.Subjects, d.ID, rewriteSrcs(res.Doc, srcs)); err != nil {
			return nil, err
		}
		return d, nil
	}
	return nil, errors.New("not an office file")
}

// officeEdited notes that a working copy was changed, so its file is written back after a minute.
func (s *Server) officeEdited(ctx context.Context, id *auth.Identity, docID string) {
	if s.files == nil || id == nil {
		return
	}
	if err := s.files.MarkEdited(context.WithoutCancel(ctx), id.OrgID, docID, id.PrincipalID); err != nil {
		s.log.WarnContext(ctx, "note edit for write-back", "doc", docID, "error", err)
	}
}

// officeBytes makes the file's content from its working copy. cur is the file as it is now: what the edit did not touch (masters, layouts, theme, styles,
// headers, fonts, pictures, slides nobody changed) is carried over from it byte for byte, and only what changed is written.
func (s *Server) officeBytes(ctx context.Context, id *auth.Identity, d *docs.Document, filename string, cur []byte) ([]byte, error) {
	switch officeKind(filename) {
	case docs.KindSheet:
		g, err := sheets.Parse(d.Body)
		if err != nil {
			return nil, err
		}
		return g.XLSXOnto(cur)
	case docs.KindDeck:
		dk, err := slides.Parse(d.Body)
		if err != nil {
			return nil, err
		}
		return dk.PPTXOnto(cur)
	case docs.KindDoc:
		doc, err := docexport.Parse(d.Body)
		if err != nil {
			return nil, err
		}
		r := (&http.Request{}).WithContext(ctx)
		return docexport.DOCXOnto(doc, d.Title, &docImages{s: s, r: r, id: id, max: 200}, cur)
	}
	return nil, errors.New("not an office file")
}

// writeBackOffice writes one claimed working copy to its file. The claim is given back when anything fails, so the next sweep tries again.
func (s *Server) writeBackOffice(ctx context.Context, c files.Claimed) error {
	fail := func(err error) error { s.files.Release(ctx, c.FileID); return err }
	subj, err := s.az.SubjectsFor(ctx, c.OrgID, c.ActorID)
	if err != nil {
		return fail(err)
	}
	id := &auth.Identity{PrincipalID: c.ActorID, OrgID: c.OrgID, Subjects: subj}
	d, err := s.docs.Get(ctx, c.OrgID, subj, c.DocID)
	if err != nil {
		return fail(err)
	}
	meta, err := s.files.Get(ctx, c.OrgID, c.FileID)
	if err != nil {
		return fail(err)
	}
	var cur []byte
	if _, rc, err := s.files.Open(ctx, c.OrgID, c.FileID); err == nil {
		cur, _ = io.ReadAll(io.LimitReader(rc, maxImport+1))
		rc.Close()
		if len(cur) > maxImport {
			cur = nil
		}
	}
	data, err := s.officeBytes(ctx, id, d, meta.Filename, cur)
	if err != nil {
		return fail(err)
	}
	if _, err := s.files.Replace(ctx, c.OrgID, c.FileID, c.ActorID, int64(len(data)), bytes.NewReader(data), c.Seq); err != nil {
		return fail(err)
	}
	return nil
}

// flushOfficeFile writes a file's pending change before the file is read, so a download is never behind the screen.
func (s *Server) flushOfficeFile(ctx context.Context, orgID, fileID string) {
	c, err := s.files.ClaimFile(ctx, orgID, fileID)
	if err != nil || c == nil {
		return
	}
	if err := s.writeBackOffice(ctx, *c); err != nil {
		s.log.WarnContext(ctx, "write back before read", "file", fileID, "error", err)
	}
}

// OfficeLoop writes every working copy a minute after it changed, for as long as the server runs. A restart loses nothing: whether a file is behind
// is recorded in the database, and a sweep right after the start picks it up.
func (s *Server) OfficeLoop(ctx context.Context) {
	t := time.NewTicker(15 * time.Second)
	defer t.Stop()
	for {
		cs, err := s.files.Claim(ctx, officeWriteBackAfter, 20)
		if err != nil && ctx.Err() == nil {
			s.log.WarnContext(ctx, "office write-back sweep", "error", err)
		}
		for _, c := range cs {
			if err := s.writeBackOffice(ctx, c); err != nil && ctx.Err() == nil {
				s.log.WarnContext(ctx, "office write-back", "file", c.FileID, "error", err)
			}
		}
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		}
	}
}

// getFileVersions lists the earlier contents of a file edited in place.
func (s *Server) getFileVersions(w http.ResponseWriter, r *http.Request) {
	id := auth.From(r.Context())
	docID, fid := r.PathValue("id"), r.PathValue("fid")
	if err := s.docs.CanReadAttachment(r.Context(), id.OrgID, id.Subjects, docID, fid); err != nil {
		s.fail(w, r, http.StatusNotFound, "no such file")
		return
	}
	vs, err := s.files.Versions(r.Context(), id.OrgID, fid)
	if err != nil {
		s.fail(w, r, http.StatusInternalServerError, "could not read the versions")
		return
	}
	type row struct {
		ID      string    `json:"id"`
		Size    int64     `json:"size"`
		SavedAt time.Time `json:"saved_at"`
		Href    string    `json:"href"`
	}
	out := make([]row, 0, len(vs))
	for _, v := range vs {
		out = append(out, row{v.ID, v.Size, v.SavedAt, "/documents/" + docID + "/files/" + fid + "/versions/" + v.ID})
	}
	s.writeJSON(w, http.StatusOK, out)
}

// getFileVersion downloads one earlier content of a file.
func (s *Server) getFileVersion(w http.ResponseWriter, r *http.Request) {
	id := auth.From(r.Context())
	docID, fid := r.PathValue("id"), r.PathValue("fid")
	if err := s.docs.CanReadAttachment(r.Context(), id.OrgID, id.Subjects, docID, fid); err != nil {
		s.fail(w, r, http.StatusNotFound, "no such file")
		return
	}
	meta, rc, err := s.files.OpenVersion(r.Context(), id.OrgID, fid, r.PathValue("vid"))
	if err != nil {
		if filesAway(err) {
			s.fail(w, r, http.StatusServiceUnavailable, blob.UnavailableMessage)
			return
		}
		s.fail(w, r, http.StatusNotFound, "no such version")
		return
	}
	defer rc.Close()
	w.Header().Set("Content-Type", meta.ContentType)
	w.Header().Set("Content-Length", fmt.Sprintf("%d", meta.Size))
	w.Header().Set("Content-Disposition", fmt.Sprintf("attachment; filename=%q", meta.Filename))
	_, _ = io.Copy(w, rc)
}
