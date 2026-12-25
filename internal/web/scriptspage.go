package web

import (
	"encoding/json"
	"errors"
	"net/http"

	"github.com/Embernet-ai/hearth/internal/audit"
	"github.com/Embernet-ai/hearth/internal/auth"
	"github.com/Embernet-ai/hearth/internal/collab"
	"github.com/Embernet-ai/hearth/internal/core"
	"github.com/Embernet-ai/hearth/internal/scripting"
)

// The script editor and its runs. A script project belongs to one sheet or document; anybody who can edit the document edits its scripts, and a run
// is always the person's own: the document's own access checks, and only the scopes that person granted.

func (s *Server) scriptsOn(w http.ResponseWriter) bool {
	if s.scripts == nil || s.collab == nil {
		s.writeJSON(w, http.StatusServiceUnavailable, map[string]string{"error": "scripts are not switched on here"})
		return false
	}
	return true
}

// scriptDoc checks the person can open the document and says whether they can edit it.
func (s *Server) scriptDoc(w http.ResponseWriter, r *http.Request) (*auth.Identity, string, bool, bool) {
	if !s.scriptsOn(w) {
		return nil, "", false, false
	}
	id := auth.From(r.Context())
	docID := r.PathValue("id")
	st, err := s.collab.Open(r.Context(), id.OrgID, id.Subjects, docID)
	if err != nil || (st.Kind != "sheet" && st.Kind != "doc") {
		s.writeJSON(w, http.StatusNotFound, map[string]string{"error": "no such sheet or document"})
		return nil, "", false, false
	}
	can := s.az.Require(r.Context(), id.Subjects, core.Ref{Type: core.EntityDocument, ID: docID}, core.AccessEdit) == nil
	return id, docID, can, true
}

func (s *Server) scriptErr(w http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, scripting.ErrStale):
		s.writeJSON(w, http.StatusConflict, map[string]string{"error": "someone saved the scripts after you opened them; reload to see their changes"})
	case errors.Is(err, scripting.ErrBad):
		s.writeJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
	case errors.Is(err, scripting.ErrNotFound), errors.Is(err, collab.ErrNotFound):
		s.writeJSON(w, http.StatusNotFound, map[string]string{"error": "there is no script here yet"})
	default:
		s.log.Error("scripts", "error", err)
		s.writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "the scripts could not be reached"})
	}
}

// getScripts is the project, what can be run, and what this person has granted.
func (s *Server) getScripts(w http.ResponseWriter, r *http.Request) {
	id, docID, can, ok := s.scriptDoc(w, r)
	if !ok {
		return
	}
	out := map[string]any{"custom": []string{}, "customDocs": []scripting.CustomDoc{}, "canEdit": can, "scopes": scripting.AllScopes, "scopeText": scripting.ScopeText, "files": []scripting.File{}, "functions": []string{}, "version": 0, "granted": []string{}}
	p, err := s.scripts.Store.Project(r.Context(), id.OrgID, docID)
	if err != nil && !errors.Is(err, scripting.ErrNotFound) {
		s.scriptErr(w, err)
		return
	}
	if p != nil {
		hs, _ := s.scripts.Store.Hosts(r.Context(), p.ID, id.PrincipalID)
		if hs == nil {
			hs = []string{}
		}
		out["hosts"] = hs
		g, err := s.scripts.Store.Grants(r.Context(), p.ID, id.PrincipalID)
		if err != nil {
			s.scriptErr(w, err)
			return
		}
		gl := []string{}
		for _, sc := range scripting.AllScopes {
			if g[sc] {
				gl = append(gl, sc)
			}
		}
		out["functions"], out["version"], out["granted"], out["id"] = scripting.Functions(p.Files), p.Version, gl, p.ID
		if can { // the code, like Google's, is for the people who can change the file; a viewer runs it, and reads what it shows
			out["files"] = p.Files
		}
	}
	kind := kindOf(r, s, id, docID)
	dc := scripting.DocContext{OrgID: id.OrgID, DocID: docID, Principal: id.PrincipalID, Actor: id.Subjects}
	if names, err := s.scripts.CustomFunctions(r.Context(), dc, kind); err == nil && names != nil {
		out["custom"] = names
	}
	out["customDocs"] = s.scripts.CustomDocs(r.Context(), dc, kind)
	if can {
		out["api"] = json.RawMessage(scripting.APIJSON)
	}
	s.writeJSON(w, http.StatusOK, out)
}

