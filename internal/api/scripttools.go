package api

// Scripts as tools, so any assistant (Hearth's own, or one a person brings) can read the scripts of a sheet or document, write them, run a function and
// see the runs. A tool acts as the person who connected it: the document's own access decides what it may touch, and a script runs only with the
// scopes that person granted in Extensions > Script permissions. An assistant cannot grant a scope; a run that needs one says so.

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	"github.com/Embernet-ai/hearth/internal/agents"
	"github.com/Embernet-ai/hearth/internal/scripting"
)

// WithScripts switches the script tools on. Nil leaves them off.
func (s *Service) WithScripts(sc *scripting.Service) *Service { s.scripts = sc; return s }

func (s *Service) scriptTools() []appTool {
	return []appTool{
		{name: "scripts_read", desc: "The scripts of a sheet or document: each file's code, and the functions that can be run.",
			props:    map[string]any{"document": p("string", "The id of the sheet or document.")},
			required: []string{"document"},
			run: func(s *Service, ctx context.Context, c *agents.Caller, a map[string]any) (string, error) {
				if _, err := s.scripts.Eng.Open(ctx, c.OrgID, c.Subjects, argStr(a, "document")); err != nil {
					return "", errors.New("no such sheet or document")
				}
				pr, err := s.scripts.Store.Project(ctx, c.OrgID, argStr(a, "document"))
				if errors.Is(err, scripting.ErrNotFound) {
					return "This document has no scripts yet.", nil
				}
				if err != nil {
					return "", err
				}
				var b strings.Builder
				fmt.Fprintf(&b, "Version %d. Functions: %s\n", pr.Version, strings.Join(scripting.Functions(pr.Files), ", "))
				for _, f := range pr.Files {
					fmt.Fprintf(&b, "\n--- %s\n%s\n", f.Name, f.Code)
				}
				return b.String(), nil
			}},
		{name: "scripts_write", write: true, desc: "Save the scripts of a sheet or document (JavaScript files; the API is in the Reference tab of Extensions > Script editor: Sheets.active(), Docs.active(), UI, Utilities, Storage). Replaces every file. Needs the version scripts_read gave, or 0 for a document with no scripts yet.",
			props: map[string]any{"document": p("string", "The id of the sheet or document."), "version": p("number", "The version scripts_read gave, 0 for a first save."),
				"files": map[string]any{"type": "array", "description": "Every file of the project.", "items": map[string]any{"type": "object", "properties": map[string]any{"name": p("string", "File name, like Code.js."), "code": p("string", "The JavaScript.")}, "required": []string{"name", "code"}}}},
			required: []string{"document", "version", "files"},
			run: func(s *Service, ctx context.Context, c *agents.Caller, a map[string]any) (string, error) {
				doc := argStr(a, "document")
				if !s.scripts.Eng.CanEdit(ctx, c.Subjects, doc) {
					return "", errors.New("you can read this document but not change it")
				}
				var files []scripting.File
				raw, _ := json.Marshal(a["files"])
				if err := json.Unmarshal(raw, &files); err != nil {
					return "", errors.New("files is a list of {name, code}")
				}
				ver, _ := a["version"].(float64)
				pr, err := s.scripts.Store.Save(ctx, c.OrgID, doc, c.AgentID, int(ver), files)
				if err != nil {
					return "", err
				}
				return fmt.Sprintf("Saved, version %d. Functions: %s", pr.Version, strings.Join(scripting.Functions(pr.Files), ", ")), nil
			}},
		{name: "scripts_run", write: true, desc: "Run one function of a sheet's or document's script, as the person connected. The script can only use the permissions that person granted it under Extensions, Script permissions; a run that needs another says which, and only the person can allow it.",
			props: map[string]any{"document": p("string", "The id of the sheet or document."), "function": p("string", "The function to run."),
				"args": map[string]any{"type": "array", "description": "Optional. The arguments, as JSON values."}, "tab": p("string", "Optional. For a sheet, the tab the script's active sheet is.")},
			required: []string{"document", "function"},
			run: func(s *Service, ctx context.Context, c *agents.Caller, a map[string]any) (string, error) {
				args, _ := a["args"].([]any)
				out, err := s.scripts.Run(ctx, scripting.RunInput{
					Doc:      scripting.DocContext{OrgID: c.OrgID, DocID: argStr(a, "document"), Principal: c.AgentID, Actor: c.Subjects, ActiveTab: argStr(a, "tab")},
					UserName: c.AgentName, Function: argStr(a, "function"), Args: args, Source: scripting.SrcEditor,
				})
				if err != nil {
					if errors.Is(err, scripting.ErrNotFound) {
						return "", errors.New("this document has no scripts, or you cannot open it")
					}
					return "", err
				}
				var b strings.Builder
				if out.Err != nil {
					fmt.Fprintf(&b, "Failed (%s): %s", out.Err.Kind, out.Err.Message)
					if out.Err.Need != "" {
						fmt.Fprintf(&b, "\nThe person must allow %q under Extensions, Script permissions.", out.Err.Need)
					}
				} else {
					fmt.Fprintf(&b, "Done in %d ms, %d changes to the file.", out.Duration.Milliseconds(), out.Applied)
					if len(out.Value) > 0 {
						fmt.Fprintf(&b, "\nReturned: %s", out.Value)
					}
				}
				for _, l := range out.Logs {
					fmt.Fprintf(&b, "\n[%s] %s", l.Level, l.Text)
				}
				return b.String(), nil
			}},
		{name: "scripts_runs", desc: "The recent runs of a sheet's or document's scripts: who ran what, from where, whether it worked, and its log.",
			props:    map[string]any{"document": p("string", "The id of the sheet or document.")},
			required: []string{"document"},
			run: func(s *Service, ctx context.Context, c *agents.Caller, a map[string]any) (string, error) {
				if _, err := s.scripts.Eng.Open(ctx, c.OrgID, c.Subjects, argStr(a, "document")); err != nil {
					return "", errors.New("no such sheet or document")
				}
				pr, err := s.scripts.Store.Project(ctx, c.OrgID, argStr(a, "document"))
				if errors.Is(err, scripting.ErrNotFound) {
					return "No script has run here.", nil
				}
				if err != nil {
					return "", err
				}
				runs, err := s.scripts.Store.Runs(ctx, pr.ID, 20)
				if err != nil {
					return "", err
				}
				var b strings.Builder
				for _, r := range runs {
					res := "done"
					if !r.OK {
						res = "failed: " + r.ErrorText
					}
					fmt.Fprintf(&b, "- %s %s from %s by %s: %s (%d ms)\n", r.At.Format("2006-01-02 15:04"), r.Function, r.Source, r.By, res, r.DurationMS)
				}
				if b.Len() == 0 {
					return "No script has run here.", nil
				}
				return b.String(), nil
			}},
	}
}
