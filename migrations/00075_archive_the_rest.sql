-- Removing a space, a team, a webhook, a rule, a saved view, a favorite, a custom field, a canvas box
-- or line, a downtime entry or a checklist line archives it: the row stays with the time it was
-- removed, leaves the lists, and can be restored whole. Unique names and one-open-downtime rules
-- count only the rows that are not archived, so a name can be used again while the old one sits in
-- the archive, and restoring into a clash is refused with a clear message.

-- +goose Up

ALTER TABLE webhooks         ADD COLUMN deleted_at timestamptz;
ALTER TABLE teams            ADD COLUMN deleted_at timestamptz;
ALTER TABLE rules            ADD COLUMN deleted_at timestamptz;
ALTER TABLE saved_views      ADD COLUMN deleted_at timestamptz;
ALTER TABLE crm_saved_views  ADD COLUMN deleted_at timestamptz;
ALTER TABLE crm_favorites    ADD COLUMN deleted_at timestamptz;
ALTER TABLE property_defs    ADD COLUMN deleted_at timestamptz;
ALTER TABLE canvas_nodes     ADD COLUMN deleted_at timestamptz;
ALTER TABLE canvas_edges     ADD COLUMN deleted_at timestamptz;
ALTER TABLE asset_downtime   ADD COLUMN deleted_at timestamptz;
ALTER TABLE checklist_items  ADD COLUMN deleted_at timestamptz;
ALTER TABLE spaces           ADD COLUMN deleted_at timestamptz;

DROP INDEX teams_org_name_idx;
CREATE UNIQUE INDEX teams_org_name_idx ON teams (org_id, lower(name)) WHERE deleted_at IS NULL;
DROP INDEX teams_external_idx;
CREATE UNIQUE INDEX teams_external_idx ON teams (org_id, external_id)
    WHERE external_id IS NOT NULL AND deleted_at IS NULL;

DROP INDEX spaces_unique_child;
CREATE UNIQUE INDEX spaces_unique_child
    ON spaces (org_id, parent_id, lower(btrim(name)))
    WHERE parent_id IS NOT NULL AND deleted_at IS NULL;
DROP INDEX spaces_unique_root;
CREATE UNIQUE INDEX spaces_unique_root
    ON spaces (org_id, lower(btrim(name)))
    WHERE parent_id IS NULL AND deleted_at IS NULL;

DROP INDEX saved_views_owner_name_key;
CREATE UNIQUE INDEX saved_views_owner_name_key ON saved_views (org_id, owner_id, name) WHERE deleted_at IS NULL;
DROP INDEX crm_saved_views_owner_name_key;
CREATE UNIQUE INDEX crm_saved_views_owner_name_key ON crm_saved_views (org_id, owner_id, list, name) WHERE deleted_at IS NULL;

DROP INDEX canvas_nodes_once;
CREATE UNIQUE INDEX canvas_nodes_once ON canvas_nodes (canvas_id, entity_type, entity_id)
    WHERE entity_id IS NOT NULL AND deleted_at IS NULL;
DROP INDEX canvas_edges_once;
CREATE UNIQUE INDEX canvas_edges_once ON canvas_edges (from_node, to_node) WHERE deleted_at IS NULL;

DROP INDEX asset_downtime_one_open;
CREATE UNIQUE INDEX asset_downtime_one_open ON asset_downtime (asset_id)
    WHERE ended_at IS NULL AND deleted_at IS NULL;

-- +goose Down

DROP INDEX asset_downtime_one_open;
CREATE UNIQUE INDEX asset_downtime_one_open ON asset_downtime (asset_id) WHERE ended_at IS NULL;
DROP INDEX canvas_edges_once;
CREATE UNIQUE INDEX canvas_edges_once ON canvas_edges (from_node, to_node);
DROP INDEX canvas_nodes_once;
CREATE UNIQUE INDEX canvas_nodes_once ON canvas_nodes (canvas_id, entity_type, entity_id) WHERE entity_id IS NOT NULL;
DROP INDEX crm_saved_views_owner_name_key;
CREATE UNIQUE INDEX crm_saved_views_owner_name_key ON crm_saved_views (org_id, owner_id, list, name);
DROP INDEX saved_views_owner_name_key;
CREATE UNIQUE INDEX saved_views_owner_name_key ON saved_views (org_id, owner_id, name);
DROP INDEX spaces_unique_root;
CREATE UNIQUE INDEX spaces_unique_root ON spaces (org_id, lower(btrim(name))) WHERE parent_id IS NULL;
DROP INDEX spaces_unique_child;
CREATE UNIQUE INDEX spaces_unique_child ON spaces (org_id, parent_id, lower(btrim(name))) WHERE parent_id IS NOT NULL;
DROP INDEX teams_external_idx;
CREATE UNIQUE INDEX teams_external_idx ON teams (org_id, external_id) WHERE external_id IS NOT NULL;
DROP INDEX teams_org_name_idx;
CREATE UNIQUE INDEX teams_org_name_idx ON teams (org_id, lower(name));

ALTER TABLE spaces           DROP COLUMN deleted_at;
ALTER TABLE checklist_items  DROP COLUMN deleted_at;
ALTER TABLE asset_downtime   DROP COLUMN deleted_at;
ALTER TABLE canvas_edges     DROP COLUMN deleted_at;
ALTER TABLE canvas_nodes     DROP COLUMN deleted_at;
ALTER TABLE property_defs    DROP COLUMN deleted_at;
ALTER TABLE crm_favorites    DROP COLUMN deleted_at;
ALTER TABLE crm_saved_views  DROP COLUMN deleted_at;
ALTER TABLE saved_views      DROP COLUMN deleted_at;
ALTER TABLE rules            DROP COLUMN deleted_at;
ALTER TABLE teams            DROP COLUMN deleted_at;
ALTER TABLE webhooks         DROP COLUMN deleted_at;
