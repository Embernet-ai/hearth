-- A conversation can be muted for a while: until this moment it behaves as off, and after it the person's own choice applies again.
-- A message can be pinned to its conversation, so the thing everyone needs to find stays one click away.

-- +goose Up
ALTER TABLE channel_members ADD COLUMN muted_until timestamptz;

CREATE TABLE message_pins (
    message_id uuid PRIMARY KEY REFERENCES messages(id) ON DELETE CASCADE,
    channel_id uuid NOT NULL REFERENCES channels(id) ON DELETE CASCADE,
    pinned_by  uuid NOT NULL,
    pinned_at  timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX message_pins_channel_idx ON message_pins (channel_id, pinned_at DESC);

-- +goose Down
DROP TABLE message_pins;
ALTER TABLE channel_members DROP COLUMN muted_until;
