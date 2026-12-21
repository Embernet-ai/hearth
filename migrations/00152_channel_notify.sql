-- How loudly each person wants one conversation: the default (a direct message and a room tell you, the company room tells you only
-- when you are named), every message, only when named, or never. On by default, the person turns a noisy room down.

-- +goose Up
ALTER TABLE channel_members
    ADD COLUMN notify text NOT NULL DEFAULT 'default',
    ADD CONSTRAINT channel_members_notify_check CHECK (notify IN ('default', 'all', 'mentions', 'off'));

-- +goose Down
ALTER TABLE channel_members DROP CONSTRAINT channel_members_notify_check, DROP COLUMN notify;
