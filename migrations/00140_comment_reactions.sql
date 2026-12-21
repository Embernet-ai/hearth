-- Emoji reactions on a comment in a document, a slide or a cell, as in Google Docs: one row per person per emoji, toggled by pressing it again.
-- +goose Up
CREATE TABLE comment_reactions (
    comment_id   uuid        NOT NULL REFERENCES document_comments (id) ON DELETE CASCADE,
    principal_id uuid        NOT NULL,
    emoji        text        NOT NULL CHECK (char_length(emoji) BETWEEN 1 AND 32),
    created_at   timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (comment_id, principal_id, emoji)
);

-- +goose Down
DROP TABLE IF EXISTS comment_reactions;
