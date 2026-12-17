-- Importing a person's mail: the messages of a Google Workspace or Microsoft 365 mailbox are filed into their mailbox on the
-- company mail server, so the import counts them and the kind list takes mail.

-- +goose Up
ALTER TABLE workspace_imports DROP CONSTRAINT workspace_imports_kind;
ALTER TABLE workspace_imports ADD CONSTRAINT workspace_imports_kind CHECK (kind IN ('files', 'calendar', 'mail'));
ALTER TABLE workspace_imports ADD COLUMN messages integer NOT NULL DEFAULT 0;

-- +goose Down
ALTER TABLE workspace_imports DROP COLUMN messages;
ALTER TABLE workspace_imports DROP CONSTRAINT workspace_imports_kind;
ALTER TABLE workspace_imports ADD CONSTRAINT workspace_imports_kind CHECK (kind IN ('files', 'calendar'));
