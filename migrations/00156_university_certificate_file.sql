-- A finished course files its certificate on the person's profile by itself. certificate_file is the Hearth file that was filed, so a person's
-- certificate is filed once. Anything finished before this existed is marked 'skip': nothing is backfilled and nobody gets a second copy of
-- a certificate that was filed by hand.

-- +goose Up
ALTER TABLE university_assignments ADD COLUMN certificate_file text NOT NULL DEFAULT '';
UPDATE university_assignments SET certificate_file = 'skip' WHERE status = 'completed';

-- +goose Down
ALTER TABLE university_assignments DROP COLUMN certificate_file;
