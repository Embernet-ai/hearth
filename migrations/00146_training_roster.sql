-- The required security training gets a daily noon roster and a congratulation when somebody finishes. Three small tables carry it.
-- training_watch says when Hearth first looked at a course for an org, so what was already finished then is the baseline and is never congratulated.
-- training_completions is every finish Hearth has seen, once per person, with the moment the congratulation went out (null for the baseline).
-- training_snapshots is the noon record: who still owed the course that day, with names and counts, kept for good.
-- +goose Up
CREATE TABLE training_watch (
    org_id     uuid        NOT NULL REFERENCES orgs (id) ON DELETE CASCADE,
    course     text        NOT NULL,
    started_at timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (org_id, course)
);

CREATE TABLE training_completions (
    org_id       uuid        NOT NULL REFERENCES orgs (id) ON DELETE CASCADE,
    principal_id uuid        NOT NULL REFERENCES principals (id) ON DELETE CASCADE,
    course       text        NOT NULL,
    completed_on date,
    baseline     boolean     NOT NULL DEFAULT false,
    seen_at      timestamptz NOT NULL DEFAULT now(),
    announced_at timestamptz,
    PRIMARY KEY (org_id, principal_id, course)
);

CREATE TABLE training_snapshots (
    org_id    uuid        NOT NULL REFERENCES orgs (id) ON DELETE CASCADE,
    course    text        NOT NULL,
    day       date        NOT NULL,
    total     integer     NOT NULL,
    completed integer     NOT NULL,
    owed      integer     NOT NULL,
    people    jsonb       NOT NULL DEFAULT '[]',
    taken_at  timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (org_id, course, day)
);

-- A training Alert is a reason of its own, and the roster is a job The Machine runs.
ALTER TABLE notifications DROP CONSTRAINT IF EXISTS notifications_reason_check;
ALTER TABLE notifications ADD CONSTRAINT notifications_reason_check
    CHECK (reason IN ('assigned', 'mentioned', 'commented', 'changed', 'due_soon', 'messaged', 'invited', 'cancelled', 'answered', 'training'));
ALTER TABLE machine_jobs DROP CONSTRAINT machine_jobs_kind;
ALTER TABLE machine_jobs ADD CONSTRAINT machine_jobs_kind CHECK (kind IN ('daily_reports', 'post', 'prompt', 'training_overdue', 'training_roster'));

-- +goose Down
DELETE FROM notifications WHERE reason = 'training';
ALTER TABLE notifications DROP CONSTRAINT IF EXISTS notifications_reason_check;
ALTER TABLE notifications ADD CONSTRAINT notifications_reason_check
    CHECK (reason IN ('assigned', 'mentioned', 'commented', 'changed', 'due_soon', 'messaged', 'invited', 'cancelled', 'answered'));
DELETE FROM machine_jobs WHERE kind = 'training_roster';
ALTER TABLE machine_jobs DROP CONSTRAINT machine_jobs_kind;
ALTER TABLE machine_jobs ADD CONSTRAINT machine_jobs_kind CHECK (kind IN ('daily_reports', 'post', 'prompt', 'training_overdue'));
DROP TABLE training_snapshots;
DROP TABLE training_completions;
DROP TABLE training_watch;
