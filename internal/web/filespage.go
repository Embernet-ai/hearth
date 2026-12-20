package web

// Files: one list for every Document, Sheet and Slides deck, and one New / import launcher that makes or brings in
// whichever of the three is wanted and opens the right editor. The three kinds are still documents underneath, so folder access,
// history, archive and search are the ones every document has.

import (
	"context"
	"fmt"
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
	// Author is who made it (the document's owner); AuthorID filters by them. Folder is where it is filed, written out.
	Author   string
	AuthorID string
	FolderID string
	Folder   string
	Size     int64
	// SizeLabel is the size read by a person, "48 KB".
	SizeLabel string
	stamp     int64
}

// FolderRow is a folder (a department, or a folder inside one) offered as a row to open.
type FolderRow struct {
	ID    string
	Name  string
	Files int // files directly in it
	Sub   int // folders directly in it
}

// FileCrumb is one step of the path above the folder being viewed.
type FileCrumb struct {
	ID   string
	Name string
}

// FileAuthor is somebody who made files, for the Author filter.
type FileAuthor struct {
	ID    string
	Name  string
	Files int
}

// FilesPage is the data of the Files page.
type FilesPage struct {
	List    []FileRow
	Filter  string // "", doc, sheet, deck or pdf
	Spaces  []*plant.Space
	Error   string
	Folders []FolderRow
	Crumbs  []FileCrumb
	// Space is the folder being viewed ("" is the top, where the departments are). Inside shows everything below it too; All shows
	// every file in one list whatever folder it is in.
	Space   string
	Inside  bool
	All     bool
	Sort    string // name, author, kind, folder, size or updated
	Desc    bool
	Author  string
	Authors []FileAuthor
	// CanMove is true for somebody who may reshape the folders, who is offered Move on each row.
	CanMove bool
	// Here is the URL of this view, so a Move returns to it.
	Here string
}

