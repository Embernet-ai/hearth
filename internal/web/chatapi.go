package web

// The chat's JSON endpoints: the newest page and earlier pages, posting with media and embeds, reactions, threads, search, media
// served from Hearth's own origin, the GIF picker proxied so the provider key never reaches a browser, and the admin's settings.
//
// They sit on the same internal/channels service the channel page uses, with the same membership checks, and publish on the same
// per-channel realtime topic, so there is one chat and one way into it.

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"html"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/Embernet-ai/hearth/internal/auth"
	"github.com/Embernet-ai/hearth/internal/channels"
	"github.com/Embernet-ai/hearth/internal/docs"
	"github.com/Embernet-ai/hearth/internal/platform/blob"
	"github.com/Embernet-ai/hearth/internal/realtime"
	"github.com/google/uuid"
)

type chatMsg struct {
	ID          string           `json:"id"`
	ParentID    string           `json:"parentId,omitempty"`
	AuthorID    string           `json:"authorId"`
	Author      string           `json:"author"`
	AuthorReal  string           `json:"authorReal"`
	Body        string           `json:"body"`
	CreatedAt   time.Time        `json:"createdAt"`
	EditedAt    *time.Time       `json:"editedAt,omitempty"`
	Replies     int              `json:"replies"`
	LastReplyAt *time.Time       `json:"lastReplyAt,omitempty"`
	Mine        bool             `json:"mine"`
	Reactions   []chatReaction   `json:"reactions"`
	Attachments []chatAttachment `json:"attachments"`
	Embeds      []channels.Embed `json:"embeds"`
	Mentions    []chatMention    `json:"mentions"`
	Pinned      bool             `json:"pinned"`
}
type chatReaction struct {
	Emoji  string   `json:"emoji"`
	Count  int      `json:"count"`
	Mine   bool     `json:"mine"`
	People []string `json:"people"`
}
type chatAttachment struct {
	ID         string `json:"id"`
	Kind       string `json:"kind"`
	Name       string `json:"name"`
	Type       string `json:"type"`
	Size       int64  `json:"size"`
	URL        string `json:"url"`
	DurationMS int    `json:"durationMs,omitempty"`
	Waveform   []int  `json:"waveform,omitempty"`
}
type chatMention struct {
	Type  string `json:"type"`
	ID    string `json:"id"`
	Label string `json:"label"`
}

func chatDTO(me string, list []*channels.Message) []chatMsg {
	out := make([]chatMsg, 0, len(list))
	for _, m := range list {
		d := chatMsg{ID: m.ID, AuthorID: m.AuthorID, Author: m.AuthorName, AuthorReal: m.AuthorReal, Body: m.Body, CreatedAt: m.CreatedAt,
			EditedAt: m.EditedAt, Replies: m.Replies, LastReplyAt: m.LastReplyAt, Mine: m.AuthorID == me, Pinned: m.Pinned,
			Reactions: []chatReaction{}, Attachments: []chatAttachment{}, Embeds: []channels.Embed{}, Mentions: []chatMention{}}
		if m.ParentID != nil {
			d.ParentID = *m.ParentID
		}
		for _, r := range m.Reactions {
			cr := chatReaction{Emoji: r.Emoji, Count: r.Count, People: r.People}
			for _, p := range r.Members {
				cr.Mine = cr.Mine || p == me
			}
			d.Reactions = append(d.Reactions, cr)
		}
		for _, a := range m.Attachments {
			d.Attachments = append(d.Attachments, chatAttachment{ID: a.FileID, Kind: a.Kind, Name: a.Filename, Type: a.Type,
				Size: a.Size, URL: "/chat/media/" + a.FileID, DurationMS: a.DurationMS, Waveform: a.Waveform})
		}
		for _, e := range m.Embeds {
			if e.Type == "gif" {
				e.URL = "/chat/gif?u=" + url.QueryEscape(e.URL)
				if e.Preview != "" {
					e.Preview = "/chat/gif?u=" + url.QueryEscape(e.Preview)
				}
			}
			d.Embeds = append(d.Embeds, e)
		}
		for _, mn := range m.Mentions {
			d.Mentions = append(d.Mentions, chatMention{Type: string(mn.Type), ID: mn.ID, Label: mn.Label})
		}
		out = append(out, d)
	}
	return out
}

// filesAway is whether an error is the file store being away. People are told so in plain words, with a 503, and nothing else is affected.
func filesAway(err error) bool { return errors.Is(err, blob.ErrUnavailable) }

func (s *Server) chatErr(w http.ResponseWriter, err error) {
	code := http.StatusInternalServerError
	switch {
	case filesAway(err):
		s.writeJSON(w, http.StatusServiceUnavailable, map[string]string{"error": blob.UnavailableMessage})
		return
	case errors.Is(err, channels.ErrNotFound):
		code = http.StatusNotFound
	case errors.Is(err, channels.ErrNotMember), errors.Is(err, channels.ErrArchived), errors.Is(err, channels.ErrLocked), errors.Is(err, channels.ErrNotPoster), errors.Is(err, channels.ErrNotRoomManager):
		code = http.StatusForbidden
	case errors.Is(err, channels.ErrEmpty), errors.Is(err, channels.ErrDeleted), errors.Is(err, channels.ErrDMPeople), errors.Is(err, channels.ErrNotRoom), errors.Is(err, channels.ErrSlug):
		code = http.StatusBadRequest
	}
	msg := strings.TrimPrefix(err.Error(), "channels: ")
	if code == http.StatusInternalServerError {
		s.log.Error("chat api", "error", err)
		msg = "something went wrong"
	}
	s.writeJSON(w, code, map[string]string{"error": msg})
}

