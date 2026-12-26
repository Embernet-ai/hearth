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
	"strconv"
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
	// Raw is the file's own bytes, for a file that opens in an editor and so has another Href.
	Raw       string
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
	// A stored file seen through the thing it is attached to (a task, a work order, a page, a report) has Attached set: Title is its
	// name, ParentTitle and ParentHref say what it hangs on, Thumb is a small picture for an image, and Preview says how it opens
	// (pdf in the viewer, image or video in the browser, or nothing, a download).
	Attached    bool
	ParentTitle string
	ParentHref  string
	Thumb       string
	Preview     string
}

// unfiledFolder is the id of the folder that holds files with no parent. Only administrators are offered it.
const unfiledFolder = "unfiled"

// filesPerPage is how many rows one page of the list carries.
const filesPerPage = 200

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
	// Query narrows the list to names (and what a file is attached to) holding these words. Total is how many rows match before
	// the list is cut into pages, Page is the one shown and Pages how many there are.
	Query string
	Total int
	Page  int
	Pages int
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
		if docOpensInEditor(d.Kind, false) {
			r.Href = "/write/" + d.ID
		}
		if r.Title == "" {
			r.Title = "Untitled document"
		}
	}
	r.UpdatedAt = d.UpdatedAt.UTC().Format("2006-01-02T15:04:05Z")
	return r
}

// fileTypes are the Type filters that pick stored files rather than documents.
var fileTypes = map[string]bool{"image": true, "video": true, "page": true, "standin": true, "other": true}

// fileType says what a stored file is: image, video, pdf, page (a web page somebody attached), standin (a web page stored where a
// file should be, see docs.AttachedFile) or other, with the label a person reads.
func fileType(a docs.AttachedFile) (key, label string) {
	ct := strings.ToLower(a.ContentType)
	switch {
	case a.StandIn:
		return "standin", "Web page (not the file)"
	case strings.HasPrefix(ct, "image/"):
		return "image", "Image"
	case strings.HasPrefix(ct, "video/"):
		return "video", "Video"
	case ct == "application/pdf":
		return "pdf", "PDF"
	case strings.HasPrefix(ct, "text/html"):
		return "page", "Web page"
	}
	switch strings.ToLower(path.Ext(a.Filename)) {
	case ".docx", ".doc", ".odt", ".rtf":
		return "other", "Word"
	case ".xlsx", ".xls", ".csv", ".ods":
		return "other", "Excel"
	case ".pptx", ".ppt", ".odp":
		return "other", "PowerPoint"
	}
	return "other", "File"
}

