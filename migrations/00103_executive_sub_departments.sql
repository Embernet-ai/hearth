-- Departments inside departments. Executive holds Finance, Operations and HR; Sales holds Marketing; Engineering holds Red Team and White Team.
--
-- 00096 made a channel for each top-level department. This lets any space be a department, at any depth, so a sub-department has its own
-- private channel. Who is in a channel is worked out, never hand-kept: the people filed under that space, plus the people filed under any
-- ancestor that has members_only set (Executive). A person in Finance is in Finance's channel and nothing above it. A person in
-- Executive is in Executive's channel and in every channel under it.
--
-- members_only is the one setting that makes a space private to its people: only the people filed under it, or under a part of it,
-- reach it, and being a super admin opens nothing there. Executive carries it. Everything inside it follows, documents, tasks, search,
-- chat, the API and the tools, through hearth_space_ok below. Turning it off on the space (UPDATE spaces SET members_only = false) hands
-- it back to the usual rules.

-- +goose Up
ALTER TABLE spaces ADD COLUMN members_only boolean NOT NULL DEFAULT false;
CREATE INDEX spaces_members_only_idx ON spaces (id) WHERE members_only;

-- Whether a principal may reach a space. True when no space from this one up to the top is members_only; otherwise true only for a person
-- filed under one of the spaces from this one up to the highest members_only space. No principal means the system itself, which is trusted.
-- +goose StatementBegin
CREATE FUNCTION hearth_space_ok(p_space uuid, p_principal text) RETURNS boolean LANGUAGE plpgsql STABLE AS $$
DECLARE r boolean;
BEGIN
    IF p_space IS NULL OR p_principal IS NULL OR p_principal = '' THEN RETURN true; END IF;
    IF NOT EXISTS (SELECT 1 FROM spaces WHERE members_only) THEN RETURN true; END IF;
    WITH RECURSIVE up AS (
        SELECT id, parent_id, members_only, 0 AS d FROM spaces WHERE id = p_space
      UNION ALL
        SELECT s.id, s.parent_id, s.members_only, up.d + 1 FROM spaces s JOIN up ON s.id = up.parent_id WHERE up.d < 12
    )
    SELECT CASE WHEN NOT EXISTS (SELECT 1 FROM up WHERE members_only) THEN true
                ELSE EXISTS (SELECT 1 FROM principal_departments pd
                              WHERE pd.principal_id = p_principal::uuid
                                AND pd.space_id IN (SELECT id FROM up WHERE d <= (SELECT max(d) FROM up WHERE members_only)))
           END INTO r;
    RETURN COALESCE(r, true);
END $$;
-- +goose StatementEnd

-- The same question about a document or a space by id; anything else is not held in a members_only space.
-- +goose StatementBegin
CREATE FUNCTION hearth_restricted_ok(p_type text, p_id uuid, p_principal text) RETURNS boolean LANGUAGE plpgsql STABLE AS $$
DECLARE sp uuid;
BEGIN
    IF p_type = 'space' THEN RETURN hearth_space_ok(p_id, p_principal);
    ELSIF p_type = 'document' THEN
        SELECT space_id INTO sp FROM documents WHERE id = p_id;
        RETURN hearth_space_ok(sp, p_principal);
    END IF;
    RETURN true;
END $$;
-- +goose StatementEnd

-- Where a space went when it was merged into another, so an old link to the merged space opens the one it became.
CREATE TABLE space_moves (
    old_id   uuid        PRIMARY KEY,
    new_id   uuid        NOT NULL REFERENCES spaces (id) ON DELETE CASCADE,
    moved_at timestamptz NOT NULL DEFAULT now()
);

-- +goose StatementBegin
CREATE OR REPLACE FUNCTION hearth_dept_channel(p_space uuid) RETURNS uuid LANGUAGE plpgsql AS $$
DECLARE
    sp spaces%ROWTYPE;
    cid uuid;
    base text;
    try text;
    n int := 0;
BEGIN
    SELECT * INTO sp FROM spaces WHERE id = p_space AND is_department AND deleted_at IS NULL;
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

