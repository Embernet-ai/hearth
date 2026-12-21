-- +goose Up
-- A grant made by sharing a document with somebody by name, as against one that reaches them through a department, a delegation, an
-- assignment or their own making. A person who is not an admin sees a task they are not assigned only when it was shared with them.
ALTER TABLE grants ADD COLUMN shared boolean NOT NULL DEFAULT false;

-- Nothing is lost: every person grant that already sits on a task counts as shared. Older rows cannot be told apart from the ones a
-- department copied onto its tasks, so this errs on the side of keeping the visibility people have today. Only new grants are told apart.
UPDATE grants SET shared = true
 WHERE entity_type = 'document' AND subject_key LIKE 'principal:%'
   AND entity_id IN (SELECT id FROM documents WHERE kind = 'task');

-- +goose Down
ALTER TABLE grants DROP COLUMN IF EXISTS shared;
