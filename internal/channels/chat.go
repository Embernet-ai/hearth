package channels

// Reactions, media, embeds, search and settings: what the chat rework added on top of messages.

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/jackc/pgx/v5"

	"github.com/Embernet-ai/hearth/internal/core"
	"github.com/Embernet-ai/hearth/internal/platform/markdown"
)

// Reaction is one emoji on a message and who put it there.
type Reaction struct {
	Emoji   string
	Count   int
	People  []string // display names
	Mine    bool
	Members []string // principal ids, for the client to mark its own
}

// Attachment is a photo, a video, a voice message or a file on a message.
type Attachment struct {
	FileID     string
	Kind       string // file, image, video, voice
	Filename   string
	Type       string // content type
	Size       int64
	DurationMS int
	Waveform   []int
}

// Embed is a GIF or a link preview the server resolved when the message was posted.
type Embed struct {
	Type        string `json:"type"` // gif, link
	URL         string `json:"url"`
	Preview     string `json:"preview,omitempty"`
	Title       string `json:"title,omitempty"`
	Description string `json:"description,omitempty"`
	Image       string `json:"image,omitempty"`
	Width       int    `json:"width,omitempty"`
	Height      int    `json:"height,omitempty"`
}

// Settings is what the workspace admin chooses for chat.
type Settings struct {
	GifEnabled   bool
	GifRating    string
	MaxImageMB   int
	MaxVideoMB   int
	MaxVoiceSecs int
}

// DefaultSettings ships on, and as open as the GIF provider allows.
func DefaultSettings() Settings {
	return Settings{GifEnabled: true, GifRating: "r", MaxImageMB: 25, MaxVideoMB: 500, MaxVoiceSecs: 600}
}

var ratings = map[string]bool{"g": true, "pg": true, "pg-13": true, "r": true}

// GetSettings reads the workspace's chat settings; a workspace that never set any has the defaults.
func (s *Service) GetSettings(ctx context.Context, orgID string) (Settings, error) {
	st := DefaultSettings()
	err := s.db.QueryRow(ctx, `SELECT gif_enabled, gif_rating, max_image_mb, max_video_mb, max_voice_secs
		FROM chat_settings WHERE org_id = $1`, orgID).
		Scan(&st.GifEnabled, &st.GifRating, &st.MaxImageMB, &st.MaxVideoMB, &st.MaxVoiceSecs)
	if errors.Is(err, pgx.ErrNoRows) {
		return st, nil
	}
	if err != nil {
		return st, fmt.Errorf("channels: settings: %w", err)
	}
	return st, nil
}

// SaveSettings stores them. The caller has already checked that this person is a workspace admin.
func (s *Service) SaveSettings(ctx context.Context, orgID string, st Settings) error {
	if !ratings[st.GifRating] {
		return errors.New("channels: the GIF rating is g, pg, pg-13 or r")
	}
	if st.MaxImageMB < 1 || st.MaxVideoMB < 1 || st.MaxVoiceSecs < 5 {
		return errors.New("channels: the media limits need real numbers")
	}
	_, err := s.db.Exec(ctx, `
		INSERT INTO chat_settings (org_id, gif_enabled, gif_rating, max_image_mb, max_video_mb, max_voice_secs)
		VALUES ($1,$2,$3,$4,$5,$6)
		ON CONFLICT (org_id) DO UPDATE SET gif_enabled=$2, gif_rating=$3, max_image_mb=$4, max_video_mb=$5,
		    max_voice_secs=$6, updated_at=now()`,
		orgID, st.GifEnabled, st.GifRating, st.MaxImageMB, st.MaxVideoMB, st.MaxVoiceSecs)
	return err
}

// canRead reports whether this person may read the channel a message is in: a member, or anybody for a public one.
func (s *Service) canRead(ctx context.Context, orgID, principalID, messageID string) (channelID string, err error) {
	err = s.db.QueryRow(ctx, `
		SELECT m.channel_id::text FROM messages m
		JOIN channels c ON c.id = m.channel_id
		LEFT JOIN channel_members me ON me.channel_id = c.id AND me.principal_id = $3
		WHERE m.id = $2 AND m.org_id = $1 AND m.deleted_at IS NULL
		  AND `+reachable("$3"),
		orgID, messageID, principalID).Scan(&channelID)
	if errors.Is(err, pgx.ErrNoRows) {
		return "", ErrNotFound
	}
	return channelID, err
}

