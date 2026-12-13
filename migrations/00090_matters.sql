-- Matters: a named piece of work (a client's case, a project) that gathers its folders, its people, its words and its dates, so a
-- search or a retention rule can speak for the whole matter instead of for one kind of content at a time.
--
-- A matter takes in an item when the item sits in one of its folders (or below them), or when it matches the matter's words and
-- belongs to one of its custodians, inside its dates. The same test answers eDiscovery and decides which retention rule applies,
-- so what a search returns for a matter is exactly what the matter's retention governs.

-- +goose Up

CREATE TABLE matters (
    id             uuid        PRIMARY KEY,
    org_id         uuid        NOT NULL REFERENCES orgs (id) ON DELETE CASCADE,
    name           text        NOT NULL,
    client         text        NOT NULL DEFAULT '',
    reference      text        NOT NULL DEFAULT '',
    custodian_ids  uuid[]      NOT NULL DEFAULT '{}',
    space_ids      uuid[]      NOT NULL DEFAULT '{}',
    terms          text[]      NOT NULL DEFAULT '{}',
    from_at        timestamptz,
    to_at          timestamptz,
    -- Null: the matter follows the organisation's retention policies. A number: what the matter holds is archived after that many
    -- days instead, whatever the organisation's policy says.
    retention_days integer,
    created_by     uuid        REFERENCES principals (id) ON DELETE SET NULL,
    created_at     timestamptz NOT NULL DEFAULT now(),
    closed_at      timestamptz,
    closed_by      uuid        REFERENCES principals (id) ON DELETE SET NULL,
    CONSTRAINT matter_name CHECK (btrim(name) <> ''),
    CONSTRAINT matter_retention CHECK (retention_days IS NULL OR retention_days >= 1),
    CONSTRAINT matter_reaches CHECK (cardinality(space_ids) > 0 OR cardinality(terms) > 0 OR cardinality(custodian_ids) > 0)
);
CREATE UNIQUE INDEX matters_name_idx ON matters (org_id, lower(name));
CREATE INDEX matters_org_idx ON matters (org_id, created_at DESC);

-- Which matter's rule archived an item, so a restore and a report can say so.
ALTER TABLE retention_archived ADD COLUMN matter_id uuid REFERENCES matters (id) ON DELETE SET NULL;

-- +goose Down
ALTER TABLE retention_archived DROP COLUMN IF EXISTS matter_id;
DROP TABLE IF EXISTS matters;
