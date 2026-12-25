package web

// Sheets: Hearth's own spreadsheet. A sheet is a document of kind sheet, so folder access, history, archive and search are the
// ones every document has; the grid is drawn by sheetsui.js and edited together through internal/collab.

import (
	"errors"
	"io"
	"net/http"
	"path"
	"strings"
	"time"

	"github.com/Embernet-ai/hearth/internal/auth"
	"github.com/Embernet-ai/hearth/internal/core"
	"github.com/Embernet-ai/hearth/internal/docs"
	"github.com/Embernet-ai/hearth/internal/plant"
	"github.com/Embernet-ai/hearth/internal/safefetch"
	"github.com/Embernet-ai/hearth/internal/sheetnotify"
	"github.com/Embernet-ai/hearth/internal/sheets"
)

// SheetsPage is the data of the sheets pages.
type SheetsPage struct {
	// List is every sheet the reader may open, newest edit first.
	List []*docs.Document
	// Doc is the sheet being edited, and CanEdit says whether the reader may change it.
	Doc     *docs.Document
	CanEdit bool
	// Spaces are the folders a new sheet can be filed in.
	Spaces []*plant.Space
	// Error is why the last form was not taken.
	Error string
}

const maxSheetFile = 20 << 20

// sheetsList draws the one Files list, with the reason a form was not taken.
func (s *Server) sheetsList(w http.ResponseWriter, r *http.Request, problem string) {
	s.filesList(w, r, problem)
}

func (s *Server) getSheets(w http.ResponseWriter, r *http.Request) { filesRedirect("sheet")(w, r) }

func (s *Server) postSheetCreate(w http.ResponseWriter, r *http.Request) {
	id := auth.From(r.Context())
	if strings.HasPrefix(r.Header.Get("Content-Type"), "multipart/form-data") {
		s.postSheetImport(w, r) // the form that brings a file in
		return
	}
	title := strings.TrimSpace(r.FormValue("title"))
	if title == "" {
		title = "Untitled sheet"
	}
	s.makeSheet(w, r, id, title, r.FormValue("space"), sheets.New())
}

func (s *Server) makeSheet(w http.ResponseWriter, r *http.Request, id *auth.Identity, title, space string, g *sheets.Grid) {
	p := docs.CreateParams{Kind: docs.KindSheet, Title: title, Body: g.String(), BodyFormat: docs.FormatPlain}
	if space != "" {
		p.SpaceID = &space
	}
	d, err := s.docs.Create(r.Context(), id.OrgID, id.Subjects, p)
	if err != nil {
		s.log.ErrorContext(r.Context(), "create sheet", "error", err)
		s.sheetsList(w, r, "The sheet could not be made. Check that you may add to that folder.")
		return
	}
	s.notify(id.OrgID, "documents")
	http.Redirect(w, r, "/sheets/"+d.ID, http.StatusSeeOther)
}

// postSheetImport makes a sheet from an Excel or CSV file.
func (s *Server) postSheetImport(w http.ResponseWriter, r *http.Request) {
	id := auth.From(r.Context())
	if err := r.ParseMultipartForm(maxSheetFile); err != nil {
		s.sheetsList(w, r, "That file could not be read.")
		return
	}
	f, hdr, err := r.FormFile("file")
	if err != nil {
		s.sheetsList(w, r, "Choose an Excel or CSV file first.")
		return
	}
	defer f.Close()
	var g *sheets.Grid
	ext := strings.ToLower(path.Ext(hdr.Filename))
	switch ext {
	case ".xlsx", ".xlsm":
		g, err = sheets.FromXLSX(io.LimitReader(f, maxSheetFile))
	case ".ods":
		g, err = sheets.FromODS(io.LimitReader(f, maxSheetFile))
	case ".xls":
		g, err = sheets.FromXLS(io.LimitReader(f, maxSheetFile))
	case ".csv", ".tsv", ".txt":
		var data []byte
		if data, err = io.ReadAll(io.LimitReader(f, maxSheetFile)); err == nil {
			g, err = sheets.FromCSV(data)
		}
	default:
		s.sheetsList(w, r, "Hearth reads .xlsx, .xls, .ods, .csv and .tsv files.")
		return
	}
	if err != nil {
		msg := "That file could not be read as a sheet."
		if errors.Is(err, sheets.ErrTooBig) {
			msg = err.Error() + "."
		}
		s.sheetsList(w, r, msg)
		return
	}
	title := strings.TrimSpace(r.FormValue("title"))
	if title == "" {
		title = strings.TrimSuffix(hdr.Filename, ext)
	}
	s.makeSheet(w, r, id, title, r.FormValue("space"), g)
}

