-- Publish a deck to the web: one row per published deck holds the secret link token. Stopping deletes the row, so the link dies at once. The deck
-- itself is read through its document, so an archived deck stops answering too.

-- +goose Up
CREATE TABLE deck_publish (
    document_id uuid        PRIMARY KEY REFERENCES documents (id) ON DELETE CASCADE,
    org_id      uuid        NOT NULL REFERENCES orgs (id) ON DELETE CASCADE,
    token       text        NOT NULL UNIQUE CHECK (char_length(token) >= 32),
    created_by  uuid        REFERENCES principals (id) ON DELETE SET NULL,
    created_at  timestamptz NOT NULL DEFAULT now()
);

-- +goose Down
DROP TABLE IF EXISTS deck_publish;