// putScripts saves the project's files.
func (s *Server) putScripts(w http.ResponseWriter, r *http.Request) {
	id, docID, can, ok := s.scriptDoc(w, r)
	if !ok {
		return
	}
	if !can {
		s.writeJSON(w, http.StatusForbidden, map[string]string{"error": "you can read this document but not change it, so you cannot change its scripts"})
		return
	}
	var in struct {
		Version int              `json:"version"`
		Files   []scripting.File `json:"files"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 2<<20)).Decode(&in); err != nil {
		s.writeJSON(w, http.StatusBadRequest, map[string]string{"error": "malformed request"})
		return
	}
	p, err := s.scripts.Store.Save(r.Context(), id.OrgID, docID, id.PrincipalID, in.Version, in.Files)
	if err != nil {
		s.scriptErr(w, err)
		return
	}
	_ = audit.Record(r.Context(), s.notifyDB, audit.Entry{OrgID: id.OrgID, ActorID: id.PrincipalID, Action: "script.save", EntityType: "document", EntityID: docID, After: map[string]any{"version": p.Version, "files": len(p.Files)}})
	custom, _ := s.scripts.CustomFunctions(r.Context(), scripting.DocContext{OrgID: id.OrgID, DocID: docID, Principal: id.PrincipalID, Actor: id.Subjects}, kindOf(r, s, id, docID))
	s.writeJSON(w, http.StatusOK, map[string]any{"version": p.Version, "functions": scripting.Functions(p.Files), "custom": custom, "customDocs": s.scripts.CustomDocs(r.Context(), scripting.DocContext{OrgID: id.OrgID, DocID: docID, Principal: id.PrincipalID, Actor: id.Subjects}, kindOf(r, s, id, docID)), "id": p.ID})
}

// postScriptRun runs a function as the person.
func (s *Server) postScriptRun(w http.ResponseWriter, r *http.Request) {
	id, docID, _, ok := s.scriptDoc(w, r)
	if !ok {
		return
	}
	var in struct {
		Function  string `json:"function"`
		Args      []any  `json:"args"`
		Source    string `json:"source"`
		Tab       string `json:"tab"`
		Selection string `json:"selection"`
		Addon     string `json:"addon"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 256<<10)).Decode(&in); err != nil || in.Function == "" || len(in.Function) > 80 {
		s.writeJSON(w, http.StatusBadRequest, map[string]string{"error": "name the function to run"})
		return
	}
	src := scripting.SrcEditor
	switch in.Source {
	case scripting.SrcMenu, scripting.SrcDialog, scripting.SrcOpen, scripting.SrcEdit:
		src = in.Source
	}
	ri := scripting.RunInput{
		Doc:      scripting.DocContext{OrgID: id.OrgID, DocID: docID, Principal: id.PrincipalID, Actor: id.Subjects, ActiveTab: in.Tab, Selection: in.Selection},
		UserName: id.DisplayName, Function: in.Function, Args: in.Args, Source: src,
		Simple: src == scripting.SrcOpen || src == scripting.SrcEdit,
	}
	var out *scripting.Outcome
	var err error
	if in.Addon != "" {
		out, err = s.scripts.RunAddon(r.Context(), ri, in.Addon)
	} else {
		out, err = s.scripts.Run(r.Context(), ri)
	}
	if err != nil {
		s.scriptErr(w, err)
		return
	}
	if out.Applied > 0 {
		s.noteEdited(id.OrgID, id.Subjects, docID)
	}
	s.frameURLs(r, id, out)
	s.writeJSON(w, http.StatusOK, out)
}

