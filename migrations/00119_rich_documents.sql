-- Rich documents. A document body may now be a ProseMirror document written as JSON (body_format 'rich'), the format tables,
-- pictures, fonts, pages, footnotes and comments on a selection need. Markdown and plain documents are untouched: a Markdown
-- document converts to rich the first time it is opened for editing, and the Markdown it had stays in document_versions.
-- A saved version can carry a name, so a person can find "Sent to the customer" in the history.

-- +goose Up
ALTER TABLE documents DROP CONSTRAINT documents_body_format_check;
ALTER TABLE documents ADD CONSTRAINT documents_body_format_check CHECK (body_format IN ('markdown', 'plain', 'rich'));
ALTER TABLE document_versions ADD COLUMN name text NOT NULL DEFAULT '';
ALTER TABLE document_versions ADD COLUMN body_format text NOT NULL DEFAULT 'markdown';

-- A version always takes the format its document has, whoever writes it, so no writer has to remember to say.
-- +goose StatementBegin
CREATE FUNCTION document_versions_format() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
    SELECT body_format INTO NEW.body_format FROM documents WHERE id = NEW.document_id;
    RETURN NEW;
END $$;
-- +goose StatementEnd
CREATE TRIGGER document_versions_format BEFORE INSERT ON document_versions
    FOR EACH ROW EXECUTE FUNCTION document_versions_format();

-- +goose Down
DROP TRIGGER IF EXISTS document_versions_format ON document_versions;
DROP FUNCTION IF EXISTS document_versions_format();
ALTER TABLE document_versions DROP COLUMN IF EXISTS body_format;
ALTER TABLE document_versions DROP COLUMN IF EXISTS name;
ALTER TABLE documents DROP CONSTRAINT documents_body_format_check;
ALTER TABLE documents ADD CONSTRAINT documents_body_format_check CHECK (body_format IN ('markdown', 'plain'));