// openSheet reads a sheet the reader may see, and says whether they may edit it.
func (s *Server) openSheet(w http.ResponseWriter, r *http.Request) (*docs.Document, bool, bool) {
	id := auth.From(r.Context())
	d, err := s.docs.Get(r.Context(), id.OrgID, id.Subjects, r.PathValue("id"))
	if err != nil || d.Kind != docs.KindSheet {
		s.fail(w, r, http.StatusNotFound, "no such sheet")
		return nil, false, false
	}
	can := s.az.Require(r.Context(), id.Subjects, core.Ref{Type: core.EntityDocument, ID: d.ID}, core.AccessEdit) == nil
	return d, can, true
}

func (s *Server) getSheet(w http.ResponseWriter, r *http.Request) {
	d, can, ok := s.openSheet(w, r)
	if !ok {
		return
	}
	d.Body = "" // the grid is fetched and kept in step by the editing layer
	s.render(w, r, "sheet", page{Title: d.Title, SpaceID: spaceOf(d), Sheets: &SheetsPage{Doc: d, CanEdit: can}})
}

func spaceOf(d *docs.Document) string {
	if d.SpaceID != nil {
		return *d.SpaceID
	}
	return ""
}

func (s *Server) getSheetExport(w http.ResponseWriter, r *http.Request) {
	d, _, ok := s.openSheet(w, r)
	if !ok {
		return
	}
	g, err := sheets.Parse(d.Body)
	if err != nil {
		s.fail(w, r, http.StatusInternalServerError, "that sheet could not be read")
		return
	}
	if sheets.UsesFeeds(g) {
		sheets.ResolveFeeds(r.Context(), g, s.sheetResolver(r)) // the file shows what the page shows
	}
	name := strings.NewReplacer(`"`, "", "/", "-", "\\", "-", "\r", "", "\n", "").Replace(strings.TrimSpace(d.Title))
	if name == "" {
		name = "sheet"
	}
	var data []byte
	switch r.PathValue("ext") {
	case "csv":
		data, err = g.CSV()
		w.Header().Set("Content-Type", "text/csv; charset=utf-8")
	case "tsv":
		data, err = g.TSV()
		w.Header().Set("Content-Type", "text/tab-separated-values; charset=utf-8")
	case "html":
		data, err = g.HTML(d.Title)
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		w.Header().Set("Content-Security-Policy", "sandbox")
	case "ods":
		data, err = g.ODS()
		w.Header().Set("Content-Type", "application/vnd.oasis.opendocument.spreadsheet")
	case "pdf":
		data, err = g.PDF(d.Title)
		w.Header().Set("Content-Type", "application/pdf")
	case "xlsx":
		data, err = g.XLSX()
		w.Header().Set("Content-Type", "application/vnd.openxmlformats-officedocument.spreadsheetml.sheet")
	default:
		s.fail(w, r, http.StatusNotFound, "no such format")
		return
	}
	if err != nil {
		s.log.ErrorContext(r.Context(), "export sheet", "error", err)
		s.fail(w, r, http.StatusInternalServerError, "could not write the file")
		return
	}
	w.Header().Set("Content-Disposition", `attachment; filename="`+name+`.`+r.PathValue("ext")+`"`)
	w.Header().Set("Cache-Control", "no-store")
	_, _ = w.Write(data)
}

