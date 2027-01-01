// Package api is the public REST interface, and it has no privileged back
// door.
//
// # The whole design
//
// Every handler here resolves a token to a principal, builds that principal's
// subject set with the same call the session middleware uses, and then calls
// the same service method the HTML page calls. There is no "internal" variant,
// no service account, and no bypass flag.
//
// That is why "the API refuses what the interface refuses, for the same
// caller" is true by construction rather than by a check somebody remembered
// to write into each endpoint. The way that claim usually stops being true is
// an endpoint added in a hurry that reaches for the database directly, and the
// interface this package holds does not offer a method that would let one.
//
// # Why a token belongs to a person
//
// An API token acts AS somebody. It is not a second identity with its own
// permissions, because the moment it is, two people have to be kept in step
// and one of them is a row nobody looks at. Somebody who leaves and is
// suspended takes their tokens with them, which is the behaviour an auditor
// asks about first.
package api

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/Embernet-ai/hearth/internal/agents"
	"github.com/Embernet-ai/hearth/internal/auth"
	"github.com/Embernet-ai/hearth/internal/calendar"
	"github.com/Embernet-ai/hearth/internal/core"
	"github.com/Embernet-ai/hearth/internal/crm"
	"github.com/Embernet-ai/hearth/internal/docs"
	"github.com/Embernet-ai/hearth/internal/machine"
	"github.com/Embernet-ai/hearth/internal/maint"
	"github.com/Embernet-ai/hearth/internal/remotearchive"
	"github.com/Embernet-ai/hearth/internal/schedule"
	"github.com/Embernet-ai/hearth/internal/scripting"
	"github.com/Embernet-ai/hearth/internal/timelog"
	"github.com/Embernet-ai/hearth/internal/timeoff"
	"github.com/Embernet-ai/hearth/internal/userzone"
)

var (
	ErrNoToken  = errors.New("api: no valid token")
	ErrNotFound = errors.New("api: not found")
	ErrInvalid  = errors.New("api: that request cannot be answered")
)

// Scopes. Two, and the grants underneath are the real answer.
const (
	ScopeRead  = "read"
	ScopeWrite = "write"
)

// Scopes in the order the form offers them.
var Scopes = []string{ScopeRead, ScopeWrite}

// Token is a credential belonging to a person.
type Token struct {
	ID          string
	OrgID       string
	PrincipalID string
	OwnerName   string
	Name        string
	Scopes      []string
	CreatedAt   time.Time
	LastUsedAt  *time.Time
	ExpiresAt   *time.Time
	// Secret exists once, on the call that minted it.
	Secret string
}

// Can reports whether this token carries a scope. Write implies read, for the
// same reason it does for agents: a write endpoint reads the current version
// first, and a token that cannot is a token that cannot write.
func (t Token) Can(scope string) bool {
	for _, s := range t.Scopes {
		if s == scope || (s == ScopeWrite && scope == ScopeRead) {
			return true
		}
	}
	return false
}

// Caller is an authenticated request, ready to be checked exactly like a
// session.
type Caller struct {
	OrgID       string
	PrincipalID string
	Name        string
	TokenID     string
	Scopes      []string
	Subjects    core.Subjects
}

func (c *Caller) Can(scope string) bool { return Token{Scopes: c.Scopes}.Can(scope) }

// Subjects resolves a principal's permission subjects.
type Subjects interface {
	SubjectsFor(ctx context.Context, orgID, principalID string) (core.Subjects, error)
}

// Spine is the slice of the product the endpoints reach.
//
// Every method takes a subject set. That is not a convention, it is the
// mechanism: there is no method on this interface that could be called without
// one, so an endpoint that skips the permission check cannot be written here
// without changing this declaration, which is the sort of change somebody
// notices in review.
type Spine interface {
	Get(ctx context.Context, orgID string, actor core.Subjects, id string) (*docs.Document, error)
	GetAsSystem(ctx context.Context, orgID, id string) (*docs.Document, error)
	List(ctx context.Context, orgID string, actor core.Subjects, p docs.ListParams) ([]*docs.Document, error)
	Create(ctx context.Context, orgID string, actor core.Subjects, p docs.CreateParams) (*docs.Document, error)
	CreateAsAgent(ctx context.Context, orgID string, actor core.Subjects, p docs.CreateParams) (*docs.Document, error)
	Update(ctx context.Context, orgID string, actor core.Subjects, id string, p docs.UpdateParams) (*docs.Document, error)
	Delete(ctx context.Context, orgID string, actor core.Subjects, id string) error
	DiscardIfBlank(ctx context.Context, orgID string, actor core.Subjects, id string) (bool, error)
	Unarchive(ctx context.Context, orgID string, actor core.Subjects, id string) (string, error)
	ArchivedList(ctx context.Context, orgID string, actor core.Subjects, kind string, limit int) ([]docs.Archived, error)
	Assign(ctx context.Context, orgID string, actor core.Subjects, docID string, assigneeIDs []string, primary string) error
	Attachments(ctx context.Context, orgID string, actor core.Subjects, docID string) ([]docs.Attachment, error)
	RemoveAttachment(ctx context.Context, orgID string, actor core.Subjects, docID, fileID string) error
	RestoreAttachment(ctx context.Context, orgID string, actor core.Subjects, docID, fileID string) error
	RemovedAttachments(ctx context.Context, orgID string, actor core.Subjects, docID string) ([]docs.Attachment, error)
	ServiceHistory(ctx context.Context, orgID string, actor core.Subjects, f docs.ServiceFilter) ([]*docs.ServiceRecord, error)
	Search(ctx context.Context, orgID string, actor core.Subjects, q docs.Query) ([]*docs.Row, error)
}

