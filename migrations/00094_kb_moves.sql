-- Where each wiki page went when the knowledge base moved to EmberOps, so an old Hearth link lands on the article.

-- +goose Up
CREATE TABLE kb_moves (
    document_id uuid        PRIMARY KEY REFERENCES documents (id) ON DELETE CASCADE,
    route       text        NOT NULL,
    article     text        NOT NULL,
    versions    integer     NOT NULL DEFAULT 0,
    files       integer     NOT NULL DEFAULT 0,
    moved_at    timestamptz NOT NULL DEFAULT now()
);

-- +goose Down
DROP TABLE IF EXISTS kb_moves;
