-- Tags on contacts: free labels like embernet-work-waitlist, set by a person, the API, an agent tool or a flow. A tag is a
-- word or two, unique per contact ignoring case, and a list can be filtered by one. This is the same shape company_tags has.

-- +goose Up

CREATE TABLE contact_tags (
    contact_id uuid NOT NULL REFERENCES contacts (id) ON DELETE CASCADE,
    tag        text NOT NULL,
    CONSTRAINT contact_tags_not_blank CHECK (btrim(tag) <> ''),
    CONSTRAINT contact_tags_short CHECK (length(tag) <= 48)
);
CREATE UNIQUE INDEX contact_tags_unique_idx ON contact_tags (contact_id, lower(tag));
CREATE INDEX contact_tags_tag_idx ON contact_tags (lower(tag));

-- +goose Down

DROP TABLE contact_tags;
