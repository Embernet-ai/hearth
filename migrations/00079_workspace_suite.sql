-- The workspace suite: retention and legal hold, booking pages and rooms, and the team wiki.
--
-- Retention archives what is older than a policy says (every delete in Hearth archives, so a retention sweep sets the
-- same deleted_at a person's delete sets, and writes down what it did so a restore can undo it). A legal hold keeps
-- the content of its custodians out of every sweep. Booking pages are public links that book a person's time; rooms
-- are resources people book. The wiki is a tree of pages with a revision for every save.

-- +goose Up

CREATE TABLE retention_policies (
    id          uuid        PRIMARY KEY,
    org_id      uuid        NOT NULL REFERENCES orgs (id) ON DELETE CASCADE,
    scope       text        NOT NULL,
    days        integer     NOT NULL,
    enabled     boolean     NOT NULL DEFAULT true,
    created_by  uuid        REFERENCES principals (id) ON DELETE SET NULL,
    created_at  timestamptz NOT NULL DEFAULT now(),
    updated_at  timestamptz NOT NULL DEFAULT now(),
    archived_at timestamptz,
    CONSTRAINT retention_scope_check CHECK (scope IN ('messages', 'files', 'documents')),
    CONSTRAINT retention_days_check CHECK (days >= 1)
);
CREATE UNIQUE INDEX retention_policy_scope_idx ON retention_policies (org_id, scope) WHERE archived_at IS NULL;

-- Empty custodians means the whole organisation.
CREATE TABLE legal_holds (
    id            uuid        PRIMARY KEY,
    org_id        uuid        NOT NULL REFERENCES orgs (id) ON DELETE CASCADE,
    name          text        NOT NULL,
    matter        text        NOT NULL DEFAULT '',
    custodian_ids uuid[]      NOT NULL DEFAULT '{}',
    from_at       timestamptz,
    to_at         timestamptz,
    created_by    uuid        REFERENCES principals (id) ON DELETE SET NULL,
    created_at    timestamptz NOT NULL DEFAULT now(),
    released_at   timestamptz,
    released_by   uuid        REFERENCES principals (id) ON DELETE SET NULL,
    CONSTRAINT legal_hold_name CHECK (btrim(name) <> '')
);
CREATE INDEX legal_holds_org_idx ON legal_holds (org_id, created_at DESC);

-- What a sweep archived, so a restore puts back exactly that and nothing else.
CREATE TABLE retention_archived (
    id          bigserial   PRIMARY KEY,
    org_id      uuid        NOT NULL REFERENCES orgs (id) ON DELETE CASCADE,
    scope       text        NOT NULL,
    item_id     uuid        NOT NULL,
    policy_id   uuid        REFERENCES retention_policies (id) ON DELETE SET NULL,
    archived_at timestamptz NOT NULL DEFAULT now(),
    restored_at timestamptz,
    restored_by uuid        REFERENCES principals (id) ON DELETE SET NULL
);
CREATE INDEX retention_archived_open_idx ON retention_archived (org_id, scope, item_id) WHERE restored_at IS NULL;

CREATE TABLE booking_resources (
    id          uuid        PRIMARY KEY,
    org_id      uuid        NOT NULL REFERENCES orgs (id) ON DELETE CASCADE,
    name        text        NOT NULL,
    kind        text        NOT NULL DEFAULT 'room',
    capacity    integer     NOT NULL DEFAULT 0,
    location    text        NOT NULL DEFAULT '',
    created_by  uuid        REFERENCES principals (id) ON DELETE SET NULL,
    created_at  timestamptz NOT NULL DEFAULT now(),
    archived_at timestamptz,
    CONSTRAINT booking_resource_name CHECK (btrim(name) <> ''),
    CONSTRAINT booking_resource_kind CHECK (kind IN ('room', 'equipment', 'vehicle', 'desk'))
);
CREATE UNIQUE INDEX booking_resource_name_idx ON booking_resources (org_id, lower(name)) WHERE archived_at IS NULL;

-- A person's public booking page. Hours are minutes after midnight in tz, on the listed weekdays (0 Sunday to 6 Saturday).
CREATE TABLE booking_pages (
    id          uuid        PRIMARY KEY,
    org_id      uuid        NOT NULL REFERENCES orgs (id) ON DELETE CASCADE,
    owner_id    uuid        NOT NULL REFERENCES principals (id) ON DELETE CASCADE,
    slug        text        NOT NULL,
    title       text        NOT NULL,
    description text        NOT NULL DEFAULT '',
    minutes     integer     NOT NULL DEFAULT 30,
    buffer_min  integer     NOT NULL DEFAULT 0,
    days_ahead  integer     NOT NULL DEFAULT 30,
    weekdays    integer[]   NOT NULL DEFAULT '{1,2,3,4,5}',
    start_min   integer     NOT NULL DEFAULT 540,
    end_min     integer     NOT NULL DEFAULT 1020,
    tz          text        NOT NULL DEFAULT 'UTC',
    resource_id uuid        REFERENCES booking_resources (id) ON DELETE SET NULL,
    created_at  timestamptz NOT NULL DEFAULT now(),
    archived_at timestamptz,
    CONSTRAINT booking_page_slug CHECK (slug ~ '^[a-z0-9][a-z0-9-]{1,60}$'),
    CONSTRAINT booking_page_minutes CHECK (minutes BETWEEN 5 AND 480),
    CONSTRAINT booking_page_hours CHECK (start_min >= 0 AND end_min <= 1440 AND start_min < end_min)
);
CREATE UNIQUE INDEX booking_page_slug_idx ON booking_pages (slug) WHERE archived_at IS NULL;

CREATE TABLE bookings (
    id           uuid        PRIMARY KEY,
    org_id       uuid        NOT NULL REFERENCES orgs (id) ON DELETE CASCADE,
    page_id      uuid        REFERENCES booking_pages (id) ON DELETE SET NULL,
    resource_id  uuid        REFERENCES booking_resources (id) ON DELETE SET NULL,
    host_id      uuid        REFERENCES principals (id) ON DELETE SET NULL,
    title        text        NOT NULL,
    starts_at    timestamptz NOT NULL,
    ends_at      timestamptz NOT NULL,
    guest_name   text        NOT NULL DEFAULT '',
    guest_email  text        NOT NULL DEFAULT '',
    booked_by    uuid        REFERENCES principals (id) ON DELETE SET NULL,
    event_id     uuid,
    cancel_token text        NOT NULL,
    created_at   timestamptz NOT NULL DEFAULT now(),
    cancelled_at timestamptz,
    CONSTRAINT booking_order CHECK (ends_at > starts_at),
    CONSTRAINT booking_has_target CHECK (host_id IS NOT NULL OR resource_id IS NOT NULL)
);
CREATE INDEX bookings_host_idx ON bookings (host_id, starts_at) WHERE cancelled_at IS NULL;
CREATE INDEX bookings_resource_idx ON bookings (resource_id, starts_at) WHERE cancelled_at IS NULL;
CREATE UNIQUE INDEX bookings_token_idx ON bookings (cancel_token);

CREATE TABLE wiki_pages (
    id          uuid        PRIMARY KEY,
    org_id      uuid        NOT NULL REFERENCES orgs (id) ON DELETE CASCADE,
    parent_id   uuid        REFERENCES wiki_pages (id) ON DELETE SET NULL,
    slug        text        NOT NULL,
    title       text        NOT NULL,
    body        text        NOT NULL DEFAULT '',
    position    integer     NOT NULL DEFAULT 0,
    published   boolean     NOT NULL DEFAULT false,
    version     integer     NOT NULL DEFAULT 1,
    created_by  uuid        REFERENCES principals (id) ON DELETE SET NULL,
    updated_by  uuid        REFERENCES principals (id) ON DELETE SET NULL,
    created_at  timestamptz NOT NULL DEFAULT now(),
    updated_at  timestamptz NOT NULL DEFAULT now(),
    archived_at timestamptz,
    archived_by uuid        REFERENCES principals (id) ON DELETE SET NULL,
    CONSTRAINT wiki_slug CHECK (slug ~ '^[a-z0-9][a-z0-9-]{0,80}$'),
    CONSTRAINT wiki_title CHECK (btrim(title) <> '')
);
CREATE UNIQUE INDEX wiki_slug_idx ON wiki_pages (org_id, slug) WHERE archived_at IS NULL;
CREATE INDEX wiki_parent_idx ON wiki_pages (org_id, parent_id, position) WHERE archived_at IS NULL;

CREATE TABLE wiki_revisions (
    page_id   uuid        NOT NULL REFERENCES wiki_pages (id) ON DELETE CASCADE,
    version   integer     NOT NULL,
    title     text        NOT NULL,
    body      text        NOT NULL,
    edited_by uuid        REFERENCES principals (id) ON DELETE SET NULL,
    edited_at timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (page_id, version)
);

-- +goose Down

DROP TABLE wiki_revisions;
DROP TABLE wiki_pages;
DROP TABLE bookings;
DROP TABLE booking_pages;
DROP TABLE booking_resources;
DROP TABLE retention_archived;
DROP TABLE legal_holds;
DROP TABLE retention_policies;
