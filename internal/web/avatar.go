package web

// Profile pictures. Somebody puts one on their own account; everybody in the
// organisation sees it beside that person's name, because a face is found
// faster than a name. Without one, the same picture address serves their
// initials on a colour of their name, so a page never has to know who has a
// photo -- it always asks for /people/{id}/avatar.

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"html"
	"io"
	"net/http"
	"strings"
	"time"
	"unicode"

	"github.com/Embernet-ai/hearth/internal/auth"
	"github.com/Embernet-ai/hearth/internal/core"
	"github.com/Embernet-ai/hearth/internal/notify"
	"github.com/Embernet-ai/hearth/internal/university"
	"github.com/Embernet-ai/hearth/internal/vordsync"
)

// maxAvatarBytes is plenty for a face; a phone photo straight off the camera
// is the thing it stops, and the message says to crop it.
const maxAvatarBytes = 2 << 20

// PictureSyncer writes a person's picture address onto their Vord identity (internal/vordsync).
type PictureSyncer interface {
	SetPicture(ctx context.Context, email, address string) (bool, error)
}

// readAvatarUpload reads the one uploaded picture and returns it already cut to the house square.
func (s *Server) readAvatarUpload(w http.ResponseWriter, r *http.Request) ([]byte, string, bool) {
	r.Body = http.MaxBytesReader(w, r.Body, maxAvatarBytes+64<<10)
	if err := r.ParseMultipartForm(maxAvatarBytes + 64<<10); err != nil {
		s.fail(w, r, http.StatusRequestEntityTooLarge, "that picture is too big; 2 MB at most, a cropped photo is plenty")
		return nil, "", false
	}
	f, _, err := r.FormFile("avatar")
	if err != nil {
		s.fail(w, r, http.StatusBadRequest, "no picture was sent")
		return nil, "", false
	}
	defer f.Close()
	data, err := io.ReadAll(io.LimitReader(f, maxAvatarBytes+1))
	if err != nil {
		s.fail(w, r, http.StatusBadRequest, "could not read the picture")
		return nil, "", false
	}
	if len(data) > maxAvatarBytes {
		s.fail(w, r, http.StatusRequestEntityTooLarge, "that picture is too big; 2 MB at most, a cropped photo is plenty")
		return nil, "", false
	}
	out, kind, err := normalizeAvatar(data)
	if err != nil {
		s.fail(w, r, http.StatusBadRequest, err.Error())
		return nil, "", false
	}
	return out, kind, true
}

// putAvatar stores a picture that is already the house square, records who put it on whose profile, and pushes the address to Vord.
// An empty data removes the picture.
func (s *Server) putAvatar(ctx context.Context, orgID, actorID, targetID string, data []byte, kind string) error {
	fileID := ""
	if len(data) > 0 {
		stored, err := s.files.Upload(ctx, orgID, targetID, "avatar", kind, int64(len(data)), bytes.NewReader(data))
		if err != nil {
			return fmt.Errorf("store avatar: %w", err)
		}
		fileID = stored.ID
	}
	if err := s.auth.SetAvatarBy(ctx, orgID, actorID, targetID, fileID); err != nil {
		return err
	}
	if actorID != targetID && s.inbox != nil {
		title := "your profile picture"
		if fileID == "" {
			title = "your profile picture (removed it)"
		}
		if _, err := s.inbox.Deliver(ctx, notify.Delivery{
			OrgID: orgID, PrincipalID: targetID, Reason: notify.ReasonChanged, Ref: core.Ref{Type: core.EntityPrincipal, ID: targetID},
			Title: title, ActorID: actorID, DedupeKey: "avatar:" + targetID + ":" + fileID + ":" + time.Now().UTC().Format(time.RFC3339Nano),
		}); err != nil {
			s.log.WarnContext(ctx, "avatar: could not tell the person their picture was changed", "error", err)
		}
	}
	s.syncPicture(ctx, orgID, targetID)
	return nil
}