func (s *Server) chatMessages(w http.ResponseWriter, r *http.Request) {
	id := auth.From(r.Context())
	chID := r.PathValue("id")
	if _, err := s.channels.Get(r.Context(), id.OrgID, id.PrincipalID, chID); err != nil {
		s.chatErr(w, err)
		return
	}
	var before time.Time
	if b := r.URL.Query().Get("before"); b != "" {
		t, err := time.Parse(time.RFC3339Nano, b)
		if err != nil {
			s.writeJSON(w, http.StatusBadRequest, map[string]string{"error": "before is a time"})
			return
		}
		before = t
	}
	limit := 50
	if l, err := strconv.Atoi(r.URL.Query().Get("limit")); err == nil && l > 0 && l <= 200 {
		limit = l
	}
	list, err := s.channels.ChannelPage(r.Context(), id.OrgID, chID, before, limit)
	if err != nil {
		s.chatErr(w, err)
		return
	}
	// Opening the newest page is what marks the channel read; paging backwards is not. Where the person had read to is sent first, so the
	// page can draw its "New" line there.
	var lastRead *time.Time
	hadUnread := false
	if c, err := s.channels.Get(r.Context(), id.OrgID, id.PrincipalID, chID); err == nil {
		lastRead = c.LastRead
		hadUnread = c.LastAt != nil && (c.LastRead == nil || c.LastAt.After(*c.LastRead))
	}
	if before.IsZero() && r.URL.Query().Get("peek") == "" {
		_ = s.channels.MarkRead(r.Context(), chID, id.PrincipalID)
		// Reading in one window clears the badge in the person's other windows and in EmberOps and Thoth. Only when something was unread, so
		// the refresh this event causes finds nothing new to say and the two do not chase each other.
		if hadUnread {
			s.hub.Publish(realtime.PersonTopic(id.PrincipalID), realtime.Event{Name: "inbox", Data: "read"})
		}
	}
	s.writeJSON(w, http.StatusOK, map[string]any{"messages": chatDTO(id.PrincipalID, list), "more": len(list) == limit, "lastRead": lastRead})
}

func (s *Server) chatReplies(w http.ResponseWriter, r *http.Request) {
	id := auth.From(r.Context())
	parent := r.PathValue("id")
	// The thread is readable by whoever can read the channel its parent is in.
	if _, err := s.channels.CanReadMessage(r.Context(), id.OrgID, id.PrincipalID, parent); err != nil {
		s.chatErr(w, err)
		return
	}
	list, err := s.channels.Replies(r.Context(), id.OrgID, parent, 200)
	if err != nil {
		s.chatErr(w, err)
		return
	}
	s.writeJSON(w, http.StatusOK, map[string]any{"messages": chatDTO(id.PrincipalID, list)})
}

type chatPost struct {
	Body        string `json:"body"`
	Parent      string `json:"parent"`
	Attachments []struct {
		ID         string `json:"id"`
		Kind       string `json:"kind"`
		DurationMS int    `json:"durationMs"`
		Waveform   []int  `json:"waveform"`
	} `json:"attachments"`
	Gif *channels.Embed `json:"gif"`
}

func (s *Server) chatPostMessage(w http.ResponseWriter, r *http.Request) {
	id := auth.From(r.Context())
	chID := r.PathValue("id")
	var in chatPost
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<20)).Decode(&in); err != nil {
		s.writeJSON(w, http.StatusBadRequest, map[string]string{"error": "malformed message"})
		return
	}
	body := strings.TrimSpace(in.Body)
	// A message that is only a GIF or only media has no text, and is still a message.
	if body == "" && (in.Gif != nil || len(in.Attachments) > 0) {
		body = "​"
		if in.Gif != nil {
			body = "GIF"
		}
	}
	m, err := s.channels.Post(r.Context(), id.OrgID, id.Subjects, channels.PostParams{ChannelID: chID, ParentID: in.Parent, Body: body})
	if err != nil {
		s.chatErr(w, err)
		return
	}
	var files []channels.AttachParams
	for _, a := range in.Attachments {
		files = append(files, channels.AttachParams{FileID: a.ID, Kind: a.Kind, DurationMS: a.DurationMS, Waveform: a.Waveform})
	}
	if len(files) > 0 {
		if err := s.channels.AttachMedia(r.Context(), id.OrgID, id.PrincipalID, m.ID, files); err != nil {
			s.chatErr(w, err)
			return
		}
	}
	if in.Gif != nil && gifHostOK(in.Gif.URL) {
		g := channels.Embed{Type: "gif", URL: in.Gif.URL, Preview: in.Gif.Preview, Title: in.Gif.Title, Width: in.Gif.Width, Height: in.Gif.Height}
		_ = s.channels.SetEmbeds(r.Context(), id.OrgID, m.ID, []channels.Embed{g})
	}
	s.hub.Publish(realtime.ChannelTopic(chID), realtime.Event{Name: "message", Data: chID})
	s.chatAlert(r.Context(), id.OrgID, id.PrincipalID, s.chatNameOf(r.Context(), id.OrgID, id.PrincipalID, id.DisplayName), chID, body, m.Mentions)
	// Links are previewed after the reply is sent, so a slow site never slows a message.
	if first := firstLink(body); first != "" && in.Gif == nil {
		org, mid := id.OrgID, m.ID
		go func() {
			ctx, cancel := context.WithTimeout(context.Background(), 8*time.Second)
			defer cancel()
			if e, err := fetchPreview(ctx, first); err == nil && e != nil {
				if s.channels.SetEmbeds(ctx, org, mid, []channels.Embed{*e}) == nil {
					s.hub.Publish(realtime.ChannelTopic(chID), realtime.Event{Name: "message", Data: chID})
				}
			}
		}()
	}
	s.writeJSON(w, http.StatusOK, map[string]string{"id": m.ID})
}

