-- Departments inside departments. Executive holds Finance, Operations and HR; Sales holds Marketing; Engineering holds Red Team and White Team.
--
-- 00096 made a channel for each top-level department. This lets any space be a department, at any depth, so a sub-department has its own
-- private channel. Who is in a channel is worked out, never hand-kept: the people filed under that space, plus the people filed under any
-- ancestor that has members_see_subs set (Executive). A person in Finance is in Finance's channel and nothing above it. A person in
-- Executive is in Executive's channel and in every channel under it.

-- +goose Up
ALTER TABLE spaces ADD COLUMN members_see_subs boolean NOT NULL DEFAULT false;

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
                SELECT a.id FROM spaces a JOIN up ON up.id = a.id WHERE a.members_see_subs AND a.deleted_at IS NULL));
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
CREATE TRIGGER spaces_department_channel AFTER INSERT OR UPDATE OF name, kind, parent_id, deleted_at, is_department, members_see_subs ON spaces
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

-- +goose Down
DROP TABLE IF EXISTS space_moves;
DROP FUNCTION IF EXISTS hearth_dept_sync(uuid);
ALTER TABLE spaces DROP COLUMN IF EXISTS members_see_subs;
