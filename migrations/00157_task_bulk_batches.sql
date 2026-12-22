-- A bulk change to many tasks is one batch, so one undo can put every task in it back. snapshot holds what each task was before, per field
-- the change touched; undone_at says the batch was undone. Nothing is deleted: archiving a task in a batch is the same soft archive as
-- everywhere else and undo restores it.

-- +goose Up
CREATE TABLE task_bulk_batches (
    id         uuid        PRIMARY KEY DEFAULT gen_random_uuid(),
    org_id     uuid        NOT NULL,
    actor_id   uuid        NOT NULL,
    summary    text        NOT NULL DEFAULT '',
    snapshot   jsonb       NOT NULL,
    created_at timestamptz NOT NULL DEFAULT now(),
    undone_at  timestamptz
);
CREATE INDEX task_bulk_batches_actor_idx ON task_bulk_batches (org_id, actor_id, created_at DESC);

-- +goose Down
DROP TABLE task_bulk_batches;
