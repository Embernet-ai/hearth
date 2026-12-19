-- Audience questions for a presentation, kept with the deck instead of in memory, so a talk's questions survive a restart and a second server
-- sees the same list. A question belongs to its deck and goes with it; a vote is one person's, once.

-- +goose Up
CREATE TABLE deck_questions (
    id          uuid        PRIMARY KEY,
    org_id      uuid        NOT NULL REFERENCES orgs (id) ON DELETE CASCADE,
    document_id uuid        NOT NULL REFERENCES documents (id) ON DELETE CASCADE,
    body        text        NOT NULL CHECK (char_length(body) BETWEEN 1 AND 300),
    asker_id    uuid        REFERENCES principals (id) ON DELETE SET NULL,
    asker_name  text        NOT NULL DEFAULT 'Someone',
    answered_at timestamptz,
    created_at  timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX deck_questions_doc_idx ON deck_questions (document_id, created_at);

CREATE TABLE deck_question_votes (
    question_id  uuid        NOT NULL REFERENCES deck_questions (id) ON DELETE CASCADE,
    principal_id uuid        NOT NULL REFERENCES principals (id) ON DELETE CASCADE,
    created_at   timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (question_id, principal_id)
);

-- +goose Down
DROP TABLE IF EXISTS deck_question_votes;
DROP TABLE IF EXISTS deck_questions;
