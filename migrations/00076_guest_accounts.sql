-- A guest is somebody outside the company (a customer's engineer) who signs in through Vord with the hearth-guest role.
-- A guest is always a contractor account: it reaches only what was shared with it, and the web layer shows it the
-- work pages and nothing else. On top of that a guest holds no org-wide subject, so a record shared with the whole
-- organisation is not shared with it, and it is never given an API token or the assistant.

-- +goose Up

ALTER TABLE principals ADD COLUMN guest boolean NOT NULL DEFAULT false;
ALTER TABLE principals ADD CONSTRAINT principals_guest_is_contractor CHECK (NOT guest OR contractor);

-- +goose Down

ALTER TABLE principals DROP CONSTRAINT principals_guest_is_contractor;
ALTER TABLE principals DROP COLUMN guest;