func fileRow(d *docs.Document) FileRow {
	r := FileRow{ID: d.ID, Title: d.Title, Kind: d.Kind}
	switch d.Kind {
	case docs.KindSheet:
		r.KindLabel, r.Href = "Sheets", "/sheets/"+d.ID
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
		r.KindLabel, r.Href = "Documents", "/documents/"+d.ID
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

func humanSize(n int64) string {
	switch {
	case n <= 0:
		return ""
	case n < 1024:
		return fmt.Sprintf("%d B", n)
	case n < 1<<20:
		return fmt.Sprintf("%d KB", (n+512)/1024)
	case n < 1<<30:
		return fmt.Sprintf("%.1f MB", float64(n)/(1<<20))
	}
	return fmt.Sprintf("%.1f GB", float64(n)/(1<<30))
}

// fileSizes is what each file weighs: a PDF its attachment, anything else the text it holds.
func (s *Server) fileSizes(ctx context.Context, orgID string, ids []string) map[string]int64 {
	out := map[string]int64{}
	if s.searchDB == nil || len(ids) == 0 {
		return out
	}
	rows, err := s.searchDB.Query(ctx, `
		SELECT d.id::text,
		       CASE WHEN d.kind = 'pdf' THEN COALESCE((SELECT f.size_bytes FROM entity_links l JOIN files f ON f.id = l.to_id
		            WHERE l.from_type = 'document' AND l.from_id = d.id AND l.to_type = 'file' AND l.kind = 'attachment'
		            ORDER BY l.created_at LIMIT 1), 0)
		            ELSE octet_length(d.body) END
		  FROM documents d WHERE d.org_id = $1 AND d.id = ANY($2::uuid[])`, orgID, ids)
	if err != nil {
		s.log.WarnContext(ctx, "file sizes", "error", err)
		return out
	}
	defer rows.Close()
	for rows.Next() {
		var id string
		var n int64
		if rows.Scan(&id, &n) == nil {
			out[id] = n
		}
	}
	return out
}

func (s *Server) filesList(w http.ResponseWriter, r *http.Request, problem string) {
	id := auth.From(r.Context())
	q := r.URL.Query()
	want := filesKind(q.Get("kind"))
	space, inside, all := q.Get("space"), q.Get("inside") == "1", q.Get("all") == "1"
	sortKey, desc, author := q.Get("sort"), q.Get("dir") == "desc", q.Get("author")
	if sortKey == "" {
		sortKey, desc = "updated", q.Get("dir") != "asc"
	}

	var spaces []*plant.Space
	if s.plant != nil {
		spaces, _ = s.plant.SpaceTree(r.Context(), id.OrgID, id.Subjects)
	}
	byID := make(map[string]*plant.Space, len(spaces))
	for _, sp := range spaces {
		byID[sp.ID] = sp
	}
	names := map[string]string{}
	if s.auth != nil {
		if ps, err := s.auth.People(r.Context(), id.OrgID); err == nil {
			for _, p := range ps {
				names[p.PrincipalID] = p.DisplayName
			}
		}
	}
	// Is s under (or the same as) the folder being viewed?
	under := func(spaceID, root string) bool {
		for depth := 0; spaceID != "" && depth < 64; depth++ {
			if spaceID == root {
				return true
			}
			sp := byID[spaceID]
			if sp == nil || sp.ParentID == nil {
				return false
			}
			spaceID = *sp.ParentID
		}
		return false
	}

	var rows []FileRow
	var docIDs []string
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
			fr := fileRow(d)
			fr.stamp = d.UpdatedAt.UnixNano()
			fr.AuthorID, fr.Author = d.OwnerID, names[d.OwnerID]
			if d.SpaceID != nil {
				fr.FolderID = *d.SpaceID
				if sp := byID[*d.SpaceID]; sp != nil {
					fr.Folder = sp.Path
				}
			}
			if len(d.Body) > 0 && d.Kind != docs.KindPDF {
				fr.Size = int64(len(d.Body))
			}
			rows = append(rows, fr)
			docIDs = append(docIDs, d.ID)
		}
	}
	for i, n := range s.fileSizes(r.Context(), id.OrgID, docIDs) {
		for j := range rows {
			if rows[j].ID == i {
				rows[j].Size = n
			}
		}
	}

	// Who made files, over everything the reader can see, before the author filter narrows it.
	count := map[string]int{}
	for _, fr := range rows {
		count[fr.AuthorID]++
	}
	var authors []FileAuthor
	for aid, n := range count {
		nm := names[aid]
		if nm == "" {
			nm = "Unknown"
		}
		authors = append(authors, FileAuthor{ID: aid, Name: nm, Files: n})
	}
	sort.Slice(authors, func(i, j int) bool { return strings.ToLower(authors[i].Name) < strings.ToLower(authors[j].Name) })

	// Folders and the files that are in this level.
	var folders []FolderRow
	if !all {
		files := map[string]int{}
		sub := map[string]int{}
		for _, fr := range rows {
			if fr.FolderID != "" {
				files[fr.FolderID]++
			}
		}
		for _, sp := range spaces {
			if sp.Kind == "project" {
				continue
			}
			parent := ""
			if sp.ParentID != nil && byID[*sp.ParentID] != nil {
				parent = *sp.ParentID
			}
			if parent != "" {
				sub[parent]++
			}
			if parent == space {
				folders = append(folders, FolderRow{ID: sp.ID, Name: sp.Name, Files: files[sp.ID]})
			}
		}
		for i := range folders {
			folders[i].Sub = sub[folders[i].ID]
		}
	}
	var crumbs []FileCrumb
	for sp, depth := byID[space], 0; sp != nil && depth < 64; depth++ {
		crumbs = append([]FileCrumb{{ID: sp.ID, Name: sp.Name}}, crumbs...)
		if sp.ParentID == nil {
			break
		}
		sp = byID[*sp.ParentID]
	}

	var shown []FileRow
	for _, fr := range rows {
		switch {
		case all:
		case inside && space != "":
			if !under(fr.FolderID, space) {
				continue
			}
		case fr.FolderID != space:
			continue
		}
		if author != "" && fr.AuthorID != author {
			continue
		}
		fr.SizeLabel = humanSize(fr.Size)
		shown = append(shown, fr)
	}
	less := func(a, b FileRow) bool {
		lc := strings.ToLower
		switch sortKey {
		case "name":
			return lc(a.Title) < lc(b.Title)
		case "author":
			return lc(a.Author) < lc(b.Author)
		case "kind":
			return a.KindLabel < b.KindLabel
		case "folder":
			return lc(a.Folder) < lc(b.Folder)
		case "size":
			return a.Size < b.Size
		}
		return a.stamp < b.stamp
	}
	sort.SliceStable(shown, func(i, j int) bool {
		if desc {
			return less(shown[j], shown[i])
		}
		return less(shown[i], shown[j])
	})

	canMove := false
	if s.plant != nil {
		canMove, _ = s.plant.MayManageAnySpace(r.Context(), id.OrgID, id.Subjects)
	}
	s.render(w, r, "files", page{Title: "Files", Files: &FilesPage{List: shown, Filter: want, Spaces: spaces, Error: problem,
		Folders: folders, Crumbs: crumbs, Space: space, Inside: inside, All: all, Sort: sortKey, Desc: desc, Author: author,
		Authors: authors, CanMove: canMove, Here: r.URL.RequestURI()}})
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
