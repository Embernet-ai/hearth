package web

// Quick notes: a person's own notes and checklists (internal/quicknotes), with a color, a pin, labels, a photo or recording, and an archive.
// The page is drawn in the browser from the JSON these handlers return; only the owner reads or changes a note.

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strings"

	"github.com/Embernet-ai/hearth/internal/auth"
	"github.com/Embernet-ai/hearth/internal/quicknotes"
)

const maxNoteFile = 25 << 20

var noteFileTypes = map[string]bool{"image/png": true, "image/jpeg": true, "image/gif": true, "image/webp": true, "audio/webm": true, "audio/ogg": true, "audio/mpeg": true, "audio/wav": true, "audio/mp4": true}

func (s *Server) notesErr(w http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, quicknotes.ErrNotFound):
		s.writeJSON(w, http.StatusNotFound, map[string]string{"error": "no such note"})
	case errors.Is(err, quicknotes.ErrBad):
		s.writeJSON(w, http.StatusBadRequest, map[string]string{"error": "write something first, in a note of a size that fits"})
	default:
		s.log.Error("quick notes", "error", err)
		s.writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "the notes could not be reached"})
	}
}

func (s *Server) getNotesPage(w http.ResponseWriter, r *http.Request) {
	s.render(w, r, "notes", page{Title: "Notes"})
}

func (s *Server) getNotesAPI(w http.ResponseWriter, r *http.Request) {
	id := auth.From(r.Context())
	q := r.URL.Query()
	list, labels, err := s.notes.List(r.Context(), id.OrgID, id.PrincipalID, q.Get("archived") == "1", q.Get("q"), q.Get("label"))
	if err != nil {
		s.notesErr(w, err)
		return
	}
	s.writeJSON(w, http.StatusOK, map[string]any{"notes": list, "labels": labels})
}

type noteIn struct {
	Do     string   `json:"do"`
	Kind   string   `json:"kind"`
	Title  string   `json:"title"`
	Body   string   `json:"body"`
	Color  string   `json:"color"`
	Labels []string `json:"labels"`
	File   string   `json:"file"`
}

func (s *Server) readNote(w http.ResponseWriter, r *http.Request) (noteIn, bool) {
	var in noteIn
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 128<<10)).Decode(&in); err != nil {
		s.writeJSON(w, http.StatusBadRequest, map[string]string{"error": "malformed note"})
		return in, false
	}
	return in, true
}

func (s *Server) postNotesAPI(w http.ResponseWriter, r *http.Request) {
	id := auth.From(r.Context())
	in, ok := s.readNote(w, r)
	if !ok {
		return
	}
	n, err := s.notes.Create(r.Context(), id.OrgID, id.PrincipalID, quicknotes.Params{Kind: in.Kind, Title: in.Title, Body: in.Body, Color: in.Color, Labels: in.Labels})
	if err != nil {
		s.notesErr(w, err)
		return
	}
	s.writeJSON(w, http.StatusOK, n)
}

// postNoteAct is one endpoint for what is done to a note: save, pin, unpin, archive, restore, remove a file.
func (s *Server) postNoteAct(w http.ResponseWriter, r *http.Request) {
	id := auth.From(r.Context())
	in, ok := s.readNote(w, r)
	if !ok {
		return
	}
	nid := r.PathValue("id")
	var n *quicknotes.Note
	var err error
	switch in.Do {
	case "save":
		n, err = s.notes.Save(r.Context(), id.OrgID, id.PrincipalID, nid, quicknotes.Params{Kind: in.Kind, Title: in.Title, Body: in.Body, Color: in.Color, Labels: in.Labels})
	case "pin":
		n, err = s.notes.Pin(r.Context(), id.OrgID, id.PrincipalID, nid, true)
	case "unpin":
		n, err = s.notes.Pin(r.Context(), id.OrgID, id.PrincipalID, nid, false)
	case "archive":
		n, err = s.notes.Archive(r.Context(), id.OrgID, id.PrincipalID, nid, true)
	case "restore":
		n, err = s.notes.Archive(r.Context(), id.OrgID, id.PrincipalID, nid, false)
	case "remove-file":
		n, err = s.notes.RemoveFile(r.Context(), id.OrgID, id.PrincipalID, nid, in.File)
	default:
		s.writeJSON(w, http.StatusBadRequest, map[string]string{"error": "unknown action"})
		return
	}
	if err != nil {
		s.notesErr(w, err)
		return
	}
	s.writeJSON(w, http.StatusOK, n)
}

