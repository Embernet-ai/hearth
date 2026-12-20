-- Where each page of the workspace wiki went when the wiki and the knowledge base became one thing in EmberOps, so an old /wiki link lands on the article.

-- +goose Up
CREATE TABLE kb_wiki_moves (
    page_id  uuid        PRIMARY KEY REFERENCES wiki_pages (id) ON DELETE CASCADE,
    slug     text        NOT NULL,
    route    text        NOT NULL,
    article  text        NOT NULL,
    versions integer     NOT NULL DEFAULT 0,
    moved_at timestamptz NOT NULL DEFAULT now()
);

-- +goose Down
DROP TABLE IF EXISTS kb_wiki_moves;
