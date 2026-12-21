-- Sites: a small website a team builds in Hearth from blocks (headings, text, pictures, buttons, columns, video), as Google Sites does, shown at /s/<address>
-- when it is published. A site has pages; a page holds its blocks as JSON the server checks before it keeps them. Nothing is deleted: archiving keeps the row.
-- +goose Up
CREATE TABLE sites (
    id          uuid        PRIMARY KEY,
    org_id      uuid        NOT NULL,
    owner_id    uuid        NOT NULL,
    title       text        NOT NULL,
    slug        text        NOT NULL UNIQUE CHECK (slug ~ '^[a-z0-9][a-z0-9-]{1,38}[a-z0-9]$'),
    theme       jsonb       NOT NULL DEFAULT '{}',
    published   boolean     NOT NULL DEFAULT false,
    created_at  timestamptz NOT NULL DEFAULT now(),
    updated_at  timestamptz NOT NULL DEFAULT now(),
    archived_at timestamptz
);
CREATE INDEX sites_org_idx ON sites (org_id) WHERE archived_at IS NULL;

CREATE TABLE site_pages (
    id          uuid        PRIMARY KEY,
    site_id     uuid        NOT NULL REFERENCES sites (id) ON DELETE CASCADE,
    slug        text        NOT NULL CHECK (slug ~ '^[a-z0-9][a-z0-9-]{0,38}$'),
    title       text        NOT NULL,
    blocks      jsonb       NOT NULL DEFAULT '[]',
    position    integer     NOT NULL DEFAULT 0,
    updated_at  timestamptz NOT NULL DEFAULT now(),
    archived_at timestamptz,
    UNIQUE (site_id, slug)
);

-- +goose Down
DROP TABLE IF EXISTS site_pages;
DROP TABLE IF EXISTS sites;
