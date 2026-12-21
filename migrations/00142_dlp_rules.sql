-- Data loss prevention rules: what must not leave the company inside a document. A rule names what to look for (a built-in detector or a pattern an admin
-- writes), what to do when it is found (warn: let it go and write it to the audit log; block: refuse), and, if wanted, the department it covers (the
-- folder and everything under it). Nothing is deleted: turning a rule off or archiving it keeps the row.
-- +goose Up
CREATE TABLE dlp_rules (
    id          uuid        PRIMARY KEY,
    org_id      uuid        NOT NULL,
    name        text        NOT NULL,
    detector    text        NOT NULL CHECK (detector IN ('card', 'ssn', 'aws_key', 'private_key', 'custom')),
    pattern     text        NOT NULL DEFAULT '',
    action      text        NOT NULL DEFAULT 'block' CHECK (action IN ('warn', 'block')),
    space_id    uuid        REFERENCES spaces (id) ON DELETE RESTRICT,
    enabled     boolean     NOT NULL DEFAULT true,
    created_by  uuid        NOT NULL,
    created_at  timestamptz NOT NULL DEFAULT now(),
    archived_at timestamptz
);
CREATE INDEX dlp_rules_org_idx ON dlp_rules (org_id) WHERE archived_at IS NULL;

-- +goose Down
DROP TABLE IF EXISTS dlp_rules;
