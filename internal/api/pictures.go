package api

// The one profile picture, for the apps that list people by their email: the phone's team and contacts. A person's picture address is kept
// on their Vord identity and served by Hearth (internal/web/avatar.go); this answers it for a list of emails in one call, so a phone shows the
// same face Hearth does without holding anything of its own.

import (
	"net/http"
	"net/url"
	"strings"

	"github.com/Embernet-ai/hearth/internal/vordsync"
)

// maxPictureEmails bounds one request: a roster is dozens of people, not thousands.
const maxPictureEmails = 200

// WithPictures turns on GET /v1/people/pictures. base is Hearth's public address and issuer the Vord issuer whose subjects name the pictures.
func (s *Service) WithPictures(base, issuer string) *Service {
	s.pictureBase, s.pictureIssuer = strings.TrimRight(base, "/"), strings.TrimSuffix(issuer, "/")
	return s
}

func (s *Service) pictureRoutes(mux *http.ServeMux) {
	mux.HandleFunc("GET /v1/people/pictures", s.peoplePictures)
}

// peoplePictures answers {"pictures": {"ann@example.com": "https://hearth.example.com/avatars/<sub>"}} for the emails asked (comma separated, or the
// email parameter repeated) who have a picture. People with none, and addresses nobody holds, are simply absent, so the caller shows initials.
func (s *Service) peoplePictures(w http.ResponseWriter, r *http.Request) {
	c := from(r)
	if s.pictureBase == "" || s.pictureIssuer == "" {
		writeErr(w, http.StatusNotFound, "pictures are not set up here")
		return
	}
	var emails []string
	for _, v := range r.URL.Query()["email"] {
		for _, e := range strings.Split(v, ",") {
			if e = strings.ToLower(strings.TrimSpace(e)); e != "" {
				emails = append(emails, e)
			}
		}
	}
	if len(emails) == 0 || len(emails) > maxPictureEmails {
		writeErr(w, http.StatusBadRequest, "ask for between 1 and 200 emails")
		return
	}
	rows, err := s.db.Query(r.Context(), `
		SELECT lower(ui.email::text), ui.subject
		FROM user_identities ui JOIN principals p ON p.id = ui.principal_id
		WHERE ui.issuer = $1 AND p.org_id = $2 AND p.status = 'active' AND p.kind = 'user' AND p.avatar_key IS NOT NULL
		  AND lower(ui.email::text) = ANY($3)`, s.pictureIssuer, c.OrgID, emails)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "could not read the pictures")
		return
	}
	defer rows.Close()
	out := map[string]string{}
	for rows.Next() {
		var email, sub string
		if err := rows.Scan(&email, &sub); err != nil {
			writeErr(w, http.StatusInternalServerError, "could not read the pictures")
			return
		}
		if addr, err := vordsync.PictureAddress(s.pictureBase, sub); err == nil {
			if _, perr := url.Parse(addr); perr == nil {
				out[email] = addr
			}
		}
	}
	writeJSON(w, http.StatusOK, map[string]any{"pictures": out})
}
