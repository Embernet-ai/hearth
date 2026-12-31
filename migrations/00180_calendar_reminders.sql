-- +goose Up
-- A person's reminders for one event or one repeating event. Nothing is stored for an event whose reminder was never chosen: a timed event
-- then reminds ten minutes before, an all day event not at all. An empty list is a reminder that was turned off on purpose.
CREATE TABLE calendar_reminders (
    org_id       uuid    NOT NULL,
    principal_id uuid    NOT NULL,
    item_id      text    NOT NULL,
    minutes      integer[] NOT NULL DEFAULT '{}',
    updated_at   timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (principal_id, item_id),
    CONSTRAINT calendar_reminders_range CHECK (cardinality(minutes) <= 5)
);

-- +goose Down
DROP TABLE IF EXISTS calendar_reminders;
