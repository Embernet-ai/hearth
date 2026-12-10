-- Who a shift's calendar event belongs to. In EmberOPS a personal event is Private, so only its owner's own calendar calls can
-- change or archive it; when a shift changes hands the person it was on is no longer on the shift row, so it is kept here.

-- +goose Up
ALTER TABLE shifts ADD COLUMN calendar_event_person uuid;
UPDATE shifts SET calendar_event_person = principal_id WHERE calendar_event_id IS NOT NULL AND principal_id IS NOT NULL;

-- +goose Down
ALTER TABLE shifts DROP COLUMN IF EXISTS calendar_event_person;