func (s *Server) chatReact(w http.ResponseWriter, r *http.Request) {
	id := auth.From(r.Context())
	var in struct {
		Emoji string `json:"emoji"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 4096)).Decode(&in); err != nil {
		s.writeJSON(w, http.StatusBadRequest, map[string]string{"error": "malformed"})
		return
	}
	ch, err := s.channels.ToggleReaction(r.Context(), id.OrgID, id.PrincipalID, r.PathValue("id"), in.Emoji)
	if err != nil {
		s.chatErr(w, err)
		return
	}
	s.hub.Publish(realtime.ChannelTopic(ch), realtime.Event{Name: "message", Data: ch})
	s.writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

func (s *Server) chatSearch(w http.ResponseWriter, r *http.Request) {
	id := auth.From(r.Context())
	// ?channel= keeps the search to one conversation, for the box inside a channel or a direct message. The channel is read with the same rule
	// the page uses, so a person cannot search one they cannot open.
	var hits []channels.SearchHit
	var err error
	if chID := r.URL.Query().Get("channel"); chID != "" {
		if _, gerr := s.channels.Get(r.Context(), id.OrgID, id.PrincipalID, chID); gerr != nil {
			s.chatErr(w, gerr)
			return
		}
		hits, err = s.channels.SearchIn(r.Context(), id.OrgID, id.PrincipalID, chID, r.URL.Query().Get("q"), 40)
	} else {
		hits, err = s.channels.SearchMessages(r.Context(), id.OrgID, id.PrincipalID, r.URL.Query().Get("q"), 40)
	}
	if err != nil {
		s.chatErr(w, err)
		return
	}
	type hit struct {
		ID, Channel, ChannelName, Author, Excerpt string
		Archived                                  bool
		At                                        time.Time
	}
	out := make([]map[string]any, 0, len(hits))
	for _, h := range hits {
		out = append(out, map[string]any{"id": h.MessageID, "channel": h.ChannelID, "channelName": h.ChannelName,
			"archived": h.Archived, "author": h.AuthorName, "authorReal": h.AuthorReal, "authorId": h.AuthorID, "excerpt": h.Excerpt, "at": h.CreatedAt})
	}
	s.writeJSON(w, http.StatusOK, map[string]any{"hits": out})
}

// chatMarkRead is "mark all read" for a section of the list: the channels the page names, those this person is in and has something unread in.
func (s *Server) chatMarkRead(w http.ResponseWriter, r *http.Request) {
	id := auth.From(r.Context())
	var in struct {
		Channels []string `json:"channels"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<16)).Decode(&in); err != nil || len(in.Channels) == 0 || len(in.Channels) > 500 {
		s.writeJSON(w, http.StatusBadRequest, map[string]string{"error": "name the channels to mark read"})
		return
	}
	for _, c := range in.Channels {
		if _, err := uuid.Parse(c); err != nil {
			s.writeJSON(w, http.StatusBadRequest, map[string]string{"error": "that is not a channel"})
			return
		}
	}
	moved, err := s.channels.MarkChannelsRead(r.Context(), id.OrgID, id.PrincipalID, in.Channels)
	if err != nil {
		s.chatErr(w, err)
		return
	}
	// Clears the badge in the person's other windows and in EmberOps and Thoth, the same event opening a channel sends.
	if len(moved) > 0 {
		s.hub.Publish(realtime.PersonTopic(id.PrincipalID), realtime.Event{Name: "inbox", Data: "read"})
	}
	s.writeJSON(w, http.StatusOK, map[string]any{"marked": moved})
}

func (s *Server) chatUnread(w http.ResponseWriter, r *http.Request) {
	id := auth.From(r.Context())
	n, err := s.channels.UnreadTotal(r.Context(), id.OrgID, id.PrincipalID)
	if err != nil {
		s.chatErr(w, err)
		return
	}
	s.writeJSON(w, http.StatusOK, map[string]int{"unread": n})
}

// chatPeople feeds the @ picker: the people this person can see by name.
func (s *Server) chatPeople(w http.ResponseWriter, r *http.Request) {
	people, err := s.channels.People(r.Context(), auth.From(r.Context()).OrgID, auth.From(r.Context()).Subjects)
	if err != nil {
		s.chatErr(w, err)
		return
	}
	out := make([]map[string]string, 0, len(people))
	for _, p := range people {
		out = append(out, map[string]string{"id": p.ID, "name": p.Name, "handle": p.Handle, "real": p.Real, "nickname": p.Nickname})
	}
	s.writeJSON(w, http.StatusOK, map[string]any{"people": out})
}

// ---------------------------------------------------------------------------
// Settings
// ---------------------------------------------------------------------------

func (s *Server) chatSettingsGet(w http.ResponseWriter, r *http.Request) {
	id := auth.From(r.Context())
	st, err := s.channels.GetSettings(r.Context(), id.OrgID)
	if err != nil {
		s.chatErr(w, err)
		return
	}
	admin, _ := s.auth.IsAdmin(r.Context(), id.OrgID, id.PrincipalID)
	canRooms, _ := s.channels.MayManageRooms(r.Context(), id.OrgID, id.PrincipalID)
	s.writeJSON(w, http.StatusOK, map[string]any{"gifEnabled": st.GifEnabled && s.gifKey() != "", "gifRating": st.GifRating,
		"maxImageMb": st.MaxImageMB, "maxVideoMb": st.MaxVideoMB, "maxVoiceSecs": st.MaxVoiceSecs, "admin": admin, "canManageRooms": canRooms, "meetings": s.meetOn()})
}

