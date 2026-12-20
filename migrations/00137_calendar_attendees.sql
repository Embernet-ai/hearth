-- One event with attendees, the way Google Calendar keeps it. An event (or a repeating event's series) stays one row owned by its organizer;
-- the people invited are rows here, each with the answer they gave. Guests read the organizer's event, so a change of time, title or place
-- or a cancel reaches them without a copy to keep in step.
--
-- event_id is text because the event may live in Hearth (calendar_events.id, calendar_series.id) or in EmberOPS, where the Event is
-- found by its hearth_id; one table answers for both.
--
-- Before this, inviting a guest put a copy of the event on the guest's own calendar, marked "Invited by <organizer>" in the notes, and
-- listed the guests in the organizer's notes as "Guests: <names>". The second half of this file turns each such pair into an attendee
-- row and archives the copy (kept, restorable, like every delete here). It reads and writes only matched pairs and is safe to run twice.

-- +goose Up
CREATE TABLE IF NOT EXISTS calendar_attendees (
    event_id     text        NOT NULL,
    org_id       uuid        NOT NULL REFERENCES orgs (id) ON DELETE CASCADE,
    principal_id uuid        NOT NULL REFERENCES principals (id) ON DELETE CASCADE,
    organizer_id uuid        NOT NULL REFERENCES principals (id) ON DELETE CASCADE,
    response     text        NOT NULL DEFAULT 'needs' CHECK (response IN ('needs', 'yes', 'no', 'maybe')),
    invited_at   timestamptz NOT NULL DEFAULT now(),
    responded_at timestamptz,
    PRIMARY KEY (event_id, principal_id)
);
CREATE INDEX IF NOT EXISTS calendar_attendees_person_idx ON calendar_attendees (principal_id);
CREATE INDEX IF NOT EXISTS calendar_attendees_org_idx ON calendar_attendees (org_id);

-- An invitation, a cancel and a guest's answer are told in the inbox like anything else, each with its own verb.
ALTER TABLE notifications DROP CONSTRAINT IF EXISTS notifications_reason_check;
ALTER TABLE notifications ADD CONSTRAINT notifications_reason_check
    CHECK (reason IN ('assigned', 'mentioned', 'commented', 'changed', 'due_soon', 'messaged', 'invited', 'cancelled', 'answered'));

-- Single events: a copy on a guest's calendar and the organizer's event it came from.
CREATE TEMP TABLE guest_pairs AS
SELECT DISTINCT ON (g.id) 'event'::text AS kind, g.id AS copy_id, o.id AS event_id, g.org_id, g.principal_id AS guest_id, o.principal_id AS organizer_id
  FROM calendar_events g
  JOIN principals gp ON gp.id = g.principal_id
  JOIN principals op ON op.org_id = g.org_id AND op.kind = 'user'
                    AND op.display_name = substring(g.notes FROM '(?:^|\n)Invited by ([^\n]+)$')
  JOIN calendar_events o ON o.org_id = g.org_id AND o.principal_id = op.id AND o.id <> g.id AND o.deleted_at IS NULL
                        AND o.title = g.title AND o.starts_at = g.starts_at AND o.ends_at = g.ends_at AND o.all_day = g.all_day
                        AND o.notes ~ '(^|\n)Guests: [^\n]*' AND position(gp.display_name IN o.notes) > 0
 WHERE g.deleted_at IS NULL AND g.principal_id IS NOT NULL AND g.notes ~ '(^|\n)Invited by [^\n]+$'
 ORDER BY g.id, o.created_at;

-- Repeating events: the same pairing between series.
INSERT INTO guest_pairs
SELECT DISTINCT ON (g.id) 'series', g.id, o.id, g.org_id, g.principal_id, o.principal_id
  FROM calendar_series g
  JOIN principals gp ON gp.id = g.principal_id
  JOIN principals op ON op.org_id = g.org_id AND op.kind = 'user'
                    AND op.display_name = substring(g.notes FROM '(?:^|\n)Invited by ([^\n]+)$')
  JOIN calendar_series o ON o.org_id = g.org_id AND o.principal_id = op.id AND o.id <> g.id AND o.deleted_at IS NULL
                        AND o.title = g.title AND o.starts_at = g.starts_at AND o.ends_at = g.ends_at AND o.all_day = g.all_day AND o.rrule = g.rrule
                        AND o.notes ~ '(^|\n)Guests: [^\n]*' AND position(gp.display_name IN o.notes) > 0
 WHERE g.deleted_at IS NULL AND g.principal_id IS NOT NULL AND g.notes ~ '(^|\n)Invited by [^\n]+$'
 ORDER BY g.id, o.created_at;

INSERT INTO calendar_attendees (event_id, org_id, principal_id, organizer_id)
SELECT event_id::text, org_id, guest_id, organizer_id FROM guest_pairs
ON CONFLICT (event_id, principal_id) DO NOTHING;

UPDATE calendar_events SET deleted_at = now(), updated_at = now() WHERE id IN (SELECT copy_id FROM guest_pairs WHERE kind = 'event');
UPDATE calendar_series SET deleted_at = now(), updated_at = now() WHERE id IN (SELECT copy_id FROM guest_pairs WHERE kind = 'series');

-- The organizer's notes no longer carry the guest list: the attendees are the list.
UPDATE calendar_events SET notes = btrim(regexp_replace(notes, '(^|\n)Guests: [^\n]*', '', 'g'), E' \n') WHERE id IN (SELECT event_id FROM guest_pairs WHERE kind = 'event');
UPDATE calendar_series SET notes = btrim(regexp_replace(notes, '(^|\n)Guests: [^\n]*', '', 'g'), E' \n') WHERE id IN (SELECT event_id FROM guest_pairs WHERE kind = 'series');
DROP TABLE guest_pairs;

-- +goose Down
DELETE FROM notifications WHERE reason IN ('invited', 'cancelled', 'answered');
ALTER TABLE notifications DROP CONSTRAINT IF EXISTS notifications_reason_check;
ALTER TABLE notifications ADD CONSTRAINT notifications_reason_check
    CHECK (reason IN ('assigned', 'mentioned', 'commented', 'changed', 'due_soon', 'messaged'));
DROP TABLE IF EXISTS calendar_attendees;
