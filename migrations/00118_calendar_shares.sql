-- Calendar sharing: a person shares their own calendar with a colleague or a team, to see (and, if they choose, to add and remove
-- events on). The events stay one set of rows owned by the person; a share is only who else may see them.

-- +goose Up
CREATE TABLE calendar_shares (
    id           uuid        PRIMARY KEY,
    org_id       uuid        NOT NULL REFERENCES orgs (id) ON DELETE CASCADE,
    owner_id     uuid        NOT NULL REFERENCES principals (id) ON DELETE CASCADE,
    person_id    uuid        REFERENCES principals (id) ON DELETE CASCADE,
    team_id      uuid        REFERENCES teams (id) ON DELETE CASCADE,
    can_edit     boolean     NOT NULL DEFAULT false,
    created_at   timestamptz NOT NULL DEFAULT now(),
    CONSTRAINT calendar_shares_one_grantee CHECK ((person_id IS NULL) <> (team_id IS NULL)),
    CONSTRAINT calendar_shares_not_self CHECK (person_id IS DISTINCT FROM owner_id)
);
CREATE UNIQUE INDEX calendar_shares_person_idx ON calendar_shares (owner_id, person_id) WHERE person_id IS NOT NULL;
CREATE UNIQUE INDEX calendar_shares_team_idx ON calendar_shares (owner_id, team_id) WHERE team_id IS NOT NULL;
CREATE INDEX calendar_shares_person_lookup ON calendar_shares (person_id) WHERE person_id IS NOT NULL;

-- +goose Down
DROP TABLE calendar_shares;
