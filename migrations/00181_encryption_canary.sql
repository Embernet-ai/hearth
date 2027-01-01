-- +goose Up

-- A value sealed with HEARTH_ENCRYPTION_KEY, made by the first start that has a key, so every later start can prove the key it was given is the
-- one this installation's sealed data (Google and Microsoft tokens, mailbox passwords, chat webhooks, e-signing keys) was sealed with. Without it
-- a lost key that is quietly replaced by a new one starts fine and fails one feature at a time, long after. The one row is enforced by the check.
CREATE TABLE encryption_canary (
    id          smallint    PRIMARY KEY CHECK (id = 1),
    sealed      bytea       NOT NULL,
    created_at  timestamptz NOT NULL DEFAULT now()
);

-- +goose Down
DROP TABLE IF EXISTS encryption_canary;