// CanReadMessage is the channel a message is in, if this person may read it.
func (s *Service) CanReadMessage(ctx context.Context, orgID, principalID, messageID string) (string, error) {
	return s.canRead(ctx, orgID, principalID, messageID)
}

// ToggleReaction puts the emoji on a message, or takes this person's one off. It returns the channel, for the live event.
func (s *Service) ToggleReaction(ctx context.Context, orgID, principalID, messageID, emoji string) (string, error) {
	emoji = strings.TrimSpace(emoji)
	if emoji == "" || utf8.RuneCountInString(emoji) > 16 {
		return "", errors.New("channels: that is not an emoji")
	}
	ch, err := s.canRead(ctx, orgID, principalID, messageID)
	if err != nil {
		return "", err
	}
	tag, err := s.db.Exec(ctx, `DELETE FROM message_reactions WHERE message_id=$1 AND principal_id=$2 AND emoji=$3`,
		messageID, principalID, emoji)
	if err != nil {
		return "", fmt.Errorf("channels: react: %w", err)
	}
	if tag.RowsAffected() == 0 {
		if _, err := s.db.Exec(ctx, `INSERT INTO message_reactions (message_id, principal_id, emoji) VALUES ($1,$2,$3)`,
			messageID, principalID, emoji); err != nil {
			return "", fmt.Errorf("channels: react: %w", err)
		}
	}
	return ch, nil
}

// AttachParams is a file on a message.
type AttachParams struct {
	FileID     string
	Kind       string
	DurationMS int
	Waveform   []int
}

// AttachMedia ties uploaded files to a message its author just posted.
func (s *Service) AttachMedia(ctxOrg context.Context, orgID, authorID, messageID string, files []AttachParams) error {
	var owner string
	if err := s.db.QueryRow(ctxOrg, `SELECT author_id::text FROM messages WHERE id=$1 AND org_id=$2`, messageID, orgID).Scan(&owner); err != nil {
		return ErrNotFound
	}
	if owner != authorID {
		return errors.New("channels: only the author attaches to a message")
	}
	for i, f := range files {
		kind := f.Kind
		switch kind {
		case "file", "image", "video", "voice":
		default:
			kind = "file"
		}
		var wave any
		if len(f.Waveform) > 0 {
			b, _ := json.Marshal(f.Waveform)
			wave = string(b)
		}
		if _, err := s.db.Exec(ctxOrg, `
			INSERT INTO message_attachments (message_id, file_id, kind, duration_ms, waveform, position)
			SELECT $1, f.id, $3, NULLIF($4,0), $5::jsonb, $6 FROM files f WHERE f.id=$2 AND f.org_id=$7
			ON CONFLICT DO NOTHING`, messageID, f.FileID, kind, f.DurationMS, wave, i, orgID); err != nil {
			return fmt.Errorf("channels: attach: %w", err)
		}
	}
	return nil
}

// SetEmbeds records the GIF or link previews a message carries.
func (s *Service) SetEmbeds(ctx context.Context, orgID, messageID string, e []Embed) error {
	b, err := json.Marshal(e)
	if err != nil {
		return err
	}
	_, err = s.db.Exec(ctx, `UPDATE messages SET embeds = $3::jsonb WHERE id=$1 AND org_id=$2`, messageID, orgID, string(b))
	return err
}

