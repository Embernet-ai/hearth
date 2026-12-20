-- What the phone app's own stream carries. Every push Hearth would send is also written here for a person who has the app signed in,
-- so a phone that was asleep, offline or between connections reads what it missed from the id it last saw. Two days is kept.
-- +goose Up
CREATE TABLE app_stream_events (
    id           bigserial PRIMARY KEY,
    principal_id uuid NOT NULL,
    kind         text NOT NULL,
    body         text NOT NULL,
    url          text NOT NULL DEFAULT '',
    tag          text NOT NULL DEFAULT '',
    created_at   timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX app_stream_events_person_idx ON app_stream_events (principal_id, id);
CREATE INDEX app_stream_events_age_idx ON app_stream_events (created_at);

-- +goose Down
DROP TABLE IF EXISTS app_stream_events;
