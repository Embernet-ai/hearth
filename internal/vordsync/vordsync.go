// Package vordsync keeps one Vord realm role, fireball-executive, exactly in step with Hearth's Executive org.
//
// Who is in Executive lives in Hearth: whoever holds a grant on the Executive area or one of its Finance, Operations and HR sub-areas. The
// role is how that membership travels to the apps as identity: EmberOps maps it to the LMS roles that run EmberNet University on every
// sign in (vord.realm_role_grants), so a person added to Executive gains them at their next sign in and one taken out loses them. This
// package adds and removes that one role and nothing else, through a Vord service client that Vord's own chart declares.
//
// People in Keep (Patrick and Eric) are never removed from the role, whatever Hearth says: they keep every power they hold in everything we host.
package vordsync

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/url"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
)

// Config is the Vord admin API and what it may touch.
type Config struct {
	// AdminURL is Vord's base, e.g. https://vord.example.com/id (admin API under /admin/realms, token under /realms/master).
	AdminURL string
	// TokenRealm is the realm the service client lives in (master).
	TokenRealm string
	// Realm is the realm whose role is kept.
	Realm string
	// Role is the one realm role this package adds and removes.
	Role string
	// ClientID and ClientSecret are the service client.
	ClientID, ClientSecret string
	// Keep are emails never removed from the role.
	Keep []string
	HTTP *http.Client
}

// Service syncs.
type Service struct {
	cfg  Config
	db   *pgxpool.Pool
	log  *slog.Logger
	hc   *http.Client
	mu   sync.Mutex
	tok  string
	exp  time.Time
	keep map[string]bool
}

// New builds the service.
func New(db *pgxpool.Pool, cfg Config, log *slog.Logger) *Service {
	hc := cfg.HTTP
	if hc == nil {
		hc = &http.Client{Timeout: 30 * time.Second}
	}
	if log == nil {
		log = slog.Default()
	}
	keep := map[string]bool{}
	for _, k := range cfg.Keep {
		keep[strings.ToLower(strings.TrimSpace(k))] = true
	}
	cfg.AdminURL = strings.TrimRight(cfg.AdminURL, "/")
	if cfg.TokenRealm == "" {
		cfg.TokenRealm = "master"
	}
	return &Service{cfg: cfg, db: db, log: log, hc: hc, keep: keep}
}

// Plan is what a pass would do.
type Plan struct {
	Add, Remove []string
	// Missing are Executive members with no Vord account yet (picked up on a later pass, after they have signed in once).
	Missing []string
}

// Diff is the pure part: who to add and remove so that have becomes want, never removing a person on keep, and never touching anybody not in
// the role already (an account that is in the role but not in want is a removal; an account in want and not in the role is an add).
func Diff(want, have []string, keep map[string]bool) (add, remove []string) {
	w, h := map[string]bool{}, map[string]bool{}
	for _, e := range want {
		w[strings.ToLower(e)] = true
	}
	for _, e := range have {
		h[strings.ToLower(e)] = true
	}
	for e := range w {
		if !h[e] {
			add = append(add, e)
		}
	}
	for e := range h {
		if !w[e] && !keep[e] {
			remove = append(remove, e)
		}
	}
	sort.Strings(add)
	sort.Strings(remove)
	return add, remove
}

// Executives lists the sign-in emails of everybody holding a grant on an Executive area or one of its sub-areas. Same rule as the University's
// training admins.
func (s *Service) Executives(ctx context.Context, orgID string) ([]string, error) {
	rows, err := s.db.Query(ctx, `
		SELECT DISTINCT lower(e.email) FROM spaces ex
		  JOIN spaces area ON (area.id = ex.id OR area.parent_id = ex.id) AND area.deleted_at IS NULL
		  JOIN grants g ON g.entity_type = 'space' AND g.entity_id = area.id AND g.subject_key LIKE 'principal:%'
		  JOIN principals p ON p.id = substring(g.subject_key from 11)::uuid AND p.status = 'active' AND p.kind = 'user'
		  JOIN LATERAL (SELECT email::text AS email FROM user_identities i WHERE i.principal_id = p.id AND i.email IS NOT NULL
		                UNION SELECT email::text FROM local_credentials c WHERE c.principal_id = p.id) e ON true
		 WHERE ex.org_id = $1 AND lower(ex.name) = 'executive' AND ex.parent_id IS NULL AND ex.deleted_at IS NULL
		   AND (g.expires_at IS NULL OR g.expires_at > now())
		 ORDER BY 1`, orgID)
	if err != nil {
		return nil, fmt.Errorf("vordsync: executives: %w", err)
	}
	defer rows.Close()
	var out []string
	for rows.Next() {
		var e string
		if err := rows.Scan(&e); err != nil {
			return nil, err
		}
		out = append(out, e)
	}
	return out, rows.Err()
}