// postNoteFile attaches a photo or a recording to a note.
func (s *Server) postNoteFile(w http.ResponseWriter, r *http.Request) {
	id := auth.From(r.Context())
	nid := r.PathValue("id")
	if _, err := s.notes.Get(r.Context(), id.OrgID, id.PrincipalID, nid); err != nil {
		s.notesErr(w, err)
		return
	}
	r.Body = http.MaxBytesReader(w, r.Body, maxNoteFile+1<<20)
	if err := r.ParseMultipartForm(8 << 20); err != nil {
		s.writeJSON(w, http.StatusBadRequest, map[string]string{"error": "could not read the file"})
		return
	}
	f, hdr, err := r.FormFile("file")
	if err != nil {
		s.writeJSON(w, http.StatusBadRequest, map[string]string{"error": "no file was sent"})
		return
	}
	defer f.Close()
	data, err := io.ReadAll(io.LimitReader(f, maxNoteFile+1))
	if err != nil || len(data) == 0 || len(data) > maxNoteFile {
		s.writeJSON(w, http.StatusRequestEntityTooLarge, map[string]string{"error": "that file is too large"})
		return
	}
	// the type is what the bytes are, never what the browser says; a recording's codec name after the type is not part of it
	ct := strings.ToLower(http.DetectContentType(data))
	if i := strings.IndexByte(ct, ';'); i >= 0 {
		ct = ct[:i]
	}
	if ct == "video/webm" && strings.HasPrefix(strings.ToLower(hdr.Header.Get("Content-Type")), "audio/webm") {
		ct = "audio/webm"
	}
	if !noteFileTypes[ct] {
		s.writeJSON(w, http.StatusUnsupportedMediaType, map[string]string{"error": "a note holds a picture or a recording"})
		return
	}
	stored, err := s.files.Upload(r.Context(), id.OrgID, id.PrincipalID, hdr.Filename, ct, int64(len(data)), bytes.NewReader(data))
	if err != nil {
		s.log.Error("note file", "error", err)
		s.writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "the file could not be kept"})
		return
	}
	n, err := s.notes.AddFile(r.Context(), id.OrgID, id.PrincipalID, nid, quicknotes.File{ID: stored.ID, Name: hdr.Filename, Type: ct})
	if err != nil {
		s.notesErr(w, err)
		return
	}
	s.writeJSON(w, http.StatusOK, n)
}

// getNoteFile serves a note's own photo or recording to its owner.
func (s *Server) getNoteFile(w http.ResponseWriter, r *http.Request) {
	id := auth.From(r.Context())
	nid, fid := r.PathValue("id"), r.PathValue("fid")
	if !s.notes.HasFile(r.Context(), id.OrgID, id.PrincipalID, nid, fid) {
		s.fail(w, r, http.StatusNotFound, "no such file")
		return
	}
	meta, rc, err := s.files.Open(r.Context(), id.OrgID, fid)
	if err != nil {
		s.fail(w, r, http.StatusNotFound, "no such file")
		return
	}
	defer rc.Close()
	w.Header().Set("Content-Type", meta.ContentType)
	w.Header().Set("Content-Disposition", "inline")
	w.Header().Set("Cache-Control", "private, no-store")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	_, _ = io.Copy(w, rc)
}
