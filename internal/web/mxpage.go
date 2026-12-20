package web

// Mail on the company's own mail server (Mox, or any IMAP and SMTP server), on screen. Each person connects their own mailbox, reads,
// writes and archives. The admin says where the server is. The service is internal/mail; this file is the pages and the forms.

import (
	"errors"
	"net/http"
	"strconv"
	"strings"

	"github.com/Embernet-ai/hearth/internal/audience"
	"github.com/Embernet-ai/hearth/internal/auth"
	"github.com/Embernet-ai/hearth/internal/mail"
	"github.com/Embernet-ai/hearth/internal/mailtools"
	"github.com/Embernet-ai/hearth/internal/platform/secret"
	"github.com/Embernet-ai/hearth/internal/teams"
)

// MXPage is the data of the mail pages. Each page fills the part it draws.
type MXPage struct {
	Admin      bool
	Configured bool
	Server     mail.Server
	Connected  bool
	Address    string
	Folders    []mail.Folder
	Folder     string
	Messages   []mail.Summary
	Total      int
	Offset     int
	Prev, Next int
	HasPrev    bool
	HasNext    bool
	Message    *mail.Message
	Compose    bool
	To, Cc     string
	Subject    string
	Body       string
	Error      string
	Notice     string

	// Group addresses, aliases, templates and merge (internal/mailtools).
	ListsOn    bool
	Domain     string
	Lists      []mailtools.List
	Teams      []*teams.Team
	Audiences  []audience.List
	Mailboxes  []mailtools.Mailbox
	Account    string
	Aliases    []string
	Templates  []mailtools.Template
	TemplateID string
	Recipients string
	Merged     *mailtools.MergeResult
}

const mxPage = 25

func (s *Server) mxOn(w http.ResponseWriter, r *http.Request) bool {
	if s.mbx == nil {
		s.fail(w, r, http.StatusNotFound, "this deployment does not have mail")
		return false
	}
	return true
}

// mxText turns a mail error into what the page says. Anything unexpected is logged and not shown.
func (s *Server) mxText(r *http.Request, err error) string {
	switch {
	case errors.Is(err, mail.ErrNotConfigured), errors.Is(err, mail.ErrNoMailbox), errors.Is(err, mail.ErrLogin),
		errors.Is(err, mail.ErrNoFolder), errors.Is(err, mail.ErrNoMessage), errors.Is(err, mail.ErrInvalid), errors.Is(err, mail.ErrNotAdmin):
		return strings.TrimPrefix(err.Error(), "that is not valid: ")
	case errors.Is(err, secret.ErrNoKey):
		return "Mail needs the install's encryption key (HEARTH_ENCRYPTION_KEY) so a mailbox password can be kept safely."
	}
	s.log.WarnContext(r.Context(), "mail", "error", err)
	if strings.HasPrefix(err.Error(), "mail: ") {
		return strings.TrimPrefix(err.Error(), "mail: ")
	}
	return "The mail server did not answer. Try again in a moment."
}

func (s *Server) mxBase(r *http.Request) MXPage {
	id := auth.From(r.Context())
	pg := MXPage{Admin: s.ws != nil && s.ws.IsAdmin(r.Context(), id.OrgID, id.PrincipalID), Folder: "Inbox"}
	if srv, err := s.mbx.GetServer(r.Context(), id.OrgID); err == nil {
		pg.Configured, pg.Server = true, srv
	}
	if a, ok, err := s.mbx.Address(r.Context(), id.OrgID, id.PrincipalID); err == nil && ok {
		pg.Connected, pg.Address = true, a
	}
	return pg
}

func (s *Server) getMail(w http.ResponseWriter, r *http.Request) {
	if !s.mxOn(w, r) {
		return
	}
	id := auth.From(r.Context())
	pg := s.mxBase(r)
	if f := strings.TrimSpace(r.URL.Query().Get("folder")); f != "" {
		pg.Folder = f
	}
	if pg.Configured && pg.Connected {
		pg.Offset, _ = strconv.Atoi(r.URL.Query().Get("offset"))
		if pg.Offset < 0 {
			pg.Offset = 0
		}
		var err error
		if pg.Messages, pg.Total, err = s.mbx.List(r.Context(), id.OrgID, id.PrincipalID, pg.Folder, pg.Offset, mxPage); err != nil {
			pg.Error = s.mxText(r, err)
		}
		if fs, err := s.mbx.Folders(r.Context(), id.OrgID, id.PrincipalID); err == nil {
			pg.Folders = fs
		}
		pg.HasPrev, pg.Prev = pg.Offset > 0, max(0, pg.Offset-mxPage)
		pg.HasNext, pg.Next = pg.Offset+mxPage < pg.Total, pg.Offset+mxPage
	}
	s.render(w, r, "webmail", page{Title: "Mail", MX: &pg})
}

func (s *Server) getMailMessage(w http.ResponseWriter, r *http.Request) {
	if !s.mxOn(w, r) {
		return
	}
	id := auth.From(r.Context())
	pg := s.mxBase(r)
	pg.Folder = strings.TrimSpace(r.URL.Query().Get("folder"))
	if pg.Folder == "" {
		pg.Folder = "Inbox"
	}
	uid, _ := strconv.ParseUint(r.URL.Query().Get("uid"), 10, 32)
	m, err := s.mbx.Read(r.Context(), id.OrgID, id.PrincipalID, pg.Folder, uint32(uid))
	if err != nil {
		pg.Error = s.mxText(r, err)
	} else {
		pg.Message = &m
	}
	s.render(w, r, "webmail", page{Title: "Mail", MX: &pg})
}

