package web

// Personal API tokens: every signed-in person makes, sees and revokes their own from their account page. A token made here acts
// only as that person, with that person's grants, exactly like the token an admin makes for themselves on the integrations page.

import (
	"errors"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/Embernet-ai/hearth/internal/api"
	"github.com/Embernet-ai/hearth/internal/auth"
)

// loadOwnTokens fills the account page's API tokens section with the caller's own tokens, and nobody else's.
func (s *Server) loadOwnTokens(r *http.Request, p *page) {
	id := auth.From(r.Context())
	if id == nil || id.Guest || id.Contractor {
		return
	}
	p.TokensOn = true
	p.APIScopes = api.Scopes
	p.APIBase = strings.TrimSuffix(s.publicBase(r), "/") + "/api/v1"
	p.NewToken = r.URL.Query().Get("token")
	tokens, err := s.api.TokensOf(r.Context(), id.OrgID, id.PrincipalID)
	if err != nil {
		s.log.ErrorContext(r.Context(), "list own api tokens", "error", err)
		return
	}
	p.APITokens = tokens
}

// mintOwnToken issues a token that acts as the signed-in person, whatever the form says.
func (s *Server) mintOwnToken(w http.ResponseWriter, r *http.Request) {
	id := auth.From(r.Context())
	if err := r.ParseForm(); err != nil {
		s.fail(w, r, http.StatusBadRequest, "malformed form")
		return
	}
	var ttl time.Duration
	if days, err := strconv.Atoi(strings.TrimSpace(r.FormValue("days"))); err == nil && days > 0 {
		ttl = time.Duration(days) * 24 * time.Hour
	}
	s.mintFor(w, r, id, r.FormValue("name"), r.Form["scopes"], ttl)
}

// mintHalyardToken is the one-click token for connecting Halyard: labeled Halyard, read and write, no expiry.
func (s *Server) mintHalyardToken(w http.ResponseWriter, r *http.Request) {
	s.mintFor(w, r, auth.From(r.Context()), "Halyard", []string{api.ScopeRead, api.ScopeWrite}, 0)
}

func (s *Server) mintFor(w http.ResponseWriter, r *http.Request, id *auth.Identity, name string, scopes []string, ttl time.Duration) {
	t, err := s.api.Mint(r.Context(), id.OrgID, id.PrincipalID, name, scopes, ttl)
	if err != nil {
		if errors.Is(err, api.ErrInvalid) {
			s.fail(w, r, http.StatusBadRequest, strings.TrimPrefix(err.Error(), "api: "))
			return
		}
		s.log.ErrorContext(r.Context(), "mint own api token", "error", err)
		s.fail(w, r, http.StatusInternalServerError, "could not make a token")
		return
	}
	// Once, in the redirect, and never again: a token readable from a page leaks through a screen share.
	http.Redirect(w, r, "/account?token="+url.QueryEscape(t.Secret)+"#api-tokens", http.StatusSeeOther)
}

// revokeOwnToken ends one of the caller's own tokens. Another person's token is "no such token".
func (s *Server) revokeOwnToken(w http.ResponseWriter, r *http.Request) {
	id := auth.From(r.Context())
	if err := s.api.RevokeOwn(r.Context(), id.OrgID, id.PrincipalID, r.PathValue("id")); err != nil {
		s.fail(w, r, http.StatusNotFound, "no such token")
		return
	}
	http.Redirect(w, r, "/account#api-tokens", http.StatusSeeOther)
}
