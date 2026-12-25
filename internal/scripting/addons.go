package scripting

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/Embernet-ai/hearth/internal/audit"
)

// An add-on is a script project an organization's admin published. People install it and grant it the scopes they choose out of the ones it declares;
// after that its onInstall and onOpen run for them, its menus appear in the sheets and documents of the kinds it runs in, and the functions it defines
// work in their cells. It runs as the person, with their grants, in a runtime of its own, with its own small store.

// Add-on kinds of file.
const (
	RunsInSheet    = "sheet"
	RunsInDocument = "document"
)

// Addon is what the list shows.
type Addon struct {
	ID          string    `json:"id"`
	Name        string    `json:"name"`
	Description string    `json:"description"`
	Version     int       `json:"version"`
	RunsIn      []string  `json:"runsIn"`
	Scopes      []string  `json:"scopes"`
	Installed   bool      `json:"installed"`
	Granted     []string  `json:"granted,omitempty"`
	Withdrawn   bool      `json:"withdrawn,omitempty"`
	PublishedBy string    `json:"publishedBy,omitempty"`
	UpdatedAt   time.Time `json:"updatedAt"`
	// Files is the add-on's code; the list sends it so the person reads what they install.
	Files []File `json:"files,omitempty"`
}

func runsInValid(rs []string) bool {
	if len(rs) == 0 {
		return false
	}
	for _, r := range rs {
		if r != RunsInSheet && r != RunsInDocument {
			return false
		}
	}
	return true
}

// kindRunsIn is the add-on word for a document kind.
func kindRunsIn(kind string) string {
	if kind == "sheet" {
		return RunsInSheet
	}
	return RunsInDocument
}

// Publish makes an add-on of a project's files, or a new version of the one with that name.
func (s *Store) Publish(ctx context.Context, orgID, publisher, name, description string, runsIn, scopes []string, files []File) (*Addon, error) {
	name = strings.TrimSpace(name)
	if name == "" || len(name) > 80 || len(description) > 500 || !runsInValid(runsIn) {
		return nil, fmt.Errorf("%w: an add-on has a name, a description and where it runs", ErrBad)
	}
	for _, sc := range scopes {
		if !ValidScope(sc) {
			return nil, fmt.Errorf("%w: %q is not a scope", ErrBad, sc)
		}
	}
	if err := ValidFiles(files); err != nil {
		return nil, err
	}
	fj, _ := json.Marshal(files)
	a := &Addon{Name: name, Description: description, RunsIn: runsIn, Scopes: scopes}
	if a.Scopes == nil {
		a.Scopes = []string{}
	}
	err := s.db.QueryRow(ctx, `INSERT INTO addons (org_id, name, description, runs_in, scopes, files, published_by) VALUES ($1,$2,$3,$4,$5,$6,$7)
		ON CONFLICT (org_id, name) DO UPDATE SET description=EXCLUDED.description, runs_in=EXCLUDED.runs_in, scopes=EXCLUDED.scopes, files=EXCLUDED.files,
		    published_by=EXCLUDED.published_by, version=addons.version+1, updated_at=now(), withdrawn_at=NULL
		RETURNING id, version, updated_at`, orgID, name, description, runsIn, a.Scopes, fj, publisher).Scan(&a.ID, &a.Version, &a.UpdatedAt)
	return a, err
}

// Addons lists the organization's add-ons with whether the person has installed each.
func (s *Store) Addons(ctx context.Context, orgID, principal string, withFiles bool) ([]*Addon, error) {
	rows, err := s.db.Query(ctx, `SELECT a.id, a.name, a.description, a.version, a.runs_in, a.scopes, a.updated_at, a.withdrawn_at IS NOT NULL, a.files, COALESCE(p.display_name,''),
		i.principal_id IS NOT NULL, COALESCE(i.scopes, '{}')
		FROM addons a LEFT JOIN addon_installs i ON i.addon_id = a.id AND i.principal_id = $2
		LEFT JOIN principals p ON p.id = a.published_by WHERE a.org_id=$1 ORDER BY a.name`, orgID, principal)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []*Addon
	for rows.Next() {
		var a Addon
		var fj []byte
		if err := rows.Scan(&a.ID, &a.Name, &a.Description, &a.Version, &a.RunsIn, &a.Scopes, &a.UpdatedAt, &a.Withdrawn, &fj, &a.PublishedBy, &a.Installed, &a.Granted); err != nil {
			return nil, err
		}
		if withFiles {
			_ = json.Unmarshal(fj, &a.Files)
		}
		out = append(out, &a)
	}
	return out, rows.Err()
}

