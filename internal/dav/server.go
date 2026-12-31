package dav

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"strings"
	"time"

	"github.com/emersion/go-webdav/caldav"
	"github.com/emersion/go-webdav/carddav"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/Embernet-ai/hearth/internal/auth"
	"github.com/Embernet-ai/hearth/internal/calendar"
	"github.com/Embernet-ai/hearth/internal/core"
	"github.com/Embernet-ai/hearth/internal/crm"
)

// SubjectResolver computes what a person may see, the same way a signed-in page does.
type SubjectResolver interface {
	SubjectsFor(ctx context.Context, orgID, principalID string) (core.Subjects, error)
}

// Paths. The CalDAV and CardDAV trees are separate so each app finds its own home from the address it was given.
const (
	CalPrefix  = "/dav/cal"
	CardPrefix = "/dav/card"
)

// Server is the CalDAV and CardDAV endpoint.
type Server struct {
	db    *pgxpool.Pool
	pw    *Passwords
	cal   calendar.Store
	share calendar.Sharing
	crm   crm.Store
	subj  SubjectResolver
	log   *slog.Logger
	// bearer takes the person's own API token, the one Halyard carries, in place of an app password. nil leaves app passwords the only way in.
	bearer BearerResolver
}

// BearerResolver turns an Authorization header into a person, the same way the editors' bearer sign-in does (internal/auth).
type BearerResolver interface {
	Resolve(ctx context.Context, header string) (orgID, principalID string, canWrite bool, err error)
}

// WithBearer lets the calendar and contacts trees take the person's API token as well as an app password. The token acts as its owner and no
// more: the same subjects a signed-in page computes, a read token may only read, and a revoked, expired or unknown token is refused.
func (s *Server) WithBearer(b BearerResolver) *Server { s.bearer = b; return s }

// readsOnly are the methods that change nothing; every other WebDAV method needs a token that may write.
func readsOnly(m string) bool {
	switch m {
	case http.MethodGet, http.MethodHead, http.MethodOptions, "PROPFIND", "REPORT":
		return true
	}
	return false
}

// New builds the endpoint. share may be nil, which leaves shared calendars out.
func New(db *pgxpool.Pool, pw *Passwords, cal calendar.Store, share calendar.Sharing, c crm.Store, subj SubjectResolver, log *slog.Logger) *Server {
	return &Server{db: db, pw: pw, cal: cal, share: share, crm: c, subj: subj, log: log}
}

type who struct {
	org, principal string
	subjects       core.Subjects
}

type whoKey struct{}

func whoFrom(ctx context.Context) who { w, _ := ctx.Value(whoKey{}).(who); return w }

// Register puts both trees and the well-known addresses on the mux, outside the session-checked routes, because an app sends no cookie.
func (s *Server) Register(mux *http.ServeMux) {
	cal := &caldav.Handler{Backend: &calBackend{s: s}, Prefix: CalPrefix}
	card := &carddav.Handler{Backend: &cardBackend{s: s}, Prefix: CardPrefix}
	mux.Handle(CalPrefix+"/", s.auth(cal))
	mux.Handle(CardPrefix+"/", s.auth(card))
	mux.HandleFunc("/.well-known/caldav", func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, CalPrefix+"/", http.StatusMovedPermanently)
	})
	mux.HandleFunc("/.well-known/carddav", func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, CardPrefix+"/", http.StatusMovedPermanently)
	})
}

// auth checks the app password and runs the request as its owner.
func (s *Server) auth(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if h := r.Header.Get("Authorization"); s.bearer != nil && strings.HasPrefix(h, "Bearer ") {
			org, principal, canWrite, err := s.bearer.Resolve(r.Context(), h)
			switch {
			case errors.Is(err, auth.ErrNoBearer):
				w.Header().Set("WWW-Authenticate", `Bearer realm="hearth"`)
				http.Error(w, "no valid token", http.StatusUnauthorized)
				return
			case err != nil:
				w.Header().Set("Retry-After", "2")
				http.Error(w, "could not check that token, try again", http.StatusServiceUnavailable)
				return
			}
			if !canWrite && !readsOnly(r.Method) {
				http.Error(w, "this token is read only", http.StatusForbidden)
				return
			}
			subj, serr := s.subj.SubjectsFor(r.Context(), org, principal)
			if serr != nil {
				s.log.ErrorContext(r.Context(), "dav subjects", "error", serr)
				http.Error(w, "could not resolve access", http.StatusInternalServerError)
				return
			}
			next.ServeHTTP(w, r.WithContext(context.WithValue(r.Context(), whoKey{}, who{org: org, principal: principal, subjects: subj})))
			return
		}
		user, secret, ok := r.BasicAuth()
		if ok {
			org, principal, err := s.pw.Authenticate(r.Context(), user, secret)
			if err == nil {
				subj, serr := s.subj.SubjectsFor(r.Context(), org, principal)
				if serr != nil {
					s.log.ErrorContext(r.Context(), "dav subjects", "error", serr)
					http.Error(w, "could not resolve access", http.StatusInternalServerError)
					return
				}
				ctx := context.WithValue(r.Context(), whoKey{}, who{org: org, principal: principal, subjects: subj})
				next.ServeHTTP(w, r.WithContext(ctx))
				return
			}
			// Slow a guesser down without holding a real app up for long.
			time.Sleep(400 * time.Millisecond)
		}
		w.Header().Set("WWW-Authenticate", `Basic realm="Hearth", charset="UTF-8"`)
		http.Error(w, "sign in with an app password from your calendar page", http.StatusUnauthorized)
	})
}
