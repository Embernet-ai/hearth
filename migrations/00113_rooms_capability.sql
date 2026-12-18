-- Who runs rooms (Patrick, 2026-12-18: "Admin. Admin team can only create right now. Or people with appropriate permissions."). Hearth's
-- permission system is capabilities (internal/authz/capability.go), and a new one is a migration because capability_grants has a CHECK on
-- the names. "rooms" is Manage rooms: making a room, and renaming it, adding and removing its people, archiving and restoring it. A super
-- admin holds it through super_admin, and hands it to anybody else on the person's page like the others.

-- +goose Up
ALTER TABLE capability_grants DROP CONSTRAINT capability_grants_known;
ALTER TABLE capability_grants ADD CONSTRAINT capability_grants_known CHECK (capability IN (
    'super_admin',  -- everything, and the right to grant the rest
    'finance',      -- rates, costs, anything with money in it
    'time_all',     -- everybody's hours, load and capacity
    'audit',        -- the audit log
    'people',       -- colleagues, teams, provisioning
    'agents',       -- agents, API tokens, integrations
    'rooms'         -- making and running chat rooms
));

-- +goose Down
DELETE FROM capability_grants WHERE capability = 'rooms';
ALTER TABLE capability_grants DROP CONSTRAINT capability_grants_known;
ALTER TABLE capability_grants ADD CONSTRAINT capability_grants_known CHECK (capability IN (
    'super_admin', 'finance', 'time_all', 'audit', 'people', 'agents'
));
