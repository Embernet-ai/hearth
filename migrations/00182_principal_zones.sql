-- +goose Up
-- The time zone each person reads their clock in. It is taken from their own device the first time they sign in (source 'device') and
-- changed by them in Settings (source 'chosen'). A device report never replaces a row that is already there, so a zone somebody picked
-- stays picked. Nobody with no row reads the company zone until their device has spoken.
CREATE TABLE principal_zones (
    principal_id uuid        PRIMARY KEY REFERENCES principals (id) ON DELETE CASCADE,
    zone         text        NOT NULL,
    source       text        NOT NULL CHECK (source IN ('device', 'chosen')),
    updated_at   timestamptz NOT NULL DEFAULT now(),
    CONSTRAINT principal_zones_zone_len CHECK (char_length(zone) BETWEEN 1 AND 64)
);

-- Somebody who already typed a zone into their notification settings made that choice. The column's own defaults (UTC in the table,
-- America/New_York in the form) were never a choice, so those rows are left to their device.
INSERT INTO principal_zones (principal_id, zone, source)
SELECT principal_id, timezone, 'chosen'
FROM notification_prefs
WHERE timezone NOT IN ('', 'UTC', 'America/New_York')
ON CONFLICT (principal_id) DO NOTHING;

-- +goose Down
DROP TABLE IF EXISTS principal_zones;
