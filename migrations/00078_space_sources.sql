-- The folders and lists the ClickUp import made are remembered by the source's own path (Sales/CRM, Sales/CRM/Leads), so a person can
-- rename one in Hearth without the next import making a second copy under the old name. New imports record this themselves; this gives the
-- spaces made before that the same record. A path is the area it hangs under, the folder, and the list, exactly as the import builds it,
-- and a row already there is left alone.

-- +goose Up

INSERT INTO external_refs (org_id, source, external_id, entity_type, entity_id)
SELECT DISTINCT ON (f.org_id, a.name || '/' || f.name) f.org_id, 'clickup-space', a.name || '/' || f.name, 'space', f.id
  FROM spaces f
  JOIN spaces a ON a.id = f.parent_id AND a.parent_id IS NULL AND a.kind = 'area'
 WHERE f.kind = 'folder' AND f.deleted_at IS NULL AND a.deleted_at IS NULL
 ORDER BY f.org_id, a.name || '/' || f.name, f.created_at
ON CONFLICT (org_id, source, external_id) DO NOTHING;

-- A list in a folder: area/folder/list.
INSERT INTO external_refs (org_id, source, external_id, entity_type, entity_id)
SELECT DISTINCT ON (l.org_id, a.name || '/' || f.name || '/' || l.name) l.org_id, 'clickup-space', a.name || '/' || f.name || '/' || l.name, 'space', l.id
  FROM spaces l
  JOIN spaces f ON f.id = l.parent_id AND f.kind = 'folder'
  JOIN spaces a ON a.id = f.parent_id AND a.parent_id IS NULL AND a.kind = 'area'
 WHERE l.kind = 'project' AND l.deleted_at IS NULL AND f.deleted_at IS NULL AND a.deleted_at IS NULL
 ORDER BY l.org_id, a.name || '/' || f.name || '/' || l.name, l.created_at
ON CONFLICT (org_id, source, external_id) DO NOTHING;

-- A list straight under the area, with no folder: area//list.
INSERT INTO external_refs (org_id, source, external_id, entity_type, entity_id)
SELECT DISTINCT ON (l.org_id, a.name || '//' || l.name) l.org_id, 'clickup-space', a.name || '//' || l.name, 'space', l.id
  FROM spaces l
  JOIN spaces a ON a.id = l.parent_id AND a.parent_id IS NULL AND a.kind = 'area'
 WHERE l.kind = 'project' AND l.deleted_at IS NULL AND a.deleted_at IS NULL
 ORDER BY l.org_id, a.name || '//' || l.name, l.created_at
ON CONFLICT (org_id, source, external_id) DO NOTHING;

-- +goose Down

DELETE FROM external_refs WHERE source = 'clickup-space';
