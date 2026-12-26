-- Encrypted documents. A person's encryption keys (the public halves, and the private halves sealed in their own browser under a passphrase and
-- under a recovery key, so Hearth cannot open them), and the encrypted documents themselves: one sealed envelope per revision. The server never
-- holds a passphrase, a recovery key, a document key or any plain text. The design is in the codex, work/notes/2026-12-25-hearth-encrypted-documents-k36.md.

-- +goose Up
ALTER TABLE documents DROP CONSTRAINT documents_body_format_check;
ALTER TABLE documents ADD CONSTRAINT documents_body_format_check CHECK (body_format IN ('markdown', 'plain', 'rich', 'sealed'));

CREATE TABLE person_keys (
    org_id        uuid        NOT NULL,
    person_id     uuid        NOT NULL,
    kem_public    text        NOT NULL,
    sig_public    text        NOT NULL,
    fingerprint   text        NOT NULL,
    alg           text        NOT NULL,
    pass_wrap     jsonb       NOT NULL,
    recovery_wrap jsonb       NOT NULL,
    generation    integer     NOT NULL DEFAULT 1,
    created_at    timestamptz NOT NULL DEFAULT now(),
    updated_at    timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (org_id, person_id)
);

CREATE TABLE sealed_documents (
    document_id uuid        PRIMARY KEY REFERENCES documents (id) ON DELETE CASCADE,
    org_id      uuid        NOT NULL,
    rev         integer     NOT NULL,
    envelope    text        NOT NULL,
    saved_by    uuid        NOT NULL,
    saved_at    timestamptz NOT NULL DEFAULT now()
);

CREATE TABLE sealed_history (
    document_id uuid        NOT NULL REFERENCES documents (id) ON DELETE CASCADE,
    rev         integer     NOT NULL,
    envelope    text        NOT NULL,
    saved_by    uuid        NOT NULL,
    saved_at    timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (document_id, rev)
);

-- +goose Down
DROP TABLE IF EXISTS sealed_history;
DROP TABLE IF EXISTS sealed_documents;
DROP TABLE IF EXISTS person_keys;
ALTER TABLE documents DROP CONSTRAINT documents_body_format_check;
ALTER TABLE documents ADD CONSTRAINT documents_body_format_check CHECK (body_format IN ('markdown', 'plain', 'rich'));