func (s *Server) chatSettingsSave(w http.ResponseWriter, r *http.Request) {
	id := auth.From(r.Context())
	if admin, _ := s.auth.IsAdmin(r.Context(), id.OrgID, id.PrincipalID); !admin {
		s.writeJSON(w, http.StatusForbidden, map[string]string{"error": "only a workspace admin changes chat settings"})
		return
	}
	var in struct {
		GifEnabled   bool   `json:"gifEnabled"`
		GifRating    string `json:"gifRating"`
		MaxImageMB   int    `json:"maxImageMb"`
		MaxVideoMB   int    `json:"maxVideoMb"`
		MaxVoiceSecs int    `json:"maxVoiceSecs"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 4096)).Decode(&in); err != nil {
		s.writeJSON(w, http.StatusBadRequest, map[string]string{"error": "malformed"})
		return
	}
	err := s.channels.SaveSettings(r.Context(), id.OrgID, channels.Settings{GifEnabled: in.GifEnabled, GifRating: in.GifRating,
		MaxImageMB: in.MaxImageMB, MaxVideoMB: in.MaxVideoMB, MaxVoiceSecs: in.MaxVoiceSecs})
	if err != nil {
		s.writeJSON(w, http.StatusBadRequest, map[string]string{"error": strings.TrimPrefix(err.Error(), "channels: ")})
		return
	}
	s.writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

// ---------------------------------------------------------------------------
// Media: upload, and serving from Hearth's own origin (so the page's content security policy never changes)
// ---------------------------------------------------------------------------

func mediaKind(contentType string) string {
	switch {
	case strings.HasPrefix(contentType, "image/"):
		return "image"
	case strings.HasPrefix(contentType, "video/"):
		return "video"
	case strings.HasPrefix(contentType, "audio/"):
		return "voice"
	}
	return "file"
}

func (s *Server) chatUpload(w http.ResponseWriter, r *http.Request) {
	id := auth.From(r.Context())
	st, err := s.channels.GetSettings(r.Context(), id.OrgID)
	if err != nil {
		s.chatErr(w, err)
		return
	}
	// The biggest the admin allows is the most this request may carry at all.
	r.Body = http.MaxBytesReader(w, r.Body, int64(st.MaxVideoMB+1)<<20)
	mr, err := r.MultipartReader()
	if err != nil {
		s.writeJSON(w, http.StatusBadRequest, map[string]string{"error": "send the file as a form upload"})
		return
	}
	// Stream the file part straight to the store, so a video is never held in memory.
	for {
		part, err := mr.NextPart()
		if err != nil {
			s.writeJSON(w, http.StatusBadRequest, map[string]string{"error": "no file was sent"})
			return
		}
		if part.FormName() != "file" {
			continue
		}
		ct := part.Header.Get("Content-Type")
		kind := mediaKind(ct)
		limit := int64(st.MaxVideoMB) << 20
		if kind == "image" || kind == "file" {
			limit = int64(st.MaxImageMB) << 20
		}
		// The store needs the size up front; spool to a temp file under the cap.
		tmp, err := os.CreateTemp("", "chat-upload-*")
		if err != nil {
			s.chatErr(w, err)
			return
		}
		defer os.Remove(tmp.Name())
		defer tmp.Close()
		n, err := io.Copy(tmp, io.LimitReader(part, limit+1))
		if err != nil {
			s.writeJSON(w, http.StatusBadRequest, map[string]string{"error": "the upload was cut off"})
			return
		}
		if n > limit {
			s.writeJSON(w, http.StatusRequestEntityTooLarge, map[string]string{"error": fmt.Sprintf("that is over this workspace's %d MB limit for %s", limit>>20, kind)})
			return
		}
		if _, err := tmp.Seek(0, io.SeekStart); err != nil {
			s.chatErr(w, err)
			return
		}
		name := part.FileName()
		if name == "" {
			name = "upload"
		}
		f, err := s.files.Upload(r.Context(), id.OrgID, id.PrincipalID, name, ct, n, tmp)
		if err != nil {
			s.chatErr(w, err)
			return
		}
		s.writeJSON(w, http.StatusOK, map[string]any{"id": f.ID, "kind": kind, "name": f.Filename, "type": f.ContentType, "size": f.Size,
			"url": "/chat/media/" + f.ID})
		return
	}
}

// chatMedia serves an attachment to whoever can read the channel it was posted in, with range support so video seeks.
func (s *Server) chatMedia(w http.ResponseWriter, r *http.Request) {
	id := auth.From(r.Context())
	fid := r.PathValue("fid")
	ok, err := s.channels.AttachmentReadable(r.Context(), id.OrgID, id.PrincipalID, fid)
	if err != nil || !ok {
		// The uploader may see their own file before it is posted.
		meta, gerr := s.files.Get(r.Context(), id.OrgID, fid)
		if gerr != nil || meta.UploadedBy != id.PrincipalID {
			http.NotFound(w, r)
			return
		}
	}
	meta, err := s.files.Get(r.Context(), id.OrgID, fid)
	if err != nil {
		http.NotFound(w, r)
		return
	}
	ct := meta.ContentType
	// Only types a browser plays inline are served inline; anything else downloads.
	k := mediaKind(ct)
	if k == "file" || ct == "image/svg+xml" {
		w.Header().Set("Content-Disposition", fmt.Sprintf("attachment; filename=%q", meta.Filename))
		ct = "application/octet-stream"
	}
	w.Header().Set("Content-Type", ct)
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("Cache-Control", "private, max-age=3600")
	if !s.files.Available() {
		http.Error(w, blob.UnavailableMessage, http.StatusServiceUnavailable)
		return
	}
	rs := &lazySeeker{ctx: r.Context(), size: meta.Size, open: func() (io.ReadCloser, error) {
		_, rc, err := s.files.Open(r.Context(), id.OrgID, fid)
		return rc, err
	}}
	defer rs.Close()
	http.ServeContent(w, r, "", meta.CreatedAt, rs)
}

// lazySeeker lets http.ServeContent answer a range request over a stream: a seek reopens the object and skips to the offset.
type lazySeeker struct {
	ctx  context.Context
	size int64
	open func() (io.ReadCloser, error)
	rc   io.ReadCloser
	pos  int64
}

func (l *lazySeeker) Read(p []byte) (int, error) {
	if l.rc == nil {
		rc, err := l.open()
		if err != nil {
			return 0, err
		}
		l.rc = rc
		if l.pos > 0 {
			if _, err := io.CopyN(io.Discard, rc, l.pos); err != nil {
				return 0, err
			}
		}
	}
	n, err := l.rc.Read(p)
	l.pos += int64(n)
	return n, err
}

func (l *lazySeeker) Seek(off int64, whence int) (int64, error) {
	var np int64
	switch whence {
	case io.SeekStart:
		np = off
	case io.SeekCurrent:
		np = l.pos + off
	case io.SeekEnd:
		np = l.size + off
	}
	if np < 0 {
		return 0, errors.New("negative seek")
	}
	if np != l.pos && l.rc != nil {
		_ = l.rc.Close()
		l.rc = nil
	}
	l.pos = np
	return np, nil
}

func (l *lazySeeker) Close() {
	if l.rc != nil {
		_ = l.rc.Close()
	}
}

// ---------------------------------------------------------------------------
// GIFs
// ---------------------------------------------------------------------------

// gifKey is the GIF provider key. It comes from the install's secret like every other provider key and is only ever used on the server.
func (s *Server) gifKey() string { return strings.TrimSpace(os.Getenv("HEARTH_GIPHY_API_KEY")) }

func gifHostOK(u string) bool {
	p, err := url.Parse(u)
	if err != nil || p.Scheme != "https" {
		return false
	}
	h := strings.ToLower(p.Hostname())
	return h == "giphy.com" || strings.HasSuffix(h, ".giphy.com")
}

var gifClient = &http.Client{Timeout: 10 * time.Second}

func (s *Server) chatGifs(w http.ResponseWriter, r *http.Request) {
	id := auth.From(r.Context())
	st, err := s.channels.GetSettings(r.Context(), id.OrgID)
	if err != nil {
		s.chatErr(w, err)
		return
	}
	key := s.gifKey()
	if !st.GifEnabled || key == "" {
		s.writeJSON(w, http.StatusOK, map[string]any{"gifs": []any{}, "enabled": false})
		return
	}
	q := strings.TrimSpace(r.URL.Query().Get("q"))
	v := url.Values{"api_key": {key}, "limit": {"24"}, "rating": {st.GifRating}, "bundle": {"messaging_non_clips"}}
	if o := r.URL.Query().Get("pos"); o != "" {
		v.Set("offset", o)
	}
	ep := "https://api.giphy.com/v1/gifs/trending"
	if q != "" {
		ep = "https://api.giphy.com/v1/gifs/search"
		v.Set("q", q)
	}
	req, _ := http.NewRequestWithContext(r.Context(), http.MethodGet, ep+"?"+v.Encode(), nil)
	resp, err := gifClient.Do(req)
	if err != nil {
		s.writeJSON(w, http.StatusBadGateway, map[string]string{"error": "the GIF provider did not answer"})
		return
	}
	defer resp.Body.Close()
	var raw struct {
		Data []struct {
			Title  string `json:"title"`
			Images map[string]struct {
				URL    string `json:"url"`
				Width  string `json:"width"`
				Height string `json:"height"`
			} `json:"images"`
		} `json:"data"`
	}
	if resp.StatusCode != http.StatusOK || json.NewDecoder(io.LimitReader(resp.Body, 4<<20)).Decode(&raw) != nil {
		s.writeJSON(w, http.StatusBadGateway, map[string]string{"error": "the GIF provider refused the request"})
		return
	}
	out := []map[string]any{}
	for _, d := range raw.Data {
		full, small := d.Images["fixed_height"], d.Images["fixed_height_small"]
		if !gifHostOK(full.URL) {
			continue
		}
		wd, _ := strconv.Atoi(full.Width)
		ht, _ := strconv.Atoi(full.Height)
		prev := small.URL
		if !gifHostOK(prev) {
			prev = full.URL
		}
		out = append(out, map[string]any{"title": d.Title, "url": full.URL, "preview": prev,
			"previewUrl": "/chat/gif?u=" + url.QueryEscape(prev), "width": wd, "height": ht})
	}
	s.writeJSON(w, http.StatusOK, map[string]any{"gifs": out, "enabled": true})
}

// chatGifImage fetches a GIF for the browser, only from the provider's own hosts, so people's browsers never contact it.
func (s *Server) chatGifImage(w http.ResponseWriter, r *http.Request) {
	u := r.URL.Query().Get("u")
	if !gifHostOK(u) {
		http.NotFound(w, r)
		return
	}
	req, _ := http.NewRequestWithContext(r.Context(), http.MethodGet, u, nil)
	resp, err := gifClient.Do(req)
	if err != nil || resp.StatusCode != http.StatusOK {
		http.Error(w, "gif unavailable", http.StatusBadGateway)
		return
	}
	defer resp.Body.Close()
	ct := resp.Header.Get("Content-Type")
	if !strings.HasPrefix(ct, "image/") {
		http.NotFound(w, r)
		return
	}
	w.Header().Set("Content-Type", ct)
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("Cache-Control", "private, max-age=86400")
	_, _ = io.Copy(w, io.LimitReader(resp.Body, 20<<20))
}

// ---------------------------------------------------------------------------
// Link previews
// ---------------------------------------------------------------------------

var (
	linkRe  = regexp.MustCompile(`https?://[^\s<>"')]+`)
	ogTagRe = regexp.MustCompile(`(?is)<meta\s[^>]*?(?:property|name)\s*=\s*["'](og:title|og:description|og:image|twitter:title|twitter:description|twitter:image|description)["'][^>]*?content\s*=\s*["']([^"']*)["']`)
	ogRev   = regexp.MustCompile(`(?is)<meta\s[^>]*?content\s*=\s*["']([^"']*)["'][^>]*?(?:property|name)\s*=\s*["'](og:title|og:description|og:image|twitter:title|twitter:description|twitter:image|description)["']`)
	titleRe = regexp.MustCompile(`(?is)<title[^>]*>(.*?)</title>`)
)

func firstLink(body string) string {
	m := linkRe.FindString(body)
	return strings.TrimRight(m, ".,;:!?")
}

// previewClient will not dial a private, loopback or link-local address, so a pasted link cannot be used to look inside the network.
var previewClient = &http.Client{
	Timeout: 6 * time.Second,
	Transport: &http.Transport{
		DialContext: func(ctx context.Context, network, addr string) (net.Conn, error) {
			host, port, err := net.SplitHostPort(addr)
			if err != nil {
				return nil, err
			}
			ips, err := net.DefaultResolver.LookupIPAddr(ctx, host)
			if err != nil {
				return nil, err
			}
			for _, ip := range ips {
				a := ip.IP
				if a.IsLoopback() || a.IsPrivate() || a.IsLinkLocalUnicast() || a.IsUnspecified() || a.IsMulticast() || a.IsLinkLocalMulticast() ||
					(a.To4() != nil && a[len(a)-4] == 100 && a[len(a)-3]&0xc0 == 64) {
					return nil, errors.New("that address is not public")
				}
			}
			var d net.Dialer
			return d.DialContext(ctx, network, net.JoinHostPort(ips[0].IP.String(), port))
		},
		DisableKeepAlives: true,
	},
	CheckRedirect: func(req *http.Request, via []*http.Request) error {
		if len(via) >= 3 {
			return errors.New("too many redirects")
		}
		return nil
	},
}

func fetchPreview(ctx context.Context, link string) (*channels.Embed, error) {
	u, err := url.Parse(link)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") {
		return nil, errors.New("not a web link")
	}
	req, _ := http.NewRequestWithContext(ctx, http.MethodGet, link, nil)
	req.Header.Set("User-Agent", "Hearth link preview")
	req.Header.Set("Accept", "text/html")
	resp, err := previewClient.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK || !strings.Contains(resp.Header.Get("Content-Type"), "text/html") {
		return nil, errors.New("nothing to preview")
	}
	b, _ := io.ReadAll(io.LimitReader(resp.Body, 512<<10))
	e := &channels.Embed{Type: "link", URL: link}
	set := func(k, v string) {
		v = strings.TrimSpace(html.UnescapeString(v))
		switch {
		case strings.HasSuffix(k, "title") && e.Title == "":
			e.Title = v
		case strings.HasSuffix(k, "description") && e.Description == "":
			e.Description = v
		case strings.HasSuffix(k, "image") && e.Image == "":
			if iu, err := u.Parse(v); err == nil && (iu.Scheme == "http" || iu.Scheme == "https") {
				e.Image = iu.String()
			}
		}
	}
	for _, m := range ogTagRe.FindAllStringSubmatch(string(b), 20) {
		set(strings.ToLower(m[1]), m[2])
	}
	for _, m := range ogRev.FindAllStringSubmatch(string(b), 20) {
		set(strings.ToLower(m[2]), m[1])
	}
	if e.Title == "" {
		if m := titleRe.FindStringSubmatch(string(b)); m != nil {
			e.Title = strings.TrimSpace(html.UnescapeString(m[1]))
		}
	}
	if e.Title == "" {
		return nil, errors.New("nothing to preview")
	}
	if len(e.Description) > 300 {
		e.Description = e.Description[:300] + "..."
	}
	return e, nil
}