type Service struct {
	db *pgxpool.Pool
	// zones is the zone each person reads their clock in: a time an assistant is given with no zone is on the clock of the person it acts for.
	zones *userzone.Service
	// federated takes a Vord access token in place of an API token (Halyard signs in with Vord). Nil leaves only API tokens. See WithFederated.
	federated Federated
	// pictureBase and pictureIssuer are WithPictures: where pictures are served and whose subjects name them. Empty leaves that route 404.
	pictureBase, pictureIssuer string
	subjects                   Subjects
	docs                       Spine
	// openPub speaks to one person's live stream (WithHalyardOpen), for the tools that open a file in their Halyard.
	openPub func(person, name, data string)
	// rich is the editing layer for rich documents (WithRich): their text read, added to and replaced the way the editor edits them. Nil leaves those routes 404.
	rich RichEditor
	// crmStore and sales are the CRM endpoints' services (WithCRM). Nil leaves
	// those routes answering 404.
	crmStore crm.Store
	sales    crm.Sales
	// time is the admin time removal (WithTime). Nil leaves that route 404.
	time timelog.Store
	// timeoff is the time off routes and tools (WithTimeOff). Nil leaves them 404.
	timeoff timeoff.Store
	// sched is the scheduling and time clock routes and tools (WithSchedule). Nil leaves them 404.
	sched schedule.Store
	// machine is The Machine's routes and tools (WithMachine). Nil leaves them 404.
	machine *machine.Service
	// spaces is the space routes (WithSpaces). Nil leaves them 404.
	spaces SpaceStore
	// fileStore and attacher are WithFiles: the file routes. Nil leaves them 404.
	fileStore FileStore
	attacher  Attacher
	// comments is the document comment thread (WithComments). Nil leaves those tools off.
	comments Commenter
	// calendar is the calendar tools' store (WithCalendar). Nil leaves them off.
	calendar calendar.Store
	// calls and maint are archive and restore for logged calls and schedules (WithCalls, WithMaint).
	calls CallLog
	maint maint.Store
	// remote is archive and restore for forms, marketing and social (WithRemoteArchive).
	remote *remotearchive.Service
	// formsApp, socialApp and marketingApp are the tools for those apps (WithFormsApp and the like).
	formsApp     FormsClient
	socialApp    SocialClient
	marketingApp MarketingClient
	// blocks is the block list tools (WithBlocklist). Nil leaves them off.
	blocks BlockStore
	// scripts is the script tools (WithScripts). Nil leaves them off.
	scripts *scripting.Service
	// ws is the workspace tools (WithWorkspace). Nil leaves them off.
	ws WorkspaceStore
	// mbx is the mail tools (WithMailbox). Nil leaves them off.
	mbx MailStore
	// admin and archiveKinds are the settings kinds the archive tools take (WithAdmin, WithArchive).
	admin        AdminChecker
	archiveKinds map[string]ArchiveKind
}

func New(db *pgxpool.Pool, s Subjects, d Spine) *Service {
	return &Service{db: db, subjects: s, docs: d, zones: userzone.New(db)}
}

// zoneOf is the zone of the person an assistant call acts for (the company's for an agent that is nobody's).
func (s *Service) zoneOf(ctx context.Context, c *agents.Caller) *time.Location {
	return s.zones.Of(ctx, c.AgentID)
}

// -----------------------------------------------------------------------------
// Tokens
// -----------------------------------------------------------------------------

// Mint issues a token that acts as one person.
func (s *Service) Mint(ctx context.Context, orgID, principalID, name string,
	scopes []string, ttl time.Duration) (*Token, error) {
	return s.mint(ctx, orgID, principalID, name, scopes, ttl, "api")
}

