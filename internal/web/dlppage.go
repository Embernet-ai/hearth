package web

// Data loss prevention rules (internal/dlp): what a document may not carry out of the company. The admin page writes the rules; the three ways a document
// leaves (publish to the web, a guest share, email) read the stored text against the rules that cover it, and a block refuses.

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strings"

	"github.com/Embernet-ai/hearth/internal/audit"
	"github.com/Embernet-ai/hearth/internal/auth"
	"github.com/Embernet-ai/hearth/internal/dlp"
	"github.com/Embernet-ai/hearth/internal/docexport"
	"github.com/Embernet-ai/hearth/internal/docs"
)

// dlpCheck scans a document that is about to leave (how says where: "publish", "share" or "email"). It writes every match to the audit log by rule name,
// never the matched text, and answers true, after writing the refusal, when a blocking rule matched. A failure to read the rules lets the action through,
// logged, rather than stopping the company's work on a fault.
func (s *Server) dlpCheck(w http.ResponseWriter, r *http.Request, id *auth.Identity, d *docs.Document, how string) bool {
	if s.dlp == nil || d == nil {
		return false
	}
	text := d.Body
	if d.BodyFormat == docs.BodyRich {
		if n, err := docexport.Parse(d.Body); err == nil {
			text = docexport.Text(n)
		}
	}
	text = d.Title + "\n" + text
	hits, err := s.dlp.Scan(r.Context(), id.OrgID, d.ID, text)
	if err != nil {
		s.log.ErrorContext(r.Context(), "dlp scan", "error", err)
		return false
	}
	var names []string
	for _, h := range hits {
		act := "dlp.warn"
		if h.Action == "block" {
			act = "dlp.block"
			names = append(names, h.Rule)
		}
		if s.audit != nil {
			_ = s.audit.Access(r.Context(), audit.Entry{OrgID: id.OrgID, ActorID: id.PrincipalID, Action: act, EntityType: "document", EntityID: d.ID, After: map[string]any{"rule": h.Rule, "how": how}})
		}
	}
	if !dlp.Blocks(hits) {
		return false
	}
	msg := fmt.Sprintf("A company rule keeps this document from being sent out: %s. Take that out of the document, or ask an admin.", strings.Join(names, ", "))
	if how == "share" {
		s.fail(w, r, http.StatusUnprocessableEntity, msg)
	} else {
		s.writeJSON(w, http.StatusUnprocessableEntity, map[string]any{"error": msg, "dlp": names})
	}
	return true
}

func (s *Server) dlpAdmin(w http.ResponseWriter, r *http.Request) (*auth.Identity, bool) {
	id := auth.From(r.Context())
	if s.dlp == nil {
		s.writeJSON(w, http.StatusNotFound, map[string]string{"error": "not set up"})
		return id, false
	}
	if ok, err := s.auth.IsAdmin(r.Context(), id.OrgID, id.PrincipalID); err != nil || !ok {
		s.writeJSON(w, http.StatusForbidden, map[string]string{"error": "only an admin sets these rules"})
		return id, false
	}
	return id, true
}

func (s *Server) getDLPPage(w http.ResponseWriter, r *http.Request) {
	if ok, _ := s.auth.IsAdmin(r.Context(), auth.From(r.Context()).OrgID, auth.From(r.Context()).PrincipalID); !ok {
		s.fail(w, r, http.StatusNotFound, "no such page")
		return
	}
	s.render(w, r, "dlp", page{Title: "Data loss rules"})
}

func (s *Server) getDLPAPI(w http.ResponseWriter, r *http.Request) {
	id, ok := s.dlpAdmin(w, r)
	if !ok {
		return
	}
	rules, err := s.dlp.List(r.Context(), id.OrgID)
	if err != nil {
		s.log.ErrorContext(r.Context(), "dlp list", "error", err)
		s.writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "the rules could not be read"})
		return
	}
	type sp struct {
		ID   string `json:"id"`
		Name string `json:"name"`
	}
	var spaces []sp
	if s.plant != nil {
		if tree, err := s.plant.SpaceTree(r.Context(), id.OrgID, id.Subjects); err == nil {
			for _, x := range tree {
				spaces = append(spaces, sp{ID: x.ID, Name: strings.Repeat("  ", x.Depth) + x.Name})
			}
		}
	}
	s.writeJSON(w, http.StatusOK, map[string]any{"rules": rules, "detectors": dlp.Detectors, "spaces": spaces})
}

