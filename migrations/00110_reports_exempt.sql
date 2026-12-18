-- +goose Up
-- Some people never owe a daily report: Patrick, Eric, Yessid and the CRM Automation account (Patrick, 2026-12-18: "Eric and Yessid are
-- exempt from having to do reports as am I, I just do them so we have the data we need. CRM Automation also does not need to make reports").
-- The flag is on the person, a super admin changes it on the person's page, and The Machine and the owing counts leave them out. What they
-- file still counts as filed.
ALTER TABLE principals ADD COLUMN IF NOT EXISTS reports_exempt boolean NOT NULL DEFAULT false;

UPDATE principals p SET reports_exempt = true
 WHERE p.kind = 'user' AND (
       EXISTS (SELECT 1 FROM user_identities u WHERE u.principal_id = p.id AND lower(u.email::text) IN ('patrick@fireballz.ai', 'eric@fireballz.ai', 'yessid@fireballz.ai'))
    OR EXISTS (SELECT 1 FROM local_credentials c WHERE c.principal_id = p.id AND (lower(c.email::text) IN ('patrick@fireballz.ai', 'eric@fireballz.ai', 'yessid@fireballz.ai') OR lower(c.email::text) = 'crm-automation@automation.invalid')));

-- +goose Down
ALTER TABLE principals DROP COLUMN IF EXISTS reports_exempt;
