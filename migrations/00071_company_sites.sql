-- Sites: the places a customer is worked at.
--
-- A company carries one address (00048). A customer such as a plant with two
-- buildings, a job at a customer's other facility, or a project run on
-- somebody else's floor has more than one place, and the notes about what is
-- installed there belong to the place and not to the firm. A site belongs to a
-- company, is seen by whoever can see the company, and keeps the address as it
-- was written (location) next to the split fields, so an address that was typed
-- as one line is never lost for not fitting the form.

-- +goose Up

CREATE TABLE company_sites (
    id              uuid        PRIMARY KEY,
    org_id          uuid        NOT NULL REFERENCES orgs (id) ON DELETE CASCADE,
    company_id      uuid        NOT NULL REFERENCES companies (id) ON DELETE CASCADE,
    name            text        NOT NULL,
    -- site, plant, project or office. A word, not a constraint, so a team can
    -- say what it needs to.
    kind            text        NOT NULL DEFAULT 'site',
    location        text        NOT NULL DEFAULT '',
    address_street  text        NOT NULL DEFAULT '',
    address_city    text        NOT NULL DEFAULT '',
    address_state   text        NOT NULL DEFAULT '',
    address_postcode text       NOT NULL DEFAULT '',
    address_country text        NOT NULL DEFAULT '',
    -- What is installed there: controllers, drives, lines, the things a service
    -- call needs to know before somebody drives out.
    equipment_notes text        NOT NULL DEFAULT '',
    notes           text        NOT NULL DEFAULT '',

    created_by      uuid        NOT NULL REFERENCES principals (id) ON DELETE RESTRICT,
    created_at      timestamptz NOT NULL DEFAULT now(),
    updated_at      timestamptz NOT NULL DEFAULT now(),
    deleted_at      timestamptz,

    CONSTRAINT company_sites_name_not_blank CHECK (btrim(name) <> '')
);
CREATE INDEX company_sites_company_idx ON company_sites (company_id, name) WHERE deleted_at IS NULL;
CREATE INDEX company_sites_org_idx ON company_sites (org_id) WHERE deleted_at IS NULL;
-- One site of a name per company, so a second import run or a person adding the
-- same place twice finds the first.
CREATE UNIQUE INDEX company_sites_name_idx ON company_sites (company_id, lower(btrim(name)))
    WHERE deleted_at IS NULL;

-- +goose Down
DROP TABLE IF EXISTS company_sites;
