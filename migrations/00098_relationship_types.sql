-- Relationship types on people too.
--
-- company_types (00049) already says what a company is to us: client, prospect, vendor and the rest, any number at once,
-- with erp_role lining Vendor up with an EmberOps Supplier and Customer with a Customer. Jeff needs to filter the people we
-- buy from apart from the people we sell to, and that has to work on a contact as well as a company, from one list of types,
-- so a contact carries the same types through its own links table. A filter on a person also matches the types of their
-- company (the lists read that at query time; nothing is copied), so a person at a vendor is a vendor person without
-- anybody tagging them one by one.
--
-- The list gains Reseller or channel, and Client reads Customer, the word we use, where an admin has not renamed it.
-- Keys never change (the API and the sync name types by key), so client stays client.

-- +goose Up

CREATE TABLE contact_type_links (
    contact_id uuid NOT NULL REFERENCES contacts (id) ON DELETE CASCADE,
    type_id    uuid NOT NULL REFERENCES company_types (id) ON DELETE CASCADE,
    PRIMARY KEY (contact_id, type_id)
);
CREATE INDEX contact_type_links_type_idx ON contact_type_links (type_id);

INSERT INTO company_types (id, org_id, key, label, erp_role, position)
SELECT gen_random_uuid(), o.id, 'reseller', 'Reseller or channel', '',
       coalesce((SELECT max(t.position) FROM company_types t WHERE t.org_id = o.id), 0) + 1
FROM orgs o
ON CONFLICT DO NOTHING;

UPDATE company_types SET label = 'Customer' WHERE key = 'client' AND label = 'Client';

-- +goose Down
UPDATE company_types SET label = 'Client' WHERE key = 'client' AND label = 'Customer';
DROP TABLE IF EXISTS contact_type_links;
