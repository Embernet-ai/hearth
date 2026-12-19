-- The Notebook (internal/notebook): a question answered from the company's documents and files with its sources numbered.
-- notebook_chunks keeps the vector of a passage by the hash of its text and the model, so a passage is embedded once and
-- nothing about who may read it is stored here: candidates always come from search, as the person asking.
-- notebook_answers is each person's own recent questions and answers, visible to that person alone.

-- +goose Up
CREATE TABLE notebook_chunks (
    org_id       uuid        NOT NULL REFERENCES orgs (id) ON DELETE CASCADE,
    model        text        NOT NULL,
    content_hash text        NOT NULL,
    embedding    bytea       NOT NULL,
    created_at   timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (org_id, model, content_hash)
);

CREATE TABLE notebook_answers (
    id           uuid        PRIMARY KEY DEFAULT gen_random_uuid(),
    org_id       uuid        NOT NULL REFERENCES orgs (id) ON DELETE CASCADE,
    principal_id uuid        NOT NULL REFERENCES principals (id) ON DELETE CASCADE,
    question     text        NOT NULL,
    answer       text        NOT NULL,
    sources      jsonb       NOT NULL DEFAULT '[]',
    ranked       text        NOT NULL DEFAULT 'words',
    model        text        NOT NULL DEFAULT '',
    created_at   timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX notebook_answers_person ON notebook_answers (principal_id, created_at DESC);

-- +goose Down
DROP TABLE IF EXISTS notebook_answers;
DROP TABLE IF EXISTS notebook_chunks;
