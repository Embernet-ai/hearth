-- Direct messages: one-to-one and small-group conversations between people. A channel of kind 'dm' with its participants as members,
-- private to them, found again by the set of people (dm_key), so reopening the same people opens the same conversation.

-- This was 00097 in 2.52.0 and was renumbered above 99 in 2.52.1; it runs safely on a database that already ran it under the old number.

-- +goose Up
ALTER TABLE channels ADD COLUMN IF NOT EXISTS kind text NOT NULL DEFAULT 'channel';
ALTER TABLE channels ADD COLUMN IF NOT EXISTS dm_key text;
ALTER TABLE channels DROP CONSTRAINT IF EXISTS channels_kind_check;
ALTER TABLE channels ADD CONSTRAINT channels_kind_check CHECK (kind IN ('channel', 'department', 'dm'));
ALTER TABLE channels DROP CONSTRAINT IF EXISTS channels_dm_private;
ALTER TABLE channels ADD CONSTRAINT channels_dm_private CHECK (kind <> 'dm' OR visibility = 'private');
CREATE UNIQUE INDEX IF NOT EXISTS channels_dm_key_idx ON channels (org_id, dm_key) WHERE dm_key IS NOT NULL;

UPDATE channels SET kind = 'department' WHERE department_id IS NOT NULL OR company;
-- The chats brought from ClickUp that were direct messages stay archived, and are visible only to the people who were in them.
UPDATE channels SET kind = 'dm' WHERE source = 'clickup' AND visibility = 'private' AND name LIKE 'Direct message:%';

-- +goose StatementBegin
CREATE OR REPLACE FUNCTION hearth_channel_kind() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
    IF NEW.kind = 'channel' AND (NEW.department_id IS NOT NULL OR NEW.company) THEN NEW.kind := 'department'; END IF;
    RETURN NEW;
END $$;
-- +goose StatementEnd
DROP TRIGGER IF EXISTS channels_kind ON channels;
CREATE TRIGGER channels_kind BEFORE INSERT ON channels FOR EACH ROW EXECUTE FUNCTION hearth_channel_kind();

ALTER TABLE notifications DROP CONSTRAINT IF EXISTS notifications_reason_check;
ALTER TABLE notifications ADD CONSTRAINT notifications_reason_check
    CHECK (reason IN ('assigned', 'mentioned', 'commented', 'changed', 'due_soon', 'messaged'));

-- +goose Down
DROP TRIGGER IF EXISTS channels_kind ON channels;
DROP FUNCTION IF EXISTS hearth_channel_kind();
ALTER TABLE notifications DROP CONSTRAINT notifications_reason_check;
ALTER TABLE notifications ADD CONSTRAINT notifications_reason_check
    CHECK (reason IN ('assigned', 'mentioned', 'commented', 'changed', 'due_soon'));
DROP INDEX IF EXISTS channels_dm_key_idx;
ALTER TABLE channels DROP CONSTRAINT IF EXISTS channels_dm_private, DROP CONSTRAINT IF EXISTS channels_kind_check;
ALTER TABLE channels DROP COLUMN IF EXISTS dm_key, DROP COLUMN IF EXISTS kind;