func (s *Service) mint(ctx context.Context, orgID, principalID, name string,
	scopes []string, ttl time.Duration, kind string) (*Token, error) {

	name = strings.TrimSpace(name)
	if name == "" {
		return nil, fmt.Errorf("%w: a token needs a name so it can be revoked "+
			"without guessing which one it is", ErrInvalid)
	}
	// A guest is outside the company and uses the web app only: no token, so no API and no assistant through one.
	var guest bool
	if err := s.db.QueryRow(ctx, `SELECT guest FROM principals WHERE id = $1 AND org_id = $2`, principalID, orgID).Scan(&guest); err == nil && guest {
		return nil, fmt.Errorf("%w: a guest account does not use the API", ErrInvalid)
	}
	clean := make([]string, 0, 2)
	for _, sc := range scopes {
		if sc == ScopeRead || sc == ScopeWrite {
			clean = append(clean, sc)
		}
	}
	if len(clean) == 0 {
		clean = []string{ScopeRead}
	}

	raw := make([]byte, 32)
	if _, err := rand.Read(raw); err != nil {
		return nil, fmt.Errorf("api: generate token: %w", err)
	}
	// The prefix makes a leaked token recognisable in a log or a repository
	// scan as something to revoke rather than as noise.
	secret := "hearth_api_" + base64.RawURLEncoding.EncodeToString(raw)
	sum := sha256.Sum256([]byte(secret))

	t := &Token{
		ID: uuid.NewString(), OrgID: orgID, PrincipalID: principalID,
		Name: name, Scopes: clean, Secret: secret,
	}
	var expires *time.Time
	if ttl > 0 {
		e := time.Now().Add(ttl)
		expires, t.ExpiresAt = &e, &e
	}
	if err := s.db.QueryRow(ctx, `
		INSERT INTO api_tokens (id, org_id, principal_id, name, hash, scopes, expires_at, kind)
		VALUES ($1,$2,$3,$4,$5,$6,$7,$8) RETURNING created_at`,
		t.ID, orgID, principalID, name, sum[:], clean, expires, kind).Scan(&t.CreatedAt); err != nil {
		return nil, fmt.Errorf("api: mint: %w", err)
	}
	return t, nil
}

// Revoke stops a token.
func (s *Service) Revoke(ctx context.Context, orgID, id string) error {
	ct, err := s.db.Exec(ctx,
		`UPDATE api_tokens SET revoked_at=now() WHERE id=$1 AND org_id=$2 AND revoked_at IS NULL`,
		id, orgID)
	if err != nil {
		return fmt.Errorf("api: revoke: %w", err)
	}
	if ct.RowsAffected() == 0 {
		return ErrNotFound
	}
	return nil
}

// Tokens lists the live credentials in an org.
func (s *Service) Tokens(ctx context.Context, orgID string) ([]*Token, error) {
	rows, err := s.db.Query(ctx, `
		SELECT t.id::text, t.principal_id::text, COALESCE(p.display_name,''), t.name,
		       t.scopes, t.created_at, t.last_used_at, t.expires_at
		FROM api_tokens t
		JOIN principals p ON p.id = t.principal_id
		WHERE t.org_id = $1 AND t.revoked_at IS NULL
		ORDER BY p.display_name, t.name`, orgID)
	if err != nil {
		return nil, fmt.Errorf("api: list tokens: %w", err)
	}
	defer rows.Close()

	var out []*Token
	for rows.Next() {
		t := &Token{OrgID: orgID}
		if err := rows.Scan(&t.ID, &t.PrincipalID, &t.OwnerName, &t.Name, &t.Scopes,
			&t.CreatedAt, &t.LastUsedAt, &t.ExpiresAt); err != nil {
			return nil, fmt.Errorf("api: scan token: %w", err)
		}
		out = append(out, t)
	}
	return out, rows.Err()
}

// TokensOf lists the live personal API tokens of one person, and only theirs. Phone devices are not listed: they are the
// phone's own sign-in, ended from Notification settings.
func (s *Service) TokensOf(ctx context.Context, orgID, principalID string) ([]*Token, error) {
	rows, err := s.db.Query(ctx, `
		SELECT t.id::text, COALESCE(p.display_name,''), t.name, t.scopes, t.created_at, t.last_used_at, t.expires_at
		FROM api_tokens t
		JOIN principals p ON p.id = t.principal_id
		WHERE t.org_id = $1 AND t.principal_id = $2 AND t.kind = 'api' AND t.revoked_at IS NULL
		ORDER BY t.created_at DESC`, orgID, principalID)
	if err != nil {
		return nil, fmt.Errorf("api: list own tokens: %w", err)
	}
	defer rows.Close()

	var out []*Token
	for rows.Next() {
		t := &Token{OrgID: orgID, PrincipalID: principalID}
		if err := rows.Scan(&t.ID, &t.OwnerName, &t.Name, &t.Scopes, &t.CreatedAt, &t.LastUsedAt, &t.ExpiresAt); err != nil {
			return nil, fmt.Errorf("api: scan own token: %w", err)
		}
		out = append(out, t)
	}
	return out, rows.Err()
}

