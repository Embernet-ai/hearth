-- Importing a person's Google Workspace or Microsoft 365 account into Hearth: their drive as folders and documents with the
-- files attached, and their calendar's whole history. Each import is a row people can watch, and each thing it brought over is
-- written down, so a second run skips what is already here and a stopped run picks up where it stopped.

-- +goose Up

CREATE TABLE workspace_imports (
    id           uuid        PRIMARY KEY,
    org_id       uuid        NOT NULL REFERENCES orgs (id) ON DELETE CASCADE,
    principal_id uuid        NOT NULL REFERENCES principals (id) ON DELETE CASCADE,
    provider     text        NOT NULL,
    kind         text        NOT NULL,
    source       text        NOT NULL DEFAULT '',
    status       text        NOT NULL DEFAULT 'running',
    folders      integer     NOT NULL DEFAULT 0,
    files        integer     NOT NULL DEFAULT 0,
    events       integer     NOT NULL DEFAULT 0,
    skipped      integer     NOT NULL DEFAULT 0,
    failed       integer     NOT NULL DEFAULT 0,
    notes        text[]      NOT NULL DEFAULT '{}',
    started_at   timestamptz NOT NULL DEFAULT now(),
    finished_at  timestamptz,
    CONSTRAINT workspace_imports_kind CHECK (kind IN ('files', 'calendar')),
    CONSTRAINT workspace_imports_status CHECK (status IN ('running', 'done', 'failed', 'interrupted'))
);
CREATE INDEX workspace_imports_person_idx ON workspace_imports (principal_id, started_at DESC);

CREATE TABLE workspace_import_items (
    principal_id uuid        NOT NULL REFERENCES principals (id) ON DELETE CASCADE,
    provider     text        NOT NULL,
    kind         text        NOT NULL,
    source_id    text        NOT NULL,
    target_id    uuid,
    created_at   timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (principal_id, provider, kind, source_id)
);

-- +goose Down
DROP TABLE IF EXISTS workspace_import_items;
DROP TABLE IF EXISTS workspace_imports;
