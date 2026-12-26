package web

// Encrypted documents (K36). The page at /sealed/{id} is the Documents editor with its text sealed in the browser: the person's keys are made and
// unlocked there, the text is encrypted before it is sent, and everything this file stores is ciphertext or a public key. The server decides who may
// fetch or replace an envelope, refuses a stale save, and records who did what. It never sees a passphrase, a key or a word of the document.
// The design, including lost keys, is in the codex: work/notes/2026-12-25-hearth-encrypted-documents-k36.md.

import (
	"encoding/json"
	"errors"
	"net/http"
	"strings"

	"github.com/Embernet-ai/hearth/internal/audit"
	"github.com/Embernet-ai/hearth/internal/auth"
	"github.com/Embernet-ai/hearth/internal/core"
	"github.com/Embernet-ai/hearth/internal/docs"
	"github.com/Embernet-ai/hearth/internal/sealed"
)

// sealedTitle is what the server and every list shows for an encrypted document: the real name is inside the ciphertext.
const sealedTitle = "Encrypted document"

// SealedPage is the data of the encrypted document page.
type SealedPage struct {
	Doc     *docs.Document
	CanEdit bool
}

func (s *Server) sealedOff(w http.ResponseWriter) bool {
	if s.sealed == nil {
		s.writeJSON(w, http.StatusServiceUnavailable, map[string]string{"error": "encrypted documents are not switched on here"})
		return true
	}
	return false
}

func (s *Server) sealedAudit(r *http.Request, action, doc string, after map[string]any) {
	id := auth.From(r.Context())
	if err := s.audit.Access(r.Context(), audit.Entry{OrgID: id.OrgID, ActorID: id.PrincipalID, Action: action, EntityType: "document", EntityID: doc, After: after}); err != nil {
		s.log.WarnContext(r.Context(), "audit encrypted document", "error", err)
	}
}

// openSealed finds an encrypted document the person may read.
func (s *Server) openSealed(w http.ResponseWriter, r *http.Request, json bool) (*docs.Document, bool, bool) {
	id := auth.From(r.Context())
	d, err := s.docs.Get(r.Context(), id.OrgID, id.Subjects, r.PathValue("id"))
	if err != nil || d.Kind != docs.KindDoc || d.BodyFormat != docs.BodySealed {
		if json {
			s.writeJSON(w, http.StatusNotFound, map[string]string{"error": "no such encrypted document"})
		} else {
			s.fail(w, r, http.StatusNotFound, "no such document")
		}
		return nil, false, false
	}
	can := s.az.Require(r.Context(), id.Subjects, core.Ref{Type: core.EntityDocument, ID: d.ID}, core.AccessEdit) == nil
	return d, can, true
}

func (s *Server) getSealed(w http.ResponseWriter, r *http.Request) {
	d, can, ok := s.openSealed(w, r, false)
	if !ok {
		return
	}
	id := auth.From(r.Context())
	if !id.Guest {
		_ = s.docs.MarkOpened(r.Context(), id.PrincipalID, d.ID)
	}
	d.Body = ""
	s.render(w, r, "sealed", page{Title: d.Title, SpaceID: spaceOf(d), Sealed: &SealedPage{Doc: d, CanEdit: can}})
}

// postSealedNew makes an empty encrypted document and sends the person to it. The first revision is written by their browser.
func (s *Server) postSealedNew(w http.ResponseWriter, r *http.Request) {
	if s.sealedOff(w) {
		return
	}
	id := auth.From(r.Context())
	if id.Guest || id.Contractor {
		s.fail(w, r, http.StatusForbidden, "encrypted documents are for staff")
		return
	}
	p := docs.CreateParams{Kind: docs.KindDoc, Title: sealedTitle, Body: "", BodyFormat: docs.BodySealed}
	if sp := r.FormValue("space"); sp != "" {
		p.SpaceID = &sp
	}
	d, err := s.docs.Create(r.Context(), id.OrgID, id.Subjects, p)
	if err != nil {
		s.log.ErrorContext(r.Context(), "create encrypted document", "error", err)
		s.fail(w, r, http.StatusInternalServerError, "could not make the document")
		return
	}
	s.sealedAudit(r, "sealed.create", d.ID, nil)
	http.Redirect(w, r, "/sealed/"+d.ID, http.StatusSeeOther)
}

