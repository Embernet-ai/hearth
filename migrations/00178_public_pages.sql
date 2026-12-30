-- The public sites' pages for the public unified search (bead 2f1821): one row per canonical, indexable page of embernet.ai, its docs,
-- fireballindustries.com, the blog, hotloop.io, its docs, stablewerx.com and the store. Public text only, nothing per person, so there is
-- no org column. title_tok, head_tok and body_tok hold the words already split by the Go tokenizer (CJK as bigrams), and the search
-- vector is built from them with the 'simple' config so every language indexes the same way.

-- +goose Up
CREATE TABLE IF NOT EXISTS public_pages (
    url          text PRIMARY KEY,
    site         text        NOT NULL,
    lang         text        NOT NULL DEFAULT 'en',
    title        text        NOT NULL,
    description  text        NOT NULL DEFAULT '',
    body         text        NOT NULL DEFAULT '',
    title_tok    text        NOT NULL DEFAULT '',
    head_tok     text        NOT NULL DEFAULT '',
    body_tok     text        NOT NULL DEFAULT '',
    lastmod      timestamptz,
    content_hash text        NOT NULL DEFAULT '',
    fetched_at   timestamptz NOT NULL DEFAULT now(),
    tsv          tsvector GENERATED ALWAYS AS (
        setweight(to_tsvector('simple', title_tok), 'A') ||
        setweight(to_tsvector('simple', head_tok), 'B') ||
        setweight(to_tsvector('simple', body_tok), 'C')
    ) STORED
);
CREATE INDEX IF NOT EXISTS public_pages_tsv ON public_pages USING gin (tsv);
CREATE INDEX IF NOT EXISTS public_pages_site ON public_pages (site, lang);

-- +goose Down
DROP TABLE IF EXISTS public_pages;
