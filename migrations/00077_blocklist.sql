-- The block list: people and companies nobody contacts again. A person is held by name and email address, a
-- company by name and email domain. An entry covers every contact, company and address that matches it, the ones
-- that exist and the ones made later, because a match is worked out when something is read or sent, never copied
-- onto the record. Removing an entry keeps the row with who removed it and when, so the list has a history and
-- every add and remove is also written to the audit log.

-- +goose Up

CREATE TABLE blocklist_entries (
    id         uuid        PRIMARY KEY,
    org_id     uuid        NOT NULL REFERENCES orgs (id) ON DELETE CASCADE,
    kind       text        NOT NULL,
    name       text        NOT NULL DEFAULT '',
    -- A person's address, lowercase.
    email      text        NOT NULL DEFAULT '',
    -- A company's email domain, lowercase and bare: example.com, not @example.com or a URL.
    domain     text        NOT NULL DEFAULT '',
    reason     text        NOT NULL DEFAULT '',
    added_by   uuid        REFERENCES principals (id) ON DELETE SET NULL,
    added_at   timestamptz NOT NULL DEFAULT now(),
    removed_at timestamptz,
    removed_by uuid        REFERENCES principals (id) ON DELETE SET NULL,

    CONSTRAINT blocklist_kind_check CHECK (kind IN ('person', 'company')),
    CONSTRAINT blocklist_person_has_email CHECK (kind <> 'person' OR btrim(email) <> ''),
    CONSTRAINT blocklist_company_has_name_or_domain CHECK (kind <> 'company' OR btrim(name) <> '' OR btrim(domain) <> '')
);
CREATE INDEX blocklist_org_idx ON blocklist_entries (org_id, added_at DESC);
CREATE UNIQUE INDEX blocklist_person_idx ON blocklist_entries (org_id, lower(email))
    WHERE kind = 'person' AND removed_at IS NULL;
CREATE UNIQUE INDEX blocklist_company_domain_idx ON blocklist_entries (org_id, lower(domain))
    WHERE kind = 'company' AND domain <> '' AND removed_at IS NULL;

-- +goose Down

DROP TABLE blocklist_entries;
