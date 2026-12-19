-- Editing together. A document keeps the revision of its last live edit, and the edits themselves wait in a short log so a
-- browser that missed a few can catch up (internal/collab). The body stays in documents, so history, folder access, archive and
-- search are the ones every document has.

-- +goose Up
ALTER TABLE documents ADD COLUMN collab_rev bigint NOT NULL DEFAULT 0;

CREATE TABLE collab_ops (
    document_id uuid        NOT NULL REFERENCES documents (id) ON DELETE CASCADE,
    rev         bigint      NOT NULL,
    actor       uuid        NOT NULL REFERENCES principals (id) ON DELETE CASCADE,
    op          jsonb       NOT NULL,
    created_at  timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (document_id, rev)
);

-- +goose Down
DROP TABLE IF EXISTS collab_ops;
ALTER TABLE documents DROP COLUMN IF EXISTS collab_rev;
