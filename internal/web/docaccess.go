package web

// Asking for access to a document. A person who opens a document they cannot see is told it exists in their organization and can ask the owner for access;
// the owner gets a notification with the person's note and shares the document from the Share dialog.

import (
	"fmt"
	"html"
	"net/http"
	"strings"
	"time"

	"github.com/Embernet-ai/hearth/internal/auth"
	"github.com/Embernet-ai/hearth/internal/core"
	"github.com/Embernet-ai/hearth/internal/notify"
)

// askForAccess answers a GET for a document the person cannot open, when it exists in their organization. It reports whether it answered.
func (s *Server) askForAccess(w http.ResponseWriter, r *http.Request, id *auth.Identity) bool {
	docID := r.PathValue("id")
	info, err := s.docs.AccessRequestInfo(r.Context(), id.OrgID, docID)
	if err != nil {
		return false
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(http.StatusForbidden)
	fmt.Fprintf(w, `<!doctype html><html lang="en"><head><meta charset="utf-8"><meta name="viewport" content="width=device-width,initial-scale=1"><meta name="robots" content="noindex"><title>You need access</title>
<link rel="stylesheet" href="/static/%s/hearth.css"></head><body><main class="card" style="max-width:32rem;margin:3rem auto;padding:1.2rem">
<h1>You need access</h1><p>%s is a document in your organization, and you have not been given access. Ask its owner.</p>
<form method="post" action="/documents/%s/request-access"><label>Add a note, if you like<br><textarea name="note" rows="3" maxlength="500" style="width:100%%"></textarea></label>
<p><button type="submit" data-f="request-access">Request access</button></p></form></main></body></html>`, assetVersion(), html.EscapeString(strings.TrimSpace(info.Title)), html.EscapeString(docID))
	return true
}

// postRequestAccess tells the owner of a document that somebody asked for access.
func (s *Server) postRequestAccess(w http.ResponseWriter, r *http.Request) {
	id := auth.From(r.Context())
	docID := r.PathValue("id")
	info, err := s.docs.AccessRequestInfo(r.Context(), id.OrgID, docID)
	if err != nil || id.Guest {
		s.fail(w, r, http.StatusNotFound, "no such document")
		return
	}
	if err := r.ParseForm(); err != nil {
		s.fail(w, r, http.StatusBadRequest, "malformed form")
		return
	}
	note := strings.TrimSpace(r.FormValue("note"))
	if len(note) > 500 {
		note = note[:500]
	}
	if s.inbox != nil && info.OwnerID != "" {
		_, _ = s.inbox.Deliver(r.Context(), notify.Delivery{
			OrgID: id.OrgID, PrincipalID: info.OwnerID, Reason: notify.ReasonAssigned,
			Ref:   core.Ref{Type: core.EntityDocument, ID: docID},
			Title: "asked for access to " + info.Title, Excerpt: note, ActorID: id.PrincipalID,
			DedupeKey: "access-asked:" + docID + ":" + id.PrincipalID + ":" + time.Now().UTC().Format("2006-01-02"),
		})
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	fmt.Fprintf(w, `<!doctype html><html lang="en"><head><meta charset="utf-8"><meta name="viewport" content="width=device-width,initial-scale=1"><title>Request sent</title>
<link rel="stylesheet" href="/static/%s/hearth.css"></head><body><main class="card" style="max-width:32rem;margin:3rem auto;padding:1.2rem"><h1>Request sent</h1><p>The owner of %s has been told. You will be able to open it once they share it with you.</p><p><a href="/">Back to Hearth</a></p></main></body></html>`, assetVersion(), html.EscapeString(info.Title))
}