// postScriptGrants sets what this person lets the project do. Only the person can grant for themselves.
func (s *Server) postScriptGrants(w http.ResponseWriter, r *http.Request) {
	id, docID, _, ok := s.scriptDoc(w, r)
	if !ok {
		return
	}
	var in struct {
		Scopes []string `json:"scopes"`
		Hosts  []string `json:"hosts"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 16<<10)).Decode(&in); err != nil {
		s.writeJSON(w, http.StatusBadRequest, map[string]string{"error": "malformed request"})
		return
	}
	p, err := s.scripts.Store.Project(r.Context(), id.OrgID, docID)
	if err != nil {
		s.scriptErr(w, err)
		return
	}
	if err := s.scripts.Store.SetGrants(r.Context(), p.ID, id.PrincipalID, in.Scopes); err != nil {
		s.scriptErr(w, err)
		return
	}
	if err := s.scripts.Store.SetHosts(r.Context(), p.ID, id.PrincipalID, in.Hosts); err != nil {
		s.scriptErr(w, err)
		return
	}
	_ = audit.Record(r.Context(), s.notifyDB, audit.Entry{OrgID: id.OrgID, ActorID: id.PrincipalID, Action: "script.grant", EntityType: "document", EntityID: docID, After: map[string]any{"scopes": in.Scopes}})
	s.writeJSON(w, http.StatusOK, map[string]any{"granted": in.Scopes})
}

// getScriptRuns is the history of the project's runs.
func (s *Server) getScriptRuns(w http.ResponseWriter, r *http.Request) {
	id, docID, can, ok := s.scriptDoc(w, r)
	if !ok {
		return
	}
	if !can { // a run's log can hold what the script read; the people who can change the file read it
		s.writeJSON(w, http.StatusOK, map[string]any{"runs": []any{}})
		return
	}
	p, err := s.scripts.Store.Project(r.Context(), id.OrgID, docID)
	if err != nil {
		if errors.Is(err, scripting.ErrNotFound) {
			s.writeJSON(w, http.StatusOK, map[string]any{"runs": []any{}})
			return
		}
		s.scriptErr(w, err)
		return
	}
	runs, err := s.scripts.Store.Runs(r.Context(), p.ID, 50)
	if err != nil {
		s.scriptErr(w, err)
		return
	}
	if runs == nil {
		runs = []scripting.RunRow{}
	}
	s.writeJSON(w, http.StatusOK, map[string]any{"runs": runs})
}

// frameBridge is the one script every sandboxed panel gets. It is the whole of what the panel can reach: hearth.run asks the script to run one of
// its own functions and answers with what it returned, over postMessage to the page that opened the panel.
const frameBridge = `<script>(function(){var p={};window.hearth={run:function(fn,args){return new Promise(function(ok,no){var id=Math.random().toString(36).slice(2);p[id]=[ok,no];parent.postMessage({hs:1,id:id,fn:fn,args:args||[]},"*");});},close:function(){parent.postMessage({hs:1,close:1},"*");}};window.addEventListener("message",function(e){var d=e.data;if(!d||!d.hs||!p[d.id]){return;}var c=p[d.id];delete p[d.id];if(d.ok){c[0](d.value);}else{c[1](new Error(d.error));}});})();</script>`

// frameURLs swaps each page a script showed for the address the panel loads it from.
func (s *Server) frameURLs(r *http.Request, id *auth.Identity, out *scripting.Outcome) {
	for i, raw := range out.UI {
		var u struct {
			Type string `json:"type"`
			HTML string `json:"html"`
		}
		if json.Unmarshal(raw, &u) != nil || u.Type != "html" {
			continue
		}
		var m map[string]any
		_ = json.Unmarshal(raw, &m)
		delete(m, "html")
		fid, err := s.scripts.Store.SaveFrame(r.Context(), id.OrgID, id.PrincipalID, frameBridge+u.HTML)
		if err != nil {
			m = map[string]any{"type": "alert", "text": "That panel is too large to show."}
		} else {
			m["src"] = "/script-frame/" + fid
		}
		out.UI[i], _ = json.Marshal(m)
	}
}

// getScriptFrame serves a panel a script showed. It is sandboxed with no origin of its own, so it cannot read the session, the page around it or the
// network; the only door it has is the postMessage bridge above.
func (s *Server) getScriptFrame(w http.ResponseWriter, r *http.Request) {
	if !s.scriptsOn(w) {
		return
	}
	id := auth.From(r.Context())
	html, err := s.scripts.Store.Frame(r.Context(), id.OrgID, id.PrincipalID, r.PathValue("fid"))
	if err != nil {
		http.NotFound(w, r)
		return
	}
	h := w.Header()
	h.Set("Content-Type", "text/html; charset=utf-8")
	h.Set("Content-Security-Policy", "sandbox allow-scripts allow-forms allow-modals; default-src 'none'; script-src 'unsafe-inline'; style-src 'unsafe-inline'; img-src data:; frame-ancestors 'self'")
	h.Set("X-Frame-Options", "SAMEORIGIN")
	h.Set("Cache-Control", "no-store")
	_, _ = w.Write([]byte(`<!doctype html><meta charset="utf-8">` + html))
}

// getScriptTriggers lists the triggers of the file, the script's and the add-ons'. Everybody who can open the document sees them all, so a trigger set by somebody
// else is not a surprise; each person removes their own, and an editor of the document can remove any.
func (s *Server) getScriptTriggers(w http.ResponseWriter, r *http.Request) {
	id, docID, _, ok := s.scriptDoc(w, r)
	if !ok {
		return
	}
	ts, err := s.scripts.Store.Triggers(r.Context(), docID, "")
	if err != nil {
		s.scriptErr(w, err)
		return
	}
	if ts == nil {
		ts = []*scripting.Trigger{}
	}
	s.writeJSON(w, http.StatusOK, map[string]any{"triggers": ts, "me": id.PrincipalID})
}

// postScriptTrigger sets up a trigger that runs as the person who asks: a function of the file's script, or a scheduled function of an add-on they installed.
func (s *Server) postScriptTrigger(w http.ResponseWriter, r *http.Request) {
	id, docID, can, ok := s.scriptDoc(w, r)
	if !ok {
		return
	}
	if !can {
		s.writeJSON(w, http.StatusForbidden, map[string]string{"error": "you can read this document but not change it, so you cannot set up triggers"})
		return
	}
	var in scripting.Trigger
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 16<<10)).Decode(&in); err != nil {
		s.writeJSON(w, http.StatusBadRequest, map[string]string{"error": "malformed request"})
		return
	}
	project := ""
	if in.AddonID != "" {
		dc := scripting.DocContext{OrgID: id.OrgID, DocID: docID, Principal: id.PrincipalID, Actor: id.Subjects}
		if err := s.scripts.CheckAddonFunction(r.Context(), dc, in.AddonID, in.Function); err != nil {
			s.scriptErr(w, err)
			return
		}
	} else {
		p, err := s.scripts.Store.Project(r.Context(), id.OrgID, docID)
		if err != nil {
			s.scriptErr(w, err)
			return
		}
		project = p.ID
	}
	t, err := s.scripts.Store.AddTrigger(r.Context(), id.OrgID, docID, project, id.PrincipalID, in)
	if err != nil {
		s.scriptErr(w, err)
		return
	}
	after := map[string]any{"trigger": t.ID, "event": t.Event, "function": t.Function, "every": t.Every}
	if t.AddonID != "" {
		after["addon"] = t.AddonID
	}
	_ = audit.Record(r.Context(), s.notifyDB, audit.Entry{OrgID: id.OrgID, ActorID: id.PrincipalID, Action: "script.trigger.add", EntityType: "document", EntityID: docID, After: after})
	s.writeJSON(w, http.StatusOK, t)
}

// deleteScriptTrigger removes a trigger: one's own, or any when one can edit the document.
func (s *Server) deleteScriptTrigger(w http.ResponseWriter, r *http.Request) {
	id, docID, can, ok := s.scriptDoc(w, r)
	if !ok {
		return
	}
	who := id.PrincipalID
	if can {
		who = ""
	}
	if err := s.scripts.Store.RemoveTrigger(r.Context(), docID, r.PathValue("tid"), who); err != nil {
		s.scriptErr(w, err)
		return
	}
	_ = audit.Record(r.Context(), s.notifyDB, audit.Entry{OrgID: id.OrgID, ActorID: id.PrincipalID, Action: "script.trigger.remove", EntityType: "document", EntityID: docID, After: map[string]any{"trigger": r.PathValue("tid")}})
	s.writeJSON(w, http.StatusOK, map[string]any{"removed": true})
}

// postScriptEvent is the page telling the server what a person just did in the file: opened it, or edited a cell. A person who can only read the file
// fires nothing, as in Google's.
func (s *Server) postScriptEvent(w http.ResponseWriter, r *http.Request) {
	id, docID, can, ok := s.scriptDoc(w, r)
	if !ok {
		return
	}
	var in struct {
		Event string         `json:"event"`
		Tab   string         `json:"tab"`
		Data  map[string]any `json:"data"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 64<<10)).Decode(&in); err != nil || (in.Event != scripting.EventOpen && in.Event != scripting.EventEdit && in.Event != scripting.EventChange) {
		s.writeJSON(w, http.StatusBadRequest, map[string]string{"error": "the events are open, edit and change"})
		return
	}
	if !can {
		s.writeJSON(w, http.StatusOK, map[string]any{"runs": []any{}})
		return
	}
	outs, err := s.scripts.Event(r.Context(), scripting.RunInput{
		Doc:      scripting.DocContext{OrgID: id.OrgID, DocID: docID, Principal: id.PrincipalID, Actor: id.Subjects, ActiveTab: in.Tab},
		UserName: id.DisplayName,
	}, in.Event, in.Data)
	if err != nil && !errors.Is(err, scripting.ErrNotFound) {
		s.scriptErr(w, err)
		return
	}
	addonOuts, err := s.scripts.AddonEvent(r.Context(), scripting.RunInput{
		Doc:      scripting.DocContext{OrgID: id.OrgID, DocID: docID, Principal: id.PrincipalID, Actor: id.Subjects, ActiveTab: in.Tab},
		UserName: id.DisplayName,
	}, in.Event, in.Data)
	if err != nil && !errors.Is(err, scripting.ErrNotFound) {
		s.log.Error("add-on event", "error", err)
	}
	// a trigger shows menus, and nothing else, to the person who opened the file; messages and dialogs from a trigger are dropped, as Google drops them
	menus := []json.RawMessage{}
	for _, o := range outs {
		if o.Applied > 0 {
			s.noteEdited(id.OrgID, id.Subjects, docID)
		}
		for _, raw := range o.UI {
			var u struct {
				Type string `json:"type"`
			}
			if json.Unmarshal(raw, &u) == nil && u.Type == "menu" {
				menus = append(menus, raw)
			}
		}
	}
	// an add-on's menu is its own entry under Extensions, named for the add-on, and an item runs that add-on's function
	for _, ao := range addonOuts {
		if ao.Outcome != nil && ao.Applied > 0 {
			s.noteEdited(id.OrgID, id.Subjects, docID)
		}
		if ao.Outcome == nil {
			continue
		}
		var items []json.RawMessage
		for _, raw := range ao.UI {
			var u struct {
				Type  string            `json:"type"`
				Items []json.RawMessage `json:"items"`
			}
			if json.Unmarshal(raw, &u) == nil && u.Type == "menu" {
				items = append(items, u.Items...)
			}
		}
		if len(items) > 0 {
			m, _ := json.Marshal(map[string]any{"type": "menu", "name": ao.Name, "addon": ao.AddonID, "items": items})
			menus = append(menus, m)
		}
	}
	s.writeJSON(w, http.StatusOK, map[string]any{"ran": len(outs) + len(addonOuts), "ui": menus})
}

