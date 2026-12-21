package web

import (
	"net/http"
	"regexp"

	"github.com/Embernet-ai/hearth/internal/audit"
	"github.com/Embernet-ai/hearth/internal/auth"
)

// The access log: every time a signed-in person opens a document, sheet, deck or PDF, downloads an attached file, or exports a document,
// the audit log gets a row naming who and when. The audit log already holds every change; this adds the reads, so a clinic or a tax
// firm can answer "who saw this file" from the same page. It sits around the whole signed-in site so no route can forget it.
var accessPaths = []struct {
	re     *regexp.Regexp
	action string
}{
	{regexp.MustCompile(`^/documents/([0-9a-f-]{36})/files/[0-9a-f-]{36}$`), audit.ActionFileDownload},
	{regexp.MustCompile(`^/documents/([0-9a-f-]{36})/export/[a-z0-9]+$`), audit.ActionExport},
	{regexp.MustCompile(`^/sheets/([0-9a-f-]{36})/export/[a-z0-9]+$`), audit.ActionExport},
	{regexp.MustCompile(`^/slides/([0-9a-f-]{36})/export/[a-z0-9]+$`), audit.ActionExport},
	{regexp.MustCompile(`^/(?:documents|write|sheets|slides|pdf)/([0-9a-f-]{36})$`), audit.ActionDocumentRead},
}

// statusWriter remembers the status the handler answered with, so only a read that was served is recorded.
type statusWriter struct {
	http.ResponseWriter
	status int
}

func (w *statusWriter) WriteHeader(code int) {
	if w.status == 0 {
		w.status = code
	}
	w.ResponseWriter.WriteHeader(code)
}

func (w *statusWriter) Write(b []byte) (int, error) {
	if w.status == 0 {
		w.status = http.StatusOK
	}
	return w.ResponseWriter.Write(b)
}

// Unwrap lets http.ResponseController reach the real writer for flushing.
func (w *statusWriter) Unwrap() http.ResponseWriter { return w.ResponseWriter }

func (s *Server) accessLog(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if s.audit == nil || r.Method != http.MethodGet {
			next.ServeHTTP(w, r)
			return
		}
		action, doc := "", ""
		for _, p := range accessPaths {
			if m := p.re.FindStringSubmatch(r.URL.Path); m != nil {
				action, doc = p.action, m[1]
				break
			}
		}
		if action == "" {
			next.ServeHTTP(w, r)
			return
		}
		sw := &statusWriter{ResponseWriter: w}
		next.ServeHTTP(sw, r)
		id := auth.From(r.Context())
		if id == nil || sw.status >= 300 {
			return
		}
		if err := s.audit.Access(r.Context(), audit.Entry{OrgID: id.OrgID, ActorID: id.PrincipalID, Action: action, EntityType: "document", EntityID: doc}); err != nil {
			s.log.ErrorContext(r.Context(), "access log", "action", action, "error", err)
		}
	})
}
