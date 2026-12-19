-- Video meetings on the company's own LiveKit server (the Video meetings Store app). One row per meeting, started from an event, a
-- chat room, or the Meetings page. The server's address and key come from the install (HEARTH_LIVEKIT_*), never from this table.

-- +goose Up
CREATE TABLE meetings (
    id            uuid        PRIMARY KEY,
    org_id        uuid        NOT NULL REFERENCES orgs (id) ON DELETE CASCADE,
    title         text        NOT NULL,
    room          text        NOT NULL,
    started_by    uuid        NOT NULL REFERENCES principals (id) ON DELETE CASCADE,
    event_id      uuid        REFERENCES calendar_events (id) ON DELETE SET NULL,
    channel_id    uuid,
    pin           text        NOT NULL DEFAULT '',
    recording_id  text        NOT NULL DEFAULT '',
    recording_file text       NOT NULL DEFAULT '',
    started_at    timestamptz NOT NULL DEFAULT now(),
    ended_at      timestamptz,
    CONSTRAINT meetings_title_check CHECK (btrim(title) <> ''),
    CONSTRAINT meetings_room_unique UNIQUE (room)
);
CREATE INDEX meetings_open_idx ON meetings (org_id, started_at DESC) WHERE ended_at IS NULL;
CREATE INDEX meetings_event_idx ON meetings (event_id) WHERE event_id IS NOT NULL;
CREATE INDEX meetings_channel_idx ON meetings (channel_id) WHERE channel_id IS NOT NULL;

-- +goose Down
DROP TABLE meetings;
