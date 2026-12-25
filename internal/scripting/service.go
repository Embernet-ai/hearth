package scripting

import (
	"context"
	"errors"
	"regexp"
	"sort"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/Embernet-ai/hearth/internal/audit"
	"github.com/Embernet-ai/hearth/internal/collab"
	"github.com/Embernet-ai/hearth/internal/docs"
	"github.com/Embernet-ai/hearth/internal/safefetch"
)

// Service runs scripts for people and keeps the record.
type Service struct {
	db    *pgxpool.Pool
	Store *Store
	Eng   *collab.Engine

	subjects SubjectsFunc
	limit    rate
	docs     *docs.Service
	gate     *gate
	fetch    *safefetch.Fetcher
}

// WithRecords lets scripts read and make Hearth records, as the person running them.
func (s *Service) WithRecords(d *docs.Service) *Service { s.docs = d; return s }

// WithFetcher lets scripts get web addresses on the hosts a person allowed.
func (s *Service) WithFetcher(f *safefetch.Fetcher) *Service { s.fetch = f; return s }

// host builds the bridge for one run.
func (s *Service) host(doc DocContext, userName, project string, hosts []string) *DocHost {
	return &DocHost{Eng: s.Eng, Store: s.Store, Ctx: doc, Project: project, UserName: userName, Docs: s.docs, Fetch: s.fetch, Hosts: hosts}
}

// NewService is the service over the pool and the collaboration engine.
func NewService(db *pgxpool.Pool, eng *collab.Engine) *Service {
	return &Service{db: db, Store: NewStore(db), Eng: eng, gate: defaultGate()}
}

// Sources a run can come from. A trigger has fewer rights than a person at the menu: Google's simple triggers use only the open file and the
// screen, so the same here.
const (
	SrcEditor = "editor"
	SrcMenu   = "menu"
	SrcDialog = "dialog"
	SrcOpen   = "open"
	SrcEdit   = "edit"
	SrcChange = "change"
	SrcTime   = "time"
	SrcCustom = "custom"
	SrcAddon  = "addon"
)

// RunInput is one run asked for.
type RunInput struct {
	Doc      DocContext
	UserName string
	Function string
	Args     []any
	Source   string
	// Simple limits the run to the open file and the screen (a trigger that was never set up by a person).
	Simple bool
}

// Outcome is what a run did.
type Outcome struct {
	Result
	// Applied is how many edits reached the sheet.
	Applied int `json:"applied"`
	// Granted lists the scopes the person has granted this project, so the page knows what to ask for.
	Granted []string `json:"granted"`
}

// Run runs one function of the document's project as the person.
func (s *Service) Run(ctx context.Context, in RunInput) (*Outcome, error) {
	proj, err := s.Store.Project(ctx, in.Doc.OrgID, in.Doc.DocID)
	if err != nil {
		return nil, err
	}
	granted, err := s.Store.Grants(ctx, proj.ID, in.Doc.Principal)
	if err != nil {
		return nil, err
	}
	allowed := granted
	if in.Simple {
		allowed = map[string]bool{}
		for _, sc := range []string{ScopeDocRead, ScopeDocWrite, ScopeUI} {
			if granted[sc] {
				allowed[sc] = true
			}
		}
	}
	hosts, _ := s.Store.Hosts(ctx, proj.ID, in.Doc.Principal)
	h := s.host(in.Doc, in.UserName, proj.ID, hosts)
	if err := h.Open(ctx); err != nil {
		return nil, err
	}
	lim := LimitsMenu
	if in.Source == SrcOpen || in.Source == SrcEdit || in.Source == SrcChange || in.Source == SrcTime {
		lim = LimitsTrigger
	}
	if in.Source == SrcCustom {
		lim = LimitsFunc
	}
	res := Run(ctx, Request{Files: proj.Files, Function: in.Function, Args: in.Args, Granted: allowed, Host: h, Limits: lim})
	out := &Outcome{Result: res}
	// the edits of a run that failed are not sent: a script that stops halfway leaves the sheet as it was
	if res.Err == nil {
		n, cerr := h.Commit(ctx)
		out.Applied = n
		if cerr != nil {
			msg := "the sheet could not take the script's changes: " + cerr.Error()
			if errors.Is(cerr, collab.ErrLocked) {
				msg = "this document is locked for signatures"
			}
			out.Err = &RunError{Kind: ErrKindScript, Message: msg}
		}
	}
	for sc := range granted {
		out.Granted = append(out.Granted, sc)
	}
	sort.Strings(out.Granted)
	_ = s.Store.RecordRun(ctx, in.Doc.OrgID, proj.ID, "", in.Doc.DocID, in.Doc.Principal, in.Function, in.Source, out.Result)
	ok := out.Err == nil
	_ = audit.Record(ctx, s.db, audit.Entry{OrgID: in.Doc.OrgID, ActorID: in.Doc.Principal, Action: "script.run", EntityType: "document", EntityID: in.Doc.DocID,
		After: map[string]any{"function": in.Function, "source": in.Source, "ok": ok, "calls": out.Calls, "durationMs": out.Duration.Milliseconds(), "edits": out.Applied}})
	return out, nil
}

var funcRE = regexp.MustCompile(`(?m)^\s*(?:async\s+)?function\s+([A-Za-z_$][A-Za-z0-9_$]*)\s*\(`)

// Functions lists the top level functions of a project, for the Run picker. A name ending in an underscore is private, as in Apps Script.
func Functions(files []File) []string {
	seen := map[string]bool{}
	var out []string
	for _, f := range files {
		for _, m := range funcRE.FindAllStringSubmatch(f.Code, -1) {
			n := m[1]
			if n[len(n)-1] == '_' || seen[n] {
				continue
			}
			seen[n] = true
			out = append(out, n)
		}
	}
	sort.Strings(out)
	return out
}
