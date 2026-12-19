-- Group addresses, mailbox aliases and mail templates for Hearth's mail (the Mox app). Mox holds the live aliases; Hearth keeps its own
-- record of each group address and its members, so a removed list can be put back (a delete here archives), and keeps the templates
-- people write mail from.

-- +goose Up
CREATE TABLE mail_lists (
    id          uuid        PRIMARY KEY,
    org_id      uuid        NOT NULL REFERENCES orgs (id) ON DELETE CASCADE,
    address     text        NOT NULL,
    name        text        NOT NULL,
    -- where the members come from: team:<id>, audience:<key>, or emails for a list typed in
    source      text        NOT NULL DEFAULT 'emails',
    members     text[]      NOT NULL DEFAULT '{}',
    post_public boolean     NOT NULL DEFAULT false,
    created_by  uuid        NOT NULL REFERENCES principals (id) ON DELETE RESTRICT,
    created_at  timestamptz NOT NULL DEFAULT now(),
    synced_at   timestamptz,
    archived_at timestamptz,
    CONSTRAINT mail_lists_address_check CHECK (address = lower(btrim(address)) AND address LIKE '_%@_%')
);
CREATE UNIQUE INDEX mail_lists_address_idx ON mail_lists (org_id, address) WHERE archived_at IS NULL;

CREATE TABLE mail_templates (
    id          uuid        PRIMARY KEY,
    org_id      uuid        NOT NULL REFERENCES orgs (id) ON DELETE CASCADE,
    -- null is shared with everybody in the org; set is one person's own
    owner_id    uuid        REFERENCES principals (id) ON DELETE CASCADE,
    name        text        NOT NULL,
    subject     text        NOT NULL DEFAULT '',
    body        text        NOT NULL DEFAULT '',
    created_by  uuid        NOT NULL REFERENCES principals (id) ON DELETE RESTRICT,
    created_at  timestamptz NOT NULL DEFAULT now(),
    updated_at  timestamptz NOT NULL DEFAULT now(),
    archived_at timestamptz,
    CONSTRAINT mail_templates_name_check CHECK (btrim(name) <> '')
);
CREATE INDEX mail_templates_org_idx ON mail_templates (org_id) WHERE archived_at IS NULL;

-- +goose Down
DROP TABLE mail_templates;
DROP TABLE mail_lists;
