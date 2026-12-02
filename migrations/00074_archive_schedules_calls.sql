-- Removing a maintenance schedule or a logged call archives it: the row stays with the
-- time it was removed, leaves the lists, and can be restored. A schedule's occurrences
-- stay too.

-- +goose Up

ALTER TABLE pm_schedules ADD COLUMN deleted_at timestamptz;
ALTER TABLE calls ADD COLUMN deleted_at timestamptz;

-- +goose Down

ALTER TABLE calls DROP COLUMN deleted_at;
ALTER TABLE pm_schedules DROP COLUMN deleted_at;