// RevokeOwn stops one of a person's own tokens. Somebody else's token, or one that is already revoked, is ErrNotFound, so
// the answer never says whether a token id exists for another person.
func (s *Service) RevokeOwn(ctx context.Context, orgID, principalID, id string) error {
	ct, err := s.db.Exec(ctx,
		`UPDATE api_tokens SET revoked_at=now()
		 WHERE id::text=$1 AND org_id=$2 AND principal_id=$3 AND kind='api' AND revoked_at IS NULL`,
		id, orgID, principalID)
	if err != nil {
		return fmt.Errorf("api: revoke own: %w", err)
	}
	if ct.RowsAffected() == 0 {
		return ErrNotFound
	}
	return nil
}

// Authenticate resolves a bearer token to a caller.
//
// The principal's status is checked here on every call, not cached. Somebody
// who leaves and is suspended has to lose their tokens on the next request
// rather than on the next restart, and that is the first thing an auditor asks
// about.
// Federated turns a Vord access token into the person it belongs to. The token has been verified, its client and role checked and its
// identity linked to a Hearth account by the time this answers; ErrNoBearer means it is not good.
type Federated interface {
	Resolve(ctx context.Context, header string) (orgID, principalID string, canWrite bool, err error)
}

// WithFederated lets the API take a Vord access token (a JWT) as well as an API token.
func (s *Service) WithFederated(f Federated) *Service { s.federated = f; return s }

func (s *Service) fromFederated(ctx context.Context, header string) (*Caller, error) {
	org, principal, _, err := s.federated.Resolve(ctx, header)
	if errors.Is(err, auth.ErrNoBearer) {
		return nil, ErrNoToken
	}
	if err != nil {
		return nil, fmt.Errorf("api: federated: %w", err)
	}
	c := &Caller{OrgID: org, PrincipalID: principal, Scopes: []string{ScopeRead, ScopeWrite}}
	var status string
	if err := s.db.QueryRow(ctx, `SELECT COALESCE(display_name,''), status FROM principals WHERE id=$1 AND NOT guest`, principal).Scan(&c.Name, &status); err != nil || status != "active" {
		if err != nil && !errors.Is(err, pgx.ErrNoRows) {
			return nil, fmt.Errorf("api: federated: %w", err)
		}
		return nil, ErrNoToken
	}
	subjects, err := s.subjects.SubjectsFor(ctx, org, principal)
	if err != nil {
		return nil, fmt.Errorf("api: subjects: %w", err)
	}
	c.Subjects = subjects
	return c, nil
}

func (s *Service) Authenticate(ctx context.Context, header string) (*Caller, error) {
	secret := strings.TrimSpace(strings.TrimPrefix(header, "Bearer "))
	if secret == "" {
		return nil, ErrNoToken
	}
	if s.federated != nil && strings.HasPrefix(secret, "eyJ") {
		return s.fromFederated(ctx, header)
	}
	sum := sha256.Sum256([]byte(secret))

	c := &Caller{}
	var status string
	err := s.db.QueryRow(ctx, `
		SELECT t.id::text, t.org_id::text, t.principal_id::text,
		       COALESCE(p.display_name,''), t.scopes, p.status
		FROM api_tokens t
		JOIN principals p ON p.id = t.principal_id
		WHERE t.hash = $1 AND t.revoked_at IS NULL AND NOT p.guest
		  AND (t.expires_at IS NULL OR t.expires_at > now())`, sum[:]).
		Scan(&c.TokenID, &c.OrgID, &c.PrincipalID, &c.Name, &c.Scopes, &status)
	switch {
	case errors.Is(err, pgx.ErrNoRows):
		return nil, ErrNoToken
	case err != nil:
		return nil, fmt.Errorf("api: authenticate: %w", err)
	}
	if status != "active" {
		return nil, ErrNoToken
	}

	// The same call the session middleware makes. Not a copy of it: the same
	// one, so a change to how subjects are computed cannot apply to the
	// interface and not to the API.
	subjects, err := s.subjects.SubjectsFor(ctx, c.OrgID, c.PrincipalID)
	if err != nil {
		return nil, fmt.Errorf("api: subjects: %w", err)
	}
	c.Subjects = subjects

	_, _ = s.db.Exec(ctx, `UPDATE api_tokens SET last_used_at=now() WHERE id=$1`, c.TokenID)
	return c, nil
}

