-- Departments are the chat channels: every department (a top-level space) has a channel, its people are in it, and there is no manual
-- channel setup. A trigger keeps it so, which is how a department or a person added by any path (the page, the API, an import, SCIM) is
-- handled with nothing to remember.

-- +goose Up
ALTER TABLE channels ADD COLUMN department_id uuid REFERENCES spaces (id) ON DELETE SET NULL;
CREATE UNIQUE INDEX channels_department_idx ON channels (department_id) WHERE department_id IS NOT NULL;

-- +goose StatementBegin
CREATE FUNCTION hearth_dept_channel(p_space uuid) RETURNS uuid LANGUAGE plpgsql AS $$
DECLARE
    sp spaces%ROWTYPE;
    cid uuid;
    base text;
    try text;
    n int := 0;
BEGIN
    SELECT * INTO sp FROM spaces WHERE id = p_space AND parent_id IS NULL AND kind = 'area' AND deleted_at IS NULL;
    IF NOT FOUND THEN RETURN NULL; END IF;
    SELECT id INTO cid FROM channels WHERE department_id = sp.id;
    IF cid IS NOT NULL THEN RETURN cid; END IF;
    base := regexp_replace(lower(sp.name), '[^a-z0-9]+', '-', 'g');
    base := trim(both '-' from base);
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
CREATE FUNCTION hearth_space_channel() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
    IF NEW.parent_id IS NULL AND NEW.kind = 'area' AND NEW.deleted_at IS NULL THEN
        PERFORM hearth_dept_channel(NEW.id);
    END IF;
    IF TG_OP = 'UPDATE' AND NEW.name IS DISTINCT FROM OLD.name THEN
        UPDATE channels SET name = NEW.name, topic = 'The ' || NEW.name || ' department', updated_at = now() WHERE department_id = NEW.id;
    END IF;
    RETURN NULL;
END $$;
-- +goose StatementEnd
CREATE TRIGGER spaces_department_channel AFTER INSERT OR UPDATE OF name, kind, parent_id, deleted_at ON spaces
    FOR EACH ROW EXECUTE FUNCTION hearth_space_channel();

-- A person filed under a department is in its channel; taken out of it, they leave it.
-- +goose StatementBegin
CREATE FUNCTION hearth_person_channel() RETURNS trigger LANGUAGE plpgsql AS $$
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
CREATE TRIGGER principal_departments_channel AFTER INSERT OR DELETE ON principal_departments
    FOR EACH ROW EXECUTE FUNCTION hearth_person_channel();

-- Backfill: a channel for every department that has none, and everybody in their department's channel.
SELECT hearth_dept_channel(id) FROM spaces WHERE parent_id IS NULL AND kind = 'area' AND deleted_at IS NULL;
INSERT INTO channel_members (channel_id, principal_id, role, last_read_at)
SELECT c.id, pd.principal_id, 'member', now() FROM principal_departments pd JOIN channels c ON c.department_id = pd.space_id
JOIN principals p ON p.id = pd.principal_id AND p.status = 'active'
ON CONFLICT DO NOTHING;

-- +goose Down
DROP TRIGGER IF EXISTS principal_departments_channel ON principal_departments;
DROP TRIGGER IF EXISTS spaces_department_channel ON spaces;
DROP FUNCTION IF EXISTS hearth_person_channel();
DROP FUNCTION IF EXISTS hearth_space_channel();
DROP FUNCTION IF EXISTS hearth_dept_channel(uuid);
DROP INDEX IF EXISTS channels_department_idx;
ALTER TABLE channels DROP COLUMN IF EXISTS department_id;