// AttachmentReadable reports whether this person may open a file because a message in a channel they can read carries it.
func (s *Service) AttachmentReadable(ctx context.Context, orgID, principalID, fileID string) (bool, error) {
	var ok bool
	err := s.db.QueryRow(ctx, `
		SELECT EXISTS (
		  SELECT 1 FROM message_attachments a
		  JOIN messages m ON m.id = a.message_id AND m.deleted_at IS NULL AND m.org_id = $1
		  JOIN channels c ON c.id = m.channel_id
		  LEFT JOIN channel_members me ON me.channel_id = c.id AND me.principal_id = $3
		  WHERE a.file_id = $2 AND `+reachable("$3")+`)`,
		orgID, fileID, principalID).Scan(&ok)
	return ok, err
}

// loadChatExtras fills in reactions, attachments and embeds for a page of messages, three queries however long the page is.
func (s *Service) loadChatExtras(ctx context.Context, msgs []*Message) error {
	if len(msgs) == 0 {
		return nil
	}
	ids := make([]string, len(msgs))
	by := map[string]*Message{}
	for i, m := range msgs {
		ids[i] = m.ID
		by[m.ID] = m
	}

	rows, err := s.db.Query(ctx, `
		SELECT r.message_id::text, r.emoji, r.principal_id::text, COALESCE(NULLIF(p.chat_name,''), r.principal_id::text)
		FROM message_reactions r JOIN principals p ON p.id = r.principal_id
		WHERE r.message_id = ANY($1::uuid[]) ORDER BY r.created_at`, ids)
	if err != nil {
		return fmt.Errorf("channels: reactions: %w", err)
	}
	for rows.Next() {
		var mid, emoji, pid, name string
		if err := rows.Scan(&mid, &emoji, &pid, &name); err != nil {
			rows.Close()
			return err
		}
		m := by[mid]
		var rx *Reaction
		for i := range m.Reactions {
			if m.Reactions[i].Emoji == emoji {
				rx = &m.Reactions[i]
			}
		}
		if rx == nil {
			m.Reactions = append(m.Reactions, Reaction{Emoji: emoji})
			rx = &m.Reactions[len(m.Reactions)-1]
		}
		rx.Count++
		rx.People = append(rx.People, name)
		rx.Members = append(rx.Members, pid)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return err
	}

	prows, err := s.db.Query(ctx, `SELECT message_id::text FROM message_pins WHERE message_id = ANY($1::uuid[])`, ids)
	if err != nil {
		return fmt.Errorf("channels: pins: %w", err)
	}
	for prows.Next() {
		var mid string
		if err := prows.Scan(&mid); err != nil {
			prows.Close()
			return err
		}
		by[mid].Pinned = true
	}
	prows.Close()
	if err := prows.Err(); err != nil {
		return err
	}

	arows, err := s.db.Query(ctx, `
		SELECT a.message_id::text, a.file_id::text, a.kind, f.filename, f.content_type, f.size_bytes,
		       COALESCE(a.duration_ms,0), COALESCE(a.waveform::text,'[]')
		FROM message_attachments a JOIN files f ON f.id = a.file_id
		WHERE a.message_id = ANY($1::uuid[]) ORDER BY a.position`, ids)
	if err != nil {
		return fmt.Errorf("channels: attachments: %w", err)
	}
	for arows.Next() {
		var mid, wave string
		a := Attachment{}
		if err := arows.Scan(&mid, &a.FileID, &a.Kind, &a.Filename, &a.Type, &a.Size, &a.DurationMS, &wave); err != nil {
			arows.Close()
			return err
		}
		_ = json.Unmarshal([]byte(wave), &a.Waveform)
		by[mid].Attachments = append(by[mid].Attachments, a)
	}
	arows.Close()
	if err := arows.Err(); err != nil {
		return err
	}

	erows, err := s.db.Query(ctx, `SELECT id::text, embeds::text FROM messages WHERE id = ANY($1::uuid[]) AND embeds <> '[]'::jsonb`, ids)
	if err != nil {
		return fmt.Errorf("channels: embeds: %w", err)
	}
	defer erows.Close()
	for erows.Next() {
		var id, raw string
		if err := erows.Scan(&id, &raw); err != nil {
			return err
		}
		_ = json.Unmarshal([]byte(raw), &by[id].Embeds)
	}
	return erows.Err()
}