// -----------------------------------------------------------------------------
// The endpoints
// -----------------------------------------------------------------------------

// WithDocs makes the endpoints read and write documents through the store the
// pages use. On the EmberOps back end that is the one that sends every write on
// to EmberOps; without it an API write changes Hearth's own row only and the
// next read shows EmberOps's older record over it.
func (s *Service) WithDocs(d Spine) *Service {
	s.docs = d
	return s
}

// RichEditor reads and edits the text of a rich document through the collaborative editing layer, so people with it open see the change arrive.
type RichEditor interface {
	APIText(ctx context.Context, orgID string, actor core.Subjects, docID string) (string, error)
	APIAppend(ctx context.Context, orgID string, actor core.Subjects, docID, text string) (int64, error)
	APIReplace(ctx context.Context, orgID string, actor core.Subjects, docID, find, with string, all bool) (int64, int, error)
}

// WithRich turns on the document text routes.
func (s *Service) WithRich(r RichEditor) *Service {
	s.rich = r
	return s
}

// Routes returns the API handler, already authenticated.
func (s *Service) Routes() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /v1/documents", s.list)
	mux.HandleFunc("GET /v1/people", s.people)
	mux.HandleFunc("POST /v1/documents", s.create)
	mux.HandleFunc("GET /v1/documents/{id}", s.get)
	mux.HandleFunc("PATCH /v1/documents/{id}", s.update)
	mux.HandleFunc("DELETE /v1/documents/{id}", s.remove)
	mux.HandleFunc("POST /v1/documents/{id}/discard-empty", s.discardEmpty)
	mux.HandleFunc("GET /v1/documents/{id}/text", s.docText)
	mux.HandleFunc("POST /v1/documents/{id}/append", s.docAppend)
	mux.HandleFunc("POST /v1/documents/{id}/replace", s.docReplace)
	mux.HandleFunc("GET /v1/export", s.export)
	mux.HandleFunc("GET /v1/whoami", s.whoami)
	s.fileRoutes(mux)
	s.crmRoutes(mux)
	s.timeRoutes(mux)
	s.timeOffRoutes(mux)
	s.scheduleRoutes(mux)
	s.machineRoutes(mux)
	s.spaceRoutes(mux)
	s.pictureRoutes(mux)
	return s.authenticated(mux)
}

// authenticated turns a bearer token into a caller and puts it on the context.
type callerKey struct{}

func (s *Service) authenticated(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		c, err := s.Authenticate(r.Context(), r.Header.Get("Authorization"))
		if err != nil && !errors.Is(err, ErrNoToken) {
			// The store could not be read, which says nothing about the token.
			// A caller told 401 treats a good token as dead; 503 says try again.
			w.Header().Set("Retry-After", "2")
			writeErr(w, http.StatusServiceUnavailable, "could not check that token, try again")
			return
		}
		if err != nil {
			w.Header().Set("WWW-Authenticate", `Bearer realm="hearth"`)
			writeErr(w, http.StatusUnauthorized, "no valid token")
			return
		}
		// A write method needs a write token. Checked once here rather than in
		// every handler, because the one handler that forgets is the whole
		// hole.
		switch r.Method {
		case http.MethodPost, http.MethodPatch, http.MethodPut, http.MethodDelete:
			if !c.Can(ScopeWrite) {
				writeErr(w, http.StatusForbidden, "this token is read only")
				return
			}
		}
		next.ServeHTTP(w, r.WithContext(context.WithValue(r.Context(), callerKey{}, c)))
	})
}

func from(r *http.Request) *Caller {
	c, _ := r.Context().Value(callerKey{}).(*Caller)
	return c
}

func (s *Service) whoami(w http.ResponseWriter, r *http.Request) {
	c := from(r)
	// staff says whether this person holds the fireball-staff role at Vord (recorded at their last sign-in) and has a Fireball address, both together; clients that show results from the company's own apps (Halyard's search)
	// ask here and show them to staff only.
	var staff bool
	if err := s.db.QueryRow(r.Context(), `SELECT EXISTS (SELECT 1 FROM (SELECT email FROM user_identities WHERE principal_id = $1 UNION ALL SELECT email FROM local_credentials WHERE principal_id = $1) e WHERE lower(e.email::text) LIKE '%@fireballz.ai' OR lower(e.email::text) LIKE '%@embernet.ai') AND EXISTS (SELECT 1 FROM idp_staff_role WHERE principal_id = $1 AND held)`, c.PrincipalID).Scan(&staff); err != nil {
		staff = false
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"principal_id": c.PrincipalID, "name": c.Name,
		"org_id": c.OrgID, "scopes": c.Scopes, "staff": staff,
	})
}