// ---------------------------------------------------------------------------
// Edit, delete (which archives: restorable) and the channel list with its unread counts
// ---------------------------------------------------------------------------

func (s *Server) chatEdit(w http.ResponseWriter, r *http.Request) {
	id := auth.From(r.Context())
	var in struct {
		Body string `json:"body"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<20)).Decode(&in); err != nil {
		s.writeJSON(w, http.StatusBadRequest, map[string]string{"error": "malformed"})
		return
	}
	if err := s.channels.Edit(r.Context(), id.OrgID, id.Subjects, r.PathValue("id"), in.Body); err != nil {
		if errors.Is(err, channels.ErrEmpty) || errors.Is(err, channels.ErrDeleted) {
			s.chatErr(w, err)
			return
		}
		s.writeJSON(w, http.StatusForbidden, map[string]string{"error": "you cannot edit that"})
		return
	}
	s.chatTouched(r)
	s.writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

func (s *Server) chatDelete(w http.ResponseWriter, r *http.Request) {
	id := auth.From(r.Context())
	if err := s.channels.Delete(r.Context(), id.OrgID, id.Subjects, r.PathValue("id")); err != nil {
		s.writeJSON(w, http.StatusForbidden, map[string]string{"error": "you cannot remove that"})
		return
	}
	s.chatTouched(r)
	s.writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

func (s *Server) chatRestore(w http.ResponseWriter, r *http.Request) {
	id := auth.From(r.Context())
	if err := s.channels.Restore(r.Context(), id.OrgID, id.Subjects, r.PathValue("id")); err != nil {
		s.writeJSON(w, http.StatusForbidden, map[string]string{"error": "you cannot restore that"})
		return
	}
	s.chatTouched(r)
	s.writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

// chatTouched tells every tab on the channel the message belongs to that something in it changed.
func (s *Server) chatTouched(r *http.Request) {
	if ch := r.URL.Query().Get("channel"); ch != "" {
		s.hub.Publish(realtime.ChannelTopic(ch), realtime.Event{Name: "message", Data: ch})
	}
}

func (s *Server) chatChannels(w http.ResponseWriter, r *http.Request) {
	id := auth.From(r.Context())
	s.ensureChat(r.Context(), id.OrgID, id.PrincipalID)
	var list []*channels.Channel
	var err error
	if r.URL.Query().Get("archived") == "1" {
		list, err = s.channels.ListArchived(r.Context(), id.OrgID, id.PrincipalID)
	} else {
		list, err = s.channels.List(r.Context(), id.OrgID, id.PrincipalID)
	}
	if err != nil {
		s.chatErr(w, err)
		return
	}
	modes, _ := s.channels.NotifyStates(r.Context(), id.PrincipalID)
	out := make([]map[string]any, 0, len(list))
	for _, c := range list {
		out = append(out, map[string]any{"id": c.ID, "name": c.Name, "topic": c.Topic, "private": c.Visibility == channels.Private,
			"member": c.Member, "unread": c.Unread, "kind": c.Kind, "room": c.Room, "system": c.System, "restricted": c.Restricted, "canPost": c.CanPost, "peers": c.Peers, "peersReal": c.PeersReal, "slug": c.Slug,
			"lastLine": c.LastLine, "lastAt": c.LastAt, "lastRead": c.LastRead, "notify": modes[c.ID].Mode, "mutedUntil": modes[c.ID].MutedUntil})
	}
	s.writeJSON(w, http.StatusOK, map[string]any{"channels": out})
}

// kbRedirect sends an old link to a wiki page that moved to the EmberOps knowledge base to the article it became.
func (s *Server) kbRedirect(w http.ResponseWriter, r *http.Request, docID string) bool {
	if s.kbBase == "" || s.searchDB == nil {
		return false
	}
	var article string
	if err := s.searchDB.QueryRow(r.Context(), `SELECT article FROM kb_moves WHERE document_id::text = $1`, docID).Scan(&article); err != nil {
		return false
	}
	// The articles are not published to the website, so staff read them in EmberOps' knowledge base front, signed in through Vord. Writing stays in the desk.
	http.Redirect(w, r, s.opsEntry("/knowledge-base/"+url.PathEscape(article)), http.StatusMovedPermanently)
	return true
}

// chatOpenDM opens the direct message with the people sent, 2 to 8 of them counting the person asking, and returns it. The same set of
// people always opens the same conversation. It answers a form (the Message button on a person's page, which then goes to the
// conversation) and a JSON request (the picker in the chat).
func (s *Server) chatOpenDM(w http.ResponseWriter, r *http.Request) {
	id := auth.From(r.Context())
	var people []string
	asJSON := strings.Contains(r.Header.Get("Content-Type"), "json")
	if asJSON {
		var in struct {
			People []string `json:"people"`
		}
		if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 8192)).Decode(&in); err != nil {
			s.writeJSON(w, http.StatusBadRequest, map[string]string{"error": "malformed"})
			return
		}
		people = in.People
	} else {
		if err := r.ParseForm(); err != nil {
			s.fail(w, r, http.StatusBadRequest, "malformed form")
			return
		}
		people = r.Form["people"]
	}
	ch, _, err := s.channels.OpenDM(r.Context(), id.OrgID, id.Subjects, people)
	if err != nil {
		if asJSON {
			s.chatErr(w, err)
			return
		}
		s.fail(w, r, http.StatusBadRequest, strings.TrimPrefix(err.Error(), "channels: "))
		return
	}
	if asJSON {
		s.writeJSON(w, http.StatusOK, map[string]string{"id": ch.ID})
		return
	}
	http.Redirect(w, r, "/chat/"+ch.ID, http.StatusSeeOther)
}

// setDepartment marks a space (a top-level area, or a section inside a department) as a department (it gets a chat channel and its people are in it) or unmarks it (its channel is
// archived, never deleted). Only a person who may administer the installation does it.
func (s *Server) setDepartment(w http.ResponseWriter, r *http.Request) {
	id := auth.From(r.Context())
	if admin, _ := s.auth.IsAdmin(r.Context(), id.OrgID, id.PrincipalID); !admin {
		s.fail(w, r, http.StatusForbidden, "only an admin marks a department")
		return
	}
	if err := r.ParseForm(); err != nil {
		s.fail(w, r, http.StatusBadRequest, "malformed form")
		return
	}
	on := r.FormValue("department") == "on" || r.FormValue("department") == "1"
	tag, err := s.searchDB.Exec(r.Context(), `UPDATE spaces SET is_department = $3 WHERE id::text = $1 AND org_id = $2 AND deleted_at IS NULL`,
		r.PathValue("id"), id.OrgID, on)
	if err != nil || tag.RowsAffected() == 0 {
		s.fail(w, r, http.StatusNotFound, "no such department area")
		return
	}
	if strings.Contains(r.Header.Get("Accept"), "json") {
		s.writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
		return
	}
	http.Redirect(w, r, adminDepartmentsPath, http.StatusSeeOther)
}

// chatAreas lists the top-level areas and whether each is a department, for the admin's form in Chat settings.
func (s *Server) chatAreas(w http.ResponseWriter, r *http.Request) {
	id := auth.From(r.Context())
	if admin, _ := s.auth.IsAdmin(r.Context(), id.OrgID, id.PrincipalID); !admin {
		s.writeJSON(w, http.StatusForbidden, map[string]string{"error": "only an admin sees this"})
		return
	}
	rows, err := s.searchDB.Query(r.Context(), `SELECT s.id::text, CASE WHEN p.id IS NULL THEN s.name ELSE p.name || ' / ' || s.name END, s.is_department
		FROM spaces s LEFT JOIN spaces p ON p.id = s.parent_id
		WHERE s.org_id = $1 AND s.deleted_at IS NULL
		  AND ((s.parent_id IS NULL AND s.kind = 'area') OR (p.is_department AND p.deleted_at IS NULL) OR s.is_department)
		ORDER BY lower(CASE WHEN p.id IS NULL THEN s.name ELSE p.name || ' / ' || s.name END)`, id.OrgID)
	if err != nil {
		s.chatErr(w, err)
		return
	}
	defer rows.Close()
	out := []map[string]any{}
	for rows.Next() {
		var sid, name string
		var dep bool
		if err := rows.Scan(&sid, &name, &dep); err != nil {
			s.chatErr(w, err)
			return
		}
		out = append(out, map[string]any{"id": sid, "name": name, "department": dep})
	}
	s.writeJSON(w, http.StatusOK, map[string]any{"areas": out})
}

// chatPosters is who may post in a restricted channel (Announcements). Any member reads it; only a super admin changes it.
func (s *Server) chatPosters(w http.ResponseWriter, r *http.Request) {
	id := auth.From(r.Context())
	restricted, list, err := s.channels.Posters(r.Context(), id.OrgID, r.PathValue("id"))
	if err != nil {
		s.chatErr(w, err)
		return
	}
	out := make([]map[string]string, 0, len(list))
	for _, p := range list {
		out = append(out, map[string]string{"id": p.ID, "name": p.Name})
	}
	s.writeJSON(w, http.StatusOK, map[string]any{"restricted": restricted, "posters": out})
}

func (s *Server) chatSetPosters(w http.ResponseWriter, r *http.Request) {
	id := auth.From(r.Context())
	if admin, _ := s.auth.IsAdmin(r.Context(), id.OrgID, id.PrincipalID); !admin {
		s.writeJSON(w, http.StatusForbidden, map[string]any{"error": "only a super admin changes who can post"})
		return
	}
	var b struct {
		People []string `json:"people"`
	}
	if err := json.NewDecoder(r.Body).Decode(&b); err != nil {
		s.writeJSON(w, http.StatusBadRequest, map[string]any{"error": "malformed body"})
		return
	}
	if err := s.channels.SetPosters(r.Context(), id.OrgID, r.PathValue("id"), b.People); err != nil {
		s.chatErr(w, err)
		return
	}
	s.chatPosters(w, r)
}

// chatAlert tells each member who wants to hear about a message, over their own live stream, the moment it is posted: the badge on Chat, the
// bell and a desktop notification all key off it. A direct message tells everybody in it, a mention tells the person named, and the rest
// follow each person's own choice for that conversation (notify_mode: all, mentions or off). The inbox row and the phone push come from the
// notification job a moment later (internal/notify), from the same rules.
func (s *Server) chatAlert(ctx context.Context, orgID, authorID, authorName, chID, body string, mentions []channels.Mention) {
	listeners, err := s.channels.Listeners(ctx, chID, authorID)
	if err != nil || len(listeners) == 0 {
		return
	}
	named := map[string]bool{}
	for _, m := range mentions {
		if string(m.Type) == "principal" {
			named[m.ID] = true
		}
	}
	name, kind := "", ""
	if c, err := s.channels.Get(ctx, orgID, authorID, chID); err == nil {
		name, kind = c.Name, c.Kind
		if kind == "dm" {
			name = authorName
		}
	}
	line := strings.TrimSpace(strings.ReplaceAll(strings.ReplaceAll(body, "\u200b", ""), "\n", " "))
	if r := []rune(line); len(r) > 140 {
		line = string(r[:140]) + "..."
	}
	for _, l := range listeners {
		isNamed := named[l.PrincipalID]
		if l.Mode == channels.NotifyOff || (l.Mode == channels.NotifyMentions && !isNamed) {
			continue
		}
		data, _ := json.Marshal(map[string]any{"channel": chID, "name": name, "kind": kind, "author": authorName, "excerpt": line, "mention": isNamed})
		s.hub.Publish(realtime.PersonTopic(l.PrincipalID), realtime.Event{Name: "chat", Data: string(data)})
	}
}

// chatSetNotify saves how the person wants to hear about one conversation: default, all, mentions or off, or a mute that runs out on its own
// (mode "mute" with an until time).
func (s *Server) chatSetNotify(w http.ResponseWriter, r *http.Request) {
	id := auth.From(r.Context())
	var in struct {
		Mode  string     `json:"mode"`
		Until *time.Time `json:"until"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 4096)).Decode(&in); err != nil {
		s.writeJSON(w, http.StatusBadRequest, map[string]string{"error": "malformed"})
		return
	}
	var err error
	if in.Mode == "mute" {
		if in.Until == nil {
			s.writeJSON(w, http.StatusBadRequest, map[string]string{"error": "say when the mute runs out"})
			return
		}
		err = s.channels.MuteUntil(r.Context(), id.PrincipalID, r.PathValue("id"), *in.Until)
	} else {
		err = s.channels.SetNotify(r.Context(), id.PrincipalID, r.PathValue("id"), in.Mode)
	}
	if err != nil {
		if errors.Is(err, channels.ErrNotFound) {
			s.chatErr(w, err)
			return
		}
		s.writeJSON(w, http.StatusBadRequest, map[string]string{"error": strings.TrimPrefix(err.Error(), "channels: ")})
		return
	}
	s.writeJSON(w, http.StatusOK, map[string]any{"mode": in.Mode, "mutedUntil": in.Until})
}

