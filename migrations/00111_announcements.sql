-- +goose Up
-- A channel only some people post in. Everybody in it reads it and reacts to it; a posting list says who writes. The server enforces it (a
-- post by anybody else is a 403) and the composer is hidden for them, the same pattern as The Machine's lock in 00102. #Announcements is the
-- first one: every active person is in it, a new person joins it automatically (channels.EnsureEveryone reads auto_join), and Patrick, Eric
-- and Yessid are the posters (Patrick, 2026-12-18: "I want a #Announcements that allow Eric, Yessid, and I only to post in for company
-- announcements"). A super admin edits the list.
ALTER TABLE channels ADD COLUMN IF NOT EXISTS post_restricted boolean NOT NULL DEFAULT false;
ALTER TABLE channels ADD COLUMN IF NOT EXISTS auto_join boolean NOT NULL DEFAULT false;

CREATE TABLE IF NOT EXISTS channel_posters (
    channel_id   uuid NOT NULL REFERENCES channels (id) ON DELETE CASCADE,
    principal_id uuid NOT NULL REFERENCES principals (id) ON DELETE CASCADE,
    created_at   timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (channel_id, principal_id)
);

-- +goose StatementBegin
DO $$
DECLARE o record; owner uuid; cid uuid;
BEGIN
    FOR o IN SELECT id FROM orgs LOOP
        SELECT id INTO cid FROM channels WHERE org_id = o.id AND slug = 'announcements';
        IF cid IS NULL THEN
            SELECT id INTO owner FROM principals WHERE org_id = o.id AND kind = 'user' ORDER BY created_at LIMIT 1;
            CONTINUE WHEN owner IS NULL;
            INSERT INTO channels (id, org_id, slug, name, topic, visibility, created_by)
            VALUES (gen_random_uuid(), o.id, 'announcements', 'Announcements', 'Company announcements. Everybody reads, a few post.', 'public', owner)
            RETURNING id INTO cid;
        END IF;
        UPDATE channels SET post_restricted = true, auto_join = true WHERE id = cid;
        INSERT INTO channel_members (channel_id, principal_id, role, last_read_at)
        SELECT cid, p.id, 'member', now() FROM principals p WHERE p.org_id = o.id AND p.kind = 'user' AND p.status = 'active'
        ON CONFLICT DO NOTHING;
        INSERT INTO channel_posters (channel_id, principal_id)
        SELECT cid, p.id FROM principals p
         WHERE p.org_id = o.id AND p.kind = 'user' AND p.status = 'active' AND (
               EXISTS (SELECT 1 FROM user_identities u WHERE u.principal_id = p.id AND lower(u.email::text) IN ('patrick@fireballz.ai', 'eric@fireballz.ai', 'yessid@fireballz.ai'))
            OR EXISTS (SELECT 1 FROM local_credentials c WHERE c.principal_id = p.id AND lower(c.email::text) IN ('patrick@fireballz.ai', 'eric@fireballz.ai', 'yessid@fireballz.ai')))
        ON CONFLICT DO NOTHING;
    END LOOP;
END $$;
-- +goose StatementEnd

-- +goose Down
DROP TABLE IF EXISTS channel_posters;
ALTER TABLE channels DROP COLUMN IF EXISTS auto_join;
ALTER TABLE channels DROP COLUMN IF EXISTS post_restricted;
