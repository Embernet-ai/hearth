-- What ClickUp has on a task that Hearth tasks did not: tags, a planned start date, a task type (a milestone is a type), and a task shown in
-- more than one list. The time estimate was already a column (estimate_minutes) and is now set and shown. Nothing is deleted: a tag that
-- is retired keeps its row and its links, and a task leaves a list by dropping the link, not by losing the task.

-- +goose Up
ALTER TABLE task_fields
    ADD COLUMN start_on  date,
    ADD COLUMN task_type text NOT NULL DEFAULT 'task';

CREATE TABLE task_tags (
    id          uuid        PRIMARY KEY DEFAULT gen_random_uuid(),
    org_id      uuid        NOT NULL REFERENCES orgs (id) ON DELETE CASCADE,
    name        text        NOT NULL,
    color       text        NOT NULL DEFAULT '',
    archived_at timestamptz,
    created_at  timestamptz NOT NULL DEFAULT now()
);
CREATE UNIQUE INDEX task_tags_name_idx ON task_tags (org_id, lower(name)) WHERE archived_at IS NULL;

CREATE TABLE task_tag_links (
    document_id uuid NOT NULL REFERENCES documents (id) ON DELETE CASCADE,
    tag_id      uuid NOT NULL REFERENCES task_tags (id) ON DELETE CASCADE,
    PRIMARY KEY (document_id, tag_id)
);
CREATE INDEX task_tag_links_tag_idx ON task_tag_links (tag_id);

-- A task's own list is documents.space_id. These are the others it also shows in.
CREATE TABLE task_extra_spaces (
    document_id uuid NOT NULL REFERENCES documents (id) ON DELETE CASCADE,
    space_id    uuid NOT NULL REFERENCES spaces (id) ON DELETE CASCADE,
    PRIMARY KEY (document_id, space_id)
);
CREATE INDEX task_extra_spaces_space_idx ON task_extra_spaces (space_id);

-- +goose Down
DROP TABLE task_extra_spaces;
DROP TABLE task_tag_links;
DROP TABLE task_tags;
ALTER TABLE task_fields DROP COLUMN task_type, DROP COLUMN start_on;