func (s *Service) list(w http.ResponseWriter, r *http.Request) {
	c := from(r)
	limit, _ := strconv.Atoi(r.URL.Query().Get("limit"))
	if limit <= 0 || limit > 200 {
		limit = 50
	}
	lp := docs.ListParams{Kind: r.URL.Query().Get("kind"), Limit: limit}
	if sp := r.URL.Query().Get("space_id"); sp != "" {
		lp.SpaceID = &sp
	}
	dir := s.directory()
	subj := c.Subjects
	var reports []string
	// assignee=me is the caller's own work, which is what a phone asks for first. Anybody else, by id, email or name, is a
	// manager looking at a report's work, and my_reports=true is all of their reports at once; both run as the Team view does
	// (agents.Wide), so what comes back is what the page would show that person.
	if a := r.URL.Query().Get("assignee"); a != "" {
		if a == "me" {
			a = c.PrincipalID
		} else {
			id, _, err := dir.Resolve(r.Context(), c.OrgID, a)
			if err != nil {
				writeErr(w, http.StatusBadRequest, err.Error())
				return
			}
			a = id
		}
		lp.AssigneeID = &a
	}
	if r.URL.Query().Get("my_reports") == "true" {
		var err error
		if reports, err = dir.DirectReports(r.Context(), c.OrgID, c.PrincipalID); err != nil {
			writeErr(w, http.StatusInternalServerError, "could not list")
			return
		}
		if len(reports) == 0 {
			writeJSON(w, http.StatusOK, map[string]any{"documents": []map[string]any{}})
			return
		}
	}
	if lp.AssigneeID != nil && *lp.AssigneeID != c.PrincipalID || reports != nil {
		if wide, _, err := dir.Wide(r.Context(), c.OrgID, c.Subjects); err == nil {
			subj = wide
		}
	}
	if st := r.URL.Query().Get("status"); st != "" {
		lp.Status = st
	}
	var list []*docs.Document
	if reports != nil {
		q := docs.Query{Kind: lp.Kind, SpaceID: lp.SpaceID, Limit: limit,
			Sorts:   []docs.Sort{{Field: docs.Col("updated"), Desc: true}},
			Filters: []docs.Filter{{Field: docs.Col("assignee"), Op: docs.OpAnyOf, Values: reports}}}
		if lp.AssigneeID != nil {
			q.Filters = append(q.Filters, docs.Filter{Field: docs.Col("assignee"), Op: docs.OpIs, Values: []string{*lp.AssigneeID}})
		}
		if lp.Status != "" {
			q.Filters = append(q.Filters, docs.Filter{Field: docs.Col("status"), Op: docs.OpIs, Values: []string{lp.Status}})
		}
		rows, err := s.docs.Search(r.Context(), c.OrgID, subj, q)
		if err != nil {
			writeErr(w, http.StatusInternalServerError, "could not list")
			return
		}
		for _, row := range rows {
			list = append(list, row.Document)
		}
	} else {
		var err error
		if list, err = s.docs.List(r.Context(), c.OrgID, subj, lp); err != nil {
			writeErr(w, http.StatusInternalServerError, "could not list")
			return
		}
	}
	names, sizes := s.authorsAndSizes(r.Context(), c.OrgID, list)
	out := make([]map[string]any, 0, len(list))
	facts := s.taskFacts(r.Context(), c.OrgID, list)
	for _, d := range list {
		m := render(d)
		m["owner_id"], m["author"] = d.OwnerID, names[d.OwnerID]
		m["size"] = sizes[d.ID]
		facts(d, m)
		out = append(out, m)
	}
	writeJSON(w, http.StatusOK, map[string]any{"documents": out})
}

func (s *Service) get(w http.ResponseWriter, r *http.Request) {
	c := from(r)
	dir := s.directory()
	subj, level, err := dir.Wide(r.Context(), c.OrgID, c.Subjects)
	if err != nil {
		subj, level = c.Subjects, core.TeamNone
	}
	d, err := s.docs.Get(r.Context(), c.OrgID, subj, r.PathValue("id"))
	if err != nil {
		// Not-found whether it is missing or not granted, exactly as the interface answers, so an id is no oracle for what exists.
		// A manager or an executive is told apart: that it exists and is outside what they may see.
		if (level == core.TeamManager || level == core.TeamAll) && dir.TaskExists(r.Context(), c.OrgID, r.PathValue("id")) {
			writeErr(w, http.StatusForbidden, "no access: that task exists, but it is not assigned to you or to anyone who reports to you, and it is not in a department you manage")
			return
		}
		writeErr(w, http.StatusNotFound, "no such document")
		return
	}
	m := render(d)
	s.taskFacts(r.Context(), c.OrgID, []*docs.Document{d})(d, m)
	writeJSON(w, http.StatusOK, m)
}

