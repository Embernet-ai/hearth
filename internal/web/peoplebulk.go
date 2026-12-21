package web

// Adding and removing people in bulk: a seasonal crew, a school year, a new shift. One list, one button.
//
// The list is one person a line: "email", "name,email", "name<TAB>email" or "Name <email>". Add makes every account with a
// set-password link (mailed when the organisation's own mail is set up), suspend and restore move every listed account in one
// step. Each line gets its own answer in the CSV that comes back, so one bad address never stops the rest and the admin can see
// exactly what happened to whom. Everything goes through the same methods as the one-at-a-time form, so every authority check and
// every audit row is the same.

import (
	"encoding/csv"
	"fmt"
	"net/http"
	"net/mail"
	"strings"

	"github.com/Embernet-ai/hearth/internal/auth"
)

const bulkPeopleMax = 1000

type bulkRow struct{ name, email string }

// parseBulkPeople reads the list. A line that is blank or starts with # is skipped.
func parseBulkPeople(list string) []bulkRow {
	var rows []bulkRow
	for _, ln := range strings.Split(strings.ReplaceAll(list, "\r", ""), "\n") {
		ln = strings.TrimSpace(ln)
		if ln == "" || strings.HasPrefix(ln, "#") {
			continue
		}
		var name, email string
		switch {
		case strings.Contains(ln, "<") && strings.HasSuffix(ln, ">"):
			i := strings.LastIndex(ln, "<")
			name, email = strings.Trim(strings.TrimSpace(ln[:i]), `",`), ln[i+1:len(ln)-1]
		case strings.ContainsAny(ln, ",\t;"):
			parts := strings.FieldsFunc(ln, func(r rune) bool { return r == ',' || r == '\t' || r == ';' })
			if len(parts) >= 2 {
				name, email = strings.TrimSpace(parts[0]), strings.TrimSpace(parts[1])
				if strings.Contains(name, "@") && !strings.Contains(email, "@") {
					name, email = email, name
				}
			}
		default:
			email = ln
		}
		rows = append(rows, bulkRow{name: strings.TrimSpace(name), email: strings.TrimSpace(email)})
	}
	return rows
}

func (s *Server) postPeopleBulk(w http.ResponseWriter, r *http.Request) {
	id := auth.From(r.Context())
	if err := r.ParseForm(); err != nil {
		s.fail(w, r, http.StatusBadRequest, "malformed form")
		return
	}
	action := r.FormValue("action")
	if action != "add" && action != "suspend" && action != "restore" {
		s.fail(w, r, http.StatusBadRequest, "choose add, suspend or restore")
		return
	}
	rows := parseBulkPeople(r.FormValue("list"))
	if len(rows) == 0 {
		s.fail(w, r, http.StatusBadRequest, "the list is empty")
		return
	}
	if len(rows) > bulkPeopleMax {
		s.fail(w, r, http.StatusBadRequest, fmt.Sprintf("at most %d people at a time", bulkPeopleMax))
		return
	}
	byEmail := map[string]string{}
	if action != "add" {
		people, err := s.auth.People(r.Context(), id.OrgID)
		if err != nil {
			s.fail(w, r, http.StatusInternalServerError, "could not read the people")
			return
		}
		for _, p := range people {
			if p.Email != "" {
				byEmail[strings.ToLower(p.Email)] = p.PrincipalID
			}
		}
	}

	w.Header().Set("Content-Type", "text/csv; charset=utf-8")
	w.Header().Set("Content-Disposition", `attachment; filename="people-`+action+`.csv"`)
	w.Header().Set("Cache-Control", "no-store")
	cw := csv.NewWriter(w)
	_ = cw.Write([]string{"name", "email", "result", "set-password link"})
	for _, row := range rows {
		if a, err := mail.ParseAddress(row.email); err != nil {
			_ = cw.Write([]string{row.name, row.email, "not an email address", ""})
			continue
		} else {
			row.email = a.Address
		}
		switch action {
		case "add":
			l, err := s.auth.AddPersonWithLink(r.Context(), id.OrgID, id.PrincipalID, row.name, row.email)
			if err != nil {
				_ = cw.Write([]string{row.name, row.email, "not added: " + strings.TrimPrefix(err.Error(), "auth: "), ""})
				continue
			}
			url := s.linkBase(r) + "/set-password?t=" + l.Token
			result := "added"
			if s.orgMail != nil && s.orgMail.Configured(r.Context(), id.OrgID) {
				name := row.name
				if name == "" {
					name = row.email
				}
				body := fmt.Sprintf("Hello %s,\n\nUse this link to choose your password for Hearth. It works once and expires in 24 hours:\n\n%s\n\nIf you were not expecting this, ignore this email.\n", name, url)
				if err := s.orgMail.Send(r.Context(), id.OrgID, row.email, "Choose your Hearth password", body); err == nil {
					result, url = "added and mailed", ""
				}
			}
			_ = cw.Write([]string{row.name, row.email, result, url})
		default:
			pid, ok := byEmail[strings.ToLower(row.email)]
			if !ok {
				_ = cw.Write([]string{row.name, row.email, "no such person", ""})
				continue
			}
			status, done := "suspended", "suspended"
			if action == "restore" {
				status, done = "active", "restored"
			}
			if err := s.auth.SetPersonStatus(r.Context(), id.OrgID, id.PrincipalID, pid, status); err != nil {
				_ = cw.Write([]string{row.name, row.email, "not changed: " + strings.TrimPrefix(err.Error(), "auth: "), ""})
				continue
			}
			_ = cw.Write([]string{row.name, row.email, done, ""})
		}
	}
	cw.Flush()
}
