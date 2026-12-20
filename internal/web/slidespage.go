package web

// Slides: Hearth's own presentation maker. A deck is a document of kind deck, so folder access, history, archive and search are the
// ones every document has; the stage is drawn by slidesui.js and edited together through internal/collab.

import (
	"encoding/json"
	"io"
	"net/http"
	"path"
	"strings"

	"github.com/Embernet-ai/hearth/internal/auth"
	"github.com/Embernet-ai/hearth/internal/core"
	"github.com/Embernet-ai/hearth/internal/docs"
	"github.com/Embernet-ai/hearth/internal/plant"
	"github.com/Embernet-ai/hearth/internal/slides"
)

// DecksPage is the data of the slides pages.
type DecksPage struct {
	List    []*docs.Document
	Doc     *docs.Document
	CanEdit bool
	Spaces  []*plant.Space
	Error   string
	// Notes are what an imported PowerPoint file had that Hearth could not bring in.
	Notes []string
}

const maxDeckFile = 40 << 20

func (s *Server) decksList(w http.ResponseWriter, r *http.Request, problem string) {
	s.filesList(w, r, problem)
}

func (s *Server) getDecks(w http.ResponseWriter, r *http.Request) { filesRedirect("deck")(w, r) }

func (s *Server) postDeckCreate(w http.ResponseWriter, r *http.Request) {
	id := auth.From(r.Context())
	if strings.HasPrefix(r.Header.Get("Content-Type"), "multipart/form-data") {
		s.postDeckImport(w, r)
		return
	}
	title := strings.TrimSpace(r.FormValue("title"))
	if title == "" {
		title = "Untitled presentation"
	}
	s.makeDeck(w, r, id, title, r.FormValue("space"), slides.New(title))
}

func (s *Server) makeDeck(w http.ResponseWriter, r *http.Request, id *auth.Identity, title, space string, d *slides.Deck) {
	p := docs.CreateParams{Kind: docs.KindDeck, Title: title, Body: d.String(), BodyFormat: docs.FormatPlain}
	if space != "" {
		p.SpaceID = &space
	}
	doc, err := s.docs.Create(r.Context(), id.OrgID, id.Subjects, p)
	if err != nil {
		s.log.ErrorContext(r.Context(), "create deck", "error", err)
		s.decksList(w, r, "The presentation could not be made. Check that you may add to that folder.")
		return
	}
	s.notify(id.OrgID, "documents")
	http.Redirect(w, r, "/slides/"+doc.ID, http.StatusSeeOther)
}

func (s *Server) postDeckImport(w http.ResponseWriter, r *http.Request) {
	id := auth.From(r.Context())
	if err := r.ParseMultipartForm(maxDeckFile); err != nil {
		s.decksList(w, r, "That file could not be read.")
		return
	}
	f, hdr, err := r.FormFile("file")
	if err != nil {
		s.decksList(w, r, "Choose a PowerPoint file first.")
		return
	}
	defer f.Close()
	ext := strings.ToLower(path.Ext(hdr.Filename))
	if ext != ".pptx" && ext != ".odp" {
		s.decksList(w, r, "Hearth reads .pptx and .odp files.")
		return
	}
	data, err := io.ReadAll(io.LimitReader(f, maxDeckFile))
	if err != nil {
		s.decksList(w, r, "That file could not be read.")
		return
	}
	var d *slides.Deck
	if ext == ".odp" {
		d, _, err = slides.FromODP(data)
	} else {
		d, _, err = slides.FromPPTX(data)
	}
	if err != nil {
		s.decksList(w, r, "That file could not be read as a presentation.")
		return
	}
	title := strings.TrimSpace(r.FormValue("title"))
	if title == "" {
		title = strings.TrimSuffix(hdr.Filename, ext)
	}
	s.makeDeck(w, r, id, title, r.FormValue("space"), d)
}

