-- What a sheet's conditional notification rules did, kept for 30 days so the sheet's editors can read the trigger history: which rule,
-- when, whether the mail went to everyone it should, and to whom.

-- +goose Up
CREATE TABLE sheet_notify_runs (
    id          bigserial PRIMARY KEY,
    org_id      uuid        NOT NULL,
    document_id uuid        NOT NULL,
    rule_id     text        NOT NULL,
    rule_name   text        NOT NULL,
    status      text        NOT NULL CHECK (status IN ('successful', 'failed', 'partial')),
    detail      text        NOT NULL DEFAULT '',
    recipients  text[]      NOT NULL DEFAULT '{}',
    cells       text        NOT NULL DEFAULT '',
    at          timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX sheet_notify_runs_doc_idx ON sheet_notify_runs (document_id, at DESC);

-- +goose Down
DROP TABLE sheet_notify_runs;
