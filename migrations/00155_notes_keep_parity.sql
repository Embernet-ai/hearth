-- Notes as Keep has them: a note can be moved to the trash and brought back, carries a reminder that can repeat, sits where its owner dragged it, and is shared
-- with people by name, who then read or edit it. Sharing is a grant on the note (entity_type 'quick_note'), the same grants everything else in Hearth uses.
-- Nothing is deleted: the trash keeps what is in it until its owner brings it back, and the archive and the trash are both only a mark on the row.
-- +goose Up
ALTER TABLE quick_notes
    ADD COLUMN deleted_at           timestamptz,
    ADD COLUMN reminder_at          timestamptz,
    ADD COLUMN reminder_notified_at timestamptz,
    ADD COLUMN repeat               text             NOT NULL DEFAULT '' CHECK (repeat IN ('', 'daily', 'weekly', 'monthly')),
    ADD COLUMN position             double precision;
CREATE INDEX quick_notes_reminder_idx ON quick_notes (reminder_at) WHERE reminder_at IS NOT NULL AND reminder_notified_at IS NULL AND deleted_at IS NULL AND archived_at IS NULL;

-- A note's reminder coming due, and somebody sharing a note, are notifications of a reason of their own.
ALTER TABLE notifications DROP CONSTRAINT IF EXISTS notifications_reason_check;
ALTER TABLE notifications ADD CONSTRAINT notifications_reason_check
    CHECK (reason IN ('assigned', 'mentioned', 'commented', 'changed', 'due_soon', 'messaged', 'invited', 'cancelled', 'answered', 'training', 'note'));

-- +goose Down
DELETE FROM notifications WHERE reason = 'note';
ALTER TABLE notifications DROP CONSTRAINT IF EXISTS notifications_reason_check;
ALTER TABLE notifications ADD CONSTRAINT notifications_reason_check
    CHECK (reason IN ('assigned', 'mentioned', 'commented', 'changed', 'due_soon', 'messaged', 'invited', 'cancelled', 'answered', 'training'));
DROP INDEX IF EXISTS quick_notes_reminder_idx;
ALTER TABLE quick_notes DROP COLUMN IF EXISTS position, DROP COLUMN IF EXISTS repeat, DROP COLUMN IF EXISTS reminder_notified_at, DROP COLUMN IF EXISTS reminder_at, DROP COLUMN IF EXISTS deleted_at;
DELETE FROM grants WHERE entity_type = 'quick_note';
