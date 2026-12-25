-- Deleting version history archives it: the snapshot stays in the table, hidden from the history list, and can be brought back. Nothing is lost.

-- +goose Up
ALTER TABLE document_versions ADD COLUMN archived_at timestamptz;
CREATE INDEX document_versions_archived_idx ON document_versions (document_id) WHERE archived_at IS NOT NULL;

-- +goose Down
DROP INDEX IF EXISTS document_versions_archived_idx;
ALTER TABLE document_versions DROP COLUMN archived_at;
