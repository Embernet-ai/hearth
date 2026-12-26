-- Editing an uploaded Word, Excel or PowerPoint file in place.
--
-- A file opened in Documents, Sheets or Slides is edited as a working copy in Hearth's own store (saved on every change, with version history), and
-- written back to the uploaded file a minute after an edit and again after every change that follows. The link says which working copy belongs to which
-- file and whether the file is behind it. The file keeps every earlier content in file_versions, so a write-back never loses what was there.

-- +goose Up
CREATE TABLE file_versions (
    id          uuid        PRIMARY KEY DEFAULT gen_random_uuid(),
    file_id     uuid        NOT NULL REFERENCES files (id) ON DELETE CASCADE,
    org_id      uuid        NOT NULL REFERENCES orgs (id) ON DELETE RESTRICT,
    storage_key text        NOT NULL,
    size_bytes  bigint      NOT NULL,
    sha256      bytea       NOT NULL,
    saved_by    uuid        REFERENCES principals (id) ON DELETE SET NULL,
    -- when this content was the file's content
    saved_at    timestamptz NOT NULL
);
CREATE INDEX file_versions_file ON file_versions (file_id, saved_at DESC);

CREATE TABLE office_links (
    file_id     uuid        PRIMARY KEY REFERENCES files (id) ON DELETE CASCADE,
    org_id      uuid        NOT NULL REFERENCES orgs (id) ON DELETE RESTRICT,
    doc_id      uuid        NOT NULL UNIQUE REFERENCES documents (id) ON DELETE CASCADE,
    -- dirty: the working copy has changes the file does not hold yet. seq counts edits, so a write-back that finishes after a newer edit leaves it dirty.
    dirty       boolean     NOT NULL DEFAULT false,
    seq         bigint      NOT NULL DEFAULT 0,
    dirty_since timestamptz,
    claimed_at  timestamptz,
    actor_id    uuid        REFERENCES principals (id) ON DELETE SET NULL,
    written_at  timestamptz,
    created_by  uuid        NOT NULL REFERENCES principals (id) ON DELETE RESTRICT,
    created_at  timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX office_links_dirty ON office_links (dirty_since) WHERE dirty;

-- +goose Down
DROP TABLE office_links;
DROP TABLE file_versions;
