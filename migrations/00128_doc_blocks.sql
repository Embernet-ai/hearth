-- Building blocks for Documents: a piece of a document (meeting notes, a roadmap table) saved once and put into any document by anyone in the organization.
-- content is the ProseMirror JSON of the blocks. Removing one archives it so it can be brought back.

-- +goose Up
CREATE TABLE doc_blocks (
    id          uuid        PRIMARY KEY,
    org_id      uuid        NOT NULL REFERENCES orgs (id) ON DELETE CASCADE,
    name        text        NOT NULL,
    content     jsonb       NOT NULL,
    created_by  uuid        REFERENCES principals (id) ON DELETE SET NULL,
    created_at  timestamptz NOT NULL DEFAULT now(),
    archived_at timestamptz
);
CREATE UNIQUE INDEX doc_blocks_name ON doc_blocks (org_id, lower(name)) WHERE archived_at IS NULL;

-- +goose Down
DROP TABLE IF EXISTS doc_blocks;
