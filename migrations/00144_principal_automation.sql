-- +goose Up
-- An automation account is a service login that does work for the company (the CRM Automation account is one): it is a principal so it
-- can sign in and act, but it is not a person, so it never shows as somebody's calendar (the calendar list, the company view, the
-- employee picker and the share picker leave it out). The flag is on the account, never read from its name.
ALTER TABLE principals ADD COLUMN IF NOT EXISTS automation boolean NOT NULL DEFAULT false;

UPDATE principals p SET automation = true
 WHERE p.kind = 'user'
   AND EXISTS (SELECT 1 FROM local_credentials c WHERE c.principal_id = p.id AND lower(c.email::text) = 'crm-automation@automation.invalid');

-- +goose Down
ALTER TABLE principals DROP COLUMN IF EXISTS automation;
