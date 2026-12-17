-- Departments are the chat channels: every department has a channel, its people are in it, and there is no manual channel setup. There
-- is also one company-wide Everyone channel that every person is in. Triggers keep it so, which is how a department or a person added
-- by any path (the page, the API, an import, SCIM) is handled with nothing to remember.
--
-- A department is a top-level area an admin has marked as one (spaces.is_department). Areas like Knowledge base or Daily reports are
-- spaces, not departments, and get no channel.

-- This was 00096 in 2.52.0 and was renumbered above 98 in 2.52.1 (live had already applied 98). It is written to run safely on a database that
-- already ran it under the old number: every statement tolerates what is already there, and the six departments are marked only the first time.

-- +goose Up
-- +goose StatementBegin
DO $$
BEGIN
    IF NOT EXISTS (SELECT 1 FROM information_schema.columns WHERE table_name = 'spaces' AND column_name = 'is_department') THEN
        ALTER TABLE spaces ADD COLUMN is_department boolean NOT NULL DEFAULT false;
        UPDATE spaces SET is_department = true
         WHERE parent_id IS NULL AND kind = 'area' AND deleted_at IS NULL
           AND lower(name) IN ('engineering', 'sales', 'marketing', 'operations', 'hr', 'finance');
    END IF;
END $$;
-- +goose StatementEnd

ALTER TABLE channels ADD COLUMN IF NOT EXISTS department_id uuid REFERENCES spaces (id) ON DELETE SET NULL;
CREATE UNIQUE INDEX IF NOT EXISTS channels_department_idx ON channels (department_id) WHERE department_id IS NOT NULL;

-- +goose StatementBegin
CREATE OR REPLACE FUNCTION hearth_dept_channel(p_space uuid) RETURNS uuid LANGUAGE plpgsql AS $$
DECLARE
    sp spaces%ROWTYPE;
    cid uuid;
    base text;
    try text;
    n int := 0;
BEGIN
    SELECT * INTO sp FROM spaces WHERE id = p_space AND parent_id IS NULL AND is_department AND deleted_at IS NULL;
    IF NOT FOUND THEN RETURN NULL; END IF;
    SELECT id INTO cid FROM channels WHERE department_id = sp.id;
    IF cid IS NOT NULL THEN
        UPDATE channels SET archived_at = NULL WHERE id = cid AND archived_at IS NOT NULL;
        RETURN cid;
    END IF;
    base := trim(both '-' from regexp_replace(lower(sp.name), '[^a-z0-9]+', '-', 'g'));
    IF base = '' THEN base := 'department'; END IF;
    LOOP
        try := 'dept-' || base || CASE WHEN n = 0 THEN '' ELSE '-' || n END;
        BEGIN
            INSERT INTO channels (id, org_id, slug, name, topic, visibility, created_by, department_id, source)
            VALUES (gen_random_uuid(), sp.org_id, try, sp.name, 'The ' || sp.name || ' department', 'private', sp.created_by, sp.id, 'hearth')
            RETURNING id INTO cid;
            RETURN cid;
        EXCEPTION WHEN unique_violation THEN
            SELECT id INTO cid FROM channels WHERE department_id = sp.id;
            IF cid IS NOT NULL THEN RETURN cid; END IF;
            n := n + 1;
            IF n > 50 THEN RAISE; END IF;
        END;
    END LOOP;
END $$;
-- +goose StatementEnd

-- A space marked as a department gets its channel and its people; one unmarked has its channel archived, never deleted.
-- +goose StatementBegin
CREATE OR REPLACE FUNCTION hearth_space_channel() RETURNS trigger LANGUAGE plpgsql AS $$
DECLARE cid uuid;
BEGIN
    IF NEW.parent_id IS NULL AND NEW.is_department AND NEW.deleted_at IS NULL THEN
        cid := hearth_dept_channel(NEW.id);
        IF cid IS NOT NULL THEN
            INSERT INTO channel_members (channel_id, principal_id, role, last_read_at)
            SELECT cid, pd.principal_id, 'member', now() FROM principal_departments pd
              JOIN principals p ON p.id = pd.principal_id AND p.status = 'active'
             WHERE pd.space_id = NEW.id
            ON CONFLICT DO NOTHING;
        END IF;
    ELSIF TG_OP = 'UPDATE' THEN
        UPDATE channels SET archived_at = COALESCE(archived_at, now()) WHERE department_id = NEW.id;
    END IF;
    IF TG_OP = 'UPDATE' AND NEW.name IS DISTINCT FROM OLD.name THEN
        UPDATE channels SET name = NEW.name, topic = 'The ' || NEW.name || ' department', updated_at = now() WHERE department_id = NEW.id;
    END IF;
    RETURN NULL;
END $$;
-- +goose StatementEnd
DROP TRIGGER IF EXISTS spaces_department_channel ON spaces;
CREATE TRIGGER spaces_department_channel AFTER INSERT OR UPDATE OF name, kind, parent_id, deleted_at, is_department ON spaces
    FOR EACH ROW EXECUTE FUNCTION hearth_space_channel();

