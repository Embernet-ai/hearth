-- Direct messages: one-to-one and small-group conversations between people. A channel of kind 'dm' with its participants as members,
-- private to them, found again by the set of people (dm_key), so reopening the same people opens the same conversation.

-- +goose Up
ALTER TABLE channels ADD COLUMN kind text NOT NULL DEFAULT 'channel';
ALTER TABLE channels ADD COLUMN dm_key text;
ALTER TABLE channels ADD CONSTRAINT channels_kind_check CHECK (kind IN ('channel', 'department', 'dm'));
ALTER TABLE channels ADD CONSTRAINT channels_dm_private CHECK (kind <> 'dm' OR visibility = 'private');
CREATE UNIQUE INDEX channels_dm_key_idx ON channels (org_id, dm_key) WHERE dm_key IS NOT NULL;

UPDATE channels SET kind = 'department' WHERE department_id IS NOT NULL;
-- The chats brought from ClickUp that were direct messages stay archived, and are visible only to the people who were in them.
UPDATE channels SET kind = 'dm' WHERE source = 'clickup' AND visibility = 'private' AND name LIKE 'Direct message:%';

ALTER TABLE notifications DROP CONSTRAINT notifications_reason_check;
ALTER TABLE notifications ADD CONSTRAINT notifications_reason_check
    CHECK (reason IN ('assigned', 'mentioned', 'commented', 'changed', 'due_soon', 'messaged'));

-- +goose Down
ALTER TABLE notifications DROP CONSTRAINT notifications_reason_check;
ALTER TABLE notifications ADD CONSTRAINT notifications_reason_check
    CHECK (reason IN ('assigned', 'mentioned', 'commented', 'changed', 'due_soon'));
DROP INDEX IF EXISTS channels_dm_key_idx;
ALTER TABLE channels DROP CONSTRAINT IF EXISTS channels_dm_private, DROP CONSTRAINT IF EXISTS channels_kind_check;
ALTER TABLE channels DROP COLUMN IF EXISTS dm_key, DROP COLUMN IF EXISTS kind;
