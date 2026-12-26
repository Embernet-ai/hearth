-- Whether the sign-in provider (Vord) said a person holds the fireball-staff role at their last sign-in. Halyard shows results from the company's own apps to
-- staff only, and staff means this role and a Fireball address together; the address is read from the person's own login, the role only from the provider.

-- +goose Up
CREATE TABLE idp_staff_role (
    principal_id uuid PRIMARY KEY REFERENCES principals(id) ON DELETE CASCADE,
    held         boolean NOT NULL,
    seen_at      timestamptz NOT NULL DEFAULT now()
);

-- +goose Down
DROP TABLE idp_staff_role;
