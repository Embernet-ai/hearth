-- A time trigger can run a function of an add-on a person installed, in a file they chose, as that person. It belongs to the file, not to a script project, so a file with no
-- script of its own can still carry an add-on's schedule.

-- +goose Up
ALTER TABLE script_triggers ADD COLUMN document_id uuid REFERENCES documents(id) ON DELETE CASCADE;
ALTER TABLE script_triggers ADD COLUMN addon_id uuid REFERENCES addons(id) ON DELETE CASCADE;
UPDATE script_triggers t SET document_id = p.document_id FROM script_projects p WHERE p.id = t.project_id;
ALTER TABLE script_triggers ALTER COLUMN document_id SET NOT NULL;
ALTER TABLE script_triggers ALTER COLUMN project_id DROP NOT NULL;
ALTER TABLE script_triggers ADD CONSTRAINT script_triggers_owner CHECK ((project_id IS NOT NULL) <> (addon_id IS NOT NULL) AND (addon_id IS NULL OR event = 'time'));
CREATE INDEX script_triggers_document_idx ON script_triggers (document_id);

-- +goose Down
DELETE FROM script_triggers WHERE project_id IS NULL;
DROP INDEX script_triggers_document_idx;
ALTER TABLE script_triggers DROP CONSTRAINT script_triggers_owner;
ALTER TABLE script_triggers ALTER COLUMN project_id SET NOT NULL;
ALTER TABLE script_triggers DROP COLUMN addon_id;
ALTER TABLE script_triggers DROP COLUMN document_id;