// SearchHit is one message a search found.
type SearchHit struct {
	MessageID   string
	ChannelID   string
	ChannelName string
	Archived    bool
	AuthorName  string
	AuthorReal  string
	AuthorID    string
	Excerpt     string
	CreatedAt   time.Time
}

// SearchMessages finds messages by what they say and by the names of the files they carry, in every channel this person may
// read. An archived channel is out of the list and out of search too; its messages stay in the database.
func (s *Service) SearchMessages(ctx context.Context, orgID, principalID, q string, limit int) ([]SearchHit, error) {
	return s.SearchIn(ctx, orgID, principalID, "", q, limit)
}

// SearchIn is SearchMessages kept to one conversation, for the search box inside a channel or a direct message. The same read rule holds
// (a public channel, or one this person is in). An archived channel is searchable only when it is the one named, because the person opened
// it from the archive.
func (s *Service) SearchIn(ctx context.Context, orgID, principalID, channelID, q string, limit int) ([]SearchHit, error) {
	q = strings.TrimSpace(q)
	if q == "" {
		return nil, nil
	}
	if limit <= 0 || limit > 100 {
		limit = 30
	}
	rows, err := s.db.Query(ctx, `
		SELECT m.id::text, c.id::text, c.name, c.archived_at IS NOT NULL,
		       COALESCE(NULLIF(p.chat_name,''), m.author_id::text), COALESCE(NULLIF(p.display_name,''), m.author_id::text), m.author_id::text,
		       ts_headline('simple', m.body, plainto_tsquery('simple', $3), 'MaxFragments=1,MaxWords=24,MinWords=8'),
		       m.created_at
		FROM messages m
		JOIN channels c ON c.id = m.channel_id AND (c.archived_at IS NULL OR $5 <> '')
		JOIN principals p ON p.id = m.author_id
		LEFT JOIN channel_members me ON me.channel_id = c.id AND me.principal_id = $2
		WHERE m.org_id = $1 AND m.deleted_at IS NULL
		  AND `+reachable("$2")+`
		  AND ($5 = '' OR c.id::text = $5)
		  AND (m.body_tsv @@ plainto_tsquery('simple', $3)
		       OR p.display_name ILIKE '%' || $3 || '%' OR p.nickname ILIKE '%' || $3 || '%'
		       OR EXISTS (SELECT 1 FROM message_attachments a JOIN files f ON f.id = a.file_id
		                  WHERE a.message_id = m.id AND f.filename ILIKE '%' || $3 || '%'))
		ORDER BY m.created_at DESC LIMIT $4`, orgID, principalID, q, limit, channelID)
	if err != nil {
		return nil, fmt.Errorf("channels: search: %w", err)
	}
	defer rows.Close()
	var out []SearchHit
	for rows.Next() {
		var h SearchHit
		if err := rows.Scan(&h.MessageID, &h.ChannelID, &h.ChannelName, &h.Archived, &h.AuthorName, &h.AuthorReal, &h.AuthorID, &h.Excerpt, &h.CreatedAt); err != nil {
			return nil, err
		}
		h.Excerpt = markdown.PlainSnippet(h.Excerpt)
		out = append(out, h)
	}
	return out, rows.Err()
}

// UnreadTotal is what has arrived across every channel this person is in, for the badge in the rail. Archived channels never count, a
// muted or turned off conversation adds nothing, and one set to mentions only counts the messages that name this person.
func (s *Service) UnreadTotal(ctx context.Context, orgID, principalID string) (int, error) {
	var n int
	err := s.db.QueryRow(ctx, `
		SELECT count(*) FROM messages m
		JOIN channels c ON c.id = m.channel_id AND c.archived_at IS NULL
		JOIN channel_members cm ON cm.channel_id = c.id AND cm.principal_id = $2
		WHERE m.org_id = $1 AND m.deleted_at IS NULL AND m.author_id <> $2
		  AND (cm.last_read_at IS NULL OR m.created_at > cm.last_read_at)
		  AND CASE `+effectiveNotify+`
		        WHEN 'off' THEN false
		        WHEN 'mentions' THEN EXISTS (SELECT 1 FROM entity_links l WHERE l.from_type = 'message' AND l.from_id = m.id AND l.kind = 'mention' AND l.to_id = $2)
		        ELSE true END`, orgID, principalID).Scan(&n)
	return n, err
}

