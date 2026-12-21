-- +goose Up
-- A grant made by sharing a document with somebody by name, as against one that reaches them through a department, a delegation, an
-- assignment or their own making. A person who is not an admin sees a task they are not assigned only when it was shared with them.
ALTER TABLE grants ADD COLUMN shared boolean NOT NULL DEFAULT false;

-- +goose Down
ALTER TABLE grants DROP COLUMN IF EXISTS shared;
