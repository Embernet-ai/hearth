-- Scheduling: positions, shifts, swaps and drops, availability, wages and the
-- documents a position can require.
--
-- A shift is a time at a site (a company_sites row) for a position, held by a
-- person or open. Publishing writes one calendar event per assigned shift, so
-- shifts reach phones and Google Calendar through the feeds Hearth already has.
-- A swap, a drop and an open-shift claim are one table (shift_requests) and the
-- manager always decides them: nothing approves itself.
--
-- Everything is archived and never deleted (archived_at), so a removed position
-- or shift can be restored.

-- +goose Up

CREATE TABLE positions (
    id          uuid        PRIMARY KEY,
    org_id      uuid        NOT NULL REFERENCES orgs (id) ON DELETE CASCADE,
    name        text        NOT NULL,
    color       text        NOT NULL DEFAULT '#6b7280',
    -- A position may need a certification (a document name such as "CPR") that
    -- is current on the person's profile. Scheduling warns when it is not.
    requires_document text  NOT NULL DEFAULT '',
    archived_at timestamptz,
    created_at  timestamptz NOT NULL DEFAULT now(),
    CONSTRAINT positions_name_not_blank CHECK (btrim(name) <> ''),
    CONSTRAINT positions_color_check CHECK (color ~ '^#[0-9a-fA-F]{6}$')
);
CREATE UNIQUE INDEX positions_name_idx ON positions (org_id, lower(btrim(name))) WHERE archived_at IS NULL;

CREATE TABLE principal_positions (
    principal_id uuid NOT NULL REFERENCES principals (id) ON DELETE CASCADE,
    position_id  uuid NOT NULL REFERENCES positions (id) ON DELETE CASCADE,
    org_id       uuid NOT NULL REFERENCES orgs (id) ON DELETE CASCADE,
    PRIMARY KEY (principal_id, position_id)
);
CREATE INDEX principal_positions_position_idx ON principal_positions (position_id);

CREATE TABLE principal_sites (
    principal_id uuid NOT NULL REFERENCES principals (id) ON DELETE CASCADE,
    site_id      uuid NOT NULL REFERENCES company_sites (id) ON DELETE CASCADE,
    org_id       uuid NOT NULL REFERENCES orgs (id) ON DELETE CASCADE,
    PRIMARY KEY (principal_id, site_id)
);
CREATE INDEX principal_sites_site_idx ON principal_sites (site_id);

CREATE TABLE shifts (
    id                uuid        PRIMARY KEY,
    org_id            uuid        NOT NULL REFERENCES orgs (id) ON DELETE CASCADE,
    site_id           uuid        NOT NULL REFERENCES company_sites (id) ON DELETE RESTRICT,
    position_id       uuid        REFERENCES positions (id) ON DELETE RESTRICT,
    -- null is an open shift.
    principal_id      uuid        REFERENCES principals (id) ON DELETE RESTRICT,
    starts_at         timestamptz NOT NULL,
    ends_at           timestamptz NOT NULL,
    break_minutes     integer     NOT NULL DEFAULT 0,
    -- Text form of the repeat: "" for none, "weeks:N:until:YYYY-MM-DD" for every N weeks,
    -- "weekdays:until:YYYY-MM-DD" for Monday to Friday. Each occurrence is its own row;
    -- this keeps what was asked so the form can show it again.
    repeat_rule       text        NOT NULL DEFAULT '',
    series_id         uuid,
    notes             text        NOT NULL DEFAULT '',
    -- A template or saved week is a shift row with a name here and no calendar life.
    template          text        NOT NULL DEFAULT '',
    published_at      timestamptz,
    -- When the shift alarm went out, so it goes out once; cleared when the shift moves or changes hands.
    alarmed_at        timestamptz,
    calendar_event_id uuid,
    status            text        NOT NULL DEFAULT 'scheduled',
    created_by        uuid        NOT NULL REFERENCES principals (id) ON DELETE RESTRICT,
    created_at        timestamptz NOT NULL DEFAULT now(),
    updated_at        timestamptz NOT NULL DEFAULT now(),
    archived_at       timestamptz,
    CONSTRAINT shifts_order CHECK (ends_at > starts_at),
    CONSTRAINT shifts_break_sane CHECK (break_minutes BETWEEN 0 AND 480),
    CONSTRAINT shifts_status_check CHECK (status IN ('scheduled', 'confirmed', 'declined', 'cancelled'))
);
CREATE INDEX shifts_window_idx ON shifts (org_id, starts_at) WHERE archived_at IS NULL AND template = '';
CREATE INDEX shifts_person_idx ON shifts (principal_id, starts_at) WHERE archived_at IS NULL AND template = '';
CREATE INDEX shifts_site_idx   ON shifts (site_id, starts_at)      WHERE archived_at IS NULL AND template = '';

CREATE TABLE shift_requests (
    id             uuid        PRIMARY KEY,
    org_id         uuid        NOT NULL REFERENCES orgs (id) ON DELETE CASCADE,
    kind           text        NOT NULL,
    requester_id   uuid        NOT NULL REFERENCES principals (id) ON DELETE RESTRICT,
    shift_id       uuid        NOT NULL REFERENCES shifts (id) ON DELETE CASCADE,
    other_shift_id uuid        REFERENCES shifts (id) ON DELETE CASCADE,
    target_id      uuid        REFERENCES principals (id) ON DELETE RESTRICT,
    comment        text        NOT NULL DEFAULT '',
    status         text        NOT NULL DEFAULT 'pending',
    decided_by     uuid        REFERENCES principals (id) ON DELETE RESTRICT,
    decided_at     timestamptz,
    decision_note  text        NOT NULL DEFAULT '',
    created_at     timestamptz NOT NULL DEFAULT now(),
    CONSTRAINT shift_requests_kind_check CHECK (kind IN ('swap', 'drop', 'claim')),
    CONSTRAINT shift_requests_status_check CHECK (status IN ('pending', 'approved', 'denied', 'cancelled')),
    CONSTRAINT shift_requests_decision_together CHECK ((decided_at IS NULL) = (decided_by IS NULL))
);
CREATE INDEX shift_requests_pending_idx ON shift_requests (org_id, created_at) WHERE status = 'pending';
CREATE INDEX shift_requests_requester_idx ON shift_requests (requester_id, created_at DESC);

