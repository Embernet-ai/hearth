-- The Machine: a locked channel only the system posts in, and the jobs that make it talk.
--
-- The first job names everyone who has not filed the last working day's daily report. More jobs are added later from the MCP
-- tools or the settings page, with no code: a message on a schedule, or a prompt for an MCP client to run.

-- +goose Up

-- A system channel is locked: people read it and react to it, and cannot post, edit, delete, leave or archive it.
ALTER TABLE channels ADD COLUMN system boolean NOT NULL DEFAULT false;
ALTER TABLE channels DROP CONSTRAINT channels_kind_check;
ALTER TABLE channels ADD CONSTRAINT channels_kind_check CHECK (kind IN ('channel', 'department', 'dm', 'system'));
CREATE UNIQUE INDEX channels_one_system_per_org ON channels (org_id) WHERE system;

-- The Daily reports area keeps its documents and gets no chat channel of its own: The Machine replaces it. Whoever marks that area
-- as a department is overruled, so its channel never comes back.
-- +goose StatementBegin
CREATE FUNCTION hearth_no_reports_department() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
    IF NEW.open_to_all AND lower(NEW.name) = 'daily reports' THEN NEW.is_department := false; END IF;
    RETURN NEW;
END $$;
-- +goose StatementEnd
CREATE TRIGGER spaces_no_reports_department BEFORE INSERT OR UPDATE ON spaces
    FOR EACH ROW EXECUTE FUNCTION hearth_no_reports_department();
UPDATE spaces SET is_department = false WHERE open_to_all AND lower(name) = 'daily reports' AND is_department;
-- A channel made for it before this release is archived, never deleted.
UPDATE channels SET archived_at = COALESCE(archived_at, now())
 WHERE department_id IN (SELECT id FROM spaces WHERE open_to_all AND lower(name) = 'daily reports');

CREATE TABLE machine_settings (
    org_id     uuid        PRIMARY KEY REFERENCES orgs (id) ON DELETE CASCADE,
    enabled    boolean     NOT NULL DEFAULT true,
    -- The zone the org's mornings and days are counted in.
    timezone   text        NOT NULL DEFAULT 'America/New_York',
    updated_at timestamptz NOT NULL DEFAULT now(),
    updated_by uuid        REFERENCES principals (id) ON DELETE SET NULL
);

-- Days the company is closed. Nobody is chased for a daily report on one.
CREATE TABLE machine_holidays (
    org_id     uuid        NOT NULL REFERENCES orgs (id) ON DELETE CASCADE,
    day        date        NOT NULL,
    name       text        NOT NULL DEFAULT '',
    created_by uuid        REFERENCES principals (id) ON DELETE SET NULL,
    created_at timestamptz NOT NULL DEFAULT now(),
    -- Removing a holiday archives it, like every removal here.
    archived_at timestamptz,
    PRIMARY KEY (org_id, day)
);

CREATE TABLE machine_jobs (
    id         uuid        PRIMARY KEY,
    org_id     uuid        NOT NULL REFERENCES orgs (id) ON DELETE CASCADE,
    -- A stable name for a job the product ships, such as daily-reports. Empty for one somebody added.
    key        text        NOT NULL DEFAULT '',
    name       text        NOT NULL,
    -- daily_reports names who has not filed; post says a fixed message; prompt hands its text to an MCP client to run.
    kind       text        NOT NULL,
    -- Time of day as HH:MM, in the org's zone.
    run_at     text        NOT NULL DEFAULT '08:00',
    -- Which weekdays it fires on, 0 Sunday to 6 Saturday.
    days       smallint[]  NOT NULL DEFAULT '{1,2,3,4,5}',
    -- The message for a post job, the instruction for a prompt job.
    body       text        NOT NULL DEFAULT '',
    enabled    boolean     NOT NULL DEFAULT true,
    created_by uuid        REFERENCES principals (id) ON DELETE SET NULL,
    created_at timestamptz NOT NULL DEFAULT now(),
    updated_at timestamptz NOT NULL DEFAULT now(),
    archived_at timestamptz,
    CONSTRAINT machine_jobs_kind CHECK (kind IN ('daily_reports', 'post', 'prompt')),
    CONSTRAINT machine_jobs_run_at CHECK (run_at ~ '^([01][0-9]|2[0-3]):[0-5][0-9]$'),
    CONSTRAINT machine_jobs_days CHECK (cardinality(days) BETWEEN 1 AND 7 AND days <@ ARRAY[0,1,2,3,4,5,6]::smallint[])
);
CREATE UNIQUE INDEX machine_jobs_key_idx ON machine_jobs (org_id, key) WHERE key <> '' AND archived_at IS NULL;

-- One row per job per day it ran. The primary key is what stops a restart from posting twice.
CREATE TABLE machine_runs (
    job_id     uuid        NOT NULL REFERENCES machine_jobs (id) ON DELETE CASCADE,
    run_day    date        NOT NULL,
    org_id     uuid        NOT NULL REFERENCES orgs (id) ON DELETE CASCADE,
    -- started: claimed and not finished; posted: it said its piece; pending: a prompt waiting for an MCP client; done: that client finished it.
    status     text        NOT NULL DEFAULT 'started',
    message_id uuid        REFERENCES messages (id) ON DELETE SET NULL,
    prompt     text        NOT NULL DEFAULT '',
    result     text        NOT NULL DEFAULT '',
    claimed_at timestamptz NOT NULL DEFAULT now(),
    finished_at timestamptz,
    PRIMARY KEY (job_id, run_day),
    CONSTRAINT machine_runs_status CHECK (status IN ('started', 'posted', 'pending', 'done'))
);
CREATE INDEX machine_runs_pending_idx ON machine_runs (org_id) WHERE status = 'pending';

-- +goose Down
DROP TRIGGER IF EXISTS spaces_no_reports_department ON spaces;
DROP FUNCTION IF EXISTS hearth_no_reports_department();
DROP TABLE IF EXISTS machine_runs;
DROP TABLE IF EXISTS machine_jobs;
DROP TABLE IF EXISTS machine_holidays;
DROP TABLE IF EXISTS machine_settings;
DROP INDEX IF EXISTS channels_one_system_per_org;
UPDATE channels SET kind = 'channel' WHERE kind = 'system';
ALTER TABLE channels DROP CONSTRAINT IF EXISTS channels_kind_check;
ALTER TABLE channels ADD CONSTRAINT channels_kind_check CHECK (kind IN ('channel', 'department', 'dm'));
ALTER TABLE channels DROP COLUMN IF EXISTS system;
