-- The native phone app signs in through the browser and keeps a device token. A device token is an api token of kind
-- 'device': it belongs to one person, is listed in Settings and revoked there, and stops when the person is suspended.
-- +goose Up
ALTER TABLE api_tokens ADD COLUMN kind text NOT NULL DEFAULT 'api';
ALTER TABLE api_tokens ADD CONSTRAINT api_tokens_kind_known CHECK (kind IN ('api', 'device'));

-- One-time codes the browser hands the app. Kept as a hash, good for two minutes, used once.
CREATE TABLE app_sign_in_codes (
    code_hash    bytea PRIMARY KEY,
    org_id       uuid NOT NULL,
    principal_id uuid NOT NULL REFERENCES principals(id),
    challenge    text NOT NULL,
    expires_at   timestamptz NOT NULL,
    used_at      timestamptz
);
CREATE INDEX app_sign_in_codes_expiry_idx ON app_sign_in_codes (expires_at);

-- +goose Down
ALTER TABLE api_tokens DROP CONSTRAINT IF EXISTS api_tokens_kind_known;
ALTER TABLE api_tokens DROP COLUMN IF EXISTS kind;
DROP TABLE IF EXISTS app_sign_in_codes;
