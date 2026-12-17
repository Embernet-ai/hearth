-- EmberNet University: who may assign training, and what each person was assigned. The courses and their lessons, quizzes and
-- certificates live in the learning platform (Frappe LMS in EmberOps); Hearth owns the assignment, the due date and the task a person
-- sees, so the bell, the due sweeps and The Machine all work from what Hearth already has.

-- +goose Up
CREATE TABLE university_assigners (
    org_id       uuid        NOT NULL REFERENCES orgs (id) ON DELETE CASCADE,
    principal_id uuid        NOT NULL REFERENCES principals (id) ON DELETE CASCADE,
    added_by     uuid        REFERENCES principals (id) ON DELETE SET NULL,
    created_at   timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (org_id, principal_id)
);

CREATE TABLE university_assignments (
    id           uuid        PRIMARY KEY,
    org_id       uuid        NOT NULL REFERENCES orgs (id) ON DELETE CASCADE,
    principal_id uuid        NOT NULL REFERENCES principals (id) ON DELETE CASCADE,
    document_id  uuid        REFERENCES documents (id) ON DELETE SET NULL,
    course       text        NOT NULL,
    course_title text        NOT NULL,
    assigned_by  uuid        NOT NULL REFERENCES principals (id) ON DELETE RESTRICT,
    due_at       timestamptz,
    status       text        NOT NULL DEFAULT 'assigned',
    enroll_error text        NOT NULL DEFAULT '',
    enrolled_at  timestamptz,
    completed_at timestamptz,
    certificate  text        NOT NULL DEFAULT '',
    created_at   timestamptz NOT NULL DEFAULT now(),
    CONSTRAINT university_assignments_status CHECK (status IN ('assigned', 'enrolled', 'completed'))
);

-- One open assignment of a course per person: assigning it again finds the one that is there.
CREATE UNIQUE INDEX university_assignments_open_key
    ON university_assignments (org_id, principal_id, course) WHERE status <> 'completed';
CREATE INDEX university_assignments_status_idx ON university_assignments (org_id, status);
CREATE INDEX university_assignments_person_idx ON university_assignments (org_id, principal_id);

-- The Machine chases overdue training as well as missing daily reports.
ALTER TABLE machine_jobs DROP CONSTRAINT machine_jobs_kind;
ALTER TABLE machine_jobs ADD CONSTRAINT machine_jobs_kind CHECK (kind IN ('daily_reports', 'post', 'prompt', 'training_overdue'));

-- +goose Down
ALTER TABLE machine_jobs DROP CONSTRAINT machine_jobs_kind;
ALTER TABLE machine_jobs ADD CONSTRAINT machine_jobs_kind CHECK (kind IN ('daily_reports', 'post', 'prompt'));
DROP TABLE university_assignments;
DROP TABLE university_assigners;
