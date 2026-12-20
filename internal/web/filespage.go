package web

// Files: one list for every Document, Sheet and Slides deck, and one New / import launcher that makes or brings in
// whichever of the three is wanted and opens the right editor. The three kinds are still documents underneath, so folder access,
// history, archive and search are the ones every document has.

import (
	"net/http"
	"path"
	"sort"
	"strings"

	"github.com/Embernet-ai/hearth/internal/auth"
	"github.com/Embernet-ai/hearth/internal/docs"
	"github.com/Embernet-ai/hearth/internal/plant"
)

// FileRow is one line of the Files list.
type FileRow struct {
	ID        string
	Title     string
	Kind      string // doc, sheet, deck or pdf
	KindLabel string
	Href      string
	UpdatedAt string
}

// FilesPage is the data of the Files page.
type FilesPage struct {
	List   []FileRow
	Filter string // "", doc, sheet, deck or pdf
	Spaces []*plant.Space
	Error  string
}

func fileRow(d *docs.Document) FileRow {
	r := FileRow{ID: d.ID, Title: d.Title, Kind: d.Kind}
	switch d.Kind {
	case docs.KindSheet:
		r.KindLabel, r.Href = "Sheet", "/sheets/"+d.ID
		if r.Title == "" {
			r.Title = "Untitled sheet"
		}
	case docs.KindDeck:
		r.KindLabel, r.Href = "Slides", "/slides/"+d.ID
		if r.Title == "" {
			r.Title = "Untitled presentation"
		}
	case docs.KindPDF:
		r.KindLabel, r.Href = "PDF", "/pdf/"+d.ID
		if r.Title == "" {
			r.Title = "Untitled PDF"
		}
	default:
		r.KindLabel, r.Href = "Document", "/documents/"+d.ID
		if r.Title == "" {
			r.Title = "Untitled document"
		}
	}
	r.UpdatedAt = d.UpdatedAt.UTC().Format("2006-01-02T15:04:05Z")
	return r
}

func filesKind(v string) string {
	switch v {
	case "doc", "documents":
		return docs.KindDoc
	case "sheet", "sheets":
		return docs.KindSheet
	case "deck", "slides":
		return docs.KindDeck
	case "pdf", "pdfs":
		return docs.KindPDF
	}
	return ""
}

func (s *Server) filesList(w http.ResponseWriter, r *http.Request, problem string) {
	id := auth.From(r.Context())
	want := filesKind(r.URL.Query().Get("kind"))
	var rows []FileRow
	var stamps []int64
	for _, k := range []string{docs.KindDoc, docs.KindSheet, docs.KindDeck, docs.KindPDF} {
		if want != "" && want != k {
			continue
		}
		list, err := s.docs.List(r.Context(), id.OrgID, id.Subjects, docs.ListParams{Kind: k, Limit: 200})
		if err != nil {
			s.log.ErrorContext(r.Context(), "list files", "kind", k, "error", err)
			s.fail(w, r, http.StatusInternalServerError, "could not load the files")
			return
		}
		for _, d := range list {
			rows = append(rows, fileRow(d))
			stamps = append(stamps, d.UpdatedAt.UnixNano())
		}
	}
	idx := make([]int, len(rows))
	for i := range idx {
		idx[i] = i
	}
	sort.SliceStable(idx, func(a, b int) bool { return stamps[idx[a]] > stamps[idx[b]] })
	sorted := make([]FileRow, 0, len(rows))
	for _, i := range idx {
		sorted = append(sorted, rows[i])
	}
	var spaces []*plant.Space
	if s.plant != nil {
		spaces, _ = s.plant.SpaceTree(r.Context(), id.OrgID, id.Subjects)
	}
	s.render(w, r, "files", page{Title: "Files", Files: &FilesPage{List: sorted, Filter: want, Spaces: spaces, Error: problem}})
}

func (s *Server) getFiles(w http.ResponseWriter, r *http.Request) { s.filesList(w, r, "") }

// getFilesOld sends the old list addresses (/sheets, /slides) to the one list.
func filesRedirect(kind string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, "/files?kind="+kind, http.StatusSeeOther)
	}
}

// postFileNew makes a Document, a Sheet or a Slides deck and opens its editor.
func (s *Server) postFileNew(w http.ResponseWriter, r *http.Request) {
	id := auth.From(r.Context())
	if err := r.ParseForm(); err != nil {
		s.fail(w, r, http.StatusBadRequest, "malformed form")
		return
	}
	title := strings.TrimSpace(r.FormValue("title"))
	space := r.FormValue("space")
	switch filesKind(r.FormValue("kind")) {
	case docs.KindSheet:
		s.postSheetCreate(w, r)
	case docs.KindDeck:
		s.postDeckCreate(w, r)
	default:
		p := docs.CreateParams{Kind: docs.KindDoc, Title: title}
		if space != "" {
			p.SpaceID = &space
		}
		d, err := s.docs.Create(r.Context(), id.OrgID, id.Subjects, p)
		if err != nil {
			s.log.ErrorContext(r.Context(), "create document", "error", err)
			s.filesList(w, r, "The document could not be made. Check that you may add to that folder.")
			return
		}
		s.notify(id.OrgID, "documents")
		http.Redirect(w, r, "/documents/"+d.ID, http.StatusSeeOther)
	}
}

// postFileImport brings in a file of any of the three kinds: its extension says which editor opens it.
func (s *Server) postFileImport(w http.ResponseWriter, r *http.Request) {
	if err := r.ParseMultipartForm(maxUploadForm); err != nil {
		s.filesList(w, r, "That file could not be read.")
		return
	}
	f, hdr, err := r.FormFile("file")
	if err != nil {
		s.filesList(w, r, "Choose a file first.")
		return
	}
	_ = f.Close()
	switch strings.ToLower(path.Ext(hdr.Filename)) {
	case ".pdf":
		// A PDF opens in the viewer. The old way, its text as an editable Document, is one box away.
		if r.FormValue("convert") == "1" {
			s.postImport(w, r)
		} else {
			s.postPDFImport(w, r)
		}
	case ".xlsx", ".xlsm", ".xls", ".ods", ".csv", ".tsv":
		s.postSheetImport(w, r)
	case ".pptx", ".odp":
		s.postDeckImport(w, r)
	default:
		s.postImport(w, r) // Word, OpenDocument text, RTF, EPUB, PDF, web page, Markdown, text
	}
}
