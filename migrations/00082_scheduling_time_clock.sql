-- The time clock side of scheduling: a location's geofence and clock-in rules,
-- the evidence a punch keeps, the person's scheduling profile, the shift alarm,
-- and the company-wide scheduling settings.
--
-- Punch evidence lives in time_punches keyed by the time entry's id, with no
-- foreign key to time_entries, because with HEARTH_BACKEND=emberops the entry
-- itself lives in EmberOPS. A punch outside the geofence is allowed and
-- flagged; flagged punches show in the approval queue beside the entry.

-- +goose Up

ALTER TABLE company_sites
    ADD COLUMN lat              double precision,
    ADD COLUMN lng              double precision,
    ADD COLUMN timezone         text    NOT NULL DEFAULT '',
    ADD COLUMN schedulable      boolean NOT NULL DEFAULT false,
    ADD COLUMN geofence_on      boolean NOT NULL DEFAULT true,
    ADD COLUMN radius_m         integer NOT NULL DEFAULT 150,
    ADD COLUMN pass_rule        text    NOT NULL DEFAULT 'or',
    ADD COLUMN applies_to       text    NOT NULL DEFAULT 'in',
    ADD COLUMN outside_action   text    NOT NULL DEFAULT 'flag',
    ADD COLUMN early_minutes    integer NOT NULL DEFAULT 15,
    ADD COLUMN auto_out_minutes integer NOT NULL DEFAULT 60,
    ADD COLUMN allowed_ips      text[]  NOT NULL DEFAULT '{}',
    ADD CONSTRAINT company_sites_lat_check CHECK (lat IS NULL OR lat BETWEEN -90 AND 90),
    ADD CONSTRAINT company_sites_lng_check CHECK (lng IS NULL OR lng BETWEEN -180 AND 180),
    ADD CONSTRAINT company_sites_radius_check CHECK (radius_m BETWEEN 25 AND 1000),
    ADD CONSTRAINT company_sites_pass_rule_check CHECK (pass_rule IN ('or', 'and')),
    ADD CONSTRAINT company_sites_applies_check CHECK (applies_to IN ('in', 'both')),
    ADD CONSTRAINT company_sites_outside_check CHECK (outside_action IN ('flag', 'block')),
    ADD CONSTRAINT company_sites_minutes_check CHECK (early_minutes BETWEEN 0 AND 600 AND auto_out_minutes BETWEEN 0 AND 1440);

-- outside_action 'block' is a per-location choice the spec carries over from Sling;
-- the default, and Fireball's decision, is allow and flag.

ALTER TABLE capacity
    ADD COLUMN pay_type              text    NOT NULL DEFAULT 'hourly',
    ADD COLUMN kiosk_pin_hash        text    NOT NULL DEFAULT '',
    ADD COLUMN geofence_exempt       boolean NOT NULL DEFAULT false,
    ADD COLUMN hidden_from_schedule  boolean NOT NULL DEFAULT false,
    ADD COLUMN hire_date             date,
    ADD COLUMN employee_number       text    NOT NULL DEFAULT '',
    ADD CONSTRAINT capacity_pay_type_check CHECK (pay_type IN ('hourly', 'salary'));

ALTER TABLE notification_prefs
    ADD COLUMN shift_alarm_minutes smallint NOT NULL DEFAULT 60,
    ADD COLUMN shift_alarm_channel text     NOT NULL DEFAULT 'email',
    ADD CONSTRAINT notification_prefs_alarm_minutes CHECK (shift_alarm_minutes BETWEEN 0 AND 1440),
    ADD CONSTRAINT notification_prefs_alarm_channel CHECK (shift_alarm_channel IN ('email', 'push', 'both', 'off'));

