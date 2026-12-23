-- +goose Up
-- The task toggle. A person who may look wider than their own tasks flips between Mine and a wider view, and the choice is theirs to
-- keep: principals.task_scope is '' for Mine (everybody's start), 'all' for Everyone (the executive team and super admins) and 'team'
-- for My departments or My department. SubjectsFor honours it only while the person is still entitled to it.
ALTER TABLE principals ADD COLUMN task_scope text NOT NULL DEFAULT '' CHECK (task_scope IN ('', 'all', 'team'));

-- The eyeball. A manager turns it on for a task so every member of its department, and of the departments under it, sees it in their
-- My department view. Off is how every task starts.
ALTER TABLE task_fields ADD COLUMN team_visible boolean NOT NULL DEFAULT false;

-- +goose Down
ALTER TABLE task_fields DROP COLUMN team_visible;
ALTER TABLE principals DROP COLUMN task_scope;