// attachedRow turns a stored file into a row of the list.
func attachedRow(a docs.AttachedFile, unfiled bool) FileRow {
	key, label := fileType(a)
	r := FileRow{ID: a.FileID, Title: a.Filename, Kind: key, KindLabel: label, Attached: true, Size: a.Size,
		AuthorID: a.UploadedBy, UpdatedAt: a.CreatedAt.UTC().Format("2006-01-02T15:04:05Z"), stamp: a.CreatedAt.UnixNano()}
	if r.Title == "" {
		r.Title = "Untitled file"
	}
	raw := "/files/raw/" + a.FileID
	if !unfiled {
		raw = "/documents/" + a.ParentID + "/files/" + a.FileID
		r.ParentTitle, r.ParentHref = a.ParentTitle, "/documents/"+a.ParentID
		if r.ParentTitle == "" {
			r.ParentTitle = "Untitled"
		}
	}
	r.Href = raw
	// A Word, Excel or PowerPoint file opens in its editor and is saved back to the same file.
	if officeKind(a.Filename) != "" && !a.StandIn {
		r.Raw = raw
		if unfiled {
			r.Href = "/files/edit/" + a.FileID
		} else {
			r.Href = "/documents/" + a.ParentID + "/files/" + a.FileID + "/edit"
		}
	}
	switch key {
	case "pdf":
		r.Preview = "pdf"
		if !unfiled {
			r.Href = "/pdf/" + a.ParentID + "?file=" + a.FileID
		}
	case "image":
		r.Preview, r.Href, r.Thumb = "image", raw+"?inline=1", raw+"?inline=1"
	case "video":
		r.Preview, r.Href = "video", raw+"?inline=1"
	}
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
	wantType := ""
	if fileTypes[q.Get("kind")] {
		wantType = q.Get("kind")
	}
	text := strings.ToLower(strings.TrimSpace(q.Get("q")))
	pageNo := 1
	if n, err := strconv.Atoi(q.Get("page")); err == nil && n > 1 {
		pageNo = n
	}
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
		if (want != "" && want != k) || wantType != "" {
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
	sizes := s.fileSizes(r.Context(), id.OrgID, docIDs)
	for j := range rows {
		if n, ok := sizes[rows[j].ID]; ok {
			rows[j].Size = n
		}
	}

	// Every stored file, seen through what it is attached to. The list is the parent's own access list, so a file is shown to exactly
	// the people who can open its task, and in the folder its task is filed in. Files with no parent are the administrators' Unfiled
	// folder. Nothing is moved or copied: this is a view over what is already stored.
	admin := false
	if s.auth != nil {
		admin, _ = s.auth.IsAdmin(r.Context(), id.OrgID, id.PrincipalID)
	}
	if want == "" || want == docs.KindPDF {
		atts, err := s.docs.AttachedFiles(r.Context(), id.OrgID, id.Subjects)
		if err != nil {
			s.log.ErrorContext(r.Context(), "list attached files", "error", err)
			s.fail(w, r, http.StatusInternalServerError, "could not load the files")
			return
		}
		var loose []docs.AttachedFile
		if admin {
			if loose, err = s.docs.UnfiledFiles(r.Context(), id.OrgID); err != nil {
				s.log.ErrorContext(r.Context(), "list unfiled files", "error", err)
				s.fail(w, r, http.StatusInternalServerError, "could not load the files")
				return
			}
		}
		add := func(a docs.AttachedFile, unfiled bool) {
			fr := attachedRow(a, unfiled)
			switch {
			case wantType == "" && want == "" && fr.Kind == "standin":
				return // the default view leaves out the stand-in pages
			case want == docs.KindPDF && fr.Kind != "pdf":
				return
			case wantType != "" && fr.Kind != wantType:
				return
			}
			fr.Author = names[fr.AuthorID]
			if unfiled {
				fr.FolderID, fr.Folder = unfiledFolder, "Unfiled"
			} else if a.SpaceID != nil && byID[*a.SpaceID] != nil {
				fr.FolderID, fr.Folder = *a.SpaceID, byID[*a.SpaceID].Path
			}
			rows = append(rows, fr)
		}
		for _, a := range atts {
			add(a, false)
		}
		for _, a := range loose {
			add(a, true)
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
		if admin && space == "" && files[unfiledFolder] > 0 {
			folders = append(folders, FolderRow{ID: unfiledFolder, Name: "Unfiled", Files: files[unfiledFolder]})
		}
	}
	var crumbs []FileCrumb
	if space == unfiledFolder {
		crumbs = []FileCrumb{{ID: unfiledFolder, Name: "Unfiled"}}
	}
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
		if text != "" && !strings.Contains(strings.ToLower(fr.Title+" "+fr.ParentTitle+" "+fr.Folder+" "+fr.Author), text) {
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

	total := len(shown)
	pages := (total + filesPerPage - 1) / filesPerPage
	if pages < 1 {
		pages = 1
	}
	if pageNo > pages {
		pageNo = pages
	}
	shown = shown[(pageNo-1)*filesPerPage : min(total, pageNo*filesPerPage)]

	canMove := false
	if s.plant != nil {
		canMove, _ = s.plant.MayManageAnySpace(r.Context(), id.OrgID, id.Subjects)
	}
	s.render(w, r, "files", page{Title: "Files", Files: &FilesPage{List: shown, Filter: want, Spaces: spaces, Error: problem,
		Folders: folders, Crumbs: crumbs, Space: space, Inside: inside, All: all, Sort: sortKey, Desc: desc, Author: author,
		Authors: authors, Query: q.Get("q"), Total: total, Page: pageNo, Pages: pages, CanMove: canMove, Here: r.URL.RequestURI()}})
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
	if r.FormValue("kind") == "sealed" {
		s.postSealedNew(w, r) // an encrypted document: its name is chosen inside it, in the browser
		return
	}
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
		http.Redirect(w, r, "/write/"+d.ID, http.StatusSeeOther) // a new Document opens in its editor, as a new Sheet and a new deck do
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
