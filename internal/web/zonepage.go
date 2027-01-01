package web

// The person's own time zone (internal/userzone).
//
//	GET  /settings/timezone   {"zone","source","set","company"}: the zone their clock is read in, where it came from, and whether it is theirs yet
//	POST /settings/timezone   {"zone","source"}: source "device" is a device saying where it is (taken the first time only, never over a
//	                          zone the person has picked) and anything else is the person's own pick, which always wins
//
// /app/zone is the same pair for the phone apps and Halyard, which sign in with a device token.

import (
	"encoding/json"
	"net/http"
	"strings"
	"time"

	"github.com/Embernet-ai/hearth/internal/auth"
	"github.com/Embernet-ai/hearth/internal/userzone"
)

// loc is the zone the signed-in person reads their clock in: their own, or the company's until a device or they have named one.
func (s *Server) loc(r *http.Request) *time.Location {
	id := auth.From(r.Context())
	if id == nil || s.zones == nil {
		return time.Local
	}
	return s.zones.Of(r.Context(), id.PrincipalID)
}

func (s *Server) zoneState(r *http.Request) map[string]any {
	id := auth.From(r.Context())
	company := time.Local.String()
	out := map[string]any{"zone": company, "source": "", "set": false, "company": company}
	if id == nil || s.zones == nil {
		return out
	}
	if z, ok := s.zones.Lookup(r.Context(), id.PrincipalID); ok {
		out["zone"], out["source"], out["set"] = z.Name, z.Source, true
	}
	return out
}

func (s *Server) getZone(w http.ResponseWriter, r *http.Request) {
	s.writeJSON(w, http.StatusOK, s.zoneState(r))
}

func (s *Server) postZone(w http.ResponseWriter, r *http.Request) {
	id := auth.From(r.Context())
	if id == nil || s.zones == nil {
		s.writeJSON(w, http.StatusServiceUnavailable, map[string]string{"error": "time zones are not available"})
		return
	}
	var in struct {
		Zone   string `json:"zone"`
		Source string `json:"source"`
	}
	if strings.Contains(r.Header.Get("Content-Type"), "json") {
		if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 4096)).Decode(&in); err != nil {
			s.writeJSON(w, http.StatusBadRequest, map[string]string{"error": "malformed request"})
			return
		}
	} else {
		if err := r.ParseForm(); err != nil {
			s.writeJSON(w, http.StatusBadRequest, map[string]string{"error": "malformed form"})
			return
		}
		in.Zone, in.Source = r.FormValue("zone"), r.FormValue("source")
	}
	if _, err := userzone.Valid(in.Zone); err != nil {
		s.writeJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
		return
	}
	var err error
	applied := true
	if in.Source == userzone.SourceDevice {
		applied, err = s.zones.Device(r.Context(), id.PrincipalID, in.Zone)
	} else {
		_, err = s.zones.Choose(r.Context(), id.PrincipalID, in.Zone)
	}
	if err != nil {
		s.log.ErrorContext(r.Context(), "set time zone", "error", err)
		s.writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "could not save your time zone"})
		return
	}
	st := s.zoneState(r)
	st["applied"] = applied
	s.writeJSON(w, http.StatusOK, st)
}

// zoneCtx carries the signed-in person's zone down the request, so anything that formats or reads a time for them can ask the context
// (userzone.From) without being handed the server.
func (s *Server) zoneCtx(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if s.zones != nil {
			if id := auth.From(r.Context()); id != nil {
				r = r.WithContext(userzone.With(r.Context(), s.zones.Of(r.Context(), id.PrincipalID)))
			}
		}
		next.ServeHTTP(w, r)
	})
}