// chatPin pins a message to its conversation, or lets it go.
func (s *Server) chatPin(w http.ResponseWriter, r *http.Request) {
	id := auth.From(r.Context())
	var in struct {
		Pinned bool `json:"pinned"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 4096)).Decode(&in); err != nil {
		s.writeJSON(w, http.StatusBadRequest, map[string]string{"error": "malformed"})
		return
	}
	ch, err := s.channels.SetPinned(r.Context(), id.OrgID, id.PrincipalID, r.PathValue("id"), in.Pinned)
	if err != nil {
		s.chatErr(w, err)
		return
	}
	s.hub.Publish(realtime.ChannelTopic(ch), realtime.Event{Name: "message", Data: ch})
	s.writeJSON(w, http.StatusOK, map[string]bool{"pinned": in.Pinned})
}

// chatMarkUnread puts this person's read mark just before the message, so it counts as new again.
func (s *Server) chatMarkUnread(w http.ResponseWriter, r *http.Request) {
	id := auth.From(r.Context())
	ch, err := s.channels.MarkUnreadFrom(r.Context(), id.OrgID, id.PrincipalID, r.PathValue("id"))
	if err != nil {
		s.chatErr(w, err)
		return
	}
	s.writeJSON(w, http.StatusOK, map[string]string{"channel": ch})
}

// chatForward posts a copy of a message, with who wrote it and where, into another conversation the person can post in.
func (s *Server) chatForward(w http.ResponseWriter, r *http.Request) {
	id := auth.From(r.Context())
	var in struct {
		Channel string `json:"channel"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 4096)).Decode(&in); err != nil || in.Channel == "" {
		s.writeJSON(w, http.StatusBadRequest, map[string]string{"error": "choose where to send it"})
		return
	}
	src, err := s.channels.ForwardOf(r.Context(), id.OrgID, id.PrincipalID, r.PathValue("id"))
	if err != nil {
		s.chatErr(w, err)
		return
	}
	where := src.Channel
	if where != "" {
		where = " in #" + where
	}
	body := "Forwarded from " + src.Author + where + ":\n> " + strings.ReplaceAll(strings.TrimSpace(src.Body), "\n", "\n> ")
	m, err := s.channels.Post(r.Context(), id.OrgID, id.Subjects, channels.PostParams{ChannelID: in.Channel, Body: body})
	if err != nil {
		s.chatErr(w, err)
		return
	}
	s.hub.Publish(realtime.ChannelTopic(in.Channel), realtime.Event{Name: "message", Data: in.Channel})
	s.chatAlert(r.Context(), id.OrgID, id.PrincipalID, s.chatNameOf(r.Context(), id.OrgID, id.PrincipalID, id.DisplayName), in.Channel, body, m.Mentions)
	s.writeJSON(w, http.StatusOK, map[string]string{"id": m.ID, "channel": in.Channel})
}

