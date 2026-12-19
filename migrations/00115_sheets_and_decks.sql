-- Sheets and slides are documents (internal/sheets, and the deck kind internal/slides), so they take their folder access, history,
-- archive and search from the documents they are. This lets the table hold them.

-- +goose Up
ALTER TABLE documents DROP CONSTRAINT documents_kind_check;
ALTER TABLE documents ADD CONSTRAINT documents_kind_check
    CHECK (kind IN ('doc', 'task', 'wiki', 'work_order', 'asset', 'template',
                    'note', 'purchase_order', 'daily_report', 'sheet', 'deck'));

-- +goose Down
DELETE FROM documents WHERE kind IN ('sheet', 'deck');
ALTER TABLE documents DROP CONSTRAINT documents_kind_check;
ALTER TABLE documents ADD CONSTRAINT documents_kind_check
    CHECK (kind IN ('doc', 'task', 'wiki', 'work_order', 'asset', 'template',
                    'note', 'purchase_order', 'daily_report'));
