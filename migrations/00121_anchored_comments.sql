-- Comments tied to a place in a document, a slide or a cell. One table for all three, so the thread panel, the resolve and assign
-- rules and the Go service (internal/comments) are the same for Documents, Slides and Sheets. The anchor says where, in the shape
-- of its kind: a document {"mark": "<id>", "quote": "<text>"}, a slide {"slide": n, "object": "<id>"}, a sheet {"cell": "B3"}.
-- A thread is a root (parent_id null) and its replies. Who may comment is decided by the document the comment sits on.

-- +goose Up
CREATE TABLE document_comments (
    id          uuid        PRIMARY KEY,
    org_id      uuid        NOT NULL REFERENCES orgs (id) ON DELETE CASCADE,
    document_id uuid        NOT NULL REFERENCES documents (id) ON DELETE CASCADE,
    anchor_kind text        NOT NULL CHECK (anchor_kind IN ('doc', 'slide', 'sheet')),
    anchor      jsonb       NOT NULL DEFAULT '{}',
    parent_id   uuid        REFERENCES document_comments (id) ON DELETE CASCADE,
    author_id   uuid        NOT NULL REFERENCES principals (id) ON DELETE RESTRICT,
    body        text        NOT NULL,
    assignee_id uuid        REFERENCES principals (id) ON DELETE SET NULL,
    resolved_at timestamptz,
    resolved_by uuid        REFERENCES principals (id) ON DELETE SET NULL,
    created_at  timestamptz NOT NULL DEFAULT now(),
    updated_at  timestamptz NOT NULL DEFAULT now(),
    deleted_at  timestamptz
);
CREATE INDEX document_comments_doc_idx ON document_comments (document_id, created_at) WHERE deleted_at IS NULL;
CREATE INDEX document_comments_assignee_idx ON document_comments (assignee_id) WHERE assignee_id IS NOT NULL AND resolved_at IS NULL AND deleted_at IS NULL;

-- +goose Down
DROP TABLE IF EXISTS document_comments;