// kindOf is "sheet" or "doc" for a document the person can open, as the scripting service names kinds.
func kindOf(r *http.Request, s *Server, id *auth.Identity, docID string) string {
	if st, err := s.collab.Open(r.Context(), id.OrgID, id.Subjects, docID); err == nil {
		return st.Kind
	}
	return "doc"
}

// ---- add-ons ----

func (s *Server) isScriptAdmin(r *http.Request, id *auth.Identity) bool {
	ok, _ := s.auth.IsAdmin(r.Context(), id.OrgID, id.PrincipalID)
	return ok
}

// getAddons is the organization's add-ons, and whether the person has each one.
func (s *Server) getAddons(w http.ResponseWriter, r *http.Request) {
	if !s.scriptsOn(w) {
		return
	}
	id := auth.From(r.Context())
	list, err := s.scripts.Store.Addons(r.Context(), id.OrgID, id.PrincipalID, true)
	if err != nil {
		s.scriptErr(w, err)
		return
	}
	if list == nil {
		list = []*scripting.Addon{}
	}
	s.writeJSON(w, http.StatusOK, map[string]any{"addons": list, "admin": s.isScriptAdmin(r, id), "scopeText": scripting.ScopeText})
}

// postAddon publishes a document's script project as an add-on. Only an admin publishes, and only from a project they can edit.
func (s *Server) postAddon(w http.ResponseWriter, r *http.Request) {
	if !s.scriptsOn(w) {
		return
	}
	id := auth.From(r.Context())
	if !s.isScriptAdmin(r, id) {
		s.writeJSON(w, http.StatusForbidden, map[string]string{"error": "an admin publishes add-ons"})
		return
	}
	var in struct {
		DocumentID  string   `json:"documentId"`
		Name        string   `json:"name"`
		Description string   `json:"description"`
		RunsIn      []string `json:"runsIn"`
		Scopes      []string `json:"scopes"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 32<<10)).Decode(&in); err != nil {
		s.writeJSON(w, http.StatusBadRequest, map[string]string{"error": "malformed request"})
		return
	}
	if s.az.Require(r.Context(), id.Subjects, core.Ref{Type: core.EntityDocument, ID: in.DocumentID}, core.AccessEdit) != nil {
		s.writeJSON(w, http.StatusForbidden, map[string]string{"error": "you can publish only from a document you can edit"})
		return
	}
	p, err := s.scripts.Store.Project(r.Context(), id.OrgID, in.DocumentID)
	if err != nil {
		s.scriptErr(w, err)
		return
	}
	a, err := s.scripts.Store.Publish(r.Context(), id.OrgID, id.PrincipalID, in.Name, in.Description, in.RunsIn, in.Scopes, p.Files)
	if err != nil {
		s.scriptErr(w, err)
		return
	}
	_ = audit.Record(r.Context(), s.notifyDB, audit.Entry{OrgID: id.OrgID, ActorID: id.PrincipalID, Action: "addon.publish", EntityType: "addon", EntityID: a.ID, After: map[string]any{"name": a.Name, "version": a.Version, "scopes": a.Scopes, "runsIn": a.RunsIn}})
	s.writeJSON(w, http.StatusOK, a)
}

func (s *Server) deleteAddon(w http.ResponseWriter, r *http.Request) {
	if !s.scriptsOn(w) {
		return
	}
	id := auth.From(r.Context())
	if !s.isScriptAdmin(r, id) {
		s.writeJSON(w, http.StatusForbidden, map[string]string{"error": "an admin withdraws add-ons"})
		return
	}
	if err := s.scripts.Store.Withdraw(r.Context(), id.OrgID, r.PathValue("aid")); err != nil {
		s.scriptErr(w, err)
		return
	}
	_ = audit.Record(r.Context(), s.notifyDB, audit.Entry{OrgID: id.OrgID, ActorID: id.PrincipalID, Action: "addon.withdraw", EntityType: "addon", EntityID: r.PathValue("aid")})
	s.writeJSON(w, http.StatusOK, map[string]any{"withdrawn": true})
}

// postAddonInstall installs an add-on for the person with the scopes they chose, then runs its onInstall in the file they are in.
func (s *Server) postAddonInstall(w http.ResponseWriter, r *http.Request) {
	if !s.scriptsOn(w) {
		return
	}
	id := auth.From(r.Context())
	var in struct {
		Scopes []string `json:"scopes"`
		Hosts  []string `json:"hosts"`
		DocID  string   `json:"docId"`
		Tab    string   `json:"tab"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 16<<10)).Decode(&in); err != nil {
		s.writeJSON(w, http.StatusBadRequest, map[string]string{"error": "malformed request"})
		return
	}
	a, err := s.scripts.Store.Install(r.Context(), id.OrgID, id.PrincipalID, r.PathValue("aid"), in.Scopes, in.Hosts...)
	if err != nil {
		s.scriptErr(w, err)
		return
	}
	_ = audit.Record(r.Context(), s.notifyDB, audit.Entry{OrgID: id.OrgID, ActorID: id.PrincipalID, Action: "addon.install", EntityType: "addon", EntityID: a.ID, After: map[string]any{"name": a.Name, "scopes": a.Granted}})
	menus := []json.RawMessage{}
	if in.DocID != "" {
		outs, _ := s.scripts.AddonEvent(r.Context(), scripting.RunInput{Doc: scripting.DocContext{OrgID: id.OrgID, DocID: in.DocID, Principal: id.PrincipalID, Actor: id.Subjects, ActiveTab: in.Tab}, UserName: id.DisplayName}, "install", nil)
		for _, ao := range outs {
			if ao.Outcome == nil {
				continue
			}
			if ao.Applied > 0 {
				s.noteEdited(id.OrgID, id.Subjects, in.DocID)
			}
			var items []json.RawMessage
			for _, raw := range ao.UI {
				var u struct {
					Type  string            `json:"type"`
					Items []json.RawMessage `json:"items"`
				}
				if json.Unmarshal(raw, &u) == nil && u.Type == "menu" {
					items = append(items, u.Items...)
				}
			}
			if len(items) > 0 {
				m, _ := json.Marshal(map[string]any{"type": "menu", "name": ao.Name, "addon": ao.AddonID, "items": items})
				menus = append(menus, m)
			}
		}
	}
	s.writeJSON(w, http.StatusOK, map[string]any{"installed": true, "ui": menus})
}

func (s *Server) deleteAddonInstall(w http.ResponseWriter, r *http.Request) {
	if !s.scriptsOn(w) {
		return
	}
	id := auth.From(r.Context())
	if err := s.scripts.Store.Uninstall(r.Context(), id.OrgID, id.PrincipalID, r.PathValue("aid")); err != nil {
		s.scriptErr(w, err)
		return
	}
	_ = audit.Record(r.Context(), s.notifyDB, audit.Entry{OrgID: id.OrgID, ActorID: id.PrincipalID, Action: "addon.remove", EntityType: "addon", EntityID: r.PathValue("aid")})
	s.writeJSON(w, http.StatusOK, map[string]any{"removed": true})
}
