-- +goose Up
-- Where the CRM sync stopped, so the next run takes up there instead of going over the same companies again (internal/crmsync/place.go). One row per
-- organisation and key; the sync keeps a single key, "place", holding the step and the id of the first company of it that was not done.
CREATE TABLE crm_sync_state (
    org_id     uuid        NOT NULL REFERENCES orgs (id) ON DELETE CASCADE,
    key        text        NOT NULL,
    value      text        NOT NULL,
    updated_at timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (org_id, key)
);

-- +goose Down
DROP TABLE IF EXISTS crm_sync_state;
