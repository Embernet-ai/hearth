-- +goose Up
-- A person who never chose a zone reads the company clock, Eastern. What people already chose, UTC included, is left as they set it.
ALTER TABLE notification_prefs ALTER COLUMN timezone SET DEFAULT 'America/New_York';

-- +goose Down
ALTER TABLE notification_prefs ALTER COLUMN timezone SET DEFAULT 'UTC';