// Run does one pass for one org and returns what it did.
func (s *Service) Run(ctx context.Context, orgID string) (Plan, error) {
	want, err := s.Executives(ctx, orgID)
	if err != nil {
		return Plan{}, err
	}
	if len(want) == 0 {
		// Never act on an empty Executive: it is a read that failed or an org that was never set up, not a decision to empty the role.
		return Plan{}, errors.New("vordsync: Hearth's Executive has nobody in it; leaving the role as it is")
	}
	have, err := s.members(ctx)
	if err != nil {
		return Plan{}, err
	}
	add, remove := Diff(want, have, s.keep)
	var p Plan
	for _, e := range add {
		id, err := s.userID(ctx, e)
		if err != nil {
			return p, err
		}
		if id == "" {
			p.Missing = append(p.Missing, e)
			continue
		}
		if err := s.mapRole(ctx, http.MethodPost, id); err != nil {
			return p, err
		}
		p.Add = append(p.Add, e)
	}
	for _, e := range remove {
		id, err := s.userID(ctx, e)
		if err != nil {
			return p, err
		}
		if id == "" {
			continue
		}
		if err := s.mapRole(ctx, http.MethodDelete, id); err != nil {
			return p, err
		}
		p.Remove = append(p.Remove, e)
	}
	if len(p.Add)+len(p.Remove) > 0 {
		s.log.Info("vordsync: the Executive role was brought in step with Hearth", "added", p.Add, "removed", p.Remove, "missing", p.Missing)
	}
	return p, nil
}

func (s *Service) token(ctx context.Context) (string, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.tok != "" && time.Now().Add(30*time.Second).Before(s.exp) {
		return s.tok, nil
	}
	form := url.Values{"grant_type": {"client_credentials"}, "client_id": {s.cfg.ClientID}, "client_secret": {s.cfg.ClientSecret}}
	req, _ := http.NewRequestWithContext(ctx, http.MethodPost, s.cfg.AdminURL+"/realms/"+s.cfg.TokenRealm+"/protocol/openid-connect/token", strings.NewReader(form.Encode()))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	resp, err := s.hc.Do(req)
	if err != nil {
		return "", fmt.Errorf("vordsync: token: %w", err)
	}
	defer resp.Body.Close()
	b, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if resp.StatusCode != 200 {
		return "", fmt.Errorf("vordsync: token: status %d", resp.StatusCode)
	}
	var t struct {
		AccessToken string `json:"access_token"`
		ExpiresIn   int    `json:"expires_in"`
	}
	if err := json.Unmarshal(b, &t); err != nil || t.AccessToken == "" {
		return "", errors.New("vordsync: token: no access token")
	}
	s.tok, s.exp = t.AccessToken, time.Now().Add(time.Duration(t.ExpiresIn)*time.Second)
	return s.tok, nil
}

func (s *Service) call(ctx context.Context, method, path string, body any, out any) error {
	tok, err := s.token(ctx)
	if err != nil {
		return err
	}
	var rd io.Reader
	if body != nil {
		b, _ := json.Marshal(body)
		rd = strings.NewReader(string(b))
	}
	req, _ := http.NewRequestWithContext(ctx, method, s.cfg.AdminURL+"/admin/realms/"+s.cfg.Realm+path, rd)
	req.Header.Set("Authorization", "Bearer "+tok)
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	resp, err := s.hc.Do(req)
	if err != nil {
		return fmt.Errorf("vordsync: %s %s: %w", method, path, err)
	}
	defer resp.Body.Close()
	b, _ := io.ReadAll(io.LimitReader(resp.Body, 8<<20))
	if resp.StatusCode >= 300 {
		return fmt.Errorf("vordsync: %s %s: status %d", method, path, resp.StatusCode)
	}
	if out != nil && len(b) > 0 {
		return json.Unmarshal(b, out)
	}
	return nil
}

// members lists the emails of everybody holding the role (pages of 200).
func (s *Service) members(ctx context.Context) ([]string, error) {
	var out []string
	for first := 0; ; first += 200 {
		var page []struct {
			Email    string `json:"email"`
			Username string `json:"username"`
		}
		if err := s.call(ctx, http.MethodGet, fmt.Sprintf("/roles/%s/users?first=%d&max=200", url.PathEscape(s.cfg.Role), first), nil, &page); err != nil {
			return nil, err
		}
		for _, u := range page {
			e := u.Email
			if e == "" {
				e = u.Username
			}
			out = append(out, strings.ToLower(e))
		}
		if len(page) < 200 {
			return out, nil
		}
	}
}

// userID finds a Vord account by exact email; "" when there is none yet.
func (s *Service) userID(ctx context.Context, email string) (string, error) {
	var us []struct {
		ID    string `json:"id"`
		Email string `json:"email"`
	}
	if err := s.call(ctx, http.MethodGet, "/users?exact=true&email="+url.QueryEscape(email), nil, &us); err != nil {
		return "", err
	}
	for _, u := range us {
		if strings.EqualFold(u.Email, email) {
			return u.ID, nil
		}
	}
	return "", nil
}

// mapRole adds (POST) or removes (DELETE) the one role on a user.
func (s *Service) mapRole(ctx context.Context, method, userID string) error {
	var r struct {
		ID   string `json:"id"`
		Name string `json:"name"`
	}
	if err := s.call(ctx, http.MethodGet, "/roles/"+url.PathEscape(s.cfg.Role), nil, &r); err != nil {
		return err
	}
	if r.Name != s.cfg.Role || r.ID == "" {
		return errors.New("vordsync: the role is not there")
	}
	return s.call(ctx, method, "/users/"+userID+"/role-mappings/realm", []map[string]string{{"id": r.ID, "name": r.Name}}, nil)
}
