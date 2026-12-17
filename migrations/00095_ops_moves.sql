-- Where each work order and asset went when Hearth handed the plant to EmberOps, so an old Hearth link lands on the record there.

-- +goose Up
CREATE TABLE ops_moves (
    document_id uuid        PRIMARY KEY REFERENCES documents (id) ON DELETE CASCADE,
    doctype     text        NOT NULL,
    name        text        NOT NULL,
    comments    integer     NOT NULL DEFAULT 0,
    files       integer     NOT NULL DEFAULT 0,
    versions    integer     NOT NULL DEFAULT 0,
    moved_at    timestamptz NOT NULL DEFAULT now()
);

-- +goose Down
DROP TABLE IF EXISTS ops_moves;