-- Brings the channel of one department, and of every department beneath it, to exactly the people who belong in it.
-- +goose StatementBegin
CREATE FUNCTION hearth_dept_sync(p_space uuid) RETURNS void LANGUAGE plpgsql AS $$
DECLARE s record; cid uuid; want uuid[];
BEGIN
    FOR s IN
        WITH RECURSIVE sub AS (
            SELECT id, 0 AS depth FROM spaces WHERE id = p_space
          UNION ALL
            SELECT c.id, sub.depth + 1 FROM spaces c JOIN sub ON c.parent_id = sub.id WHERE sub.depth < 10
        )
        SELECT sp.id FROM spaces sp JOIN sub ON sub.id = sp.id WHERE sp.is_department AND sp.deleted_at IS NULL
    LOOP
        cid := hearth_dept_channel(s.id);
        CONTINUE WHEN cid IS NULL;
        want := ARRAY(
            SELECT pd.principal_id FROM principal_departments pd
              JOIN principals p ON p.id = pd.principal_id AND p.status = 'active'
             WHERE pd.space_id = s.id
            UNION
            SELECT pd.principal_id FROM principal_departments pd
              JOIN principals p ON p.id = pd.principal_id AND p.status = 'active'
             WHERE pd.space_id IN (
                WITH RECURSIVE up AS (
                    SELECT parent_id AS id, 0 AS depth FROM spaces WHERE id = s.id
                  UNION ALL
                    SELECT a.parent_id, up.depth + 1 FROM spaces a JOIN up ON a.id = up.id WHERE up.depth < 10
                )
                SELECT a.id FROM spaces a JOIN up ON up.id = a.id WHERE a.members_only AND a.deleted_at IS NULL));
        INSERT INTO channel_members (channel_id, principal_id, role, last_read_at)
        SELECT cid, pid, 'member', now() FROM unnest(want) AS pid ON CONFLICT DO NOTHING;
        DELETE FROM channel_members m WHERE m.channel_id = cid AND NOT (m.principal_id = ANY(want));
    END LOOP;
END $$;
-- +goose StatementEnd

-- +goose StatementBegin
CREATE OR REPLACE FUNCTION hearth_space_channel() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
    IF NEW.is_department AND NEW.deleted_at IS NULL THEN
        PERFORM hearth_dept_sync(NEW.id);
    ELSIF TG_OP = 'UPDATE' THEN
        UPDATE channels SET archived_at = COALESCE(archived_at, now()) WHERE department_id = NEW.id;
    END IF;
    IF TG_OP = 'UPDATE' AND NEW.name IS DISTINCT FROM OLD.name THEN
        UPDATE channels SET name = NEW.name, topic = 'The ' || NEW.name || ' department', updated_at = now() WHERE department_id = NEW.id;
    END IF;
    RETURN NULL;
END $$;
-- +goose StatementEnd
DROP TRIGGER spaces_department_channel ON spaces;
CREATE TRIGGER spaces_department_channel AFTER INSERT OR UPDATE OF name, kind, parent_id, deleted_at, is_department, members_only ON spaces
    FOR EACH ROW EXECUTE FUNCTION hearth_space_channel();

-- +goose StatementBegin
CREATE OR REPLACE FUNCTION hearth_person_channel() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
    IF TG_OP = 'DELETE' THEN
        PERFORM hearth_dept_sync(OLD.space_id);
    ELSE
        PERFORM hearth_dept_sync(NEW.space_id);
    END IF;
    RETURN NULL;
END $$;
-- +goose StatementEnd

-- A super admin's grant key ('*super') opens everything except a members_only space. The caller's id rides in the same key list as '*p:<id>'.
-- +goose StatementBegin
CREATE FUNCTION hearth_super_ok(keys text[], p_type text, p_id uuid) RETURNS boolean LANGUAGE sql STABLE AS $$
    SELECT '*super' = ANY(keys)
       AND hearth_restricted_ok(p_type, p_id, COALESCE((SELECT substr(k, 4) FROM unnest(keys) k WHERE k LIKE '*p:%' LIMIT 1), ''))
$$;
-- +goose StatementEnd

-- +goose Down
DROP FUNCTION IF EXISTS hearth_super_ok(text[], text, uuid);
DROP TRIGGER IF EXISTS spaces_department_channel ON spaces;
DROP FUNCTION IF EXISTS hearth_dept_sync(uuid);
DROP FUNCTION IF EXISTS hearth_restricted_ok(text, uuid, text);
DROP FUNCTION IF EXISTS hearth_space_ok(uuid, text);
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
CREATE TRIGGER spaces_department_channel AFTER INSERT OR UPDATE OF name, kind, parent_id, deleted_at, is_department ON spaces
    FOR EACH ROW EXECUTE FUNCTION hearth_space_channel();
DROP TABLE IF EXISTS space_moves;
DROP INDEX IF EXISTS spaces_members_only_idx;
ALTER TABLE spaces DROP COLUMN IF EXISTS members_only;