// syncPicture makes the Vord identity carry the picture address. It never fails the change that led to it: the picture is already saved, and
// the pass in main (keepPictures) repeats this for everybody until Vord agrees.
func (s *Server) syncPicture(ctx context.Context, orgID, principalID string) {
	if s.pictures == nil || s.baseURL == "" {
		return
	}
	sub, email, ok, err := s.auth.VordIdentity(ctx, s.vordIssuer, orgID, principalID)
	if err != nil || !ok {
		if err != nil {
			s.log.WarnContext(ctx, "avatar: no Vord identity read", "error", err)
		}
		return
	}
	addr := ""
	_, fileID, aerr := s.auth.Avatar(ctx, orgID, principalID)
	if aerr == nil && fileID != "" {
		addr, err = vordsync.PictureAddress(s.baseURL, sub)
	}
	if err == nil && aerr == nil {
		_, err = s.pictures.SetPicture(ctx, email, addr)
	}
	if err != nil {
		s.log.WarnContext(ctx, "avatar: Vord was not told the picture address yet; the next pass will", "error", err)
	}
}

func (s *Server) uploadAvatar(w http.ResponseWriter, r *http.Request) {
	id := auth.From(r.Context())
	data, kind, ok := s.readAvatarUpload(w, r)
	if !ok {
		return
	}
	if err := s.putAvatar(r.Context(), id.OrgID, id.PrincipalID, id.PrincipalID, data, kind); err != nil {
		s.log.ErrorContext(r.Context(), "set avatar", "error", err)
		s.fail(w, r, http.StatusInternalServerError, "could not save the picture")
		return
	}
	http.Redirect(w, r, "/account", http.StatusSeeOther)
}

func (s *Server) removeAvatar(w http.ResponseWriter, r *http.Request) {
	id := auth.From(r.Context())
	if err := s.putAvatar(r.Context(), id.OrgID, id.PrincipalID, id.PrincipalID, nil, ""); err != nil {
		s.log.ErrorContext(r.Context(), "remove avatar", "error", err)
		s.fail(w, r, http.StatusInternalServerError, "could not remove the picture")
		return
	}
	http.Redirect(w, r, "/account", http.StatusSeeOther)
}

// adminAvatar is an admin putting a picture on, or taking it off, somebody else's profile. The change is recorded with the admin as the actor
// and the person is told.
func (s *Server) adminAvatar(remove bool) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		id := auth.From(r.Context())
		if admin, err := s.auth.IsAdmin(r.Context(), id.OrgID, id.PrincipalID); err != nil || !admin {
			s.fail(w, r, http.StatusForbidden, "only an admin can change somebody else's picture")
			return
		}
		target := r.PathValue("id")
		if _, _, err := s.auth.Avatar(r.Context(), id.OrgID, target); err != nil {
			s.fail(w, r, http.StatusNotFound, "no such person")
			return
		}
		var data []byte
		var kind string
		if !remove {
			var ok bool
			if data, kind, ok = s.readAvatarUpload(w, r); !ok {
				return
			}
		}
		if err := s.putAvatar(r.Context(), id.OrgID, id.PrincipalID, target, data, kind); err != nil {
			s.log.ErrorContext(r.Context(), "admin avatar", "error", err)
			s.fail(w, r, http.StatusInternalServerError, "could not save the picture")
			return
		}
		http.Redirect(w, r, "/people/"+target, http.StatusSeeOther)
	}
}

