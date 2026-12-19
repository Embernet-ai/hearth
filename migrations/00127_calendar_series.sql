-- Repeating events. A series is one row holding the first occurrence and the rule (an RFC 5545 RRULE), expanded when a window is read, so it works
-- the same whichever store keeps single events (Postgres or EmberOPS). calendar_series_exceptions holds what differs from the rule: a skipped
-- occurrence (an EXDATE, kept so it can be restored) and a changed one (a RECURRENCE-ID), keyed by the occurrence's original start.

-- +goose Up
CREATE TABLE calendar_series (
    id           uuid        PRIMARY KEY,
    org_id       uuid        NOT NULL REFERENCES orgs (id) ON DELETE CASCADE,
    principal_id uuid        REFERENCES principals (id) ON DELETE CASCADE,
    space_id     uuid        REFERENCES spaces (id) ON DELETE CASCADE,
    title        text        NOT NULL,
    notes        text        NOT NULL DEFAULT '',
    location     text        NOT NULL DEFAULT '',
    starts_at    timestamptz NOT NULL,
    ends_at      timestamptz NOT NULL,
    all_day      boolean     NOT NULL DEFAULT false,
    tzid         text        NOT NULL DEFAULT 'UTC',
    rrule        text        NOT NULL,
    uid          text        NOT NULL DEFAULT '',
    created_by   uuid        REFERENCES principals (id) ON DELETE SET NULL,
    created_at   timestamptz NOT NULL DEFAULT now(),
    updated_at   timestamptz NOT NULL DEFAULT now(),
    deleted_at   timestamptz,
    CONSTRAINT calendar_series_one_owner CHECK (
        (principal_id IS NOT NULL AND space_id IS NULL) OR (principal_id IS NULL AND space_id IS NOT NULL)),
    CONSTRAINT calendar_series_order CHECK (ends_at >= starts_at),
    CONSTRAINT calendar_series_title CHECK (btrim(title) <> '')
);
CREATE INDEX calendar_series_person_idx ON calendar_series (principal_id) WHERE principal_id IS NOT NULL;
CREATE INDEX calendar_series_space_idx ON calendar_series (space_id) WHERE space_id IS NOT NULL;

CREATE TABLE calendar_series_exceptions (
    series_id      uuid        NOT NULL REFERENCES calendar_series (id) ON DELETE CASCADE,
    original_start timestamptz NOT NULL,
    skipped        boolean     NOT NULL DEFAULT false,
    title          text        NOT NULL DEFAULT '',
    notes          text        NOT NULL DEFAULT '',
    location       text        NOT NULL DEFAULT '',
    starts_at      timestamptz,
    ends_at        timestamptz,
    all_day        boolean     NOT NULL DEFAULT false,
    created_at     timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (series_id, original_start)
);

-- +goose Down
DROP TABLE IF EXISTS calendar_series_exceptions;
DROP TABLE IF EXISTS calendar_series;