func (s *Server) getMailCompose(w http.ResponseWriter, r *http.Request) {
	if !s.mxOn(w, r) {
		return
	}
	pg := s.mxBase(r)
	pg.Compose = true
	pg.To, pg.Subject = r.URL.Query().Get("to"), r.URL.Query().Get("subject")
	if s.mailtools != nil {
		id := auth.From(r.Context())
		pg.Templates, _ = s.mailtools.Templates(r.Context(), id.OrgID, id.PrincipalID)
		if tid := r.URL.Query().Get("template"); tid != "" {
			for _, t := range pg.Templates {
				if t.ID == tid {
					pg.TemplateID, pg.Subject, pg.Body = t.ID, t.Subject, t.Body
				}
			}
		}
	}
	s.render(w, r, "webmail", page{Title: "Write mail", MX: &pg})
}

func addrList(v string) []string {
	var out []string
	for _, a := range strings.FieldsFunc(v, func(r rune) bool { return r == ',' || r == ';' || r == '\n' }) {
		if a = strings.TrimSpace(a); a != "" {
			out = append(out, a)
		}
	}
	return out
}

func (s *Server) postMailSendMX(w http.ResponseWriter, r *http.Request) {
	if !s.mxOn(w, r) {
		return
	}
	id := auth.From(r.Context())
	pg := s.mxBase(r)
	pg.Compose = true
	pg.To, pg.Cc, pg.Subject, pg.Body = r.FormValue("to"), r.FormValue("cc"), r.FormValue("subject"), r.FormValue("body")
	err := s.mbx.Send(r.Context(), id.OrgID, id.PrincipalID, mail.Outgoing{To: addrList(pg.To), Cc: addrList(pg.Cc), Subject: pg.Subject, Body: pg.Body})
	if err != nil {
		pg.Error = s.mxText(r, err)
		s.render(w, r, "webmail", page{Title: "Write mail", MX: &pg})
		return
	}
	pg = s.mxBase(r)
	pg.Notice = "Sent."
	s.render(w, r, "webmail", page{Title: "Mail", MX: &pg})
}

func (s *Server) postMailArchiveMX(w http.ResponseWriter, r *http.Request) {
	if !s.mxOn(w, r) {
		return
	}
	id := auth.From(r.Context())
	uid, _ := strconv.ParseUint(r.FormValue("uid"), 10, 32)
	if err := s.mbx.Archive(r.Context(), id.OrgID, id.PrincipalID, r.FormValue("folder"), uint32(uid)); err != nil {
		pg := s.mxBase(r)
		pg.Error = s.mxText(r, err)
		s.render(w, r, "webmail", page{Title: "Mail", MX: &pg})
		return
	}
	http.Redirect(w, r, "/mail/box?folder="+r.FormValue("folder"), http.StatusSeeOther)
}

func (s *Server) postMailConnect(w http.ResponseWriter, r *http.Request) {
	if !s.mxOn(w, r) {
		return
	}
	id := auth.From(r.Context())
	if err := s.mbx.Connect(r.Context(), id.OrgID, id.PrincipalID, r.FormValue("address"), r.FormValue("password")); err != nil {
		pg := s.mxBase(r)
		pg.Error = s.mxText(r, err)
		s.render(w, r, "webmail", page{Title: "Mail", MX: &pg})
		return
	}
	http.Redirect(w, r, "/mail/box", http.StatusSeeOther)
}

func (s *Server) postMailDisconnect(w http.ResponseWriter, r *http.Request) {
	if !s.mxOn(w, r) {
		return
	}
	id := auth.From(r.Context())
	if err := s.mbx.Disconnect(r.Context(), id.OrgID, id.PrincipalID); err != nil && !errors.Is(err, mail.ErrNoMailbox) {
		pg := s.mxBase(r)
		pg.Error = s.mxText(r, err)
		s.render(w, r, "webmail", page{Title: "Mail", MX: &pg})
		return
	}
	http.Redirect(w, r, "/mail/box", http.StatusSeeOther)
}

func (s *Server) getMailServer(w http.ResponseWriter, r *http.Request) {
	if !s.mxOn(w, r) {
		return
	}
	pg := s.mxBase(r)
	if !pg.Admin {
		s.fail(w, r, http.StatusForbidden, "only an admin does that")
		return
	}
	if !pg.Configured {
		pg.Server = mail.Server{IMAPPort: 993, IMAPSecurity: "tls", SMTPPort: 465, SMTPSecurity: "tls"}
	}
	s.render(w, r, "mailserver", page{Title: "Mail server", MX: &pg})
}

func (s *Server) postMailServer(w http.ResponseWriter, r *http.Request) {
	if !s.mxOn(w, r) {
		return
	}
	id := auth.From(r.Context())
	atoi := func(k string) int { n, _ := strconv.Atoi(strings.TrimSpace(r.FormValue(k))); return n }
	v := mail.Server{IMAPHost: r.FormValue("imap_host"), IMAPPort: atoi("imap_port"), IMAPSecurity: r.FormValue("imap_security"),
		SMTPHost: r.FormValue("smtp_host"), SMTPPort: atoi("smtp_port"), SMTPSecurity: r.FormValue("smtp_security")}
	pg := s.mxBase(r)
	if err := s.mbx.SetServer(r.Context(), id.OrgID, id.PrincipalID, v); err != nil {
		if errors.Is(err, mail.ErrNotAdmin) {
			s.fail(w, r, http.StatusForbidden, err.Error())
			return
		}
		pg.Server, pg.Error = v, s.mxText(r, err)
		s.render(w, r, "mailserver", page{Title: "Mail server", MX: &pg})
		return
	}
	pg = s.mxBase(r)
	pg.Notice = "Saved."
	s.render(w, r, "mailserver", page{Title: "Mail server", MX: &pg})
}
