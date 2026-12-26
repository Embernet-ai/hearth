package web

// The assistant inside Documents: Tools, Translate document; Help me write and Refine on a selection; Generate an image; Listen
// to a summary; and a drafted reply in a comment thread. Every call goes to the model the customer connected to Hearth's assistant
// (internal/assistant) and nowhere else. With no model connected each answers plainly that there is none, and the rest of
// Documents carries on.

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strings"
	"time"

	"github.com/Embernet-ai/hearth/internal/assistant"
	"github.com/Embernet-ai/hearth/internal/auth"
	"github.com/Embernet-ai/hearth/internal/docassist"
	"github.com/Embernet-ai/hearth/internal/docexport"
	"github.com/Embernet-ai/hearth/internal/docmake"
	"github.com/Embernet-ai/hearth/internal/docs"
)

const noModelText = "No assistant model is connected to Hearth. An admin connects one under Settings, Assistant, or installs Hearth with Private AI."

// docAssistOff says why the assistant cannot answer, as the editor shows it.
func (s *Server) docAssistOff() string {
	if s.ai == nil || !s.ai.Enabled() {
		return noModelText
	}
	return ""
}

// assistFail turns a model error into an answer the editor can show: no model, no picture model, or the model's own trouble.
func (s *Server) assistFail(w http.ResponseWriter, r *http.Request, err error) {
	switch {
	case errors.Is(err, assistant.ErrOff):
		s.writeJSON(w, http.StatusServiceUnavailable, map[string]any{"error": noModelText, "off": true})
	case errors.Is(err, assistant.ErrNoSpeechModel):
		s.writeJSON(w, http.StatusServiceUnavailable, map[string]any{"error": "No speech model is connected, so the document is read with the voices on this device.", "off": true})
	case errors.Is(err, assistant.ErrNoImageModel):
		s.writeJSON(w, http.StatusServiceUnavailable, map[string]any{"error": "No picture model is connected. An admin names one for the assistant's model server (the chart's assistant.imageModel).", "off": true})
	case errors.Is(err, context.DeadlineExceeded):
		s.writeJSON(w, http.StatusGatewayTimeout, map[string]any{"error": "The model took too long to answer. Try again, or try a shorter piece of text."})
	default:
		s.log.WarnContext(r.Context(), "document assistant", "error", err)
		s.writeJSON(w, http.StatusBadGateway, map[string]any{"error": "The model could not answer: " + err.Error()})
	}
}

func (s *Server) docComplete(r *http.Request, id *auth.Identity) docassist.Complete {
	return func(ctx context.Context, purpose, system, user string) (string, error) {
		return s.ai.Complete(ctx, id.OrgID, id.PrincipalID, purpose, system, user)
	}
}

func (s *Server) assistContext(r *http.Request) (context.Context, context.CancelFunc) {
	return context.WithTimeout(r.Context(), 8*time.Minute)
}

// getDocAssist tells the editor whether a model is connected, what it can draw, and the languages Translate offers.
func (s *Server) getDocAssist(w http.ResponseWriter, r *http.Request) {
	id := auth.From(r.Context())
	if _, _, ok := s.canEditDoc(r, id, r.PathValue("id")); !ok {
		s.writeJSON(w, http.StatusNotFound, map[string]string{"error": "no such document"})
		return
	}
	off := s.docAssistOff()
	s.writeJSON(w, http.StatusOK, map[string]any{"on": off == "", "message": off, "images": off == "" && s.ai.ImageEnabled(), "speech": off == "" && s.ai.SpeechEnabled(), "transcribe": off == "" && s.ai.TranscribeEnabled(), "narrators": assistant.Narrators, "languages": docassist.Languages})
}

