-- Publishing a document to the web and limits for people who only view it. One row per document that has either. The token is the public link
-- (secret and long, like a published deck's); clearing it stops publishing at once. no_download and no_copy are for viewers: they cannot export
-- the document, and the editor stops copy and print for them.

-- +goose Up
CREATE TABLE doc_web (
    document_id uuid        PRIMARY KEY REFERENCES documents (id) ON DELETE CASCADE,
    org_id      uuid        NOT NULL REFERENCES orgs (id) ON DELETE CASCADE,
    token       text        UNIQUE CHECK (token IS NULL OR char_length(token) >= 32),
    no_download boolean     NOT NULL DEFAULT false,
    no_copy     boolean     NOT NULL DEFAULT false,
    updated_by  uuid        REFERENCES principals (id) ON DELETE SET NULL,
    updated_at  timestamptz NOT NULL DEFAULT now()
);

-- +goose Down
DROP TABLE IF EXISTS doc_web;
