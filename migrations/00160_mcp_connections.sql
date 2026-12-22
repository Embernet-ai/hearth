-- +goose Up
-- Assistants people connect to Hearth's connector. mcp_connections is one row per person and assistant (the Vord client that
-- signed them in), with when it was first and last used and how many tool calls it made; revoked_at turns away every token that
-- assistant got before that moment, so the person signs in again to use it. mcp_connector_policy is the org's one switch for
-- bring-your-own assistants, on unless an admin turns it off.
CREATE TABLE mcp_connections (
    org_id        uuid        NOT NULL REFERENCES orgs (id) ON DELETE CASCADE,
    principal_id  uuid        NOT NULL REFERENCES principals (id) ON DELETE CASCADE,
    client_id     text        NOT NULL,
    first_used_at timestamptz NOT NULL DEFAULT now(),
    last_used_at  timestamptz NOT NULL DEFAULT now(),
    calls         bigint      NOT NULL DEFAULT 0,
    revoked_at    timestamptz,
    PRIMARY KEY (org_id, principal_id, client_id)
);

CREATE TABLE mcp_connector_policy (
    org_id      uuid        PRIMARY KEY REFERENCES orgs (id) ON DELETE CASCADE,
    byo_allowed boolean     NOT NULL DEFAULT true,
    updated_by  uuid,
    updated_at  timestamptz NOT NULL DEFAULT now()
);

-- +goose Down
DROP TABLE IF EXISTS mcp_connector_policy;
DROP TABLE IF EXISTS mcp_connections;