CREATE TABLE availability (
    id           uuid        PRIMARY KEY,
    org_id       uuid        NOT NULL REFERENCES orgs (id) ON DELETE CASCADE,
    principal_id uuid        NOT NULL REFERENCES principals (id) ON DELETE CASCADE,
    -- Weekly: weekday 0 (Sunday) to 6, no dates. One-off: a date range, no weekday.
    weekday      smallint,
    starts_on    date,
    ends_on      date,
    -- Local time of day, minutes past midnight. Both null is the whole day.
    starts_min   smallint,
    ends_min     smallint,
    available    boolean     NOT NULL,
    status       text        NOT NULL DEFAULT 'pending',
    decided_by   uuid        REFERENCES principals (id) ON DELETE RESTRICT,
    decided_at   timestamptz,
    created_at   timestamptz NOT NULL DEFAULT now(),
    archived_at  timestamptz,
    CONSTRAINT availability_status_check CHECK (status IN ('pending', 'approved', 'denied')),
    CONSTRAINT availability_shape CHECK (
        (weekday IS NOT NULL AND starts_on IS NULL AND ends_on IS NULL AND weekday BETWEEN 0 AND 6) OR
        (weekday IS NULL AND starts_on IS NOT NULL AND ends_on IS NOT NULL AND ends_on >= starts_on)),
    CONSTRAINT availability_times CHECK (
        (starts_min IS NULL AND ends_min IS NULL) OR
        (starts_min BETWEEN 0 AND 1439 AND ends_min BETWEEN 1 AND 1440 AND ends_min > starts_min))
);
CREATE INDEX availability_person_idx ON availability (principal_id) WHERE archived_at IS NULL;

CREATE TABLE wages (
    id             uuid        PRIMARY KEY,
    org_id         uuid        NOT NULL REFERENCES orgs (id) ON DELETE CASCADE,
    principal_id   uuid        NOT NULL REFERENCES principals (id) ON DELETE CASCADE,
    -- null is the person's rate for any position; capacity.rate_cents stays the default under it.
    position_id    uuid        REFERENCES positions (id) ON DELETE CASCADE,
    rate_cents     integer     NOT NULL,
    effective_from date        NOT NULL,
    archived_at    timestamptz,
    CONSTRAINT wages_rate_sane CHECK (rate_cents >= 0)
);
CREATE INDEX wages_person_idx ON wages (principal_id, effective_from DESC) WHERE archived_at IS NULL;

CREATE TABLE principal_documents (
    id           uuid        PRIMARY KEY,
    org_id       uuid        NOT NULL REFERENCES orgs (id) ON DELETE CASCADE,
    principal_id uuid        NOT NULL REFERENCES principals (id) ON DELETE CASCADE,
    name         text        NOT NULL,
    description  text        NOT NULL DEFAULT '',
    -- The id of the file in Hearth's own storage, when one is attached.
    file_key     text        NOT NULL DEFAULT '',
    expires_on   date,
    created_by   uuid        NOT NULL REFERENCES principals (id) ON DELETE RESTRICT,
    created_at   timestamptz NOT NULL DEFAULT now(),
    archived_at  timestamptz,
    CONSTRAINT principal_documents_name_not_blank CHECK (btrim(name) <> '')
);
CREATE INDEX principal_documents_person_idx ON principal_documents (principal_id) WHERE archived_at IS NULL;

-- Who is told when this person asks for something or something changes for them. No rows means
-- their approver and their department's managers, which is the default.
CREATE TABLE schedule_notify (
    principal_id uuid NOT NULL REFERENCES principals (id) ON DELETE CASCADE,
    manager_id   uuid NOT NULL REFERENCES principals (id) ON DELETE CASCADE,
    org_id       uuid NOT NULL REFERENCES orgs (id) ON DELETE CASCADE,
    PRIMARY KEY (principal_id, manager_id)
);

-- Private notes on a person: admins read all, a manager reads the people they decide for, the person reads none.
CREATE TABLE schedule_notes (
    principal_id uuid        PRIMARY KEY REFERENCES principals (id) ON DELETE CASCADE,
    org_id       uuid        NOT NULL REFERENCES orgs (id) ON DELETE CASCADE,
    body         text        NOT NULL DEFAULT '',
    updated_by   uuid        REFERENCES principals (id) ON DELETE SET NULL,
    updated_at   timestamptz NOT NULL DEFAULT now()
);

-- +goose Down
DROP TABLE IF EXISTS schedule_notes;
DROP TABLE IF EXISTS schedule_notify;
DROP TABLE IF EXISTS principal_documents;
DROP TABLE IF EXISTS wages;
DROP TABLE IF EXISTS availability;
DROP TABLE IF EXISTS shift_requests;
DROP TABLE IF EXISTS shifts;
DROP TABLE IF EXISTS principal_sites;
DROP TABLE IF EXISTS principal_positions;
DROP TABLE IF EXISTS positions;
