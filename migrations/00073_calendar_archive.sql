-- Removing a calendar event archives it: the row stays with the time it was removed,
-- leaves the calendar, and can be restored.

-- +goose Up

ALTER TABLE calendar_events ADD COLUMN deleted_at timestamptz;

-- +goose Down

ALTER TABLE calendar_events DROP COLUMN deleted_at;