// chatMakeTask turns a message into a task: its first line is the title, and the whole message and a link back are the body.
func (s *Server) chatMakeTask(w http.ResponseWriter, r *http.Request) {
	id := auth.From(r.Context())
	src, err := s.channels.ForwardOf(r.Context(), id.OrgID, id.PrincipalID, r.PathValue("id"))
	if err != nil {
		s.chatErr(w, err)
		return
	}
	text := strings.TrimSpace(strings.ReplaceAll(src.Body, "\u200b", ""))
	title := strings.TrimSpace(strings.SplitN(text, "\n", 2)[0])
	if rs := []rune(title); len(rs) > 90 {
		title = strings.TrimSpace(string(rs[:90])) + "..."
	}
	if title == "" {
		title = "Follow up on a message from " + src.Author
	}
	body := text + "\n\nFrom " + src.Author + " in chat: /chat/" + src.ChannelID + "?m=" + r.PathValue("id")
	d, err := s.docs.Create(r.Context(), id.OrgID, id.Subjects, docs.CreateParams{Kind: docs.KindTask, Title: title, Body: body, Task: &docs.TaskFields{Status: docs.StatusTodo}})
	if err != nil {
		s.log.ErrorContext(r.Context(), "chat make task", "error", err)
		s.writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "could not make the task"})
		return
	}
	s.notify(id.OrgID, "documents")
	s.writeJSON(w, http.StatusOK, map[string]string{"id": d.ID, "url": "/documents/" + d.ID, "title": title})
}
