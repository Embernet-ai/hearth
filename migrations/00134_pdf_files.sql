-- A PDF in Files is a document too (kind 'pdf') holding the file as its one attachment, so it takes its folder access, archive and
-- search from the documents it is, and the viewer reads the bytes through the same permission-checked attachment route.

-- +goose Up
ALTER TABLE documents DROP CONSTRAINT documents_kind_check;
ALTER TABLE documents ADD CONSTRAINT documents_kind_check
    CHECK (kind IN ('doc', 'task', 'wiki', 'work_order', 'asset', 'template',
                    'note', 'purchase_order', 'daily_report', 'sheet', 'deck', 'pdf'));

-- +goose Down
DELETE FROM documents WHERE kind = 'pdf';
ALTER TABLE documents DROP CONSTRAINT documents_kind_check;
ALTER TABLE documents ADD CONSTRAINT documents_kind_check
    CHECK (kind IN ('doc', 'task', 'wiki', 'work_order', 'asset', 'template',
                    'note', 'purchase_order', 'daily_report', 'sheet', 'deck'));
