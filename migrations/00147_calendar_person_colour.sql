-- +goose Up
-- A person can have a calendar colour that wins over the palette everywhere the calendar colours them: the company view, the Executive
-- Calendar, the picker, chips and the day list. It is a setting on the person, found by their sign-in address, never by name in code.
ALTER TABLE principals ADD COLUMN calendar_color text CHECK (calendar_color IS NULL OR calendar_color ~ '^#[0-9a-fA-F]{6}$');

UPDATE principals p SET calendar_color = '#b42318'
 WHERE p.kind = 'user' AND EXISTS (SELECT 1 FROM user_identities u WHERE u.principal_id = p.id AND lower(u.email::text) = 'patrick@fireballz.ai');
UPDATE principals p SET calendar_color = '#1a73e8'
 WHERE p.kind = 'user' AND EXISTS (SELECT 1 FROM user_identities u WHERE u.principal_id = p.id AND lower(u.email::text) = 'eric@fireballz.ai');
UPDATE principals p SET calendar_color = '#ffffff'
 WHERE p.kind = 'user' AND EXISTS (SELECT 1 FROM user_identities u WHERE u.principal_id = p.id AND lower(u.email::text) = 'yessid@fireballz.ai');

-- +goose Down
ALTER TABLE principals DROP COLUMN IF EXISTS calendar_color;