CREATE TABLE time_punches (
    -- The key the punch has from the moment it starts. In EmberOPS the running timer and the finished entry have different
    -- ids, so the entry the punch ended as is kept apart, in time_entry_id.
    entry_id      uuid             PRIMARY KEY,
    time_entry_id uuid,
    org_id        uuid             NOT NULL REFERENCES orgs (id) ON DELETE CASCADE,
    principal_id  uuid             NOT NULL REFERENCES principals (id) ON DELETE CASCADE,
    shift_id      uuid             REFERENCES shifts (id) ON DELETE SET NULL,
    site_id       uuid             REFERENCES company_sites (id) ON DELETE SET NULL,
    kind          text             NOT NULL DEFAULT 'work',
    source        text             NOT NULL,
    punched_in_at timestamptz      NOT NULL DEFAULT now(),
    punched_out_at timestamptz,
    lat           double precision,
    lng           double precision,
    accuracy_m    double precision,
    distance_m    double precision,
    ip            text             NOT NULL DEFAULT '',
    geofence_pass boolean,
    flagged       boolean          NOT NULL DEFAULT false,
    flag_reason   text             NOT NULL DEFAULT '',
    out_lat       double precision,
    out_lng       double precision,
    out_distance_m double precision,
    out_geofence_pass boolean,
    reviewed_by   uuid             REFERENCES principals (id) ON DELETE SET NULL,
    reviewed_at   timestamptz,
    CONSTRAINT time_punches_kind_check CHECK (kind IN ('work', 'break')),
    CONSTRAINT time_punches_source_check CHECK (source IN ('phone', 'kiosk', 'web'))
);
CREATE INDEX time_punches_flagged_idx ON time_punches (org_id, punched_in_at DESC) WHERE flagged AND reviewed_at IS NULL;
CREATE INDEX time_punches_person_idx ON time_punches (principal_id, punched_in_at DESC);

-- Company-wide scheduling settings, one row per org. Defaults are Fireball's current Sling values.
CREATE TABLE schedule_settings (
    org_id                uuid        PRIMARY KEY REFERENCES orgs (id) ON DELETE CASCADE,
    week_starts           smallint    NOT NULL DEFAULT 1,
    overtime_hours        integer     NOT NULL DEFAULT 40,
    clopening_rest_hours  integer     NOT NULL DEFAULT 8,
    employees_see_all     boolean     NOT NULL DEFAULT true,
    shift_acceptance      boolean     NOT NULL DEFAULT false,
    allow_drops           boolean     NOT NULL DEFAULT true,
    allow_swaps           boolean     NOT NULL DEFAULT true,
    restrict_to_match     boolean     NOT NULL DEFAULT true,
    pto_cap_days          integer,
    updated_at            timestamptz NOT NULL DEFAULT now(),
    CONSTRAINT schedule_week_starts CHECK (week_starts BETWEEN 0 AND 6)
);

-- +goose Down
DROP TABLE IF EXISTS schedule_settings;
DROP TABLE IF EXISTS time_punches;
ALTER TABLE notification_prefs
    DROP CONSTRAINT IF EXISTS notification_prefs_alarm_channel,
    DROP CONSTRAINT IF EXISTS notification_prefs_alarm_minutes,
    DROP COLUMN IF EXISTS shift_alarm_channel, DROP COLUMN IF EXISTS shift_alarm_minutes;
ALTER TABLE capacity
    DROP CONSTRAINT IF EXISTS capacity_pay_type_check,
    DROP COLUMN IF EXISTS employee_number, DROP COLUMN IF EXISTS hire_date, DROP COLUMN IF EXISTS hidden_from_schedule,
    DROP COLUMN IF EXISTS geofence_exempt, DROP COLUMN IF EXISTS kiosk_pin_hash, DROP COLUMN IF EXISTS pay_type;
ALTER TABLE company_sites
    DROP CONSTRAINT IF EXISTS company_sites_minutes_check, DROP CONSTRAINT IF EXISTS company_sites_outside_check,
    DROP CONSTRAINT IF EXISTS company_sites_applies_check, DROP CONSTRAINT IF EXISTS company_sites_pass_rule_check,
    DROP CONSTRAINT IF EXISTS company_sites_radius_check, DROP CONSTRAINT IF EXISTS company_sites_lng_check,
    DROP CONSTRAINT IF EXISTS company_sites_lat_check,
    DROP COLUMN IF EXISTS allowed_ips, DROP COLUMN IF EXISTS auto_out_minutes, DROP COLUMN IF EXISTS early_minutes,
    DROP COLUMN IF EXISTS outside_action, DROP COLUMN IF EXISTS applies_to, DROP COLUMN IF EXISTS pass_rule,
    DROP COLUMN IF EXISTS radius_m, DROP COLUMN IF EXISTS geofence_on, DROP COLUMN IF EXISTS schedulable,
    DROP COLUMN IF EXISTS timezone, DROP COLUMN IF EXISTS lng, DROP COLUMN IF EXISTS lat;