func (s *Server) postDLPAPI(w http.ResponseWriter, r *http.Request) {
	id, ok := s.dlpAdmin(w, r)
	if !ok {
		return
	}
	var in struct {
		Name     string `json:"name"`
		Detector string `json:"detector"`
		Pattern  string `json:"pattern"`
		Action   string `json:"action"`
		SpaceID  string `json:"space_id"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 8<<10)).Decode(&in); err != nil {
		s.writeJSON(w, http.StatusBadRequest, map[string]string{"error": "malformed rule"})
		return
	}
	rule, err := s.dlp.Create(r.Context(), id.OrgID, id.PrincipalID, dlp.Params{Name: in.Name, Detector: in.Detector, Pattern: in.Pattern, Action: in.Action, SpaceID: in.SpaceID})
	if err != nil {
		s.writeJSON(w, http.StatusBadRequest, map[string]string{"error": "name the rule, pick what to look for, and make a pattern one that compiles"})
		return
	}
	if s.audit != nil {
		_ = s.audit.Access(r.Context(), audit.Entry{OrgID: id.OrgID, ActorID: id.PrincipalID, Action: "dlp.rule.add", EntityType: "dlp_rule", EntityID: rule.ID, After: map[string]any{"name": rule.Name, "detector": rule.Detector, "action": rule.Action}})
	}
	s.writeJSON(w, http.StatusOK, rule)
}

func (s *Server) postDLPAct(w http.ResponseWriter, r *http.Request) {
	id, ok := s.dlpAdmin(w, r)
	if !ok {
		return
	}
	var in struct {
		Do string `json:"do"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<10)).Decode(&in); err != nil {
		s.writeJSON(w, http.StatusBadRequest, map[string]string{"error": "malformed request"})
		return
	}
	rid := r.PathValue("id")
	var err error
	switch in.Do {
	case "enable", "disable":
		_, err = s.dlp.SetEnabled(r.Context(), id.OrgID, rid, in.Do == "enable")
	case "archive":
		err = s.dlp.Archive(r.Context(), id.OrgID, rid)
	default:
		s.writeJSON(w, http.StatusBadRequest, map[string]string{"error": "unknown action"})
		return
	}
	if errors.Is(err, dlp.ErrNotFound) {
		s.writeJSON(w, http.StatusNotFound, map[string]string{"error": "no such rule"})
		return
	}
	if err != nil {
		s.writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "that could not be saved"})
		return
	}
	if s.audit != nil {
		_ = s.audit.Access(r.Context(), audit.Entry{OrgID: id.OrgID, ActorID: id.PrincipalID, Action: "dlp.rule." + in.Do, EntityType: "dlp_rule", EntityID: rid})
	}
	s.writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

// postDLPTest tries a detector or pattern on some text, without saving a rule.
func (s *Server) postDLPTest(w http.ResponseWriter, r *http.Request) {
	if _, ok := s.dlpAdmin(w, r); !ok {
		return
	}
	var in struct {
		Detector string `json:"detector"`
		Pattern  string `json:"pattern"`
		Text     string `json:"text"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 32<<10)).Decode(&in); err != nil {
		s.writeJSON(w, http.StatusBadRequest, map[string]string{"error": "malformed request"})
		return
	}
	hit, err := dlp.Test(dlp.Params{Detector: in.Detector, Pattern: in.Pattern}, in.Text)
	if err != nil {
		s.writeJSON(w, http.StatusBadRequest, map[string]string{"error": "that pattern does not compile"})
		return
	}
	s.writeJSON(w, http.StatusOK, map[string]bool{"match": hit})
}