// getSheetHistory answers who changed a range of a tab, and what it held before each change, from the sheet's saved versions.
func (s *Server) getSheetHistory(w http.ResponseWriter, r *http.Request) {
	d, _, ok := s.openSheet(w, r)
	if !ok {
		return
	}
	id := auth.From(r.Context())
	vs, err := s.docs.History(r.Context(), id.OrgID, id.Subjects, d.ID, 200)
	if err != nil {
		s.writeJSON(w, http.StatusNotFound, map[string]string{"error": "no such sheet"})
		return
	}
	snaps := make([]sheets.Snapshot, 0, len(vs)) // History is newest first; the range walk wants oldest first
	for i := len(vs) - 1; i >= 0; i-- {
		snaps = append(snaps, sheets.Snapshot{Version: vs[i].Version, By: vs[i].AuthorName, At: vs[i].CreatedAt, Name: vs[i].Name, Body: vs[i].Body})
	}
	entries, err := sheets.RangeHistory(snaps, r.URL.Query().Get("tab"), r.URL.Query().Get("range"))
	if err != nil {
		s.writeJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
		return
	}
	if len(entries) > 50 {
		entries = entries[:50]
	}
	if entries == nil {
		entries = []sheets.HistoryEntry{}
	}
	s.writeJSON(w, http.StatusOK, map[string]any{"entries": entries, "kept": len(vs)})
}

// getSheetNotifyHistory is the trigger history of the sheet's conditional notifications for the last 30 days, filtered by the
// rule's name and the status (successful, failed, partial). Anyone who can read the sheet can read it.
func (s *Server) getSheetNotifyHistory(w http.ResponseWriter, r *http.Request) {
	d, _, ok := s.openSheet(w, r)
	if !ok {
		return
	}
	runs := []sheetnotify.Run{}
	if s.sheetNotify != nil {
		var err error
		runs, err = s.sheetNotify.History(r.Context(), auth.From(r.Context()).OrgID, d.ID, r.URL.Query().Get("rule"), r.URL.Query().Get("status"))
		if err != nil {
			s.writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "the history could not be read"})
			return
		}
	}
	s.writeJSON(w, http.StatusOK, map[string]any{"runs": runs, "days": 30})
}

func (s *Server) postSheetTitle(w http.ResponseWriter, r *http.Request) {
	d, can, ok := s.openSheet(w, r)
	if !ok {
		return
	}
	if !can {
		s.fail(w, r, http.StatusForbidden, "you can read this sheet but not change it")
		return
	}
	id := auth.From(r.Context())
	title := strings.TrimSpace(r.FormValue("title"))
	if title == "" {
		s.fail(w, r, http.StatusBadRequest, "a sheet needs a name")
		return
	}
	if _, err := s.docs.Update(r.Context(), id.OrgID, id.Subjects, d.ID, docs.UpdateParams{Title: &title}); err != nil {
		s.log.ErrorContext(r.Context(), "rename sheet", "error", err)
		s.fail(w, r, http.StatusInternalServerError, "could not rename it")
		return
	}
	http.Redirect(w, r, "/sheets/"+d.ID, http.StatusSeeOther)
}

// pictures is the one fetcher IMAGE uses: pictures only, 8 MB at most, kept for an hour, and never anything inside our network.
var pictures = safefetch.New(safefetch.Options{Types: []string{"image/"}, MaxBytes: 8 << 20, Timeout: 12 * time.Second, CacheFor: time.Hour, CacheMax: 256})

// getSheetImage serves a picture a sheet's IMAGE function names, fetched here so the page never loads from another site
// and the person who typed the address never reaches an internal one through us. Only people who can open the sheet ask.
func (s *Server) getSheetImage(w http.ResponseWriter, r *http.Request) {
	if _, _, ok := s.openSheet(w, r); !ok {
		return
	}
	res, err := pictures.Get(r.Context(), r.URL.Query().Get("u"))
	if err != nil {
		s.fail(w, r, http.StatusBadGateway, "that picture could not be fetched")
		return
	}
	h := w.Header()
	h.Set("Content-Type", res.Type)
	h.Set("X-Content-Type-Options", "nosniff")
	h.Set("Content-Security-Policy", "sandbox; default-src 'none'")
	h.Set("Cache-Control", "private, max-age=3600")
	_, _ = w.Write(res.Body)
}
