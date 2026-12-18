-- Which Training admins the University's sync gave, so that it can take back only those. A person who leaves Executive loses the admin the sync
-- gave them (their grant goes back to what it was before, or goes), never an admin somebody gave by hand and never the people on the keep list.

-- +goose Up
CREATE TABLE university_training_admins (
    org_id         uuid        NOT NULL REFERENCES orgs (id) ON DELETE CASCADE,
    principal_id   uuid        NOT NULL REFERENCES principals (id) ON DELETE CASCADE,
    space_id       uuid        NOT NULL REFERENCES spaces (id) ON DELETE CASCADE,
    -- The level the person held on the Training space before the sync raised it; NULL when they held none.
    previous_level access_level,
    created_at     timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (org_id, principal_id, space_id)
);

-- +goose Down
DROP TABLE university_training_admins;
