-- A private event: the person who owns it, and a super admin, see its title, place and notes. Everybody else who is allowed to look at the
-- calendar (a colleague it is shared with, the Executive team reading the company view) sees a busy block with no words in it.

-- +goose Up
ALTER TABLE calendar_events ADD COLUMN IF NOT EXISTS private boolean NOT NULL DEFAULT false;
ALTER TABLE calendar_series ADD COLUMN IF NOT EXISTS private boolean NOT NULL DEFAULT false;

-- +goose Down
ALTER TABLE calendar_series DROP COLUMN IF EXISTS private;
ALTER TABLE calendar_events DROP COLUMN IF EXISTS private;