-- A person filed under a department is in its channel; taken out of it, they leave it.
-- +goose StatementBegin
CREATE OR REPLACE FUNCTION hearth_person_channel() RETURNS trigger LANGUAGE plpgsql AS $$
DECLARE cid uuid;
BEGIN
    IF TG_OP = 'DELETE' THEN
        DELETE FROM channel_members m USING channels c
         WHERE m.channel_id = c.id AND c.department_id = OLD.space_id AND m.principal_id = OLD.principal_id;
        RETURN NULL;
    END IF;
    cid := hearth_dept_channel(NEW.space_id);
    IF cid IS NOT NULL THEN
        INSERT INTO channel_members (channel_id, principal_id, role, last_read_at) VALUES (cid, NEW.principal_id, 'member', now())
        ON CONFLICT DO NOTHING;
    END IF;
    RETURN NULL;
END $$;
-- +goose StatementEnd
DROP TRIGGER IF EXISTS principal_departments_channel ON principal_departments;
CREATE TRIGGER principal_departments_channel AFTER INSERT OR DELETE ON principal_departments
    FOR EACH ROW EXECUTE FUNCTION hearth_person_channel();

-- The company-wide channel: one per organisation, everybody in it.
ALTER TABLE channels ADD COLUMN IF NOT EXISTS company boolean NOT NULL DEFAULT false;
CREATE UNIQUE INDEX IF NOT EXISTS channels_company_idx ON channels (org_id) WHERE company;

-- +goose StatementBegin
CREATE OR REPLACE FUNCTION hearth_everyone_channel(p_org uuid) RETURNS uuid LANGUAGE plpgsql AS $$
DECLARE cid uuid; owner uuid; try text;
BEGIN
    SELECT id INTO cid FROM channels WHERE org_id = p_org AND company;
    IF cid IS NOT NULL THEN RETURN cid; END IF;
    SELECT id INTO owner FROM principals WHERE org_id = p_org AND kind = 'user' ORDER BY created_at LIMIT 1;
    IF owner IS NULL THEN RETURN NULL; END IF;
    FOREACH try IN ARRAY ARRAY['everyone', 'company-everyone', 'the-whole-company'] LOOP
        BEGIN
            INSERT INTO channels (id, org_id, slug, name, topic, visibility, created_by, company)
            VALUES (gen_random_uuid(), p_org, try, 'Everyone', 'The whole company', 'private', owner, true)
            RETURNING id INTO cid;
            RETURN cid;
        EXCEPTION WHEN unique_violation THEN
            SELECT id INTO cid FROM channels WHERE org_id = p_org AND company;
            IF cid IS NOT NULL THEN RETURN cid; END IF;
        END;
    END LOOP;
    SELECT id INTO cid FROM channels WHERE org_id = p_org AND company;
    RETURN cid;
END $$;
-- +goose StatementEnd

-- A new person is put in Everyone by the application when they first load a page (channels.EnsureEveryone), not by a trigger on principals: a
-- trigger there would make a channel for every person row anything inserts, which a person's own deletion could never undo.

-- Backfill: a channel for every marked department and for the company, and everybody in theirs.
SELECT hearth_dept_channel(id) FROM spaces WHERE parent_id IS NULL AND is_department AND deleted_at IS NULL;
INSERT INTO channel_members (channel_id, principal_id, role, last_read_at)
SELECT c.id, pd.principal_id, 'member', now() FROM principal_departments pd JOIN channels c ON c.department_id = pd.space_id
JOIN principals p ON p.id = pd.principal_id AND p.status = 'active'
ON CONFLICT DO NOTHING;
SELECT hearth_everyone_channel(id) FROM orgs;
INSERT INTO channel_members (channel_id, principal_id, role, last_read_at)
SELECT c.id, p.id, 'member', now() FROM channels c JOIN principals p ON p.org_id = c.org_id AND p.kind = 'user' AND p.status = 'active'
WHERE c.company
ON CONFLICT DO NOTHING;

-- +goose Down
DROP FUNCTION IF EXISTS hearth_everyone_channel(uuid);
DROP INDEX IF EXISTS channels_company_idx;
ALTER TABLE channels DROP COLUMN IF EXISTS company;
DROP TRIGGER IF EXISTS principal_departments_channel ON principal_departments;
DROP TRIGGER IF EXISTS spaces_department_channel ON spaces;
DROP FUNCTION IF EXISTS hearth_person_channel();
DROP FUNCTION IF EXISTS hearth_space_channel();
DROP FUNCTION IF EXISTS hearth_dept_channel(uuid);
DROP INDEX IF EXISTS channels_department_idx;
ALTER TABLE channels DROP COLUMN IF EXISTS department_id;
ALTER TABLE spaces DROP COLUMN IF EXISTS is_department;