// ---- keys ----

func (s *Server) getSealedKeys(w http.ResponseWriter, r *http.Request) {
	if s.sealedOff(w) {
		return
	}
	id := auth.From(r.Context())
	k, err := s.sealed.MyKeys(r.Context(), id.OrgID, id.PrincipalID)
	if errors.Is(err, sealed.ErrNoKeys) {
		s.writeJSON(w, http.StatusOK, map[string]any{"setup": true, "me": id.PrincipalID})
		return
	}
	if err != nil {
		s.log.ErrorContext(r.Context(), "load encryption keys", "error", err)
		s.writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "could not load your encryption keys"})
		return
	}
	s.writeJSON(w, http.StatusOK, map[string]any{"setup": false, "me": id.PrincipalID, "keys": k})
}

func (s *Server) keyBody(w http.ResponseWriter, r *http.Request) (sealed.Keys, bool) {
	var k sealed.Keys
	id := auth.From(r.Context())
	if id.Impersonated || id.Guest || id.Contractor {
		s.writeJSON(w, http.StatusForbidden, map[string]string{"error": "encryption keys are set only by the person they belong to, signed in as themselves"})
		return k, false
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 64<<10)).Decode(&k); err != nil {
		s.writeJSON(w, http.StatusBadRequest, map[string]string{"error": "malformed request"})
		return k, false
	}
	return k, true
}

