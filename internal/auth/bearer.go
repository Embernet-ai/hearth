package auth

// Bearer sign-in for the editors. Halyard, the desktop client, opens Documents, Sheets and Slides from a signed-in Hearth and
// carries the person's API token on every request instead of a browser cookie. The token is the same one the REST API takes
// (internal/api): it acts as its owner, is checked against the owner's status on every call, and its scope decides whether it
// may change anything. No session row is made and nothing is set on the response.

import (
	"context"
	"errors"
	"net/http"
	"strings"

	"github.com/jackc/pgx/v5"

	"github.com/Embernet-ai/hearth/internal/core"
	"github.com/Embernet-ai/hearth/internal/emberops"
)

// BearerResolver turns an Authorization header into a person. Declared here, by the consumer, so auth does not import api.
type BearerResolver interface {
	// Resolve returns who the token acts as and whether it may write. A header with no valid token answers ErrNoBearer; any
	// other error is a store failure and says nothing about the token.
	Resolve(ctx context.Context, header string) (orgID, principalID string, canWrite bool, err error)
}

// ErrNoBearer is Resolve's answer for a header that carries no valid token.
var ErrNoBearer = errors.New("auth: no valid bearer token")

// BearerLogin lets a request that carries a bearer token act as the token's owner on the paths the editors use. A request with
// no Authorization header, or for any other path, goes on to the cookie session as it always did. A bad token is refused with
// 401 rather than falling back, so a client is told its token is dead. A write method needs a write token.
// BearerExcept are paths under an allowed prefix that never take a token: the ones that make a longer lived way in (a calendar feed address, a
// CalDAV app password). A token cannot mint another credential, so a stolen one is as short lived as the token itself.
var BearerExcept = []string{"/calendar/feed", "/calendar/dav"}

func (s *Service) BearerLogin(v BearerResolver, prefixes []string, next http.Handler) http.Handler {
	if v == nil {
		return next
	}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		h := r.Header.Get("Authorization")
		if !strings.HasPrefix(h, "Bearer ") || !onPrefix(r.URL.Path, prefixes) || onPrefix(r.URL.Path, BearerExcept) {
			next.ServeHTTP(w, r)
			return
		}
		resolve := v.Resolve
		// A Vord access token is a JWT; a Hearth API token never starts this way.
		if s.vordBearer != nil && strings.HasPrefix(h, "Bearer eyJ") {
			resolve = s.vordBearer.Resolve
		}
		org, principal, canWrite, err := resolve(r.Context(), h)
		switch {
		case errors.Is(err, ErrNoBearer):
			w.Header().Set("WWW-Authenticate", `Bearer realm="hearth"`)
			http.Error(w, "no valid token", http.StatusUnauthorized)
			return
		case err != nil:
			w.Header().Set("Retry-After", "2")
			http.Error(w, "could not check that token, try again", http.StatusServiceUnavailable)
			return
		}
		switch r.Method {
		case http.MethodPost, http.MethodPatch, http.MethodPut, http.MethodDelete:
			if !canWrite {
				http.Error(w, "this token is read only", http.StatusForbidden)
				return
			}
		}
		id, err := s.identityFor(r.Context(), org, principal)
		if err != nil {
			w.Header().Set("Retry-After", "2")
			http.Error(w, "could not check that token, try again", http.StatusServiceUnavailable)
			return
		}
		next.ServeHTTP(w, r.WithContext(context.WithValue(r.Context(), identityKey, id)))
	})
}

func onPrefix(path string, prefixes []string) bool {
	for _, p := range prefixes {
		if strings.HasPrefix(path, p) {
			return true
		}
	}
	return false
}

// identityFor builds the caller a session would have, for a principal the token already named.
func (s *Service) identityFor(ctx context.Context, orgID, principalID string) (*Identity, error) {
	var name string
	var contractor, guest, reviewer bool
	if err := s.db.QueryRow(ctx,
		`SELECT COALESCE(NULLIF(display_name, ''), ''), contractor, guest, reviewer FROM principals WHERE id = $1 AND org_id = $2`,
		principalID, orgID).Scan(&name, &contractor, &guest, &reviewer); err != nil {
		return nil, err
	}
	var subjects core.Subjects
	subjects, err := s.subjects.SubjectsFor(ctx, orgID, principalID)
	if err != nil {
		return nil, err
	}
	return &Identity{
		PrincipalID: principalID, OrgID: orgID, DisplayName: name, Subjects: subjects,
		Contractor: (contractor || guest) && !subjects.Super(), Guest: guest, Reviewer: reviewer && !subjects.Super(),
	}, nil
}

// ActAs returns ctx carrying the identity a session of this person would have, for a request a trusted caller signed for them. Nothing is made or
// stored: the identity is built fresh from the person's own record and grants. With the EmberOPS back end the person's own Vord tokens come too, from
// their newest live session that holds some, so a search of EmberOps and Thoth is made as them and never as a service account; a person with no such
// session gets no token, and those two sources answer "sign in with Vord" for them, as they do in a browser with no session.
func (s *Service) ActAs(ctx context.Context, orgID, principalID string) (context.Context, error) {
	id, err := s.identityFor(ctx, orgID, principalID)
	if err != nil {
		return nil, err
	}
	ctx = context.WithValue(ctx, identityKey, id)
	if s.vord != nil && !id.Guest {
		var sid []byte
		err := s.db.QueryRow(ctx, `
			SELECT id FROM sessions
			WHERE principal_id = $1 AND org_id = $2 AND expires_at > now() AND vord_tokens IS NOT NULL AND impersonated_by IS NULL
			ORDER BY last_seen_at DESC LIMIT 1`, principalID, orgID).Scan(&sid)
		switch {
		case err == nil:
			ctx = emberops.WithRequestMemo(emberops.WithUser(ctx, s.vord.TokenSource(sid)))
		case errors.Is(err, pgx.ErrNoRows):
		default:
			return nil, err
		}
	}
	return ctx, nil
}
