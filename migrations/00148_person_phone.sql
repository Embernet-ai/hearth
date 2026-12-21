-- +goose Up
-- Staff phone numbers live in Hearth: one number per person, set by the person or an admin on the person's page, and shown in the phone and tablet
-- app's directory with a Call button. Empty means none is on file. Kept as typed apart from tidying, so +1 (216) 555-0100 stays readable.
ALTER TABLE principals ADD COLUMN IF NOT EXISTS phone text NOT NULL DEFAULT '';

-- +goose Down
ALTER TABLE principals DROP COLUMN IF EXISTS phone;
