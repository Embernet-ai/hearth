-- A store reviewer's account (a Play or App Store reviewer): outside the company, it sees no company location, no company-wide channel and
-- no company meeting, only what it was put in. Separate from contractor on purpose, so no existing contractor changes.

-- +goose Up
ALTER TABLE principals ADD COLUMN IF NOT EXISTS reviewer boolean NOT NULL DEFAULT false;

-- +goose Down
ALTER TABLE principals DROP COLUMN IF EXISTS reviewer;
