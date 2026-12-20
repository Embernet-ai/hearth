-- What a person has chosen on the calendar page: which calendars are ticked in the left list, and the colour they gave each one. target is "me", a
-- colleague's id, a department's id or a holiday calendar ("hol:us", "hol:mx"). A person with no rows sees the default list, and a row
-- exists only for a calendar they have touched.

-- +goose Up
CREATE TABLE IF NOT EXISTS calendar_prefs (
    org_id       uuid    NOT NULL REFERENCES orgs (id) ON DELETE CASCADE,
    principal_id uuid    NOT NULL REFERENCES principals (id) ON DELETE CASCADE,
    target       text    NOT NULL,
    color        text    NOT NULL DEFAULT '',
    shown        boolean NOT NULL DEFAULT false,
    PRIMARY KEY (principal_id, target),
    CONSTRAINT calendar_prefs_color CHECK (color = '' OR color ~ '^#[0-9a-fA-F]{6}$'),
    CONSTRAINT calendar_prefs_target CHECK (btrim(target) <> '' AND length(target) <= 64)
);

-- +goose Down
DROP TABLE IF EXISTS calendar_prefs;
