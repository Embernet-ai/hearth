-- +goose Up
-- A daily report exemption can end on its own. reports_exempt_until is the first day the person owes reports again, so a vacation
-- exemption switches back without anybody remembering to. Empty keeps the exemption permanent, as it has been.
ALTER TABLE principals ADD COLUMN IF NOT EXISTS reports_exempt_until date;

-- +goose Down
ALTER TABLE principals DROP COLUMN IF EXISTS reports_exempt_until;