// postAvatarHook is EmberOps changing a person's picture from its own profile page. The message is signed with the shared secret, exactly as the
// University's completion message is, and names the person whose picture it is and who is asking. Somebody changing their own needs nothing
// more; an admin changing another person's has to be an admin here.
func (s *Server) postAvatarHook(w http.ResponseWriter, r *http.Request) {
	body, err := io.ReadAll(io.LimitReader(r.Body, 4<<20))
	if err != nil || !university.Verify(s.avatarSecret, body, r.Header.Get(university.SignatureHeader)) {
		http.Error(w, "not signed", http.StatusUnauthorized)
		return
	}
	var m struct {
		Email  string `json:"email"`
		Actor  string `json:"actor"`
		Remove bool   `json:"remove"`
		Image  string `json:"image"`
		Sent   int64  `json:"sent"`
	}
	if json.Unmarshal(body, &m) != nil || m.Email == "" || m.Actor == "" {
		http.Error(w, "need email and actor", http.StatusBadRequest)
		return
	}
	if d := time.Since(time.Unix(m.Sent, 0)); d > 5*time.Minute || d < -5*time.Minute {
		http.Error(w, "stale", http.StatusBadRequest)
		return
	}
	orgID, target, err := s.auth.PrincipalByEmail(r.Context(), m.Email)
	if err != nil {
		http.Error(w, "no such person", http.StatusNotFound)
		return
	}
	actor := target
	if !strings.EqualFold(m.Actor, m.Email) {
		_, actor, err = s.auth.PrincipalByEmail(r.Context(), m.Actor)
		if err != nil {
			http.Error(w, "no such person", http.StatusNotFound)
			return
		}
		if admin, aerr := s.auth.IsAdmin(r.Context(), orgID, actor); aerr != nil || !admin {
			http.Error(w, "only an admin can change somebody else's picture", http.StatusForbidden)
			return
		}
	}
	var data []byte
	var kind string
	if !m.Remove {
		raw, derr := base64.StdEncoding.DecodeString(m.Image)
		if derr != nil || len(raw) > maxAvatarBytes {
			http.Error(w, "bad picture", http.StatusBadRequest)
			return
		}
		if data, kind, err = normalizeAvatar(raw); err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
	}
	if err := s.putAvatar(r.Context(), orgID, actor, target, data, kind); err != nil {
		s.log.ErrorContext(r.Context(), "avatar hook", "error", err)
		http.Error(w, "could not save", http.StatusInternalServerError)
		return
	}
	// The address Vord holds for them now ("" when they have no picture or no Vord identity), so EmberOps keeps Hearth's address and never a copy.
	addr := ""
	if sub, _, ok, _ := s.auth.VordIdentity(r.Context(), s.vordIssuer, orgID, target); ok {
		if _, fileID, aerr := s.auth.Avatar(r.Context(), orgID, target); aerr == nil && fileID != "" && s.baseURL != "" {
			addr, _ = vordsync.PictureAddress(s.baseURL, sub)
		}
	}
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(map[string]string{"picture": addr})
}

// getPublicAvatar is the address a person's picture has on their Vord identity. Nothing signs in to ask for it, so it is built to say nothing
// it should not: a subject nobody holds and a person with no picture get the same status, the same headers and the same plain silhouette,
// and a person with one gets only the picture, already redrawn as a 256 pixel square with none of what the sender put in the file.
func (s *Server) getPublicAvatar(w http.ResponseWriter, r *http.Request) {
	sub := r.PathValue("sub")
	hue := avatarHue(sub)
	orgID, fileID, found, err := s.auth.AvatarFileBySubject(r.Context(), sub)
	if err != nil {
		s.log.ErrorContext(r.Context(), "public avatar", "error", err)
		http.Error(w, "could not load the picture", http.StatusInternalServerError)
		return
	}
	var img []byte
	kind := ""
	if found && fileID != "" {
		img, kind = s.servedAvatar(r.Context(), orgID, fileID)
	}
	writePublicAvatar(w, r, hue, img, kind)
}

// writePublicAvatar is everything the public picture address answers with. A person with no picture and a subject nobody holds both arrive
// here with img nil and so cannot be told apart: one status, one set of headers, one drawing that depends on nothing but the address asked.
func writePublicAvatar(w http.ResponseWriter, r *http.Request, hue int, img []byte, kind string) {
	h := w.Header()
	h.Set("Cache-Control", "public, no-cache")
	h.Set("X-Content-Type-Options", "nosniff")
	h.Set("Content-Security-Policy", "default-src 'none'; sandbox")
	h.Set("Cross-Origin-Resource-Policy", "cross-origin")
	etag := fmt.Sprintf(`"n-%d"`, hue)
	if img != nil {
		sum := sha256.Sum256(img)
		etag = `"f-` + hex.EncodeToString(sum[:8]) + `"`
	}
	h.Set("ETag", etag)
	if r.Header.Get("If-None-Match") == etag {
		w.WriteHeader(http.StatusNotModified)
		return
	}
	if img != nil {
		h.Set("Content-Type", kind)
		_, _ = w.Write(img)
		return
	}
	h.Set("Content-Type", "image/svg+xml")
	fmt.Fprintf(w, `<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 64 64"><circle cx="32" cy="32" r="32" fill="hsl(%d 25%% 45%%)"/>`+
		`<circle cx="32" cy="25" r="11" fill="#fff" fill-opacity=".85"/><path d="M10 54c3-11 13-17 22-17s19 6 22 17a32 32 0 0 1-44 0z" fill="#fff" fill-opacity=".85"/></svg>`, hue)
}

