-- A deck with a few pictures could not be saved: its body is JSON with every picture inlined as base64, and the generated search column made one
-- word of each, which passed Postgres's 1 MB limit for a tsvector ("string is too long for tsvector") and failed the write, so slides that held
-- pictures were refused after the deck grew past about 800 KB. Search now reads the body without inlined pictures and no more than the first
-- 600,000 characters of it. Titles and ordinary text are indexed exactly as before.

-- +goose Up
DROP INDEX documents_search_idx;
ALTER TABLE documents DROP COLUMN search_tsv;
ALTER TABLE documents ADD COLUMN search_tsv tsvector
    GENERATED ALWAYS AS (
        setweight(to_tsvector('english', coalesce(title, '')), 'A') ||
        setweight(to_tsvector('english', left(regexp_replace(coalesce(body, ''), 'data:[a-z]+/[a-z0-9.+-]+;base64,[A-Za-z0-9+/=]*', '', 'g'), 600000)), 'B')
    ) STORED;
CREATE INDEX documents_search_idx ON documents USING gin (search_tsv);

-- +goose Down
DROP INDEX documents_search_idx;
ALTER TABLE documents DROP COLUMN search_tsv;
ALTER TABLE documents ADD COLUMN search_tsv tsvector
    GENERATED ALWAYS AS (
        setweight(to_tsvector('english', coalesce(title, '')), 'A') ||
        setweight(to_tsvector('english', coalesce(body, '')), 'B')
    ) STORED;
CREATE INDEX documents_search_idx ON documents USING gin (search_tsv);
