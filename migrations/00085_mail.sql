-- +goose Up
-- Mail on the company's own server (Mox, the EmberNet mail app, or any standard IMAP and SMTP server).
-- One row of server settings per organisation, one mailbox per person. The password is sealed with the install's key.
CREATE TABLE mail_settings (
    org_id        uuid        PRIMARY KEY REFERENCES orgs (id) ON DELETE CASCADE,
    imap_host     text        NOT NULL,
    imap_port     integer     NOT NULL DEFAULT 993,
    imap_security text        NOT NULL DEFAULT 'tls',
    smtp_host     text        NOT NULL,
    smtp_port     integer     NOT NULL DEFAULT 465,
    smtp_security text        NOT NULL DEFAULT 'tls',
    updated_by    uuid        REFERENCES principals (id) ON DELETE SET NULL,
    updated_at    timestamptz NOT NULL DEFAULT now(),
    CONSTRAINT mail_imap_security CHECK (imap_security IN ('tls', 'starttls', 'none')),
    CONSTRAINT mail_smtp_security CHECK (smtp_security IN ('tls', 'starttls', 'none'))
);

CREATE TABLE mail_accounts (
    id           uuid        PRIMARY KEY,
    org_id       uuid        NOT NULL REFERENCES orgs (id) ON DELETE CASCADE,
    principal_id uuid        NOT NULL REFERENCES principals (id) ON DELETE CASCADE,
    address      text        NOT NULL,
    secret       bytea       NOT NULL,
    created_at   timestamptz NOT NULL DEFAULT now(),
    archived_at  timestamptz,
    CONSTRAINT mail_address_check CHECK (btrim(address) <> '')
);
CREATE UNIQUE INDEX mail_account_person_idx ON mail_accounts (org_id, principal_id) WHERE archived_at IS NULL;

-- +goose Down
DROP TABLE mail_accounts;
DROP TABLE mail_settings;
