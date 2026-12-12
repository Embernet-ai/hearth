package web

// The two pages a person without a session reaches: a booking page, where a guest picks a time, and a published wiki page, the
// company's public team site. Both are drawn here on the server as plain HTML with no script, because the guest has no Hearth
// interface and needs none. What they may do is exactly what the link carries: book a slot the page offers, cancel with the
// token they were given, or read a page somebody published.

import (
	"errors"
	"html/template"
	"net/http"
	"strings"
	"time"

	"github.com/Embernet-ai/hearth/internal/platform/markdown"
	"github.com/Embernet-ai/hearth/internal/workspace"
)

const publicShell = `<!doctype html><html lang="en"><head><meta charset="utf-8"><meta name="viewport" content="width=device-width,initial-scale=1">
<meta name="robots" content="noindex"><title>{{.Title}}</title>
<style>body{font:16px/1.5 system-ui,sans-serif;margin:0;background:#fafafa;color:#1a1a1a}main{max-width:44rem;margin:0 auto;padding:1.5rem 1rem}
h1{font-size:1.6rem;margin:.2rem 0}h2{font-size:1.1rem;margin:1.4rem 0 .4rem}.muted{color:#666}.slots{display:flex;flex-wrap:wrap;gap:.5rem}
button,.btn{font:inherit;padding:.5rem .9rem;border:1px solid #c33;background:#c33;color:#fff;border-radius:6px;cursor:pointer}
.slot{background:#fff;color:#c33}input{font:inherit;padding:.5rem;border:1px solid #bbb;border-radius:6px;width:100%;box-sizing:border-box;margin:.2rem 0 .8rem}
.err{background:#fde8e8;border:1px solid #e99;padding:.6rem;border-radius:6px}.ok{background:#e8f6e8;border:1px solid #9c9;padding:.6rem;border-radius:6px}
nav a{margin-right:.8rem}pre,code{background:#eee;padding:.1rem .3rem;border-radius:4px}@media(prefers-color-scheme:dark){body{background:#161616;color:#eee}.muted{color:#aaa}input,.slot{background:#222;color:#eee}pre,code{background:#262626}}</style></head><body><main>`

var bookingTmpl = template.Must(template.New("book").Parse(publicShell + `
<h1>{{.Page.Title}}</h1><p class="muted">With {{.Page.Owner}}, {{.Page.Minutes}} minutes. Times are shown in {{.TZ}}.</p>
{{if .Page.Description}}<p>{{.Page.Description}}</p>{{end}}
{{if .Err}}<p class="err" role="alert">{{.Err}}</p>{{end}}
{{if .Done}}<p class="ok" role="status">You are booked for {{.Done.Starts}}. A link to cancel is below. Keep it.</p>
<p><a href="{{.Done.CancelURL}}">Cancel this booking</a></p>
{{else}}
{{range .Days}}<h2>{{.Label}}</h2><div class="slots">{{range .Slots}}<a class="btn slot" href="?at={{.At}}">{{.Time}}</a>{{end}}</div>{{else}}<p>No times are open right now.</p>{{end}}
{{if .Picked}}<h2>Book {{.PickedLabel}}</h2><form method="post"><input type="hidden" name="at" value="{{.Picked}}">
<label>Your name<input name="name" required maxlength="200" autocomplete="name"></label>
<label>Your email<input name="email" type="email" required maxlength="254" autocomplete="email"></label><button type="submit">Book it</button></form>{{end}}
{{end}}</main></body></html>`))

var cancelTmpl = template.Must(template.New("cancel").Parse(publicShell + `
<h1>Cancel your booking</h1>{{if .Err}}<p class="err" role="alert">{{.Err}}</p>{{end}}
{{if .Done}}<p class="ok" role="status">Your booking is cancelled.</p>{{else}}<form method="post"><button type="submit">Cancel the booking</button></form>{{end}}</main></body></html>`))

var siteTmpl = template.Must(template.New("site").Parse(publicShell + `
{{if .Kids}}<nav>{{range .Kids}}<a href="/w/{{.ID}}">{{.Title}}</a>{{end}}</nav>{{end}}
<h1>{{.Page.Title}}</h1><p class="muted">Updated {{.Updated}}</p><article>{{.Body}}</article></main></body></html>`))

type slotDay struct {
	Label string
	Slots []struct{ At, Time string }
}

func (s *Server) publicOn(w http.ResponseWriter) bool {
	if s.ws == nil {
		http.NotFound(w, nil)
		return false
	}
	return true
}

func publicHeaders(w http.ResponseWriter) {
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("Content-Security-Policy", "default-src 'none'; style-src 'unsafe-inline'; base-uri 'none'; form-action 'self'; frame-ancestors 'none'")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("Referrer-Policy", "no-referrer")
}

func (s *Server) getBook(w http.ResponseWriter, r *http.Request) {
	s.bookPage(w, r, "", nil)
}

