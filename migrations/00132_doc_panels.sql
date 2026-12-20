-- Documents panels: when a person last opened a document (the "last opened" column in the file list), a person's own dictionary words for the spelling
-- check, and the link from a calendar event to the meeting-notes document made for it.

-- +goose Up
CREATE TABLE doc_opens (
    document_id uuid        NOT NULL REFERENCES documents (id) ON DELETE CASCADE,
    person_id   uuid        NOT NULL REFERENCES principals (id) ON DELETE CASCADE,
    opened_at   timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (document_id, person_id)
);

CREATE TABLE dictionary_words (
    org_id    uuid        NOT NULL REFERENCES orgs (id) ON DELETE CASCADE,
    person_id uuid        NOT NULL REFERENCES principals (id) ON DELETE CASCADE,
    word      text        NOT NULL CHECK (char_length(word) BETWEEN 1 AND 80),
    added_at  timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (person_id, word)
);

CREATE TABLE doc_event_links (
    document_id uuid        PRIMARY KEY REFERENCES documents (id) ON DELETE CASCADE,
    org_id      uuid        NOT NULL REFERENCES orgs (id) ON DELETE CASCADE,
    event_id    text        NOT NULL,
    created_by  uuid        REFERENCES principals (id) ON DELETE SET NULL,
    created_at  timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX doc_event_links_event ON doc_event_links (org_id, event_id);

-- +goose Down
DROP TABLE IF EXISTS doc_event_links;
DROP TABLE IF EXISTS dictionary_words;
DROP TABLE IF EXISTS doc_opens;