func (s *Service) create(w http.ResponseWriter, r *http.Request) {
	c := from(r)
	var body struct {
		Kind     string  `json:"kind"`
		Title    string  `json:"title"`
		Body     string  `json:"body"`
		Status   string  `json:"status"`
		Priority int16   `json:"priority"`
		SpaceID  *string `json:"space_id"`
		// ExternalID and Source make the create safe to send twice, as on the CRM creates: the first time a pair is seen
		// the document is made and the pair remembered, every time after the same document comes back with 200 and
		// Idempotent-Replay: true. Source defaults to "api".
		ExternalID string `json:"external_id"`
		Source     string `json:"source"`
	}
	if err := decode(r, &body); err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	if strings.TrimSpace(body.Title) == "" {
		writeErr(w, http.StatusBadRequest, "a document needs a title")
		return
	}
	p := docs.CreateParams{
		Kind: body.Kind, Title: body.Title, Body: body.Body, SpaceID: body.SpaceID,
	}
	if docs.HasTaskFields(body.Kind) {
		status := body.Status
		if status == "" {
			status = docs.StatusTodo
		}
		p.Task = &docs.TaskFields{Status: status, Priority: body.Priority}
	}
	if docs.IsPlantKind(p.Kind) && body.ExternalID != "" {
		// A work order made in EmberOps has no Hearth row to find again, so a repeat of the same sync lands on the same record:
		// its id comes from the sync's own key.
		p.PlantID = uuid.NewSHA1(uuid.NameSpaceURL, []byte(c.OrgID+"/"+body.Source+"/"+body.ExternalID)).String()
	}
	var made *docs.Document
	run := func() (id string, replay bool, err error) {
		return s.once(r.Context(), c.OrgID, body.Source, body.ExternalID, "document", func() (string, error) {
			d, err := s.docs.Create(r.Context(), c.OrgID, c.Subjects, p)
			if err != nil {
				return "", err
			}
			made = d
			return d.ID, nil
		})
	}
	id, replay, err := run()
	if err == nil && replay {
		// The pair points at a document that is still there and that the caller may read. Only a document that is truly gone
		// (deleted) is forgotten so the sync can make it again. Any other failure keeps the pair and answers a retryable
		// error: forgetting it on a database blip made a second task for the same finding, 255 of them on 2026-12-28.
		d, gerr := s.docs.Get(r.Context(), c.OrgID, c.Subjects, id)
		if gerr == nil {
			w.Header().Set("Idempotent-Replay", "true")
			writeJSON(w, http.StatusOK, render(d))
			return
		}
		_, serr := s.docs.GetAsSystem(r.Context(), c.OrgID, id)
		switch {
		case errors.Is(serr, docs.ErrNotFound):
			// Truly gone: fall through and make it again.
		case serr != nil || !errors.Is(gerr, docs.ErrNotFound):
			slog.ErrorContext(r.Context(), "idempotent replay could not read the document", "id", id, "error", errors.Join(gerr, serr))
			w.Header().Set("Retry-After", "5")
			writeErr(w, http.StatusServiceUnavailable, "could not read the document that external id points at, try again")
			return
		default:
			// It exists and this caller may not view it: not ours to duplicate or to forget.
			writeErr(w, http.StatusForbidden, "that external id belongs to a document you cannot reach")
			return
		}
		if ferr := s.forget(r.Context(), c.OrgID, body.Source, "document", body.ExternalID, id); ferr != nil {
			writeErr(w, http.StatusInternalServerError, "could not create")
			return
		}
		made = nil
		id, _, err = run()
	}
	if err != nil {
		writeErr(w, http.StatusBadRequest, strings.TrimPrefix(err.Error(), "docs: "))
		return
	}
	if made == nil {
		d, gerr := s.docs.Get(r.Context(), c.OrgID, c.Subjects, id)
		if gerr != nil {
			writeErr(w, http.StatusInternalServerError, "could not create")
			return
		}
		made = d
	}
	writeJSON(w, http.StatusCreated, render(made))
}

