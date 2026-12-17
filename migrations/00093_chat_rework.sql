-- The chat rework: reactions, media and embeds on a message, search over what was said, and the ClickUp chats archived.

-- +goose Up

-- Where a channel came from. 'clickup' marks the chats brought across from ClickUp, which are archived on arrival: out of the
-- channel list and the default views, kept whole, found by search, restorable.
ALTER TABLE channels ADD COLUMN source text NOT NULL DEFAULT 'hearth';

UPDATE channels SET source = 'clickup' WHERE topic = 'Brought from ClickUp.';
UPDATE channels SET archived_at = now() WHERE source = 'clickup' AND archived_at IS NULL;

-- Embeds: GIFs and link previews, as the server resolved them when the message was posted.
ALTER TABLE messages ADD COLUMN embeds jsonb NOT NULL DEFAULT '[]'::jsonb;

-- A message can carry photos, video and voice. The bytes are files in the object store; this ties them to the message.
CREATE TABLE message_attachments (
    message_id uuid        NOT NULL REFERENCES messages (id) ON DELETE CASCADE,
    file_id    uuid        NOT NULL REFERENCES files (id) ON DELETE RESTRICT,
    kind       text        NOT NULL DEFAULT 'file',
    duration_ms integer,
    waveform   jsonb,
    position   integer     NOT NULL DEFAULT 0,
    created_at timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (message_id, file_id),
    CONSTRAINT message_attachments_kind CHECK (kind IN ('file', 'image', 'video', 'voice'))
);
CREATE INDEX message_attachments_file_idx ON message_attachments (file_id);

CREATE TABLE message_reactions (
    message_id   uuid        NOT NULL REFERENCES messages (id) ON DELETE CASCADE,
    principal_id uuid        NOT NULL REFERENCES principals (id) ON DELETE CASCADE,
    emoji        text        NOT NULL,
    created_at   timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (message_id, principal_id, emoji),
    CONSTRAINT message_reactions_emoji_len CHECK (char_length(emoji) BETWEEN 1 AND 32)
);

-- Search over what was said, archived channels included.
ALTER TABLE messages ADD COLUMN body_tsv tsvector GENERATED ALWAYS AS (to_tsvector('simple', coalesce(body, ''))) STORED;
CREATE INDEX messages_body_tsv_idx ON messages USING gin (body_tsv);

-- Chat settings the workspace admin owns: the GIF rating and the media limits.
CREATE TABLE chat_settings (
    org_id         uuid    PRIMARY KEY REFERENCES orgs (id) ON DELETE CASCADE,
    gif_enabled    boolean NOT NULL DEFAULT true,
    gif_rating     text    NOT NULL DEFAULT 'r',
    max_image_mb   integer NOT NULL DEFAULT 25,
    max_video_mb   integer NOT NULL DEFAULT 500,
    max_voice_secs integer NOT NULL DEFAULT 600,
    updated_at     timestamptz NOT NULL DEFAULT now(),
    CONSTRAINT chat_settings_rating CHECK (gif_rating IN ('g', 'pg', 'pg-13', 'r'))
);

-- +goose Down
DROP TABLE IF EXISTS chat_settings;
DROP INDEX IF EXISTS messages_body_tsv_idx;
ALTER TABLE messages DROP COLUMN IF EXISTS body_tsv;
DROP TABLE IF EXISTS message_reactions;
DROP TABLE IF EXISTS message_attachments;
ALTER TABLE messages DROP COLUMN IF EXISTS embeds;
ALTER TABLE channels DROP COLUMN IF EXISTS source;