func (s *Server) postSealedKeys(w http.ResponseWriter, r *http.Request) {
	if s.sealedOff(w) {
		return
	}
	k, ok := s.keyBody(w, r)
	if !ok {
		return
	}
	id := auth.From(r.Context())
	if err := s.sealed.SetKeys(r.Context(), id.OrgID, id.PrincipalID, k); err != nil {
		s.writeJSON(w, http.StatusConflict, map[string]string{"error": err.Error()})
		return
	}
	s.sealedAudit(r, "sealed.keys.create", id.PrincipalID, map[string]any{"fingerprint": k.Fingerprint})
	s.writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

func (s *Server) postSealedKeysReset(w http.ResponseWriter, r *http.Request) {
	if s.sealedOff(w) {
		return
	}
	k, ok := s.keyBody(w, r)
	if !ok {
		return
	}
	id := auth.From(r.Context())
	if err := s.sealed.Reset(r.Context(), id.OrgID, id.PrincipalID, k); err != nil {
		s.writeJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
		return
	}
	s.sealedAudit(r, "sealed.keys.reset", id.PrincipalID, map[string]any{"fingerprint": k.Fingerprint})
	s.writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

func (s *Server) postSealedPassphrase(w http.ResponseWriter, r *http.Request) {
	if s.sealedOff(w) {
		return
	}
	k, ok := s.keyBody(w, r)
	if !ok {
		return
	}
	id := auth.From(r.Context())
	if err := s.sealed.ChangePassphrase(r.Context(), id.OrgID, id.PrincipalID, k.PassWrap); err != nil {
		s.writeJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
		return
	}
	s.sealedAudit(r, "sealed.keys.passphrase", id.PrincipalID, nil)
	s.writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

// ---- a document ----

type sealedPerson struct {
	ID          string `json:"id"`
	Name        string `json:"name"`
	HasKeys     bool   `json:"has_keys"`
	KemPublic   string `json:"kem_public,omitempty"`
	SigPublic   string `json:"sig_public,omitempty"`
	Fingerprint string `json:"fingerprint,omitempty"`
	Holds       bool   `json:"holds"`
	Owner       bool   `json:"owner,omitempty"`
}

func (s *Server) getSealedData(w http.ResponseWriter, r *http.Request) {
	if s.sealedOff(w) {
		return
	}
	d, can, ok := s.openSealed(w, r, true)
	if !ok {
		return
	}
	id := auth.From(r.Context())
	out := map[string]any{"id": d.ID, "me": id.PrincipalID, "can_edit": can, "owner": d.OwnerID, "rev": 0, "envelope": ""}
	var holders map[string]bool
	if e, err := s.sealed.Get(r.Context(), id.OrgID, d.ID); err == nil {
		out["rev"], out["envelope"] = e.Rev, e.Envelope
		if env, perr := sealed.Parse(e.Envelope); perr == nil {
			holders = map[string]bool{}
			for _, h := range env.Holders() {
				holders[h] = true
			}
		}
	} else if !errors.Is(err, sealed.ErrNotFound) {
		s.log.ErrorContext(r.Context(), "load encrypted document", "error", err)
		s.writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "could not load the document"})
		return
	}
	// the people the document is shared with, each with the public key a new wrap would use
	ids := []string{d.OwnerID, id.PrincipalID}
	guests, _ := s.docs.Guests(r.Context(), id.OrgID, d.ID)
	names := map[string]string{id.PrincipalID: id.DisplayName}
	for _, g := range guests {
		ids = append(ids, g.PersonID)
		names[g.PersonID] = g.Name
	}
	for h := range holders {
		ids = append(ids, h)
	}
	if list, err := s.docs.Assignable(r.Context(), id.OrgID); err == nil {
		for _, p := range list {
			if _, have := names[p.ID]; !have {
				names[p.ID] = p.Name
			}
		}
	}
	pub, _ := s.sealed.PublicKeys(r.Context(), id.OrgID, ids)
	seen := map[string]bool{}
	var people []sealedPerson
	for _, pid := range ids {
		if seen[pid] {
			continue
		}
		seen[pid] = true
		k, has := pub[pid]
		people = append(people, sealedPerson{ID: pid, Name: names[pid], HasKeys: has, KemPublic: k.KemPublic, SigPublic: k.SigPublic, Fingerprint: k.Fingerprint, Holds: holders[pid], Owner: pid == d.OwnerID})
	}
	out["people"] = people
	s.sealedAudit(r, "sealed.open", d.ID, nil)
	s.writeJSON(w, http.StatusOK, out)
}

// getSealedPeople answers the people picker: everyone who could be added, and whether they have set up encryption yet.
func (s *Server) getSealedPeople(w http.ResponseWriter, r *http.Request) {
	if s.sealedOff(w) {
		return
	}
	id := auth.From(r.Context())
	list, err := s.assignable(r)
	if err != nil {
		s.writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "could not list people"})
		return
	}
	ids := make([]string, 0, len(list))
	for _, p := range list {
		ids = append(ids, p.ID)
	}
	pub, _ := s.sealed.PublicKeys(r.Context(), id.OrgID, ids)
	var out []sealedPerson
	for _, p := range list {
		if p.Automation || p.ID == id.PrincipalID {
			continue
		}
		k, has := pub[p.ID]
		out = append(out, sealedPerson{ID: p.ID, Name: p.Name, HasKeys: has, KemPublic: k.KemPublic, SigPublic: k.SigPublic, Fingerprint: k.Fingerprint})
	}
	s.writeJSON(w, http.StatusOK, map[string]any{"people": out})
}