func (s *Service) update(w http.ResponseWriter, r *http.Request) {
	c := from(r)
	var body struct {
		Title    *string `json:"title"`
		Body     *string `json:"body"`
		Status   *string `json:"status"`
		Priority *int16  `json:"priority"`
		Version  int64   `json:"version"`
	}
	if err := decode(r, &body); err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	id := r.PathValue("id")

	current, err := s.docs.Get(r.Context(), c.OrgID, c.Subjects, id)
	if err != nil {
		writeErr(w, http.StatusNotFound, "no such document")
		return
	}
	// The version is optional and defaults to what is there now. An API client
	// that wants the optimistic check sends one and gets a conflict; one that
	// does not is not forced to read before every write.
	expected := body.Version
	if expected == 0 {
		expected = current.Version
	}
	p := docs.UpdateParams{Title: body.Title, Body: body.Body, ExpectedVersion: expected}
	if body.Status != nil || body.Priority != nil {
		p.Task = &docs.TaskPatch{Status: body.Status, Priority: body.Priority}
	}

	ctx, closed := docs.WithClosedSink(r.Context())
	d, err := s.docs.Update(ctx, c.OrgID, c.Subjects, id, p)
	switch {
	case errors.Is(err, docs.ErrConflict):
		writeErr(w, http.StatusConflict, "it has changed since you read it")
		return
	case errors.Is(err, docs.ErrNotFound):
		writeErr(w, http.StatusNotFound, "no such document")
		return
	case err != nil:
		// A caller who can view but not edit gets a forbidden, exactly as the
		// interface gives them: they already know it exists.
		writeErr(w, http.StatusForbidden, "you cannot change this")
		return
	}
	out := render(d)
	if n := len(closed.IDs); n > 0 {
		// A status change on a task moved its open subtasks too. The first
		// version only closed, and closed_subtasks keeps that meaning (done or
		// cancelled); cascaded_subtasks and cascaded_to say it for any status.
		out["cascaded_subtasks"] = closed.IDs
		out["cascaded_to"] = closed.Status
		if docs.IsClosedStatus(closed.Status) {
			out["closed_subtasks"] = closed.IDs
		}
	}
	writeJSON(w, http.StatusOK, out)
}

func (s *Service) remove(w http.ResponseWriter, r *http.Request) {
	c := from(r)
	if err := s.docs.Delete(r.Context(), c.OrgID, c.Subjects, r.PathValue("id")); err != nil {
		writeErr(w, http.StatusForbidden, "you cannot remove this")
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// discardEmpty archives a Document, Sheet or Slides deck that has nothing in it and nobody else on it, for a client that made one
// and was left without writing anything (internal/docs, blank.go). It answers {"discarded": true|false} and never an error for a file
// that has content, so a client may call it on every exit.
func (s *Service) discardEmpty(w http.ResponseWriter, r *http.Request) {
	c := from(r)
	ok, err := s.docs.DiscardIfBlank(r.Context(), c.OrgID, c.Subjects, r.PathValue("id"))
	if err != nil {
		ok = false
	}
	writeJSON(w, http.StatusOK, map[string]any{"discarded": ok})
}

// -----------------------------------------------------------------------------

func render(d *docs.Document) map[string]any {
	out := map[string]any{
		"id": d.ID, "kind": d.Kind, "title": d.Title, "body": d.Body,
		"version": d.Version, "created_at": d.CreatedAt, "updated_at": d.UpdatedAt,
	}
	if d.SpaceID != nil {
		out["space_id"] = *d.SpaceID
	}
	if d.Task != nil {
		task := map[string]any{"status": d.Task.Status, "priority": d.Task.Priority}
		if d.Task.AssigneeID != nil {
			task["assignee_id"] = *d.Task.AssigneeID
		}
		if d.Task.DueAt != nil {
			task["due_at"] = d.Task.DueAt
		}
		out["task"] = task
	}
	return out
}

// maxBody bounds a request. A document body is measured in kilobytes.
const maxBody = 1 << 20

func decode(r *http.Request, v any) error {
	dec := json.NewDecoder(http.MaxBytesReader(nil, r.Body, maxBody))
	// Unknown fields are refused rather than ignored. A client that misspells
	// "title" and gets a 201 back has created something empty and been told it
	// worked, and they find out a week later.
	dec.DisallowUnknownFields()
	if err := dec.Decode(v); err != nil {
		return fmt.Errorf("that body does not parse: %w", err)
	}
	return nil
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

func writeErr(w http.ResponseWriter, status int, msg string) {
	writeJSON(w, status, map[string]any{"error": msg})
}

// Resolve is Authenticate in the shape the editors' sign-in wants (auth.BearerResolver): who the token acts as, and whether
// it may write. The same check, on every call.
func (s *Service) Resolve(ctx context.Context, header string) (orgID, principalID string, canWrite bool, err error) {
	c, err := s.Authenticate(ctx, header)
	if errors.Is(err, ErrNoToken) {
		return "", "", false, auth.ErrNoBearer
	}
	if err != nil {
		return "", "", false, err
	}
	return c.OrgID, c.PrincipalID, c.Can(ScopeWrite), nil
}