// SetPinned pins a message to its conversation or lets it go, and returns the channel for the live event. Anybody in the conversation may.
func (s *Service) SetPinned(ctx context.Context, orgID, principalID, messageID string, pinned bool) (string, error) {
	ch, err := s.canRead(ctx, orgID, principalID, messageID)
	if err != nil {
		return "", err
	}
	var member bool
	if err := s.db.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM channel_members WHERE channel_id=$1 AND principal_id=$2)`, ch, principalID).Scan(&member); err != nil {
		return "", err
	}
	if !member {
		return "", ErrNotMember
	}
	if pinned {
		_, err = s.db.Exec(ctx, `INSERT INTO message_pins (message_id, channel_id, pinned_by) VALUES ($1,$2,$3) ON CONFLICT (message_id) DO NOTHING`, messageID, ch, principalID)
	} else {
		_, err = s.db.Exec(ctx, `DELETE FROM message_pins WHERE message_id=$1`, messageID)
	}
	if err != nil {
		return "", fmt.Errorf("channels: pin: %w", err)
	}
	return ch, nil
}

// MarkUnreadFrom moves this person's read mark to just before a message, so it and everything after it count as new again.
func (s *Service) MarkUnreadFrom(ctx context.Context, orgID, principalID, messageID string) (string, error) {
	ch, err := s.canRead(ctx, orgID, principalID, messageID)
	if err != nil {
		return "", err
	}
	ct, err := s.db.Exec(ctx, `
		UPDATE channel_members cm SET last_read_at = m.created_at - interval '1 millisecond'
		  FROM messages m WHERE m.id = $3 AND cm.channel_id = m.channel_id AND cm.principal_id = $1 AND cm.channel_id = $2`, principalID, ch, messageID)
	if err != nil {
		return "", fmt.Errorf("channels: mark unread: %w", err)
	}
	if ct.RowsAffected() == 0 {
		return "", ErrNotMember
	}
	return ch, nil
}

// ForwardSource is what a forwarded message carries: who wrote it, where, and what it said.
type ForwardSource struct {
	Author, Channel, Body, ChannelID string
}

// ForwardOf reads a message for forwarding, if this person may read it.
func (s *Service) ForwardOf(ctx context.Context, orgID, principalID, messageID string) (*ForwardSource, error) {
	ch, err := s.canRead(ctx, orgID, principalID, messageID)
	if err != nil {
		return nil, err
	}
	f := &ForwardSource{ChannelID: ch}
	err = s.db.QueryRow(ctx, `
		SELECT COALESCE(NULLIF(p.chat_name,''), m.author_id::text), c.name, c.kind, m.body
		  FROM messages m JOIN principals p ON p.id = m.author_id JOIN channels c ON c.id = m.channel_id WHERE m.id = $1`, messageID).Scan(&f.Author, &f.Channel, new(string), &f.Body)
	if err != nil {
		return nil, ErrNotFound
	}
	return f, nil
}

// SetArchived archives a channel or brings it back. Nothing is deleted either way.
func (s *Service) SetArchived(ctx context.Context, orgID, principalID, channelID string, archived bool) error {
	var system, restricted, autoJoin bool
	var kind, slug string
	if err := s.db.QueryRow(ctx, `SELECT system, post_restricted, auto_join, kind, slug::text FROM channels WHERE id=$1 AND org_id=$2`, channelID, orgID).Scan(&system, &restricted, &autoJoin, &kind, &slug); err == nil && system {
		return ErrLocked
	}
	// A room is archived and restored by the room managers (a Hearth admin or somebody given Manage rooms), who must be in it to see it.
	// Any other channel keeps its own rule: its admin does it.
	rule := `EXISTS (SELECT 1 FROM channel_members m WHERE m.channel_id = c.id AND m.principal_id = $3 AND m.role = 'admin')`
	if isRoom(kind, slug, system, restricted) && !autoJoin {
		if err := s.requireRoomManager(ctx, orgID, principalID); err != nil {
			return err
		}
		rule = `EXISTS (SELECT 1 FROM channel_members m WHERE m.channel_id = c.id AND m.principal_id = $3)`
	}
	tag, err := s.db.Exec(ctx, `
		UPDATE channels c SET archived_at = CASE WHEN $4 THEN now() ELSE NULL END, updated_at = now()
		WHERE c.id = $1 AND c.org_id = $2 AND `+rule,
		channelID, orgID, principalID, archived)
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		return ErrNotMember
	}
	return nil
}

// Person is somebody a message can mention.
// Name is what chat shows (the nickname when there is one), Real the person's own name, Nickname the nickname or empty.
type Person struct{ ID, Name, Handle, Real, Nickname string }

// People lists who can be mentioned by handle, for the @ picker. A contractor's mentions are still narrowed when the message is
// posted, so this list shows nothing a mention would act on.
func (s *Service) People(ctx context.Context, orgID string, actor core.Subjects) ([]Person, error) {
	me := actor.Principal()
	rows, err := s.db.Query(ctx, `
		WITH RECURSIVE `+core.ReachablePeople("$2", "$3")+`
		SELECT id::text, COALESCE(NULLIF(chat_name,''), handle::text), handle::text, COALESCE(display_name,''), COALESCE(nickname,'')
		FROM principals WHERE org_id = $1 AND status = 'active' AND handle IS NOT NULL
		  AND kind = 'user' AND id <> $2::uuid
		  AND ($4::boolean
		       OR NOT EXISTS (SELECT 1 FROM principals a WHERE a.id = $2::uuid AND (a.contractor OR a.reviewer))
		       OR id IN (SELECT id FROM reachable_people))
		ORDER BY 2 LIMIT 2000`, orgID, me, actor.Keys(), actor.Super())
	if err != nil {
		return nil, fmt.Errorf("channels: people: %w", err)
	}
	defer rows.Close()
	var out []Person
	for rows.Next() {
		var p Person
		if err := rows.Scan(&p.ID, &p.Name, &p.Handle, &p.Real, &p.Nickname); err != nil {
			return nil, err
		}
		out = append(out, p)
	}
	return out, rows.Err()
}

// EnsureEveryone makes sure the company-wide channel exists and this person is in it. It is cheap and idempotent, and it is how a person
// who has just joined (by any path) comes to be in Everyone with nothing to set up.
func (s *Service) EnsureEveryone(ctx context.Context, orgID, principalID string) error {
	var cid *string
	if err := s.db.QueryRow(ctx, `SELECT hearth_everyone_channel($1::uuid)::text`, orgID).Scan(&cid); err != nil {
		return fmt.Errorf("channels: everyone: %w", err)
	}
	if cid == nil {
		return nil
	}
	// A store reviewer account is outside the company, so the company-wide channels do not take it in.
	if _, err := s.db.Exec(ctx, `
		INSERT INTO channel_members (channel_id, principal_id, role, last_read_at)
		SELECT $1::uuid, p.id, 'member', now() FROM principals p WHERE p.id = $2::uuid AND p.kind = 'user' AND p.status = 'active' AND NOT p.reviewer
		ON CONFLICT DO NOTHING`, *cid, principalID); err != nil {
		return err
	}
	// Channels everybody is in (Announcements): a person who has just joined is put in each of them, with nothing to set up.
	_, err := s.db.Exec(ctx, `
		INSERT INTO channel_members (channel_id, principal_id, role, last_read_at)
		SELECT c.id, p.id, 'member', now() FROM channels c JOIN principals p ON p.org_id = c.org_id
		 WHERE c.org_id = $1::uuid AND c.auto_join AND c.archived_at IS NULL AND p.id = $2::uuid AND p.kind = 'user' AND p.status = 'active' AND NOT p.reviewer
		ON CONFLICT DO NOTHING`, orgID, principalID)
	return err
}