// postSealedSave takes a sealed revision. grant and revoke name the people to give or take edit access in the same step as their wraps.
func (s *Server) postSealedSave(w http.ResponseWriter, r *http.Request) {
	if s.sealedOff(w) {
		return
	}
	d, can, ok := s.openSealed(w, r, true)
	if !ok {
		return
	}
	id := auth.From(r.Context())
	first := false
	if _, err := s.sealed.Get(r.Context(), id.OrgID, d.ID); errors.Is(err, sealed.ErrNotFound) {
		first = true
	}
	if !can && !(first && d.OwnerID == id.PrincipalID) {
		s.writeJSON(w, http.StatusForbidden, map[string]string{"error": "you can read this document but not change it"})
		return
	}
	var b struct {
		Base     int      `json:"base"`
		Envelope string   `json:"envelope"`
		Grant    []string `json:"grant"`
		Revoke   []string `json:"revoke"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, sealed.MaxEnvelope+(64<<10))).Decode(&b); err != nil {
		s.writeJSON(w, http.StatusBadRequest, map[string]string{"error": "malformed request"})
		return
	}
	env, err := sealed.Parse(b.Envelope)
	if err != nil {
		s.writeJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
		return
	}
	// a person is wrapped only if they have keys, and a person with a wrap and no access is no use to them: grant first
	for _, p := range b.Grant {
		if err := s.docs.ShareWith(r.Context(), id.OrgID, id.Subjects, d.ID, p, core.AccessEdit); err != nil {
			s.writeJSON(w, http.StatusForbidden, map[string]string{"error": "could not share with that person: " + err.Error()})
			return
		}
	}
	if _, err := s.sealed.Save(r.Context(), id.OrgID, d.ID, id.PrincipalID, b.Base, b.Envelope); err != nil {
		switch {
		case errors.Is(err, sealed.ErrConflict):
			s.writeJSON(w, http.StatusConflict, map[string]any{"error": "somebody saved a newer copy while you were typing", "conflict": true})
		case errors.Is(err, sealed.ErrBad):
			s.writeJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
		default:
			s.log.ErrorContext(r.Context(), "save encrypted document", "error", err)
			s.writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "could not save"})
		}
		return
	}
	for _, p := range b.Revoke {
		if p == d.OwnerID {
			continue
		}
		if err := s.docs.UnshareGuest(r.Context(), id.OrgID, id.Subjects, d.ID, p); err != nil {
			s.log.WarnContext(r.Context(), "unshare encrypted document", "error", err)
		}
	}
	switch {
	case first:
		s.sealedAudit(r, "sealed.seal", d.ID, map[string]any{"rev": env.Rev})
	case len(b.Grant) > 0 || len(b.Revoke) > 0:
		s.sealedAudit(r, "sealed.share", d.ID, map[string]any{"rev": env.Rev, "granted": len(b.Grant), "revoked": len(b.Revoke)})
	}
	s.notify(id.OrgID, "documents")
	s.writeJSON(w, http.StatusOK, map[string]any{"ok": true, "rev": env.Rev})
}

func (s *Server) getSealedRevisions(w http.ResponseWriter, r *http.Request) {
	if s.sealedOff(w) {
		return
	}
	d, _, ok := s.openSealed(w, r, true)
	if !ok {
		return
	}
	id := auth.From(r.Context())
	if rev := strings.TrimSpace(r.URL.Query().Get("rev")); rev != "" {
		n := 0
		for _, c := range rev {
			if c < '0' || c > '9' {
				s.writeJSON(w, http.StatusBadRequest, map[string]string{"error": "rev is a number"})
				return
			}
			n = n*10 + int(c-'0')
		}
		e, err := s.sealed.Revision(r.Context(), id.OrgID, d.ID, n)
		if err != nil {
			s.writeJSON(w, http.StatusNotFound, map[string]string{"error": "no such revision"})
			return
		}
		s.writeJSON(w, http.StatusOK, map[string]any{"rev": e.Rev, "envelope": e.Envelope, "saved_by": e.SavedBy})
		return
	}
	list, err := s.sealed.Revisions(r.Context(), id.OrgID, d.ID)
	if err != nil {
		s.writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "could not list revisions"})
		return
	}
	type row struct {
		Rev     int    `json:"rev"`
		SavedBy string `json:"saved_by"`
	}
	out := make([]row, 0, len(list))
	for _, e := range list {
		out = append(out, row{e.Rev, e.SavedBy})
	}
	s.writeJSON(w, http.StatusOK, map[string]any{"revisions": out})
}