func (s *Server) openDeck(w http.ResponseWriter, r *http.Request) (*docs.Document, bool, bool) {
	id := auth.From(r.Context())
	d, err := s.docs.Get(r.Context(), id.OrgID, id.Subjects, r.PathValue("id"))
	if err != nil || d.Kind != docs.KindDeck {
		s.fail(w, r, http.StatusNotFound, "no such presentation")
		return nil, false, false
	}
	can := s.az.Require(r.Context(), id.Subjects, core.Ref{Type: core.EntityDocument, ID: d.ID}, core.AccessEdit) == nil
	return d, can, true
}

func (s *Server) getDeck(w http.ResponseWriter, r *http.Request) {
	d, can, ok := s.openDeck(w, r)
	if !ok {
		return
	}
	d.Body = ""
	s.render(w, r, "slide", page{Title: d.Title, SpaceID: spaceOf(d), Decks: &DecksPage{Doc: d, CanEdit: can}})
}

func (s *Server) getDeckExport(w http.ResponseWriter, r *http.Request) {
	d, _, ok := s.openDeck(w, r)
	if !ok {
		return
	}
	ext := r.PathValue("ext")
	if ext != "pptx" && ext != "odp" && ext != "pdf" {
		s.fail(w, r, http.StatusNotFound, "no such format")
		return
	}
	deck, err := slides.Parse(d.Body)
	if err == nil {
		var data []byte
		mime := "application/vnd.openxmlformats-officedocument.presentationml.presentation"
		if ext == "pdf" {
			mime = "application/pdf"
			data, err = deck.PDF(d.Title)
		} else if ext == "odp" {
			mime = "application/vnd.oasis.opendocument.presentation"
			data, err = deck.ODP()
		} else {
			data, err = deck.PPTX()
		}
		if err == nil {
			name := strings.NewReplacer(`"`, "", "/", "-", "\\", "-", "\r", "", "\n", "").Replace(strings.TrimSpace(d.Title))
			if name == "" {
				name = "presentation"
			}
			w.Header().Set("Content-Type", mime)
			w.Header().Set("Content-Disposition", `attachment; filename="`+name+`.`+ext+`"`)
			w.Header().Set("Cache-Control", "no-store")
			_, _ = w.Write(data)
			return
		}
	}
	s.log.ErrorContext(r.Context(), "export deck", "error", err)
	s.fail(w, r, http.StatusInternalServerError, "could not write the file")
}

// getDeckImageFiles lists the pictures in Hearth files the caller can open, for Insert > Picture > From Hearth files.
func (s *Server) getDeckImageFiles(w http.ResponseWriter, r *http.Request) {
	if _, _, ok := s.openDeck(w, r); !ok {
		return
	}
	id := auth.From(r.Context())
	list, err := s.docs.ImageFiles(r.Context(), id.OrgID, id.Subjects, 200)
	if err != nil {
		s.log.ErrorContext(r.Context(), "list image files", "error", err)
		s.fail(w, r, http.StatusInternalServerError, "could not list the pictures")
		return
	}
	type row struct {
		Doc   string `json:"doc"`
		Title string `json:"title"`
		File  string `json:"file"`
		Name  string `json:"name"`
		Size  int64  `json:"size"`
	}
	out := make([]row, 0, len(list))
	for _, f := range list {
		out = append(out, row{f.DocID, f.DocTitle, f.FileID, f.Filename, f.Size})
	}
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	_ = json.NewEncoder(w).Encode(map[string]any{"files": out})
}

func (s *Server) postDeckTitle(w http.ResponseWriter, r *http.Request) {
	d, can, ok := s.openDeck(w, r)
	if !ok {
		return
	}
	if !can {
		s.fail(w, r, http.StatusForbidden, "you can read this presentation but not change it")
		return
	}
	id := auth.From(r.Context())
	title := strings.TrimSpace(r.FormValue("title"))
	if title == "" {
		s.fail(w, r, http.StatusBadRequest, "a presentation needs a name")
		return
	}
	if _, err := s.docs.Update(r.Context(), id.OrgID, id.Subjects, d.ID, docs.UpdateParams{Title: &title}); err != nil {
		s.fail(w, r, http.StatusInternalServerError, "could not rename it")
		return
	}
	http.Redirect(w, r, "/slides/"+d.ID, http.StatusSeeOther)
}
