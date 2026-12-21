-- Quick notes, as Keep has them: a note or a checklist a person jots down, with a color, a pin, labels, a photo or a recording, and an archive that can be
-- brought back. A person's notes are theirs alone. Nothing is deleted: archiving sets archived_at.
-- +goose Up
CREATE TABLE quick_notes (
    id          uuid        PRIMARY KEY,
    org_id      uuid        NOT NULL,
    owner_id    uuid        NOT NULL,
    kind        text        NOT NULL DEFAULT 'text' CHECK (kind IN ('text', 'list')),
    title       text        NOT NULL DEFAULT '',
    body        text        NOT NULL DEFAULT '',
    color       text        NOT NULL DEFAULT '',
    pinned      boolean     NOT NULL DEFAULT false,
    labels      text[]      NOT NULL DEFAULT '{}',
    files       jsonb       NOT NULL DEFAULT '[]',
    archived_at timestamptz,
    created_at  timestamptz NOT NULL DEFAULT now(),
    updated_at  timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX quick_notes_owner_idx ON quick_notes (org_id, owner_id, archived_at, pinned DESC, updated_at DESC);

-- +goose Down
DROP TABLE IF EXISTS quick_notes;