// Withdraw takes an add-on off the list; people who installed it keep nothing running, since a withdrawn add-on does not run.
func (s *Store) Withdraw(ctx context.Context, orgID, id string) error {
	tag, err := s.db.Exec(ctx, `UPDATE addons SET withdrawn_at=now() WHERE id=$1 AND org_id=$2 AND withdrawn_at IS NULL`, id, orgID)
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		return ErrNotFound
	}
	return nil
}

// Install records that a person installed an add-on with the scopes they chose, which must be among the ones it declares.
func (s *Store) Install(ctx context.Context, orgID, principal, id string, scopes []string, hosts ...string) (*Addon, error) {
	var a Addon
	err := s.db.QueryRow(ctx, `SELECT id, name, version, scopes, runs_in FROM addons WHERE id=$1 AND org_id=$2 AND withdrawn_at IS NULL`, id, orgID).Scan(&a.ID, &a.Name, &a.Version, &a.Scopes, &a.RunsIn)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	declared := map[string]bool{}
	for _, sc := range a.Scopes {
		declared[sc] = true
	}
	if scopes == nil {
		scopes = []string{}
	}
	for _, sc := range scopes {
		if !declared[sc] {
			return nil, fmt.Errorf("%w: this add-on does not ask for %q", ErrBad, sc)
		}
	}
	hosts = cleanHosts(hosts)
	_, err = s.db.Exec(ctx, `INSERT INTO addon_installs (addon_id, principal_id, version, scopes, hosts) VALUES ($1,$2,$3,$4,$5)
		ON CONFLICT (addon_id, principal_id) DO UPDATE SET version=EXCLUDED.version, scopes=EXCLUDED.scopes, hosts=EXCLUDED.hosts`, id, principal, a.Version, scopes, hosts)
	a.Granted = scopes
	return &a, err
}

// Uninstall removes an add-on for a person.
func (s *Store) Uninstall(ctx context.Context, orgID, principal, id string) error {
	tag, err := s.db.Exec(ctx, `DELETE FROM addon_installs WHERE principal_id=$2 AND addon_id=$1 AND addon_id IN (SELECT id FROM addons WHERE org_id=$3)`, id, principal, orgID)
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		return ErrNotFound
	}
	// the person's schedules of this add-on go with it
	_, err = s.db.Exec(ctx, `DELETE FROM script_triggers WHERE addon_id=$1 AND principal_id=$2`, id, principal)
	return err
}

// installed is an add-on a person has installed, ready to run.
type installed struct {
	Addon
	files []File
	scope map[string]bool
	hosts []string
}

// InstalledFor lists the person's installed, current add-ons that run in a kind of file.
func (s *Store) installedFor(ctx context.Context, orgID, principal, kind string) ([]*installed, error) {
	rows, err := s.db.Query(ctx, `SELECT a.id, a.name, a.version, a.runs_in, a.files, i.scopes, i.hosts FROM addon_installs i JOIN addons a ON a.id = i.addon_id
		WHERE i.principal_id=$2 AND a.org_id=$1 AND a.withdrawn_at IS NULL AND $3 = ANY(a.runs_in) ORDER BY a.name`, orgID, principal, kindRunsIn(kind))
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []*installed
	for rows.Next() {
		var x installed
		var fj []byte
		var scopes []string
		if err := rows.Scan(&x.ID, &x.Name, &x.Version, &x.RunsIn, &fj, &scopes, &x.hosts); err != nil {
			return nil, err
		}
		_ = json.Unmarshal(fj, &x.files)
		x.scope = map[string]bool{}
		for _, sc := range scopes {
			x.scope[sc] = true
		}
		out = append(out, &x)
	}
	return out, rows.Err()
}

// addonOwner is the id an add-on's store is kept under for one person: stable, and not any project's.
func addonOwner(addonID, principal string) string {
	return uuid.NewSHA1(uuid.NameSpaceOID, []byte("addon:"+addonID+":"+principal)).String()
}

// RunAddon runs a function of an installed add-on as the person.
func (s *Service) RunAddon(ctx context.Context, in RunInput, addonID string) (*Outcome, error) {
	h := s.host(in.Doc, in.UserName, "", nil)
	if err := h.Open(ctx); err != nil {
		return nil, err
	}
	list, err := s.Store.installedFor(ctx, in.Doc.OrgID, in.Doc.Principal, h.st.Kind)
	if err != nil {
		return nil, err
	}
	var ad *installed
	for _, x := range list {
		if x.ID == addonID {
			ad = x
		}
	}
	if ad == nil {
		return nil, ErrNotFound
	}
	return s.runInstalled(ctx, h, ad, in)
}