// servedAvatar is somebody's stored picture redrawn as the house square. A picture stored before the redrawing existed is drawn again here,
// so nothing is ever served that was not; the result is kept in memory for the next request.
func (s *Server) servedAvatar(ctx context.Context, orgID, fileID string) ([]byte, string) {
	if v, ok := s.avatarCache.Load(fileID); ok {
		c := v.(servedPicture)
		return c.data, c.kind
	}
	_, rc, err := s.files.Open(ctx, orgID, fileID)
	if err != nil {
		return nil, ""
	}
	defer rc.Close()
	raw, err := io.ReadAll(io.LimitReader(rc, maxAvatarBytes+1))
	if err != nil || len(raw) > maxAvatarBytes {
		return nil, ""
	}
	out, kind, err := normalizeAvatar(raw)
	if err != nil {
		return nil, ""
	}
	if s.avatarCacheN.Add(1) > 512 {
		s.avatarCache.Clear()
		s.avatarCacheN.Store(0)
	}
	s.avatarCache.Store(fileID, servedPicture{out, kind})
	return out, kind
}

type servedPicture struct {
	data []byte
	kind string
}

// getAvatar serves somebody's picture, or their initials when they have none.
// Anyone signed in to the same organisation may see it, as they may see the
// name beside it. no-cache plus an ETag naming the picture: a browser asks
// each time but is told "unchanged" for nothing, and a new picture shows at
// once rather than whenever a cache expires.
func (s *Server) getAvatar(w http.ResponseWriter, r *http.Request) {
	id := auth.From(r.Context())
	name, fileID, err := s.auth.Avatar(r.Context(), id.OrgID, r.PathValue("id"))
	if errors.Is(err, auth.ErrNoPerson) {
		http.NotFound(w, r)
		return
	}
	if err != nil {
		s.log.ErrorContext(r.Context(), "avatar", "error", err)
		http.Error(w, "could not load the picture", http.StatusInternalServerError)
		return
	}

	etag := `"i-` + fmt.Sprintf("%d", avatarHue(name)) + "-" + initials(name) + `"`
	if fileID != "" {
		etag = `"f-` + fileID + `"`
	}
	w.Header().Set("Cache-Control", "private, no-cache")
	w.Header().Set("ETag", etag)
	if r.Header.Get("If-None-Match") == etag {
		w.WriteHeader(http.StatusNotModified)
		return
	}

	if fileID != "" {
		if img, kind := s.servedAvatar(r.Context(), id.OrgID, fileID); img != nil {
			w.Header().Set("Content-Type", kind)
			w.Header().Set("X-Content-Type-Options", "nosniff")
			w.Header().Set("Content-Length", fmt.Sprintf("%d", len(img)))
			_, _ = w.Write(img)
			return
		}
		s.log.WarnContext(r.Context(), "avatar file missing; serving initials", "file", fileID)
	}

	// Initials. Drawn here, from nothing but two escaped letters and a number,
	// so there is nothing in it anybody typed that could be anything but text.
	w.Header().Set("Content-Type", "image/svg+xml")
	fmt.Fprintf(w, `<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 64 64">`+
		`<circle cx="32" cy="32" r="32" fill="hsl(%d 55%% 40%%)"/>`+
		`<text x="32" y="32" dy=".35em" text-anchor="middle" font-family="system-ui,Segoe UI,sans-serif" `+
		`font-size="26" font-weight="700" fill="#fff">%s</text></svg>`,
		avatarHue(name), html.EscapeString(initials(name)))
}

// initials is up to two letters of a name: "Luis Navarro" is LR.
func initials(name string) string {
	var out []rune
	for _, w := range strings.Fields(name) {
		for _, c := range w {
			out = append(out, unicode.ToUpper(c))
			break
		}
		if len(out) == 2 {
			break
		}
	}
	if len(out) == 0 {
		return "?"
	}
	return string(out)
}

// avatarHue is a colour for a name: the same name is the same colour
// everywhere, and different people are usually different colours.
func avatarHue(name string) int {
	h := 0
	for _, c := range name {
		h = (h*31 + int(c)) % 360
	}
	return h
}