// postDocTranslate makes a translated copy of the document and answers with where it is. The original is never touched.
func (s *Server) postDocTranslate(w http.ResponseWriter, r *http.Request) {
	id := auth.From(r.Context())
	d, _, ok := s.canEditDoc(r, id, r.PathValue("id"))
	if !ok {
		s.writeJSON(w, http.StatusNotFound, map[string]string{"error": "no such document"})
		return
	}
	if s.refuseViewerDownload(w, r, id, d) {
		return
	}
	var b struct{ Title, Language string }
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 8<<10)).Decode(&b); err != nil {
		s.writeJSON(w, http.StatusBadRequest, map[string]string{"error": "malformed request"})
		return
	}
	lang, known := docassist.LanguageName(b.Language)
	if !known {
		s.writeJSON(w, http.StatusBadRequest, map[string]string{"error": "pick a language from the list"})
		return
	}
	if off := s.docAssistOff(); off != "" {
		s.writeJSON(w, http.StatusServiceUnavailable, map[string]any{"error": off, "off": true})
		return
	}
	if d.BodyFormat != docs.BodyRich {
		s.writeJSON(w, http.StatusConflict, map[string]string{"error": "open the document in the editor once before translating it"})
		return
	}
	doc, err := docexport.Parse(d.Body)
	if err != nil {
		s.writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "this document could not be read"})
		return
	}
	ctx, stop := s.assistContext(r)
	defer stop()
	title, err := docassist.Translate(ctx, s.docComplete(r, id), doc, d.Title, lang)
	if err != nil {
		s.assistFail(w, r, err)
		return
	}
	if t := strings.TrimSpace(b.Title); t != "" {
		title = t
	}
	if title == "" {
		title = "Translation of " + d.Title
	}
	nd, err := s.docs.CreateRich(r.Context(), id.OrgID, id.Subjects, title)
	if err != nil {
		s.log.ErrorContext(r.Context(), "translate create", "error", err)
		s.writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "the translated copy could not be made"})
		return
	}
	out, _ := json.Marshal(doc)
	if err := s.docs.SetRichBody(r.Context(), id.OrgID, id.Subjects, nd.ID, string(out)); err != nil {
		s.log.ErrorContext(r.Context(), "translate body", "error", err)
		s.writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "the translated copy could not be saved"})
		return
	}
	s.notify(id.OrgID, "documents")
	s.writeJSON(w, http.StatusOK, map[string]string{"id": nd.ID, "url": "/write/" + nd.ID, "title": title, "language": lang})
}