func (s *Service) runInstalled(ctx context.Context, h *DocHost, ad *installed, in RunInput) (*Outcome, error) {
	h.Project = addonOwner(ad.ID, in.Doc.Principal)
	h.Hosts = ad.hosts
	allowed := ad.scope
	if in.Simple {
		allowed = map[string]bool{}
		for _, sc := range []string{ScopeDocRead, ScopeDocWrite, ScopeUI} {
			if ad.scope[sc] {
				allowed[sc] = true
			}
		}
	}
	lim := LimitsMenu
	if in.Source == SrcOpen || in.Source == SrcEdit || in.Source == SrcChange || in.Source == SrcTime || in.Source == SrcAddon {
		lim = LimitsTrigger
	}
	res := Run(ctx, Request{Files: ad.files, Function: in.Function, Args: in.Args, Granted: allowed, Host: h, Limits: lim})
	out := &Outcome{Result: res}
	if res.Err == nil {
		n, cerr := h.Commit(ctx)
		out.Applied = n
		if cerr != nil {
			out.Err = &RunError{Kind: ErrKindScript, Message: "the document could not take the add-on's changes: " + cerr.Error()}
		}
	}
	for sc := range ad.scope {
		out.Granted = append(out.Granted, sc)
	}
	_ = s.Store.RecordRun(ctx, in.Doc.OrgID, "", ad.ID, in.Doc.DocID, in.Doc.Principal, in.Function, SrcAddon, out.Result)
	_ = audit.Record(ctx, s.db, audit.Entry{OrgID: in.Doc.OrgID, ActorID: in.Doc.Principal, Action: "addon.run", EntityType: "document", EntityID: in.Doc.DocID,
		After: map[string]any{"addon": ad.Name, "function": in.Function, "source": in.Source, "ok": out.Err == nil}})
	return out, nil
}

// AddonEvent runs the installed add-ons' reserved function for an event (onInstall, onOpen, onEdit), for the person, and returns what each did. Their
// menus are tagged with the add-on that made them, so choosing an item runs that add-on's function.
func (s *Service) AddonEvent(ctx context.Context, in RunInput, event string, data map[string]any) ([]*AddonOutcome, error) {
	h := &DocHost{Eng: s.Eng, Store: s.Store, Ctx: in.Doc, UserName: in.UserName}
	if err := h.Open(ctx); err != nil {
		return nil, err
	}
	list, err := s.Store.installedFor(ctx, in.Doc.OrgID, in.Doc.Principal, h.st.Kind)
	if err != nil || len(list) == 0 {
		return nil, err
	}
	fn := map[string]string{EventOpen: "onOpen", EventEdit: "onEdit", "install": "onInstall"}[event]
	if fn == "" {
		return nil, nil
	}
	arg := map[string]any{"user": map[string]string{"name": in.UserName, "id": in.Doc.Principal}}
	for k, v := range data {
		arg[k] = v
	}
	var outs []*AddonOutcome
	for _, ad := range list {
		has := false
		for _, f := range Functions(ad.files) {
			if f == fn {
				has = true
			}
		}
		if !has {
			continue
		}
		hh := s.host(in.Doc, in.UserName, "", ad.hosts)
		if err := hh.Open(ctx); err != nil {
			return outs, err
		}
		ri := in
		ri.Function, ri.Args, ri.Source, ri.Simple = fn, []any{arg}, event, true
		o, err := s.runInstalled(ctx, hh, ad, ri)
		if err != nil {
			return outs, err
		}
		outs = append(outs, &AddonOutcome{AddonID: ad.ID, Name: ad.Name, Outcome: o})
	}
	return outs, nil
}

// AddonOutcome is one add-on's run for an event.
type AddonOutcome struct {
	AddonID string
	Name    string
	*Outcome
}

// addonCustom finds a custom function among the person's installed add-ons.
func (s *Service) addonCustom(ctx context.Context, doc DocContext, kind string) ([]*installed, error) {
	return s.Store.installedFor(ctx, doc.OrgID, doc.Principal, kind)
}

// CheckAddonFunction says whether a person can schedule a function of an add-on in a file: they installed it, it runs in this kind of file, and it defines the function.
func (s *Service) CheckAddonFunction(ctx context.Context, doc DocContext, addonID, fn string) error {
	h := s.host(doc, "", "", nil)
	if err := h.Open(ctx); err != nil {
		return err
	}
	list, err := s.Store.installedFor(ctx, doc.OrgID, doc.Principal, h.st.Kind)
	if err != nil {
		return err
	}
	for _, x := range list {
		if x.ID != addonID {
			continue
		}
		for _, f := range Functions(x.files) {
			if f == fn {
				return nil
			}
		}
		return fmt.Errorf("%w: %s has no function %s", ErrBad, x.Name, fn)
	}
	return fmt.Errorf("%w: install the add-on first", ErrBad)
}
