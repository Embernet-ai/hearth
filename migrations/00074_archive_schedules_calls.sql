-- Removing a maintenance schedule or a logged call archives it: the row stays with the
-- time it was removed, leaves the lists, and can be restored. A schedule's occurrences
-- stay too.

-- +goose Up

ALTER TABLE pm_schedules ADD COLUMN deleted_at timestamptz;
ALTER TABLE calls ADD COLUMN deleted_at timestamptz;

-- Forms, marketing and social items live in other apps. Archiving one pauses or
-- unpublishes it there and records what it was, so restoring puts back exactly that.
CREATE TABLE remote_archives (
    id          uuid        PRIMARY KEY DEFAULT gen_random_uuid(),
    org_id      uuid        NOT NULL REFERENCES orgs (id) ON DELETE CASCADE,
    provider    text        NOT NULL,
    kind        text        NOT NULL,
    remote_id   text        NOT NULL,
    name        text        NOT NULL DEFAULT '',
    prior       jsonb       NOT NULL DEFAULT '{}',
    archived_by uuid        NOT NULL REFERENCES principals (id) ON DELETE RESTRICT,
    archived_at timestamptz NOT NULL DEFAULT now(),
    restored_by uuid        REFERENCES principals (id) ON DELETE RESTRICT,
    restored_at timestamptz
);
-- One live archive row per item.
CREATE UNIQUE INDEX remote_archives_live_idx ON remote_archives (org_id, provider, kind, remote_id) WHERE restored_at IS NULL;

-- +goose Down

DROP TABLE IF EXISTS remote_archives;

ALTER TABLE calls DROP COLUMN deleted_at;
ALTER TABLE pm_schedules DROP COLUMN deleted_at;