// postDocAssist writes, rewrites or summarizes text for the person, who decides whether it goes into the document.
func (s *Server) postDocAssist(w http.ResponseWriter, r *http.Request) {
	id := auth.From(r.Context())
	_, can, ok := s.canEditDoc(r, id, r.PathValue("id"))
	if !ok {
		s.writeJSON(w, http.StatusNotFound, map[string]string{"error": "no such document"})
		return
	}
	var b struct {
		Action, Prompt, Text, Context, Style, Persona string
		StyleDoc                                      string   `json:"styleDoc"`
		SourceDocs                                    []string `json:"sourceDocs"`
		MailUIDs                                      []uint32 `json:"mailUIDs"`
		Web                                           []string `json:"web"`
		Search                                        bool     `json:"search"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 256<<10)).Decode(&b); err != nil {
		s.writeJSON(w, http.StatusBadRequest, map[string]string{"error": "malformed request"})
		return
	}
	// a reader may have a document summarized; only someone who can edit has it written or changed
	if !can && b.Action != "summarize" {
		s.writeJSON(w, http.StatusForbidden, map[string]string{"error": "only someone who can edit the document has the assistant write in it"})
		return
	}
	if off := s.docAssistOff(); off != "" {
		s.writeJSON(w, http.StatusServiceUnavailable, map[string]any{"error": off, "off": true})
		return
	}
	// a document chosen as the style or as a source is read as the person asking, so what they cannot open is never sent to the model
	style := b.Style
	if b.StyleDoc != "" {
		if _, t, ok := s.docWords(r, id, b.StyleDoc); ok {
			style = t
		}
	}
	var sources []docassist.Source
	for _, sid := range b.SourceDocs {
		if len(sources) >= 5 {
			break
		}
		if title, t, ok := s.docWords(r, id, sid); ok {
			sources = append(sources, docassist.Source{Title: title, Text: t})
		}
	}
	sources = append(sources, s.extraSources(r, id, b.MailUIDs, b.Web, b.Search, b.Prompt)...)
	ctx, stop := s.assistContext(r)
	defer stop()
	text, err := docassist.Assist(ctx, s.docComplete(r, id), docassist.Request{Action: b.Action, Prompt: b.Prompt, Text: b.Text, Context: b.Context, Style: style, Persona: b.Persona, Sources: sources})
	if err != nil {
		var ask docassist.AskError
		if errors.As(err, &ask) {
			s.writeJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
			return
		}
		s.assistFail(w, r, err)
		return
	}
	s.writeJSON(w, http.StatusOK, map[string]string{"text": text})
}

// postDocAssistImage draws one picture from words and returns it for the editor to store in the document's files.
func (s *Server) postDocAssistImage(w http.ResponseWriter, r *http.Request) {
	id := auth.From(r.Context())
	_, can, ok := s.canEditDoc(r, id, r.PathValue("id"))
	if !ok || !can {
		s.writeJSON(w, http.StatusNotFound, map[string]string{"error": "no such document"})
		return
	}
	var b struct{ Prompt string }
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 16<<10)).Decode(&b); err != nil || strings.TrimSpace(b.Prompt) == "" {
		s.writeJSON(w, http.StatusBadRequest, map[string]string{"error": "describe the picture you want"})
		return
	}
	if off := s.docAssistOff(); off != "" {
		s.writeJSON(w, http.StatusServiceUnavailable, map[string]any{"error": off, "off": true})
		return
	}
	ctx, stop := s.assistContext(r)
	defer stop()
	img, ct, err := s.ai.Draw(ctx, id.OrgID, id.PrincipalID, strings.TrimSpace(b.Prompt))
	if err != nil {
		s.assistFail(w, r, err)
		return
	}
	s.writeJSON(w, http.StatusOK, map[string]string{"type": ct, "data": base64.StdEncoding.EncodeToString(img)})
}

// postDocAssistSpeech reads a piece of the document aloud in a named narrator's voice and returns the audio. Anyone who can open the
// document may have it read to them, so a reader can press play on a narration block.
func (s *Server) postDocAssistSpeech(w http.ResponseWriter, r *http.Request) {
	id := auth.From(r.Context())
	if _, _, ok := s.canEditDoc(r, id, r.PathValue("id")); !ok {
		s.writeJSON(w, http.StatusNotFound, map[string]string{"error": "no such document"})
		return
	}
	var b struct{ Text, Narrator string }
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 32<<10)).Decode(&b); err != nil || strings.TrimSpace(b.Text) == "" {
		s.writeJSON(w, http.StatusBadRequest, map[string]string{"error": "there is nothing to read"})
		return
	}
	if len([]rune(b.Text)) > assistant.MaxSpeechChars {
		s.writeJSON(w, http.StatusRequestEntityTooLarge, map[string]string{"error": "read a few sentences at a time"})
		return
	}
	if off := s.docAssistOff(); off != "" {
		s.writeJSON(w, http.StatusServiceUnavailable, map[string]any{"error": off, "off": true})
		return
	}
	ctx, stop := s.assistContext(r)
	defer stop()
	audio, ct, err := s.ai.Speak(ctx, id.OrgID, id.PrincipalID, b.Text, b.Narrator)
	if err != nil {
		s.assistFail(w, r, err)
		return
	}
	w.Header().Set("Content-Type", ct)
	w.Header().Set("Cache-Control", "private, no-store")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	_, _ = w.Write(audio)
}

// postDocAssistTranscribe turns a few seconds of the editor's own microphone audio into words with the company's model, for Tools, Voice typing.
// The words go back to the page and nothing is kept.
func (s *Server) postDocAssistTranscribe(w http.ResponseWriter, r *http.Request) {
	id := auth.From(r.Context())
	if _, can, ok := s.canEditDoc(r, id, r.PathValue("id")); !ok || !can {
		s.writeJSON(w, http.StatusNotFound, map[string]string{"error": "no such document"})
		return
	}
	if off := s.docAssistOff(); off != "" || !s.ai.TranscribeEnabled() {
		if off == "" {
			off = "No speech-to-text model is connected to Hearth. An admin names one under Settings, Assistant."
		}
		s.writeJSON(w, http.StatusServiceUnavailable, map[string]any{"error": off, "off": true})
		return
	}
	audio, err := io.ReadAll(http.MaxBytesReader(w, r.Body, assistant.MaxTranscribeBytes))
	if err != nil || len(audio) == 0 {
		s.writeJSON(w, http.StatusBadRequest, map[string]string{"error": "there was no audio"})
		return
	}
	ctx, stop := s.assistContext(r)
	defer stop()
	name := "audio.webm"
	if bytes.HasPrefix(audio, []byte("RIFF")) { // the editor sends 16 kHz WAV, which a whisper.cpp server reads without help
		name = "audio.wav"
	}
	text, err := s.ai.Transcribe(ctx, id.OrgID, id.PrincipalID, audio, name)
	if err != nil {
		s.assistFail(w, r, err)
		return
	}
	s.writeJSON(w, http.StatusOK, map[string]string{"text": text})
}

// postDocAssistReply drafts a reply to a comment thread. Anyone who can open the document may ask for one; the person sends it.
func (s *Server) postDocAssistReply(w http.ResponseWriter, r *http.Request) {
	id := auth.From(r.Context())
	if _, _, ok := s.canEditDoc(r, id, r.PathValue("id")); !ok {
		s.writeJSON(w, http.StatusNotFound, map[string]string{"error": "no such document"})
		return
	}
	var b struct {
		Quote       string
		Thread      []docassist.Message
		Instruction string
		Context     string
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 256<<10)).Decode(&b); err != nil {
		s.writeJSON(w, http.StatusBadRequest, map[string]string{"error": "malformed request"})
		return
	}
	if off := s.docAssistOff(); off != "" {
		s.writeJSON(w, http.StatusServiceUnavailable, map[string]any{"error": off, "off": true})
		return
	}
	ctx, stop := s.assistContext(r)
	defer stop()
	text, err := docassist.Reply(ctx, s.docComplete(r, id), id.DisplayName, b.Quote, b.Thread, b.Instruction, b.Context)
	if err != nil {
		var ask docassist.AskError
		if errors.As(err, &ask) {
			s.writeJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
			return
		}
		s.assistFail(w, r, err)
		return
	}
	s.writeJSON(w, http.StatusOK, map[string]string{"text": text})
}

// docWords reads the words of a document the person can open: its title and its text. A document they cannot open is not found.
func (s *Server) docWords(r *http.Request, id *auth.Identity, docID string) (string, string, bool) {
	d, err := s.docs.Get(r.Context(), id.OrgID, id.Subjects, docID)
	if err != nil || d.Kind != docs.KindDoc {
		return "", "", false
	}
	if d.BodyFormat == docs.BodyRich {
		n, err := docexport.Parse(d.Body)
		if err != nil {
			return "", "", false
		}
		return d.Title, docexport.Text(n), true
	}
	return d.Title, d.Body, true
}

// getDocAssistSources lists the documents the person can open, for choosing a writing style or sources for the assistant.
func (s *Server) getDocAssistSources(w http.ResponseWriter, r *http.Request) {
	id := auth.From(r.Context())
	if _, _, ok := s.canEditDoc(r, id, r.PathValue("id")); !ok {
		s.writeJSON(w, http.StatusNotFound, map[string]string{"error": "no such document"})
		return
	}
	list, err := s.docs.List(r.Context(), id.OrgID, id.Subjects, docs.ListParams{Kind: docs.KindDoc, Limit: 200})
	if err != nil {
		s.writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "the documents could not be listed"})
		return
	}
	type item struct {
		ID    string `json:"id"`
		Title string `json:"title"`
	}
	out := []item{}
	for _, d := range list {
		if d.ID != r.PathValue("id") {
			out = append(out, item{d.ID, d.Title})
		}
	}
	s.writeJSON(w, http.StatusOK, map[string]any{"documents": out})
}

// postDocMake makes a Sheet or a Slides presentation from the person's prompt, with the model the customer connected, and files it as them.
// It answers with where the new file is, so the editor can offer a link to it. The document the person is writing in is not touched.
func (s *Server) postDocMake(w http.ResponseWriter, r *http.Request) {
	id := auth.From(r.Context())
	if _, _, ok := s.canEditDoc(r, id, r.PathValue("id")); !ok {
		s.writeJSON(w, http.StatusNotFound, map[string]string{"error": "no such document"})
		return
	}
	var b struct{ Kind, Prompt string }
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 16<<10)).Decode(&b); err != nil {
		s.writeJSON(w, http.StatusBadRequest, map[string]string{"error": "malformed request"})
		return
	}
	if off := s.docAssistOff(); off != "" {
		s.writeJSON(w, http.StatusServiceUnavailable, map[string]any{"error": off, "off": true})
		return
	}
	ctx, cancel := s.assistContext(r)
	defer cancel()
	var (
		title string
		cp    docs.CreateParams
		path  string
	)
	switch b.Kind {
	case "sheet":
		t, g, err := docmake.MakeSheet(ctx, docmake.Complete(s.docComplete(r, id)), b.Prompt)
		if err != nil {
			s.makeFail(w, r, err)
			return
		}
		title, path = t, "/sheets/"
		cp = docs.CreateParams{Kind: docs.KindSheet, Title: t, Body: g.String(), BodyFormat: docs.FormatPlain}
	case "deck":
		t, d, err := docmake.MakeDeck(ctx, docmake.Complete(s.docComplete(r, id)), b.Prompt)
		if err != nil {
			s.makeFail(w, r, err)
			return
		}
		title, path = t, "/slides/"
		cp = docs.CreateParams{Kind: docs.KindDeck, Title: t, Body: d.String(), BodyFormat: docs.FormatPlain}
	default:
		s.writeJSON(w, http.StatusBadRequest, map[string]string{"error": "make a sheet or a deck"})
		return
	}
	made, err := s.docs.Create(r.Context(), id.OrgID, id.Subjects, cp)
	if err != nil {
		s.log.ErrorContext(r.Context(), "make file from prompt", "error", err)
		s.writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "the file could not be made"})
		return
	}
	s.notify(id.OrgID, "documents")
	s.writeJSON(w, http.StatusOK, map[string]string{"id": made.ID, "title": title, "url": path + made.ID, "kind": b.Kind})
}

func (s *Server) makeFail(w http.ResponseWriter, r *http.Request, err error) {
	var ask docmake.AskError
	if errors.As(err, &ask) {
		s.writeJSON(w, http.StatusBadRequest, map[string]string{"error": ask.Error()})
		return
	}
	s.assistFail(w, r, err)
}
