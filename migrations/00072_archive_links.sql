-- Archiving a company detaches its people so they do not point at something that
-- is gone. This remembers where they were, so restoring the company puts them back
-- and nothing about the archive loses data.

-- +goose Up

ALTER TABLE contacts ADD COLUMN archived_company_id uuid;

-- +goose Down

ALTER TABLE contacts DROP COLUMN archived_company_id;
