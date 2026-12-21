-- Sites as an intranet, the way SharePoint has team sites and communication sites: a site is team or communication, may belong to a department
-- or project (its access then follows the space), keeps news posts, a navigation, a footer and a logo, can be a hub that other sites join,
-- and its pages keep versions, a draft awaiting approval, comments and likes. Who may read or change a site is a grant on the site
-- (entity_type 'site'), made through the same grants every other thing in Hearth uses; nothing here is a second permission system.
-- Nothing is deleted: archiving keeps the row. Sites made before this one stay communication sites, published as they were, and keep
-- being readable by everybody in the company, as they always were.
-- +goose Up
ALTER TABLE sites
    ADD COLUMN kind             text    NOT NULL DEFAULT 'communication' CHECK (kind IN ('team', 'communication')),
    ADD COLUMN description      text    NOT NULL DEFAULT '',
    ADD COLUMN space_id         uuid    REFERENCES spaces (id),
    ADD COLUMN hub              boolean NOT NULL DEFAULT false,
    ADD COLUMN hub_id           uuid    REFERENCES sites (id),
    ADD COLUMN nav              jsonb   NOT NULL DEFAULT '[]',
    ADD COLUMN footer           text    NOT NULL DEFAULT '',
    ADD COLUMN logo_file        text    NOT NULL DEFAULT '',
    ADD COLUMN require_approval boolean NOT NULL DEFAULT false;
CREATE UNIQUE INDEX sites_space_idx ON sites (space_id) WHERE space_id IS NOT NULL AND archived_at IS NULL;
CREATE INDEX sites_hub_idx ON sites (hub_id) WHERE hub_id IS NOT NULL;

ALTER TABLE site_pages
    ADD COLUMN kind         text        NOT NULL DEFAULT 'page' CHECK (kind IN ('page', 'news')),
    ADD COLUMN status       text        NOT NULL DEFAULT 'published' CHECK (status IN ('draft', 'pending', 'published')),
    ADD COLUMN draft        jsonb,
    ADD COLUMN summary      text        NOT NULL DEFAULT '',
    ADD COLUMN thumb_file   text        NOT NULL DEFAULT '',
    ADD COLUMN promoted     boolean     NOT NULL DEFAULT false,
    ADD COLUMN author_id    uuid,
    ADD COLUMN published_at timestamptz,
    ADD COLUMN view_count   integer     NOT NULL DEFAULT 0;
UPDATE site_pages SET published_at = updated_at WHERE published_at IS NULL;
CREATE INDEX site_pages_news_idx ON site_pages (published_at DESC) WHERE kind = 'news' AND archived_at IS NULL AND status = 'published';

-- Every earlier edit of a page, so a page can be read back and restored as a new latest version.
CREATE TABLE site_page_versions (
    id         uuid        PRIMARY KEY,
    page_id    uuid        NOT NULL REFERENCES site_pages (id) ON DELETE CASCADE,
    version    integer     NOT NULL,
    title      text        NOT NULL,
    blocks     jsonb       NOT NULL,
    author_id  uuid,
    note       text        NOT NULL DEFAULT '',
    created_at timestamptz NOT NULL DEFAULT now(),
    UNIQUE (page_id, version)
);

CREATE TABLE site_page_comments (
    id         uuid        PRIMARY KEY,
    page_id    uuid        NOT NULL REFERENCES site_pages (id) ON DELETE CASCADE,
    author_id  uuid        NOT NULL,
    body       text        NOT NULL CHECK (length(body) BETWEEN 1 AND 4000),
    created_at timestamptz NOT NULL DEFAULT now(),
    deleted_at timestamptz
);
CREATE INDEX site_page_comments_page_idx ON site_page_comments (page_id, created_at);

CREATE TABLE site_page_likes (
    page_id      uuid        NOT NULL REFERENCES site_pages (id) ON DELETE CASCADE,
    principal_id uuid        NOT NULL,
    created_at   timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (page_id, principal_id)
);

-- A person follows a site to see it under Following; visits make the sites they use most come first.
CREATE TABLE site_follows (
    site_id      uuid        NOT NULL REFERENCES sites (id) ON DELETE CASCADE,
    principal_id uuid        NOT NULL,
    followed_at  timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (site_id, principal_id)
);
CREATE TABLE site_visits (
    site_id      uuid        NOT NULL REFERENCES sites (id) ON DELETE CASCADE,
    principal_id uuid        NOT NULL,
    visits       integer     NOT NULL DEFAULT 0,
    last_at      timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (site_id, principal_id)
);

-- A page a person saved as a template, for the next page or news post to start from.
CREATE TABLE site_templates (
    id         uuid        PRIMARY KEY,
    org_id     uuid        NOT NULL,
    owner_id   uuid        NOT NULL,
    name       text        NOT NULL,
    kind       text        NOT NULL DEFAULT 'page' CHECK (kind IN ('page', 'news')),
    blocks     jsonb       NOT NULL DEFAULT '[]',
    created_at timestamptz NOT NULL DEFAULT now(),
    archived_at timestamptz
);
CREATE INDEX site_templates_org_idx ON site_templates (org_id) WHERE archived_at IS NULL;

-- Sites that exist keep the reach they had: the maker is its owner and everybody in the company reads it.
INSERT INTO grants (id, org_id, entity_type, entity_id, subject_key, level, granted_by)
SELECT gen_random_uuid(), s.org_id, 'site', s.id, 'principal:' || s.owner_id::text, 'admin', s.owner_id FROM sites s
ON CONFLICT (entity_type, entity_id, subject_key) DO NOTHING;
INSERT INTO grants (id, org_id, entity_type, entity_id, subject_key, level, granted_by)
SELECT gen_random_uuid(), s.org_id, 'site', s.id, 'org:' || s.org_id::text, 'view', s.owner_id FROM sites s
ON CONFLICT (entity_type, entity_id, subject_key) DO NOTHING;

-- +goose Down
DROP TABLE IF EXISTS site_templates;
DROP TABLE IF EXISTS site_visits;
DROP TABLE IF EXISTS site_follows;
DROP TABLE IF EXISTS site_page_likes;
DROP TABLE IF EXISTS site_page_comments;
DROP TABLE IF EXISTS site_page_versions;
ALTER TABLE site_pages DROP COLUMN IF EXISTS view_count, DROP COLUMN IF EXISTS published_at, DROP COLUMN IF EXISTS author_id, DROP COLUMN IF EXISTS promoted,
    DROP COLUMN IF EXISTS thumb_file, DROP COLUMN IF EXISTS summary, DROP COLUMN IF EXISTS draft, DROP COLUMN IF EXISTS status, DROP COLUMN IF EXISTS kind;
ALTER TABLE sites DROP COLUMN IF EXISTS require_approval, DROP COLUMN IF EXISTS logo_file, DROP COLUMN IF EXISTS footer, DROP COLUMN IF EXISTS nav,
    DROP COLUMN IF EXISTS hub_id, DROP COLUMN IF EXISTS hub, DROP COLUMN IF EXISTS space_id, DROP COLUMN IF EXISTS description, DROP COLUMN IF EXISTS kind;
DELETE FROM grants WHERE entity_type = 'site';