func (s *Server) bookPage(w http.ResponseWriter, r *http.Request, errMsg string, done *workspace.Booking) {
	if s.ws == nil {
		http.NotFound(w, r)
		return
	}
	pg, org, err := s.ws.PublicPage(r.Context(), r.PathValue("slug"))
	if err != nil {
		http.NotFound(w, r)
		return
	}
	loc, _ := time.LoadLocation(pg.TZ)
	slots, err := s.ws.Slots(r.Context(), pg, org, time.Now())
	if err != nil {
		http.Error(w, "could not load the times", http.StatusInternalServerError)
		return
	}
	var days []slotDay
	for _, sl := range slots {
		l := sl.Starts.In(loc)
		label := l.Format("Monday, January 2")
		if len(days) == 0 || days[len(days)-1].Label != label {
			days = append(days, slotDay{Label: label})
		}
		d := &days[len(days)-1]
		d.Slots = append(d.Slots, struct{ At, Time string }{sl.Starts.UTC().Format(time.RFC3339), l.Format("3:04 PM")})
	}
	data := map[string]any{"Title": pg.Title, "Page": pg, "TZ": pg.TZ, "Days": days, "Err": errMsg, "Done": nil}
	if at := r.FormValue("at"); at != "" {
		if t, err := time.Parse(time.RFC3339, at); err == nil {
			data["Picked"], data["PickedLabel"] = at, t.In(loc).Format("Monday, January 2 at 3:04 PM")
		}
	}
	if done != nil {
		data["Done"] = map[string]string{"Starts": done.Starts.In(loc).Format("Monday, January 2 at 3:04 PM"),
			"CancelURL": s.baseURL + "/book/cancel/" + done.CancelToken}
	}
	publicHeaders(w)
	_ = bookingTmpl.Execute(w, data)
}

func (s *Server) postBook(w http.ResponseWriter, r *http.Request) {
	if s.ws == nil {
		http.NotFound(w, r)
		return
	}
	at, err := time.Parse(time.RFC3339, r.FormValue("at"))
	if err != nil {
		s.bookPage(w, r, "Pick a time first.", nil)
		return
	}
	b, err := s.ws.BookSlot(r.Context(), r.PathValue("slug"), at, r.FormValue("name"), r.FormValue("email"), time.Now())
	switch {
	case err == nil:
		s.bookPage(w, r, "", b)
	case errors.Is(err, workspace.ErrNotFound):
		http.NotFound(w, r)
	case errors.Is(err, workspace.ErrConflict), errors.Is(err, workspace.ErrInvalid):
		s.bookPage(w, r, strings.TrimPrefix(strings.TrimPrefix(err.Error(), "that is already taken: "), "that is not valid: "), nil)
	default:
		// The block list says plainly that the address is blocked; any other failure is a server fault.
		if strings.HasPrefix(err.Error(), "Blocked:") {
			s.bookPage(w, r, "That email address cannot book here.", nil)
			return
		}
		s.log.ErrorContext(r.Context(), "book a slot", "error", err)
		http.Error(w, "that did not work", http.StatusInternalServerError)
	}
}

func (s *Server) cancelPage(w http.ResponseWriter, errMsg string, done bool) {
	publicHeaders(w)
	_ = cancelTmpl.Execute(w, map[string]any{"Title": "Cancel your booking", "Err": errMsg, "Done": done})
}

func (s *Server) getBookCancel(w http.ResponseWriter, r *http.Request) {
	if s.ws == nil {
		http.NotFound(w, r)
		return
	}
	s.cancelPage(w, "", false)
}

func (s *Server) postBookCancel(w http.ResponseWriter, r *http.Request) {
	if s.ws == nil {
		http.NotFound(w, r)
		return
	}
	if err := s.ws.CancelByToken(r.Context(), r.PathValue("token")); err != nil {
		if errors.Is(err, workspace.ErrNotFound) {
			s.cancelPage(w, "That booking is already cancelled, or the link is wrong.", false)
			return
		}
		http.Error(w, "that did not work", http.StatusInternalServerError)
		return
	}
	s.cancelPage(w, "", true)
}

func (s *Server) getPublicWiki(w http.ResponseWriter, r *http.Request) {
	if s.ws == nil {
		http.NotFound(w, r)
		return
	}
	pg, err := s.ws.PublishedWikiPage(r.Context(), r.PathValue("id"))
	if err != nil {
		http.NotFound(w, r)
		return
	}
	kids, _ := s.ws.PublishedChildren(r.Context(), pg.ID)
	publicHeaders(w)
	_ = siteTmpl.Execute(w, map[string]any{"Title": pg.Title, "Page": pg, "Kids": kids, "Updated": pg.UpdatedAt.Format("January 2, 2006"),
		"Body": template.HTML(markdown.Render(pg.Body, markdown.Options{}))}) //nolint:gosec // Render escapes the source
}
