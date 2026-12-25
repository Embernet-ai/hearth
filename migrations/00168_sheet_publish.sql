-- Publish a part of a sheet to the web: a timeline view gets one secret link. One row per published item holds the token; stopping deletes the row,
-- so the link dies at once. The sheet is read through its document, so an archived sheet stops answering too.

-- +goose Up
CREATE TABLE sheet_publish (
    document_id uuid        NOT NULL REFERENCES documents (id) ON DELETE CASCADE,
    item        text        NOT NULL CHECK (char_length(item) BETWEEN 1 AND 60),
    org_id      uuid        NOT NULL REFERENCES orgs (id) ON DELETE CASCADE,
    token       text        NOT NULL UNIQUE CHECK (char_length(token) >= 32),
    created_by  uuid        REFERENCES principals (id) ON DELETE SET NULL,
    created_at  timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (document_id, item)
);

-- +goose Down
DROP TABLE IF EXISTS sheet_publish;
