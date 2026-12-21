-- +goose Up
-- The Daily reports workspace goes (Patrick 2026-12-21): a daily report files into its person's own department, the way everything
-- else does. Patrick, Danny and Lucas file into Engineering / Red Team; an engineer keeps filing where the work is.
--
-- principals.report_space_id is a person's chosen home for their reports. hearth_report_home(person) is the one rule for where a
-- report goes when none is picked: the chosen home, else the department or project they file into most (a project space is a
-- tracker, never a home), else the first department they belong to, top level before a sub-section. The web form, hearthctl and the
-- move below all read it, so they cannot disagree.
ALTER TABLE principals ADD COLUMN report_space_id uuid;
-- No foreign key on purpose: principals and spaces already point at each other, and a loop here would stop the backup ordering its tables. A home that
-- is archived or gone is skipped by hearth_report_home.

-- +goose StatementBegin
CREATE FUNCTION hearth_report_home(who uuid) RETURNS uuid AS $$
    SELECT c.id FROM (
        SELECT s.id, 0 AS rank, 0::bigint AS n, extract(epoch FROM s.created_at) AS filed_at, 0 AS sub
          FROM principals p JOIN spaces s ON s.id = p.report_space_id
         WHERE p.id = who AND s.deleted_at IS NULL
      UNION ALL
        SELECT s.id, 1, count(*), extract(epoch FROM max(d.created_at)), 0
          FROM documents d JOIN spaces s ON s.id = d.space_id
         WHERE d.created_by = who AND d.kind = 'daily_report' AND d.deleted_at IS NULL
           AND s.deleted_at IS NULL AND NOT s.open_to_all AND s.kind <> 'project'
         GROUP BY s.id
      UNION ALL
        SELECT s.id, 2, 0, -extract(epoch FROM pd.created_at), CASE WHEN s.parent_id IS NULL THEN 0 ELSE 1 END
          FROM principal_departments pd JOIN spaces s ON s.id = pd.space_id
         WHERE pd.principal_id = who AND s.deleted_at IS NULL AND NOT s.open_to_all AND s.kind <> 'project'
    ) c
    ORDER BY c.rank, c.sub, c.n DESC, c.filed_at DESC
    LIMIT 1
$$ LANGUAGE sql STABLE;
-- +goose StatementEnd

-- Patrick, Danny and Lucas: Engineering / Red Team.
UPDATE principals p SET report_space_id = rt.id
  FROM (SELECT r.id, r.org_id FROM spaces r
          JOIN spaces e ON e.id = r.parent_id AND e.parent_id IS NULL AND e.name = 'Engineering' AND e.deleted_at IS NULL
         WHERE r.name = 'Red Team' AND r.deleted_at IS NULL) rt
 WHERE p.org_id = rt.org_id AND p.kind = 'user' AND (
       EXISTS (SELECT 1 FROM user_identities u WHERE u.principal_id = p.id AND lower(u.email::text) IN ('patrick@fireballz.ai', 'danielle@fireballz.ai', 'lucas@fireballz.ai'))
    OR EXISTS (SELECT 1 FROM local_credentials c WHERE c.principal_id = p.id AND lower(c.email::text) IN ('patrick@fireballz.ai', 'danielle@fireballz.ai', 'lucas@fireballz.ai')))
   AND NOT EXISTS (SELECT 1 FROM principals q WHERE q.id = p.id AND q.report_space_id IS NOT NULL);

-- A second Lucas account with no sign-in is the same person: it follows the one that has the home.
UPDATE principals p SET report_space_id = (SELECT q.report_space_id FROM principals q
        WHERE q.org_id = p.org_id AND q.display_name = p.display_name AND q.report_space_id IS NOT NULL LIMIT 1)
 WHERE p.kind = 'user' AND p.report_space_id IS NULL AND p.display_name = 'Lucas Ragaglia'
   AND NOT EXISTS (SELECT 1 FROM local_credentials c WHERE c.principal_id = p.id);

-- Move what is filed in the Daily reports workspace to each author's home. A person with no home keeps their report where it is,
-- and the workspace stays until they have one. Spaces still carry the delegated grants through the documents trigger; the rest of the
-- new space's grants are copied the way filing does.
CREATE TEMP TABLE report_moves ON COMMIT DROP AS
SELECT d.id AS doc_id, d.org_id, hearth_report_home(d.created_by) AS dest
  FROM documents d JOIN spaces s ON s.id = d.space_id
 WHERE s.open_to_all AND lower(s.name) = 'daily reports' AND s.deleted_at IS NULL AND d.deleted_at IS NULL;

DELETE FROM report_moves WHERE dest IS NULL;

UPDATE documents d SET space_id = m.dest FROM report_moves m WHERE d.id = m.doc_id;

INSERT INTO grants (id, org_id, entity_type, entity_id, subject_key, level, granted_by, expires_at, via_space_id)
SELECT gen_random_uuid(), m.org_id, 'document', m.doc_id, g.subject_key, g.level, g.granted_by, g.expires_at, g.via_space_id
  FROM report_moves m
  JOIN grants g ON g.entity_type = 'space' AND g.entity_id = m.dest AND (g.expires_at IS NULL OR g.expires_at > now())
ON CONFLICT (entity_type, entity_id, subject_key) DO NOTHING;

-- Archive the workspace once nothing live is left in it. Archived is restorable (deleted_at), nothing is hard deleted.
UPDATE spaces s SET deleted_at = now()
 WHERE s.open_to_all AND lower(s.name) = 'daily reports' AND s.deleted_at IS NULL
   AND NOT EXISTS (SELECT 1 FROM documents d WHERE d.space_id = s.id AND d.deleted_at IS NULL);

-- +goose Down
UPDATE spaces SET deleted_at = NULL WHERE open_to_all AND lower(name) = 'daily reports';
DROP FUNCTION hearth_report_home(uuid);
ALTER TABLE principals DROP COLUMN report_space_id;
