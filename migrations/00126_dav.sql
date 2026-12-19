-- CalDAV and CardDAV: a phone or desktop calendar app signs in to Hearth with an app password, because it cannot do a Vord sign-in. A person makes
-- one per device. Only the hash is kept. dav_resources remembers the name an app chose for an event or contact it created, so the app finds it again.

-- +goose Up
CREATE TABLE dav_passwords (
    id           uuid        PRIMARY KEY,
    org_id       uuid        NOT NULL REFERENCES orgs (id) ON DELETE CASCADE,
    principal_id uuid        NOT NULL REFERENCES principals (id) ON DELETE CASCADE,
    username     text        NOT NULL UNIQUE,
    label        text        NOT NULL,
    secret_hash  bytea       NOT NULL,
    created_at   timestamptz NOT NULL DEFAULT now(),
    last_used_at timestamptz
);
CREATE INDEX dav_passwords_principal_idx ON dav_passwords (principal_id);

CREATE TABLE dav_resources (
    principal_id uuid NOT NULL REFERENCES principals (id) ON DELETE CASCADE,
    kind         text NOT NULL CHECK (kind IN ('event', 'contact')),
    name         text NOT NULL,
    object_id    text NOT NULL,
    uid          text NOT NULL DEFAULT '',
    PRIMARY KEY (principal_id, kind, name)
);
CREATE INDEX dav_resources_object_idx ON dav_resources (principal_id, kind, object_id);

-- +goose Down
DROP TABLE IF EXISTS dav_resources;
DROP TABLE IF EXISTS dav_passwords;
