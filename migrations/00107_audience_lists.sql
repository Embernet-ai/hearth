-- Audience lists for press releases and mailings: the named lists a person can be on (industry, trade press, partners and the press list).
-- Who is on a list stays where it always was, the notify_lists field on the contact, so signup, unsubscribe and the per-person log keep
-- reading it. This table only holds each list's key and the name Eric gives it, so a list can be added or renamed without code.

-- +goose Up
CREATE TABLE audience_lists (
    org_id     uuid        NOT NULL REFERENCES orgs (id) ON DELETE CASCADE,
    key        text        NOT NULL,
    name       text        NOT NULL,
    created_at timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (org_id, key),
    CONSTRAINT audience_lists_key CHECK (key ~ '^[a-z0-9][a-z0-9-]{0,62}$')
);

-- +goose Down
DROP TABLE audience_lists;
