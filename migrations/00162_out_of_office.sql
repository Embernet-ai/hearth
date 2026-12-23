-- +goose Up
-- Somebody marked out of office owes no daily report that day, wherever it is marked. Approved time off is already in Hearth; the
-- Google Calendar out-of-office events and the Gmail vacation responder are read by the out-of-office sync into this table, one row
-- per marked stretch. hearth_out_until is the one check every place that decides who owes a report calls, so nobody is excused by name.
CREATE TABLE out_of_office (
    principal_id uuid        NOT NULL REFERENCES principals (id) ON DELETE CASCADE,
    org_id       uuid        NOT NULL REFERENCES orgs (id) ON DELETE CASCADE,
    source       text        NOT NULL CHECK (source IN ('calendar', 'gmail')),
    starts_at    timestamptz NOT NULL,
    ends_at      timestamptz NOT NULL,
    synced_at    timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (principal_id, source, starts_at),
    CHECK (ends_at > starts_at)
);
CREATE INDEX out_of_office_when_idx ON out_of_office (principal_id, starts_at, ends_at);

-- +goose StatementBegin
-- The last day somebody is out when they are out on the day (an office day, in the office's zone), else null. A stretch that ends at
-- midnight, the way a vacation responder does, ends the day before.
CREATE FUNCTION hearth_out_until(who uuid, day date, tz text) RETURNS date AS $$
    SELECT max(last_day) FROM (
        SELECT r.ends_on AS last_day FROM time_off_requests r
         WHERE r.requester_id = who AND r.status = 'approved' AND day BETWEEN r.starts_on AND r.ends_on
        UNION ALL
        SELECT ((o.ends_at - interval '1 second') AT TIME ZONE tz)::date FROM out_of_office o
         WHERE o.principal_id = who
           AND (o.starts_at AT TIME ZONE tz)::date <= day
           AND ((o.ends_at - interval '1 second') AT TIME ZONE tz)::date >= day
    ) s
$$ LANGUAGE sql STABLE;
-- +goose StatementEnd

-- +goose Down
DROP FUNCTION IF EXISTS hearth_out_until(uuid, date, text);
DROP TABLE IF EXISTS out_of_office;
