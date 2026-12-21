-- The University screen: how far along each person is, and how far each assigner reaches.
--
-- progress is the percent the learning platform last reported for the course, kept beside the assignment so the screen reads one table.
-- scope says whom an assigner may assign: 'all' (Patrick, Eric, Yessid and everyone named before this) or 'department' (the people named
-- for their own department, who assign the people of the departments they run or sit in).

-- +goose Up
ALTER TABLE university_assignments
    ADD COLUMN progress    real        NOT NULL DEFAULT 0,
    ADD COLUMN progress_at timestamptz;
UPDATE university_assignments SET progress = 100 WHERE status = 'completed';

ALTER TABLE university_assigners
    ADD COLUMN scope text NOT NULL DEFAULT 'all';
ALTER TABLE university_assigners
    ADD CONSTRAINT university_assigners_scope CHECK (scope IN ('all', 'department'));

-- +goose Down
ALTER TABLE university_assigners DROP CONSTRAINT university_assigners_scope;
ALTER TABLE university_assigners DROP COLUMN scope;
ALTER TABLE university_assignments DROP COLUMN progress_at, DROP COLUMN progress;
