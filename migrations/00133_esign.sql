-- eSignature for Documents: a request freezes the document as it stood, names the signers and their order, and keeps an audit trail. Each signer has a one-time
-- link (only its SHA-256 is stored). When everyone has signed the document is sealed with ML-DSA-87 and a signed PDF is kept with the request.

-- +goose Up
CREATE TABLE esign_requests (
    id            uuid        PRIMARY KEY DEFAULT gen_random_uuid(),
    org_id        uuid        NOT NULL REFERENCES orgs (id) ON DELETE CASCADE,
    document_id   uuid        NOT NULL REFERENCES documents (id) ON DELETE CASCADE,
    created_by    uuid        REFERENCES principals (id) ON DELETE SET NULL,
    title         text        NOT NULL,
    message       text        NOT NULL DEFAULT '',
    ordered       boolean     NOT NULL DEFAULT false,
    auto_remind   boolean     NOT NULL DEFAULT true,
    status        text        NOT NULL DEFAULT 'pending' CHECK (status IN ('pending', 'completed', 'cancelled', 'declined')),
    body          text        NOT NULL,
    body_sha256   text        NOT NULL,
    expires_at    timestamptz NOT NULL,
    created_at    timestamptz NOT NULL DEFAULT now(),
    completed_at  timestamptz,
    cancelled_at  timestamptz,
    signed_pdf    bytea,
    signed_sha256 text,
    audit_sha256  text,
    seal_alg      text,
    seal_key_id   text,
    seal_sig      bytea
);
CREATE INDEX esign_requests_doc ON esign_requests (document_id, created_at DESC);
-- one live request per document: a pending one locks the document, so a second would have nothing new to freeze
CREATE UNIQUE INDEX esign_requests_one_pending ON esign_requests (document_id) WHERE status = 'pending';

CREATE TABLE esign_signers (
    id             uuid        PRIMARY KEY DEFAULT gen_random_uuid(),
    request_id     uuid        NOT NULL REFERENCES esign_requests (id) ON DELETE CASCADE,
    pos            int         NOT NULL CHECK (pos BETWEEN 1 AND 10),
    name           text        NOT NULL,
    email          text        NOT NULL,
    principal_id   uuid        REFERENCES principals (id) ON DELETE SET NULL,
    token_sha256   bytea       NOT NULL UNIQUE,
    token_sealed   bytea       NOT NULL,
    status         text        NOT NULL DEFAULT 'waiting' CHECK (status IN ('waiting', 'sent', 'signed', 'declined')),
    sent_at        timestamptz,
    viewed_at      timestamptz,
    signed_at      timestamptz,
    sign_ip        text,
    sign_agent     text,
    decline_reason text,
    reminders      int         NOT NULL DEFAULT 0,
    reminded_at    timestamptz,
    vals           jsonb       NOT NULL DEFAULT '{}'::jsonb,
    UNIQUE (request_id, pos)
);
CREATE INDEX esign_signers_principal ON esign_signers (principal_id) WHERE principal_id IS NOT NULL;

CREATE TABLE esign_events (
    id         bigserial   PRIMARY KEY,
    request_id uuid        NOT NULL REFERENCES esign_requests (id) ON DELETE CASCADE,
    signer_id  uuid        REFERENCES esign_signers (id) ON DELETE SET NULL,
    at         timestamptz NOT NULL DEFAULT now(),
    kind       text        NOT NULL,
    who        text        NOT NULL DEFAULT '',
    ip         text        NOT NULL DEFAULT '',
    agent      text        NOT NULL DEFAULT '',
    detail     text        NOT NULL DEFAULT ''
);
CREATE INDEX esign_events_req ON esign_events (request_id, id);

-- the seal key: an ML-DSA-87 seed per org, sealed with the install's secret box
CREATE TABLE esign_seal_keys (
    org_id     uuid        PRIMARY KEY REFERENCES orgs (id) ON DELETE CASCADE,
    seed       bytea       NOT NULL,
    pub        bytea       NOT NULL,
    key_id     text        NOT NULL,
    created_at timestamptz NOT NULL DEFAULT now()
);

-- +goose Down
DROP TABLE IF EXISTS esign_seal_keys;
DROP TABLE IF EXISTS esign_events;
DROP TABLE IF EXISTS esign_signers;
DROP TABLE IF EXISTS esign_requests;
